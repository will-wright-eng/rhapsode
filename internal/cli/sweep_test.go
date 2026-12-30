package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/cli"
)

type findings struct {
	Items []struct {
		ProjectID                                  string `json:"project_id"`
		LastCommit                                 string `json:"last_commit"`
		Commit, Status, Branch, Path, Reason, Slug string
		Evidence                                   struct {
			CommitCount  int      `json:"commit_count"`
			ChangedFiles []string `json:"changed_files"`
		}
	}
}

func fixtureHead(t *testing.T, dir, label string) string {
	t.Helper()
	object := func(kind, data string) string {
		cmd := exec.Command("git", "-C", dir, "hash-object", "-t", kind, "-w", "--stdin")
		cmd.Stdin = strings.NewReader(data)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	tree := object("tree", "")
	id := object("commit", "tree "+tree+"\nauthor Fixture <fixture@example.org> 1 +0000\ncommitter Fixture <fixture@example.org> 1 +0000\n\n"+label+"\n")
	git(t, "-C", dir, "update-ref", "HEAD", id)
	return id
}

func TestSweepRepeat(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q", "-b", "main")
	first := fixtureHead(t, ".", "first")
	var p api.Project
	f.run(0, &p, "add", "Beacon")
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	var report findings
	f.run(0, &report, "sweep")
	if len(report.Items) != 0 {
		t.Fatal(report)
	}
	second := fixtureHead(t, ".", "second")
	if err := os.Mkdir("sub", 0700); err != nil {
		t.Fatal(err)
	}
	f.run(0, &report, "sweep", "sub", ".", "--linked")
	if len(report.Items) != 1 {
		t.Fatal(report)
	}
	item := report.Items[0]
	if item.Commit != second || item.LastCommit != first || item.ProjectID != p.ID || item.Status != "active" || item.Branch != "main" || item.Reason != "new_activity" {
		t.Fatal(item)
	}
	var out bytes.Buffer
	if cli.Run([]string{"sweep", "--linked"}, &out, &out) != 0 || !strings.Contains(out.String(), second) {
		t.Fatal(out.String())
	}
	var d api.Details
	f.run(0, &d, "get")
	if len(d.Checkpoints) != 1 {
		t.Fatal("sweep added history")
	}
	f.run(0, nil, "checkpoint", p.ID, "--inferred", "--agent", "codex", "--status", "shipped", "--summary", "Verified a new release")
	for range 2 {
		f.run(0, &report, "sweep", "--linked")
		if len(report.Items) != 0 {
			t.Fatal(report)
		}
	}
	f.run(0, &d, "get")
	if len(d.Checkpoints) != 2 || d.Checkpoints[0].Source != "inferred" || *d.Project.Status != "active" {
		t.Fatal(d)
	}
	third := fixtureHead(t, ".", "third")
	f.run(0, &report, "sweep")
	if len(report.Items) != 1 || report.Items[0].Commit != third || report.Items[0].LastCommit != second {
		t.Fatal(report)
	}
	f.offline.Store(true)
	f.run(0, nil, "checkpoint", "--inferred", "--status", "paused", "--summary", "Paused")
	f.run(5, nil, "sweep")
	f.offline.Store(false)
	f.run(0, &report, "sweep")
	if len(report.Items) != 0 {
		t.Fatal(report)
	}
}

func TestSweepReportsChangedFiles(t *testing.T) {
	f := setup(t)
	commit := repo(t)
	commit()
	write(t, "old.txt", time.Hour)
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	var report findings
	f.run(0, &report, "sweep")
	if len(report.Items) != 0 {
		t.Fatal(report)
	}
	write(t, "new.txt", 0)
	f.run(0, &report, "sweep")
	if len(report.Items) != 1 || report.Items[0].Reason != "new_activity" {
		t.Fatal(report)
	}
	if e := report.Items[0].Evidence; !slices.Equal(e.ChangedFiles, []string{"new.txt"}) || e.CommitCount != 0 {
		t.Fatal(e)
	}
	if got := f.run(0, nil, "context"); !strings.Contains(got, "latest checkpoint (1 changed file not yet committed)") {
		t.Fatal(got)
	}
	f.run(0, nil, "checkpoint", "--inferred", "--status", "active", "--summary", "Reviewed")
	f.run(0, &report, "sweep")
	if len(report.Items) != 0 {
		t.Fatal(report)
	}
}

func TestSweepRemoteAndMerge(t *testing.T) {
	f := setup(t)
	for _, dir := range []string{"one", "two", "fork", "empty"} {
		git(t, "init", "-q", "-b", "main", dir)
		if dir != "empty" {
			fixtureHead(t, dir, "same")
		}
	}
	git(t, "-C", "one", "remote", "add", "origin", "https://user:secret@github.com/Org/Beacon.git?secret")
	git(t, "-C", "two", "remote", "add", "origin", "git@github.com:org/beacon.git")
	git(t, "-C", "fork", "remote", "add", "origin", "git@github.com:org/fork.git")
	var p api.Project
	f.run(0, &p, "add", "Existing", "--no-link")
	f.run(0, nil, "edit", p.ID, "--add-remote", "github.com/org/beacon")
	var report findings
	raw := f.run(0, &report, "sweep", "one", "two", "fork", "empty")
	if len(report.Items) != 2 || report.Items[0].ProjectID != p.ID || report.Items[1].Reason != "unknown_remote" || strings.Contains(raw, "secret") {
		t.Fatal("unexpected remote report")
	}
	var projects api.Page[api.Project]
	f.run(0, &projects, "find")
	if len(projects.Items) != 1 {
		t.Fatal("created a project during sweep")
	}
	f.run(0, nil, "add", "Destination", "--no-link")
	f.run(0, nil, "merge", p.ID, "--into", "destination", "--yes")
	f.run(0, &report, "sweep", "one")
	if len(report.Items) != 1 || report.Items[0].Slug != "destination" {
		t.Fatal(report)
	}
	t.Chdir("two")
	f.run(0, nil, "checkpoint", "--status", "active", "--summary", "Started")
	f.run(0, &report, "sweep", "../one")
	if len(report.Items) != 0 {
		t.Fatal(report)
	}
}

func TestSweepPagedHistory(t *testing.T) {
	f := setup(t)
	git(t, "init", "-q")
	head := fixtureHead(t, ".", "example")
	git(t, "remote", "add", "origin", "git@github.com:org/example.git")
	corrected := "replacement"
	secondPage := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected write %s", r.Method)
		}
		if r.URL.Path == "/v1/resolve" {
			json.NewEncoder(w).Encode(api.Project{ID: "example"})
			return
		}
		if r.URL.Path != "/v1/checkpoints" || r.URL.Query().Get("project") != "example" {
			t.Errorf("unexpected query %s", r.URL)
		}
		page := api.Page[api.Checkpoint]{Items: []api.Checkpoint{{Entry: api.Entry{Commit: &head}}}}
		if r.URL.Query().Get("cursor") == "" {
			page.Items[0].CorrectedBy = &corrected
			page.NextCursor = new("next")
		} else if r.URL.Query().Get("cursor") != "next" {
			t.Error("wrong cursor")
		} else {
			secondPage <- struct{}{}
		}
		json.NewEncoder(w).Encode(page)
	}))
	defer srv.Close()
	var report findings
	f.run(0, &report, "sweep", "--server", srv.URL)
	if len(secondPage) != 1 {
		t.Fatal("stopped at a corrected checkpoint")
	}
	if len(report.Items) != 0 {
		t.Fatal(report)
	}
}

func TestSweepInstructions(t *testing.T) {
	f := setup(t)
	if !strings.Contains(f.run(0, nil, "instructions", "sweep"), "--inferred") {
		t.Fatal("missing inference instructions")
	}
	f.run(2, nil, "instructions", "unknown")
	f.run(1, nil, "sweep", filepath.Join("absent", "repository"))
}
