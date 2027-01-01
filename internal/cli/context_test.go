package cli_test

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/cli"
)

func TestContext(t *testing.T) {
	f := setup(t)
	show := func(args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := cli.Run(append([]string{"context"}, args...), &out, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("exit %d, stderr %s", code, &stderr)
		}
		return out.String()
	}
	if got := show(); got != "" {
		t.Fatalf("unlinked folder printed %q", got)
	}
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	if got := show(); got != "Rhapsode project ledger: widget has no project yet. The first checkpoint creates one.\n" {
		t.Fatalf("unknown remote printed %q", got)
	}
	var projects api.Page[api.Project]
	f.run(0, &projects, "find")
	if len(projects.Items) != 0 {
		t.Fatal("context created a project")
	}
	record := func(status, summary string, args ...string) string {
		var r api.RecordResponse
		f.run(0, &r, append([]string{"checkpoint", "--event", status, "--summary", summary}, args...)...)
		return r.Checkpoint.ID
	}
	record("started", "Oldest", "--at", "2025-01-01T00:00:00Z")
	record("started", "Started", "--at", "2025-01-02T00:00:00Z")
	mistake := record("shipped", "Mistake", "--at", "2025-01-03T00:00:00Z")
	record("blocked", "Waiting on\n\naccess", "--at", "2025-01-04T00:00:00Z", "--corrects", mistake)
	record("shipped", "Tag seen", "--at", "2025-01-05T00:00:00Z", "--inferred")
	want := `Rhapsode project ledger: widget (widget) is abandoned, demoted from blocked after no checkpoint since 2025-01-05.
Recent checkpoints, newest first:
- 2025-01-05, inferred by test-agent, shipped: Tag seen
- 2025-01-04, reported by test-agent, blocked: Waiting on access
- 2025-01-02, reported by test-agent, started: Started
`
	if got := show(); got != want {
		t.Fatalf("got %s", got)
	}
	if got := show("--server", "http://127.0.0.1:0"); got != "" {
		t.Fatalf("offline printed %q", got)
	}
	f.offline.Store(true)
	if got := strings.TrimSpace(show("--json")); got != `{"context":""}` {
		t.Fatal(got)
	}
}

func TestContextNotesActivity(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	git(t, "config", "user.name", "Fixture")
	git(t, "config", "user.email", "fixture@example.org")
	commit := func() { git(t, "commit", "-q", "--no-verify", "--no-gpg-sign", "--allow-empty", "-m", "work") }
	expect := func(want string) {
		t.Helper()
		got := f.run(0, nil, "context")
		if want == "" && strings.Contains(got, "activity") || !strings.Contains(got, want) {
			t.Fatalf("expected %q in %s", want, got)
		}
	}
	commit()
	f.run(0, nil, "checkpoint", "--event", "started", "--summary", "Started")
	expect("")
	commit()
	expect("latest checkpoint (1 commit)")
	commit()
	expect("latest checkpoint (2 commits)")
	f.run(0, nil, "checkpoint", "--inferred", "--event", "started", "--summary", "Reviewed")
	expect("")
	git(t, "checkout", "-q", "HEAD~1")
	expect("")
}

func TestActivitySinceACommitFromAnotherMachine(t *testing.T) {
	f := setup(t)
	commit := repo(t)
	commit()
	f.run(0, nil, "checkpoint", "--event", "started", "--summary", "Started", "--at", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339))
	if err := os.RemoveAll(".git"); err != nil {
		t.Fatal(err)
	}
	commit = repo(t)
	t.Setenv("GIT_COMMITTER_DATE", time.Now().Add(-2*time.Hour).Format(time.RFC3339))
	commit()
	var report findings
	if f.run(0, &report, "sweep"); len(report.Items) != 0 {
		t.Fatal("reported a checkout that is only behind", report)
	}
	if got := f.run(0, nil, "context"); strings.Contains(got, "activity") {
		t.Fatal(got)
	}
	t.Setenv("GIT_COMMITTER_DATE", time.Now().Format(time.RFC3339))
	commit()
	if f.run(0, &report, "sweep"); len(report.Items) != 1 || report.Items[0].Evidence.CommitCount != 1 {
		t.Fatal(report)
	}
	if got := f.run(0, nil, "context"); !strings.Contains(got, "latest checkpoint (1 commit)") {
		t.Fatal(got)
	}
}

func TestContextWaitsForDelivery(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	f.offline.Store(true)
	f.run(0, nil, "checkpoint", "--event", "started", "--summary", "Started")
	if got := f.run(0, nil, "context"); strings.Contains(got, "no project") {
		t.Fatal(got)
	}
	f.offline.Store(false)
	if got := f.run(0, nil, "context"); !strings.Contains(got, "is active") {
		t.Fatal(got)
	}
}

func TestDetectedAgent(t *testing.T) {
	f := setup(t)
	f.run(0, nil, "add", "Beacon")
	for _, tt := range []struct {
		name, override, claude, codex string
		args                          []string
		agent, session                string
	}{
		{name: "claude", claude: "c1", agent: "claude-code", session: "c1"},
		{name: "codex", codex: "x1", agent: "codex", session: "x1"},
		{name: "nested", claude: "c1", codex: "x1", agent: "unknown"},
		{name: "nested with flag", claude: "c1", codex: "x1", args: []string{"--agent", "codex"}, agent: "codex", session: "x1"},
		{name: "explicit session", claude: "c1", args: []string{"--session", "mine"}, agent: "claude-code", session: "mine"},
		{name: "variable wins", override: "other", claude: "c1", agent: "other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RHAP_AGENT", tt.override)
			t.Setenv("CLAUDECODE", tt.claude)
			t.Setenv("CLAUDE_CODE_SESSION_ID", tt.claude)
			t.Setenv("CODEX_THREAD_ID", tt.codex)
			var r api.RecordResponse
			f.run(0, &r, append([]string{"checkpoint", "--event", "started", "--summary", "Update"}, tt.args...)...)
			session := ""
			if r.Checkpoint.Session != nil {
				session = *r.Checkpoint.Session
			}
			if r.Checkpoint.Agent != tt.agent || session != tt.session {
				t.Fatalf("got agent %q and session %q", r.Checkpoint.Agent, session)
			}
		})
	}
}
