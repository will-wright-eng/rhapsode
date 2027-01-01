package server

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/will-wright-eng/rhapsode/internal/api"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Server struct {
	Tailnet Tailnet
	db      *sql.DB
	machine string
	kinds   []string
}

// Tailnet names the only host and user accepted through tailscale serve. The zero value accepts neither.
type Tailnet struct {
	Host string `json:"tailnet_host"`
	User string `json:"tailnet_user"`
}

func Open(path, machine string, kinds []string) (*Server, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Serialize read-modify-write transactions, since this server is the ledger's only writer.
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA foreign_keys=ON;" + schema); err != nil {
		db.Close()
		return nil, err
	}
	if err = dropConfirmed(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Server{db: db, machine: machine, kinds: kinds}, nil
}

// Ledgers created before confirmation was removed have a NOT NULL column that would reject new projects.
func dropConfirmed(db *sql.DB) error {
	var found bool
	err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('projects') WHERE name='confirmed')").Scan(&found)
	if err != nil || !found {
		return err
	}
	_, err = db.Exec("ALTER TABLE projects DROP COLUMN confirmed")
	return err
}

func (s *Server) Close() error { return s.db.Close() }

type request struct {
	*Server
	*sql.Tx
	*http.Request
	query  url.Values
	body   []byte
	now    time.Time
	status int
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	crossOrigin := http.NewCrossOriginProtection()
	handle := func(pattern, params string, fn func(*request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			req := &request{Server: s, Request: r, status: 200}
			var result any
			var err error
			if !s.allowed(r) || crossOrigin.Check(r) != nil {
				err = problem(403, "forbidden", "Requests must come from this machine or the configured tailnet user, and from the same origin")
			} else {
				result, err = req.run(params, fn)
			}
			if err != nil {
				var p *api.Problem
				if !errors.As(err, &p) {
					log.Printf("ledger operation failed: %v", err)
					p = problem(500, "internal", "Ledger operation failed")
				}
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(p.Status)
				json.NewEncoder(w).Encode(p)
				return
			}
			if html, ok := result.(document); ok {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Content-Security-Policy", scorePolicy)
				w.Write(html)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(req.status)
			json.NewEncoder(w).Encode(result)
		})
	}
	handle("GET /{$}", "", (*request).score)
	handle("GET /v1/health", "", func(r *request) (any, error) {
		return map[string]any{"version": "v1", "mode": "local", "machine": s.machine, "time": r.now}, nil
	})
	handle("GET /v1/kinds", "", func(r *request) (any, error) { return map[string]any{"items": s.kinds}, nil })
	handle("POST /v1/projects", "", (*request).create)
	handle("GET /v1/projects", "q kind status tag machine limit cursor", (*request).search)
	handle("GET /v1/projects/{project}", "", (*request).details)
	handle("PATCH /v1/projects/{project}", "", (*request).edit)
	handle("POST /v1/projects/{project}/merge", "", (*request).merge)
	handle("GET /v1/resolve", "remote", (*request).resolve)
	handle("POST /v1/checkpoints", "", (*request).record)
	handle("GET /v1/checkpoints", "project machine agent source event since until limit cursor", (*request).history)
	handle("GET /v1/stale", "quiet_days", (*request).stale)
	return mux
}

func (s *Server) allowed(r *http.Request) bool {
	// A web page can reach a loopback server through DNS rebinding, which leaves its own hostname in Host.
	u, err := url.Parse("http://" + r.Host)
	if err != nil {
		return false
	}
	// tailscale serve passes on whatever Host the client chose, even a loopback one, but always sets this header.
	if _, proxied := r.Header["X-Forwarded-Host"]; !proxied {
		return strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	}
	// It also replaces any Tailscale-User-Login the client sent, and omits it for tagged devices and Funnel.
	return s.Tailnet.Host != "" && strings.EqualFold(u.Hostname(), s.Tailnet.Host) &&
		s.Tailnet.User != "" && strings.EqualFold(r.Header.Get("Tailscale-User-Login"), s.Tailnet.User)
}

func (r *request) run(params string, fn func(*request) (any, error)) (any, error) {
	var err error
	r.query, err = url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, malformed()
	}
	allowed := strings.Fields(params)
	for k, v := range r.query {
		if !slices.Contains(allowed, k) || len(v) > 1 && k != "tag" {
			return nil, malformed()
		}
	}
	if r.Method == "POST" || r.Method == "PATCH" {
		const maxBody = 4 << 20
		r.body, err = io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil || len(r.body) > maxBody || !utf8.Valid(r.body) || !json.Valid(r.body) {
			return nil, malformed()
		}
	}
	r.Tx, err = r.db.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer r.Rollback()
	r.now = time.Now().UTC()
	result, err := fn(r)
	if err != nil {
		return nil, err
	}
	return result, r.Commit()
}

func problem(status int, code, detail string) *api.Problem {
	title := strings.ReplaceAll(code, "_", " ")
	return &api.Problem{Status: status, Code: code, Title: strings.ToUpper(title[:1]) + title[1:], Detail: detail}
}
func invalid(field string) *api.Problem {
	p := problem(422, "invalid_field", "Invalid value for "+field)
	p.Field = field
	return p
}
func malformed() error { return problem(400, "malformed_request", "Invalid JSON or query parameters") }
func missing() error   { return problem(404, "not_found", "Record not found") }

func (r *request) decode(dst any) error {
	if err := json.Unmarshal(r.body, dst); err != nil {
		var e *json.UnmarshalTypeError
		if errors.As(err, &e) && e.Field != "" {
			return invalid(e.Field)
		}
		var parseErr *time.ParseError
		if errors.As(err, &parseErr) {
			return invalid("occurred_at")
		}
		return malformed()
	}
	return nil
}
