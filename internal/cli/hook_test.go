package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func write(t *testing.T, name string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(name, []byte("work"), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(name, at, at); err != nil {
		t.Fatal(err)
	}
}

func endQuietPeriod(t *testing.T) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "rhapsode", "sessions", "*.json"))
	linux, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "rhapsode", "sessions", "*.json"))
	files = append(files, linux...)
	if len(files) == 0 {
		t.Fatal("no session files")
	}
	for _, name := range files {
		var session map[string]any
		data, err := os.ReadFile(name)
		if err == nil {
			err = json.Unmarshal(data, &session)
		}
		session["quiet_until"] = time.Time{}
		if err == nil {
			data, err = json.Marshal(session)
		}
		if err == nil {
			err = os.WriteFile(name, data, 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestStopAsksAboutNewActivity(t *testing.T) {
	f := setup(t)
	commit := repo(t)
	commit()
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	commit()
	write(t, "old.txt", time.Hour)

	if got := start(t, "one"); !strings.Contains(got, "widget (widget) is active") || !strings.Contains(got, "latest checkpoint (1 commit)") {
		t.Fatal(got)
	}
	stop(t, "one", false)
	commit()
	start(t, "one")
	if got := hook(t, `{"hook_event_name":"Stop","session_id":"one","stop_hook_active":true}`); got != "{}\n" {
		t.Fatal(got)
	}
	stop(t, "one", true)
	stop(t, "one", false)
	write(t, "new.txt", 0)
	stop(t, "one", false)
	endQuietPeriod(t)
	stop(t, "one", true)
	stop(t, "one", false)
	endQuietPeriod(t)
	stop(t, "one", false)
}

func TestStopPassesEvidenceToInterpret(t *testing.T) {
	f := setup(t)
	commit := repo(t)
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	write(t, "old.txt", time.Hour)
	start(t, "one")
	commit()
	if err := os.Mkdir("sub", 0700); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		write(t, fmt.Sprintf("sub/new %d.txt", i), 0)
	}
	t.Chdir("sub")
	got := hook(t, `{"hook_event_name":"Stop","session_id":"one"}`)
	for _, want := range []string{"How to interpret activity", " work\\n", "- sub/new 0.txt", "- and 2 more"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "old.txt") {
		t.Error("reported a file changed before the session")
	}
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
	endQuietPeriod(t)
	write(t, "later.txt", 0)
	stop(t, "recorded", true)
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
