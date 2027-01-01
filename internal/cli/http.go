package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func validServer(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Scheme == "https" && u.Hostname() != "" || u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
}

const invalidServer = "Use an HTTPS server URL, or HTTP for a loopback address"

// Agents wait for hooks, which are killed after five seconds, so an unreachable server has to fail well before that.
const connectTimeout = 1500 * time.Millisecond

var client = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if host == "localhost" {
			address = net.JoinHostPort("127.0.0.1", port)
		}
		return (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, network, address)
	}},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (a *app) send(ctx context.Context, method, path string, body json.RawMessage) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.server+"/v1/"+path, bytes.NewReader(body))
	if err != nil {
		return nil, usage("Invalid request URL")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, local("unreachable", "Cannot reach "+a.server)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, local("unreachable", "Could not read response from "+a.server)
	}
	switch res.StatusCode {
	case 200, 201:
		if json.Valid(data) {
			return data, nil
		}
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return nil, local("unreachable", "Cannot reach "+a.server)
	default:
		var p api.Problem
		if json.Unmarshal(data, &p) == nil && p.Code != "" {
			p.Status = res.StatusCode
			return nil, &p
		}
	}
	return nil, local("internal", "Unexpected response from "+a.server)
}

func (a *app) request(method, path string, value any) (json.RawMessage, error) {
	if !a.flushed {
		if _, err := a.flush(nil, false); err != nil {
			return nil, err
		}
	}
	var body json.RawMessage
	if value != nil {
		data, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		body = data
	}
	return a.send(context.Background(), method, path, body)
}

func (a *app) get(path string, dst any) error {
	value, err := a.request("GET", path, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(value, dst)
}

func projectPath(key string) string {
	if key == "." || key == ".." {
		key = strings.ReplaceAll(key, ".", "%2E")
		return "projects/" + key
	}
	return "projects/" + url.PathEscape(key)
}
