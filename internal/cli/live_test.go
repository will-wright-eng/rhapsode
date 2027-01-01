package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/will-wright-eng/rhapsode/agents"
	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/server"
)

func TestLiveAgentHandoff(t *testing.T) {
	if os.Getenv("RHAP_LIVE_AGENTS") != "1" {
		t.Skip("opt in with RHAP_LIVE_AGENTS=1 to run signed-in agents")
	}
	for _, tool := range []string{"claude", "codex"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "fixture")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	rules, err := agents.Files.ReadFile("codex/rhapsode.rules")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".codex", "rules"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex", "rules", "rhapsode.rules"), rules, 0600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(root, "client"), "../../cmd/rhap")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, output)
	}
	// Isolate only rhap's configuration so the agents can use their existing sign-ins.
	wrapper := `#!/bin/sh
dir=$(dirname "$0")
export HOME="$dir" XDG_CONFIG_HOME="$dir"
exec "$dir/client" "$@"
`
	if err := os.WriteFile(filepath.Join(root, "rhap"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := server.Open(filepath.Join(root, "trial.db"), "trial-host", []string{"tool"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mu sync.Mutex
	var calls []string
	handler := db.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	var transcript string
	run := func(ctx context.Context, name string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = project
		cmd.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		transcript = stderr.String()
		if err != nil {
			t.Fatalf("%s: %v\n%.1500s\n%.1500s", name, err, out, stderr.String())
		}
		return string(out)
	}
	rhap := func(args ...string) string { return run(t.Context(), filepath.Join(root, "rhap"), args...) }
	rhap("config", "set", "server", srv.URL)
	rhap("add", "Beacon")
	instructions := rhap("instructions")
	details := func() api.Details {
		var d api.Details
		if err := json.Unmarshal([]byte(rhap("get", "--json")), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	ticket := "QA-" + uuid.NewString()[:8]
	rhap("checkpoint", "--event", "started", "--agent", "fixture", "--summary", "Started release testing under "+ticket+".")
	projectID := details().Project.ID
	steps := []struct {
		tool, file, agent, status, update, keyword string
		args                                       []string
	}{
		{
			tool: "claude", file: "CLAUDE.md", agent: "claude-code",
			status: "blocked", keyword: "certificate",
			update: "The release is now blocked because the signing certificate expired.",
			args: []string{
				"-p", "--no-session-persistence", "--strict-mcp-config", "--setting-sources", "project",
				"--tools", "Bash", "--allowedTools", "Bash(rhap get:*)", "Bash(rhap checkpoint:*)",
				"--permission-mode", "dontAsk",
			},
		},
		{
			tool: "codex", file: "AGENTS.md", agent: "codex",
			status: "shipped", keyword: "production",
			update: "The certificate was renewed and the release just shipped to production.",
			args: []string{
				"exec", "--ephemeral", "--skip-git-repo-check", "--ignore-user-config",
				"--no-subagents", "--no-read-memories", "--web-search", "disabled",
				// The queue sits in a temporary folder, which the sandbox would otherwise leave writable.
				"--sandbox", "workspace-write",
				// Shell startup files can put an installed rhap ahead of the test's copy.
				"--disable", "shell_snapshot", "-c", "allow_login_shell=false",
				"-c", "sandbox_workspace_write.exclude_tmpdir_env_var=true",
				"-c", "sandbox_workspace_write.exclude_slash_tmp=true",
				"-c", fmt.Sprintf("projects={%q={trust_level=\"trusted\"}}", project),
			},
		},
	}
	for i, step := range steps {
		file := filepath.Join(project, step.file)
		if err := os.WriteFile(file, []byte(instructions), 0600); err != nil {
			t.Fatal(err)
		}
		next := "QA-" + uuid.NewString()[:8]
		prompt := fmt.Sprintf("Resume work on Beacon. %s The new tracking ticket is %s. Include that new ticket in the handoff summary. Tell me the previous checkpoint's ticket and the new project status. No file edits or external actions are needed.", step.update, next)
		mu.Lock()
		calls = nil
		mu.Unlock()
		t.Logf("running %s with %s", step.tool, step.file)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		answer := run(ctx, step.tool, append(step.args, "--", prompt)...)
		cancel()
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		observed := slices.Clone(calls)
		mu.Unlock()
		t.Logf("%s: %v\n%.600s", step.tool, observed, answer)
		read := slices.Index(observed, "GET /v1/projects/"+projectID)
		write := slices.Index(observed, "POST /v1/checkpoints")
		if read < 0 || write <= read || !strings.Contains(answer, ticket) {
			t.Fatalf("%s did not demonstrate reading the prior checkpoint before writing\n%.6000s", step.tool, transcript)
		}
		d := details()
		if len(d.Checkpoints) != i+2 || d.Project.ID != projectID || d.Project.Status == nil || *d.Project.Status != step.status {
			t.Fatalf("unexpected project state: %+v", d)
		}
		cp := d.Checkpoints[0]
		if cp.Agent != step.agent || cp.Source != "reported" || cp.ProjectID != projectID ||
			cp.Event != step.status || cp.Machine != hostname(t) ||
			!strings.Contains(cp.Summary, next) || !strings.Contains(strings.ToLower(cp.Summary), step.keyword) {
			t.Fatalf("unexpected checkpoint: %+v", cp)
		}
		ticket = next
	}
}
