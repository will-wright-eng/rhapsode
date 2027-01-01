package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/server"
)

type client struct {
	t *testing.T
	http.Handler
}

func open(t *testing.T, path string) client {
	t.Helper()
	s, err := server.Open(path, "mac", []string{"app", "tool"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return client{t, s.Handler()}
}

func (c client) send(method, path string, data any) *httptest.ResponseRecorder {
	c.t.Helper()
	var b bytes.Buffer
	if raw, ok := data.(string); ok {
		b.WriteString(raw)
	} else if data != nil {
		if err := json.NewEncoder(&b).Encode(data); err != nil {
			c.t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, "/v1/"+path, &b)
	r.Host = "127.0.0.1:7337"
	c.ServeHTTP(w, r)
	return w
}

func (c client) call(method, path string, data any, status int, dst any) {
	c.t.Helper()
	w := c.send(method, path, data)
	if w.Code != status {
		c.t.Fatalf("%s %s expected %d, got %d %s", method, path, status, w.Code, w.Body)
	}
	if status >= 400 && w.Header().Get("Content-Type") != "application/problem+json" {
		c.t.Fatal(w.Header())
	}
	if dst != nil {
		if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
			c.t.Fatal(err)
		}
	}
}

func checkpoint(remote string) api.RecordRequest {
	return api.RecordRequest{
		Entry:   api.Entry{ID: uuid.Must(uuid.NewV7()).String(), Event: "started", Summary: "Started", Source: "reported", Agent: "codex", OccurredAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)},
		Project: api.Selector{Name: "Widget", Identities: []api.Identity{{Type: "remote", Value: remote}}},
	}
}

func (c client) record(req api.RecordRequest, status int) api.RecordResponse {
	c.t.Helper()
	var result api.RecordResponse
	c.call("POST", "checkpoints", req, status, &result)
	return result
}

func TestReplayAndCorrections(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("git@github.com:Acme/Widget.git")
	first := c.record(req, 201)
	if !first.ProjectCreated || first.Checkpoint.Machine != "mac" {
		t.Fatal(first)
	}
	var p api.Problem
	changed := req
	changed.Summary = "Changed"
	c.call("POST", "checkpoints", changed, 409, &p)
	if p.Code != "id_conflict" {
		t.Fatal(p)
	}
	late := checkpoint("https://github.com/acme/widget")
	late.OccurredAt = req.OccurredAt.Add(-24 * time.Hour)
	late.Event = "paused"
	if got := c.record(late, 201); got.Project.ID != first.Project.ID || *got.Project.ReportedStatus != "active" {
		t.Fatal(got)
	}
	inferred := checkpoint("github.com/acme/widget")
	inferred.OccurredAt = req.OccurredAt.Add(time.Hour)
	inferred.Source = "inferred"
	inferred.Event = "shipped"
	if got := c.record(inferred, 201); *got.Project.ReportedStatus != "active" {
		t.Fatal(got)
	}
	var stale struct{ Items []api.Stale }
	c.call("GET", "stale", nil, 200, &stale)
	if len(stale.Items) != 2 || !slices.ContainsFunc(stale.Items, func(s api.Stale) bool { return s.Reason == "mismatch" }) {
		t.Fatal(stale)
	}
	fix := checkpoint("github.com/acme/widget")
	fix.Event = "blocked"
	fix.OccurredAt = inferred.OccurredAt.Add(time.Hour)
	fix.Corrects = new(req.ID)
	if got := c.record(fix, 201); *got.Project.ReportedStatus != "blocked" {
		t.Fatal(got)
	}
	replay := c.record(req, 200)
	if replay.ProjectCreated || *replay.Checkpoint.CorrectedBy != fix.ID || *replay.Project.ReportedStatus != "blocked" {
		t.Fatal(replay)
	}
	var page api.Page[api.Checkpoint]
	c.call("GET", "checkpoints?project=widget&limit=2", nil, 200, &page)
	if len(page.Items) != 2 || page.Items[0].ID != fix.ID || page.NextCursor == nil {
		t.Fatal(page)
	}
	cursor := *page.NextCursor
	c.call("GET", "checkpoints?cursor="+cursor, nil, 422, nil)
	c.call("GET", "checkpoints?project=widget&limit=2&cursor="+cursor, nil, 200, &page)
	if len(page.Items) != 2 || page.Items[1].ID != late.ID || page.NextCursor != nil {
		t.Fatal(page)
	}
}

func TestMergeChain(t *testing.T) {
	c := open(t, ":memory:")
	a := checkpoint("github.com/a/widget")
	original := c.record(a, 201)
	b := c.record(checkpoint("github.com/b/widget"), 201)
	var target api.Project
	c.call("POST", "projects", `{"name":"Other","tags":["lang:go"]}`, 201, &target)
	c.call("PATCH", "projects/widget", `{"add_tags":["lang:sql"]}`, 200, nil)
	c.call("POST", "projects/widget/merge", `{"into":"widget-2"}`, 200, nil)
	c.call("POST", "projects/widget-2/merge", `{"into":"other"}`, 200, nil)
	var problem api.Problem
	c.call("PATCH", "projects/widget", "{}", 409, &problem)
	if problem.Code != "project_merged" || problem.ProjectID != target.ID {
		t.Fatal(problem)
	}
	c.call("POST", "projects/other/merge", `{"into":"widget"}`, 409, nil)
	if got := c.record(a, 200); got.Project.ID != target.ID || got.Checkpoint.ProjectID != original.Project.ID {
		t.Fatal(got)
	}
	newReq := checkpoint("")
	newReq.Project = api.Selector{ID: original.Project.ID}
	if got := c.record(newReq, 201); got.Checkpoint.ProjectID != target.ID {
		t.Fatal(got)
	}
	for _, project := range []string{"widget", "widget-2", b.Project.ID, "other"} {
		var d api.Details
		c.call("GET", "projects/"+project, nil, 200, &d)
		if d.Project.ID != target.ID || len(d.Checkpoints) != 3 || len(d.MergedFrom) != 2 || len(d.Project.Tags) != 2 || len(d.Project.Identities) != 2 {
			t.Fatal(d)
		}
	}
}

func TestRollbackAndConcurrentDelivery(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("github.com/a/widget")
	race := func(same bool, want int) {
		var wg sync.WaitGroup
		codes := make(chan int, 8)
		for range cap(codes) {
			next := req
			if !same {
				next.ID = uuid.Must(uuid.NewV7()).String()
			}
			wg.Go(func() { codes <- c.send("POST", "checkpoints", next).Code })
		}
		wg.Wait()
		close(codes)
		count := 0
		for status := range codes {
			if status == 201 {
				count++
			} else if status != want {
				t.Fatal(status)
			}
		}
		if count != 1 {
			t.Fatal(count)
		}
	}
	race(true, 200)
	fix := checkpoint("github.com/fork/widget")
	fix.Corrects = new(req.ID)
	fix.Source = "inferred"
	c.call("POST", "checkpoints", fix, 422, nil)
	c.call("GET", "resolve?remote=github.com/fork/widget", nil, 404, nil)
	fix.Source = "reported"
	req = fix
	race(false, 409)
	var d api.Details
	c.call("GET", "projects/widget", nil, 200, &d)
	if d.Project.Status != nil || len(d.Checkpoints) != 1 {
		t.Fatal(d)
	}
}

func TestPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	req := checkpoint("https://user:secret@GitHub.com:443/A/Widget.git?q=secret#secret")
	t.Run("write", func(t *testing.T) { open(t, path).record(req, 201) })
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("secret")) {
		t.Fatal("database missing or contains credentials")
	}
	c := open(t, path)
	c.record(req, 200)
	var project api.Project
	c.call("GET", "resolve?remote=github.com/a/widget", nil, 200, &project)
	if project.Identities[0].Value != "github.com/a/widget" {
		t.Fatal(project)
	}
}

func TestProjectOperations(t *testing.T) {
	c := open(t, ":memory:")
	c.call("GET", "health", nil, 200, nil)
	c.call("GET", "kinds", nil, 200, nil)
	c.call("POST", "projects", `{"name":"Hi There!","kind":"app","tags":["lang:go"]}`, 201, nil)
	c.call("PATCH", "projects/hi-there", `{"kind":null,"remove_tags":["lang:go"],"add_tags":["lang:go","lang:sql"],"add_identities":[{"type":"remote","value":"git@EXAMPLE.org:Org/Test.git"}]}`, 200, nil)
	var projects api.Page[api.Project]
	c.call("GET", "projects?q=HI+org&tag=lang:sql&tag=lang:go", nil, 200, &projects)
	if len(projects.Items) != 1 || projects.Items[0].Kind != nil {
		t.Fatal(projects)
	}
	c.call("POST", "projects", `{"name":"foo","identities":[{"type":"remote","value":"example.org/Org/Test"}]}`, 409, nil)
	c.call("GET", "projects?limit=201", nil, 422, nil)
	c.call("GET", "projects?unknown=value", nil, 400, nil)
	c.call("POST", "projects", "{", 400, nil)
	for _, method := range []string{"PATCH", "DELETE"} {
		if w := c.send(method, "checkpoints/"+strings.Repeat("a", 36), nil); w.Code < 400 {
			t.Fatal(w.Code)
		}
	}
}

func TestValidationAndHistoryFilters(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("gitlab.com/example/widget")
	req.OccurredAt = time.Now().UTC().Add(time.Hour)
	var p api.Problem
	c.call("POST", "checkpoints", req, 422, &p)
	if p.Code != "invalid_time" || p.Field != "occurred_at" {
		t.Fatal(p)
	}
	req.OccurredAt = time.Date(2025, 2, 1, 1, 0, 0, 0, time.UTC)
	req.Summary = strings.Repeat("界", 500)
	original := c.record(req, 201)
	req.ID = uuid.Must(uuid.NewV7()).String()
	req.Event = "shipped"
	req.OccurredAt = req.OccurredAt.Add(time.Nanosecond)
	second := c.record(req, 201)
	if *second.Project.Status != "shipped" {
		t.Fatal(second)
	}
	var history api.Page[api.Checkpoint]
	c.call("GET", "checkpoints?since=2025-02-01T01:00:00Z&until=2025-02-01T01:00:00.000000001Z&source=reported&machine=mac&agent=codex&event=started", nil, 200, &history)
	if len(history.Items) != 1 || history.Items[0].ID != original.Checkpoint.ID {
		t.Fatal(history)
	}
	c.call("POST", "projects", `{"name":"Widget"}`, 201, nil)
	var page api.Page[api.Project]
	c.call("GET", "projects?limit=1", nil, 200, &page)
	if page.NextCursor == nil || len(page.Items) != 1 || page.Items[0].ID != original.Project.ID {
		t.Fatal(page)
	}
	c.call("GET", "projects?limit=1&cursor="+*page.NextCursor, nil, 200, &page)
	if page.NextCursor != nil || len(page.Items) != 1 || page.Items[0].Slug != "widget-2" {
		t.Fatal(page)
	}
}

func TestBrowserRequests(t *testing.T) {
	c := open(t, ":memory:")
	for _, tc := range []struct {
		method, host, origin, site string
		status                     int
	}{
		{"GET", "127.0.0.1:7337", "", "", 200},
		{"GET", "localhost:7337", "", "", 200},
		{"GET", "[::1]:7337", "", "", 200},
		{"GET", "evil.example", "", "", 403},
		{"GET", "127.0.0.1.evil.example:7337", "", "", 403},
		{"GET", "", "", "", 403},
		{"POST", "127.0.0.1:7337", "", "", 201},
		{"POST", "127.0.0.1:7337", "http://127.0.0.1:7337", "", 201},
		{"POST", "127.0.0.1:7337", "https://evil.example", "", 403},
		{"POST", "127.0.0.1:7337", "null", "", 403},
		{"POST", "127.0.0.1:7337", "", "cross-site", 403},
		{"POST", "evil.example", "http://evil.example", "same-origin", 403},
	} {
		r := httptest.NewRequest(tc.method, "/v1/projects", strings.NewReader(`{"name":"Widget"}`))
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		if w.Code != tc.status || tc.status == 403 && !strings.Contains(w.Body.String(), `"code":"forbidden"`) {
			t.Errorf("%+v: got %d %s", tc, w.Code, w.Body)
		}
	}
	var projects api.Page[api.Project]
	c.call("GET", "projects", nil, 200, &projects)
	if len(projects.Items) != 2 {
		t.Fatal(projects)
	}
}

func TestTailnetRequests(t *testing.T) {
	s, err := server.Open(":memory:", "mac", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const host, user = "ledger.example.ts.net", "owner@example.org"
	for _, tc := range []struct {
		name, host, user  string
		proxied, disabled bool
		status            int
	}{
		{name: "owner", host: host, user: user, proxied: true, status: 200},
		{name: "owner on another port", host: host + ":8443", user: user, proxied: true, status: 200},
		{name: "another user", host: host, user: "guest@example.org", proxied: true, status: 403},
		{name: "tagged device", host: host, proxied: true, status: 403},
		{name: "tagged device posing as local", host: "127.0.0.1:7337", proxied: true, status: 403},
		{name: "owner through another name", host: "evil.example", user: user, proxied: true, status: 403},
		{name: "not through the proxy", host: host, user: user, status: 403},
		{name: "sharing not configured", host: host, user: user, proxied: true, disabled: true, status: 403},
		{name: "unnamed user while not configured", host: host, proxied: true, disabled: true, status: 403},
		{name: "local", host: "127.0.0.1:7337", status: 200},
	} {
		s.Tailnet = server.Tailnet{Host: host, User: user}
		if tc.disabled {
			s.Tailnet = server.Tailnet{}
		}
		r := httptest.NewRequest("GET", "/v1/health", nil)
		r.Host = tc.host
		if tc.proxied {
			r.Header.Set("X-Forwarded-Host", tc.host)
		}
		if tc.user != "" {
			r.Header.Set("Tailscale-User-Login", tc.user)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: got %d %s", tc.name, w.Code, w.Body)
		}
	}
}

func TestCheckpointMachine(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("github.com/org/widget")
	if got := c.record(req, 201).Checkpoint.Machine; got != "mac" {
		t.Fatal("older clients should be recorded as the server's machine", got)
	}
	req = checkpoint("github.com/org/widget")
	req.Machine = "laptop"
	for _, status := range []int{201, 200} {
		if got := c.record(req, status).Checkpoint.Machine; got != "laptop" {
			t.Fatal(got)
		}
	}
	req = checkpoint("github.com/org/widget")
	req.Machine = strings.Repeat("a", 256)
	c.record(req, 422)
}
