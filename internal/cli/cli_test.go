package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/cli"
	"github.com/will-wright-eng/rhapsode/internal/server"
)

type fixture struct {
	t       *testing.T
	url     string
	offline atomic.Bool
}

func setup(t *testing.T) *fixture {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("RHAP_AGENT", "test-agent")
	for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID"} {
		t.Setenv(name, "")
	}
	t.Chdir(t.TempDir())
	db, err := server.Open(":memory:", "test-host", []string{"tool", "app"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &fixture{t: t}
	handler := db.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.offline.Load() {
			w.WriteHeader(500)
			w.Write([]byte(`{"code":"internal","status":500}`))
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	f.run(0, nil, "config", "set", "server", f.url)
	return f
}

func (f *fixture) run(code int, dst any, args ...string) string {
	f.t.Helper()
	var out, stderr bytes.Buffer
	got := cli.Run(append([]string{"--json"}, args...), &out, &stderr)
	if got != code {
		f.t.Fatalf("%v: exit %d, expected %d, stdout %s stderr %s", args, got, code, &out, &stderr)
	}
	data := out.Bytes()
	if got != 0 {
		if out.Len() != 0 {
			f.t.Fatal("unexpected stdout", out.String())
		}
		lines := bytes.Split(bytes.TrimSpace(stderr.Bytes()), []byte("\n"))
		data = lines[len(lines)-1]
	}
	if dst != nil {
		if err := json.Unmarshal(data, dst); err != nil {
			f.t.Fatalf("%v: %s, %v", args, data, err)
		}
	}
	return string(data)
}

func hostname(t *testing.T) string {
	t.Helper()
	name, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func git(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

func TestOfflineDelivery(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "upstream", "https://user:secret@GitHub.com:443/Org/Widget.git?token=secret#ref")
	f.run(3, nil, "get")
	f.offline.Store(true)
	var queued struct {
		Queued bool
		ID     string
	}
	f.run(0, &queued, "checkpoint", "--event", "started", "--summary", "First", "--at", "2025-01-01T00:00:00Z")
	if !queued.Queued || queued.ID == "" {
		t.Fatal(queued)
	}
	var cfg struct {
		Path string `json:"queue_path"`
	}
	f.run(0, &cfg, "config", "show")
	data, err := os.ReadFile(filepath.Join(cfg.Path, queued.ID+".json"))
	if err != nil || bytes.Contains(data, []byte("secret")) || !bytes.Contains(data, []byte("github.com/org/widget")) {
		t.Fatal("missing or unsafe queued request", err)
	}
	f.run(5, nil, "queue", "flush")
	f.offline.Store(false)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("sent checkpoint to other server")
		}
		w.Write([]byte(`{"items":[]}`))
	}))
	defer other.Close()
	f.run(0, nil, "kinds", "--server", other.URL)
	if !strings.Contains(f.run(0, nil, "queue", "list"), queued.ID) {
		t.Fatal("queue changed")
	}
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	var d api.Details
	f.run(0, &d, "get")
	if len(d.Checkpoints) != 1 {
		t.Fatal(d)
	}
	cp := d.Checkpoints[0]
	if cp.ID != queued.ID || cp.Machine != hostname(t) || cp.Agent != "test-agent" || cp.OccurredAt.Format(time.RFC3339) != "2025-01-01T00:00:00Z" || *cp.Branch != "main" || cp.Commit != nil {
		t.Fatal(cp)
	}
	if strings.TrimSpace(f.run(0, nil, "queue", "list")) != `{"items":[]}` {
		t.Fatal("queue not empty")
	}
	f.run(0, nil, "checkpoint", "--event", "shipped", "--summary", "Release", "--inferred")
	if !strings.Contains(f.run(0, nil, "stale"), "mismatch") {
		t.Fatal("missing mismatch")
	}
}

func TestProjectLifecycle(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q")
	var problem api.Problem
	f.run(3, &problem, "get")
	if problem.Code != "project_required" {
		t.Fatal(problem)
	}
	var p api.Project
	f.run(0, &p, "add", "No Remote")
	if err := os.Mkdir("sub", 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("sub")
	var result api.RecordResponse
	f.run(0, &result, "checkpoint", "--agent", "human", "--event", "started", "--summary", "Starting")
	if result.Project.ID != p.ID || result.Checkpoint.Agent != "human" {
		t.Fatal(result)
	}
	f.run(0, nil, "edit", "--kind", "tool", "--tag", "lang:go", "--add-remote", "git@github.com:Org/Example.git")
	var found api.Page[api.Project]
	f.run(0, &found, "find", "no", "remote", "--tag", "lang:go", "--kind", "tool")
	if len(found.Items) != 1 {
		t.Fatal(found)
	}
	f.run(0, nil, "add", "Target", "--no-link")
	f.run(0, nil, "merge", p.Slug, "--into", "target", "--yes")
	f.run(4, nil, "edit", "--name", "Old")
	f.run(0, nil, "unlink")
	f.run(3, nil, "get")
	f.run(0, nil, "link", "target")
	f.run(0, nil, "doctor")
	var history api.Page[api.Checkpoint]
	f.run(0, &history, "log", "--since", "30d", "--limit", "1")
	if len(history.Items) != 1 || history.Items[0].ProjectID != p.ID {
		t.Fatal(history)
	}
}

func TestRejections(t *testing.T) {
	f := setup(t)
	var p api.Project
	f.run(0, &p, "add", "Notes")
	f.offline.Store(true)
	f.run(0, nil, "checkpoint", "--status", "bad", "--summary", "Rejected")
	f.run(0, nil, "checkpoint", "--event", "started", "--summary", "Accepted")
	f.offline.Store(false)
	f.run(6, nil, "queue", "flush")
	var q struct {
		Items []struct {
			ID, State string
			Problem   api.Problem
		}
	}
	f.run(0, &q, "queue", "list")
	if len(q.Items) != 1 || q.Items[0].State != "rejected" || q.Items[0].Problem.Field != "status" {
		t.Fatal(q)
	}
	f.run(0, nil, "queue", "drop", q.Items[0].ID, "--yes")
	var problem api.Problem
	f.run(6, &problem, "checkpoint", "notes", "--status", "bad", "--summary", "Rejected again")
	if problem.Code != "invalid_field" {
		t.Fatal(problem)
	}
	var history api.Page[api.Checkpoint]
	f.run(0, &history, "log", "--all")
	if len(history.Items) != 1 || history.Items[0].Summary != "Accepted" {
		t.Fatal(history)
	}
}

func TestLocalErrors(t *testing.T) {
	f := setup(t)
	f.run(2, nil, "config", "set", "server", "http://example.org")
	f.run(2, nil, "config", "set", "server", "https://")
	f.run(2, nil, "find", "--server", "http://localhost@example.org")
	f.run(2, nil, "checkpoint", "--event", "started")
	f.run(2, nil, "edit", "--add-remote", "/local/path")
	f.run(5, nil, "checkpoint", "unknown-slug", "--server", "http://127.0.0.1:0", "--summary", "offline", "--event", "started")
	if strings.TrimSpace(f.run(0, nil, "queue", "list")) != `{"items":[]}` {
		t.Fatal("queued slug")
	}
	var version struct{ Version string }
	if f.run(0, &version, "version"); version.Version != cli.Version {
		t.Fatal(version)
	}
	f.run(0, nil, "instructions")
}

func TestRemoteServer(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	// This address is reserved for documentation, so a connection attempt hangs or fails.
	f.run(0, nil, "config", "set", "server", "https://192.0.2.1/")
	start := time.Now()
	f.run(5, nil, "get")
	if waited := time.Since(start); waited > 3*time.Second {
		t.Fatal("an unreachable server would outlast a hook", waited)
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) }))
	defer proxy.Close()
	f.run(5, nil, "get", "--server", proxy.URL)
}

func TestLinkBoundary(t *testing.T) {
	f := setup(t)
	var p api.Project
	f.run(0, &p, "add", "Parent")
	if err := os.Mkdir("child", 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir("child")
	var d api.Details
	f.run(0, &d, "get")
	if d.Project.ID != p.ID {
		t.Fatal(d)
	}
	git(t, "init", "-q")
	git(t, "remote", "add", "one", "git@github.com:a/repo.git")
	git(t, "remote", "add", "two", "git@github.com:b/repo.git")
	var problem api.Problem
	f.run(3, &problem, "get")
	if problem.Code != "project_required" {
		t.Fatal(problem)
	}
	git(t, "remote", "add", "origin", "../local")
	f.run(3, &problem, "get")
	if problem.Code != "project_required" {
		t.Fatal(problem)
	}
}

func TestConcurrentFlushAfterLostResponse(t *testing.T) {
	f := setup(t)
	var p api.Project
	f.run(0, &p, "add", "Demo")
	var deliveries atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, err := http.NewRequest("POST", f.url+r.URL.Path, r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		if deliveries.Add(1) == 1 {
			if resp.StatusCode != 201 {
				t.Errorf("initial delivery returned %d", resp.StatusCode)
			}
			w.WriteHeader(500)
			return
		}
		if resp.StatusCode != 200 {
			t.Errorf("replay returned %d", resp.StatusCode)
		}
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	defer proxy.Close()
	var queued struct {
		ID     string
		Queued bool
	}
	f.run(0, &queued, "checkpoint", p.ID, "--event", "started", "--summary", "Started", "--server", proxy.URL)
	if !queued.Queued {
		t.Fatal(queued)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			var stderr bytes.Buffer
			code := cli.Run([]string{"queue", "flush", "--server", proxy.URL}, io.Discard, &stderr)
			if code != 0 {
				t.Errorf("flush exit %d: %s", code, &stderr)
			}
		})
	}
	wg.Wait()
	if deliveries.Load() != 2 {
		t.Fatalf("got %d deliveries", deliveries.Load())
	}
	var history api.Page[api.Checkpoint]
	f.run(0, &history, "log", "--all")
	if len(history.Items) != 1 || history.Items[0].ID != queued.ID {
		t.Fatal(history)
	}
}

func TestDoctorOffline(t *testing.T) {
	f := setup(t)
	var p api.Project
	f.run(0, &p, "add", "Notes")
	doctor := func(code int, args ...string) (report struct {
		Health  *struct{ Machine string }
		Project string
		Queue   struct{ Waiting, Rejected int }
	}) {
		t.Helper()
		var out, stderr bytes.Buffer
		if got := cli.Run(append([]string{"--json", "doctor"}, args...), &out, &stderr); got != code {
			t.Fatalf("exit %d, expected %d, stderr %s", got, code, &stderr)
		}
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err, out.String())
		}
		return report
	}
	down := []string{"--server", "http://127.0.0.1:0"}
	f.run(0, nil, append(down, "checkpoint", "--event", "started", "--summary", "Offline")...)
	if r := doctor(5, down...); r.Health != nil || r.Queue.Waiting != 1 || r.Project != p.ID {
		t.Fatal(r)
	}
	if r := doctor(0); r.Health == nil || r.Health.Machine != "test-host" || r.Queue.Waiting != 1 {
		t.Fatal(r)
	}
}

func TestCheckpointEvent(t *testing.T) {
	f := setup(t)
	f.run(0, nil, "add", "Beacon")
	for _, args := range [][]string{{}, {"--event", "active"}, {"--event", "started", "--status", "active"}} {
		if got := f.run(2, nil, append([]string{"checkpoint", "--summary", "Update"}, args...)...); !strings.Contains(got, "delivered, decided") {
			t.Fatalf("%v does not list the events: %s", args, got)
		}
	}
	var out, stderr bytes.Buffer
	code := cli.Run([]string{"checkpoint", "--status", "active", "--summary", "Old instructions", "--json"}, &out, &stderr)
	var r api.RecordResponse
	if err := json.Unmarshal(out.Bytes(), &r); code != 0 || err != nil || r.Checkpoint.Event != "active" || !strings.Contains(stderr.String(), "--event") {
		t.Fatal(code, err, &out, &stderr)
	}
	f.run(0, nil, "checkpoint", "--event", "decided", "--summary", "Chose a design")
	var log api.Page[api.Checkpoint]
	f.run(0, &log, "log", "--event", "decided")
	if len(log.Items) != 1 {
		t.Fatal(log)
	}
}
