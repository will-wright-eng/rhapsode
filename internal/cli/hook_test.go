package cli_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/will-wright-eng/rhapsode/internal/cli"
)

func hook(t *testing.T, input string, args ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	stdin, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	original := os.Stdin
	os.Stdin = stdin
	defer func() { os.Stdin = original }()
	var out, stderr bytes.Buffer
	if code := cli.Run(append([]string{"context", "--hook"}, args...), &out, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, &stderr)
	}
	return out.String()
}

func start(t *testing.T, session string) string {
	t.Helper()
	return hook(t, `{"hook_event_name":"SessionStart","session_id":"`+session+`"}`)
}

func stop(t *testing.T, session string, reminded bool) {
	t.Helper()
	raw := hook(t, `{"hook_event_name":"Stop","session_id":"`+session+`","stop_hook_active":false}`)
	var got struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("%q: %v", raw, err)
	}
	if (got.Decision == "block") != reminded || strings.Contains(got.Reason, "rhap checkpoint") != reminded {
		t.Fatalf("session %s: got %s, want reminder %v", session, raw, reminded)
	}
}

func repo(t *testing.T) (commit func()) {
	t.Helper()
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	git(t, "config", "user.name", "Fixture")
	git(t, "config", "user.email", "fixture@example.org")
	return func() { git(t, "commit", "-q", "--no-verify", "--no-gpg-sign", "--allow-empty", "-m", "work") }
}

func TestStopRemindsOncePerSession(t *testing.T) {
	f := setup(t)
	commit := repo(t)
	commit()
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	commit()

	if got := start(t, "one"); !strings.Contains(got, "widget (widget) is active") || !strings.Contains(got, "has 1 commit that") {
		t.Fatal(got)
	}
	stop(t, "one", false)
	commit()
	start(t, "one")
	if got := hook(t, `{"hook_event_name":"Stop","session_id":"one","stop_hook_active":true}`); got != "{}\n" {
		t.Fatal(got)
	}
	stop(t, "one", true)
	commit()
	stop(t, "one", false)

	stop(t, "two", false)
	commit()
	stop(t, "two", true)
}

func TestStopAcceptsACheckpoint(t *testing.T) {
	f := setup(t)
	commit := repo(t)
	commit()
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	start(t, "recorded")
	start(t, "covered")
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Feature, not committed yet", "--session", "recorded")
	commit()
	stop(t, "recorded", false)
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Recorded elsewhere")
	stop(t, "covered", false)
}

func TestStopNeverBlocksOnFailure(t *testing.T) {
	f := setup(t)
	stop(t, "folder", false)
	commit := repo(t)
	commit()
	start(t, "untracked")
	commit()
	stop(t, "untracked", false)
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	start(t, "offline")
	commit()
	f.offline.Store(true)
	stop(t, "offline", false)
	f.offline.Store(false)
	stop(t, "offline", true)
	if got := hook(t, "not json"); got != "" {
		t.Fatal(got)
	}
	hook(t, `{"hook_event_name":"Stop","session_id":"x"}`, "--server", "https://example.org")
}
