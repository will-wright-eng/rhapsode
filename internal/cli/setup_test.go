package cli_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/will-wright-eng/rhapsode/agents"
	"github.com/will-wright-eng/rhapsode/internal/cli"
)

const (
	settings = `{"model": "opus", "permissions": {"allow": ["Bash(ls:*)", "Bash(rhap get:*)"], "deny": ["Read(.env)"]}, "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "other stop"}]}], "SessionStart": [{"matcher": ".*", "hooks": [{"type": "command", "command": "other start 2>/dev/null && true"}]}]}}`
	notes    = "# Mine\n\nKeep this line"
)

type home struct {
	t    *testing.T
	dir  string
	rhap string
}

func newHome(t *testing.T) home {
	t.Helper()
	h := home{t: t, dir: t.TempDir()}
	t.Setenv("HOME", h.dir)
	t.Setenv("XDG_CONFIG_HOME", h.dir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	h.install(t.TempDir())
	h.write(".claude/CLAUDE.md", notes)
	h.write(".claude/settings.json", settings)
	h.write(".codex/AGENTS.md", notes)
	h.write(".codex/hooks.json", settings)
	return h
}

// The test binary stands in for an installed rhap, as a package manager's link would.
func (h *home) install(dir string) {
	h.t.Helper()
	self, err := os.Executable()
	if err != nil {
		h.t.Fatal(err)
	}
	h.rhap = filepath.Join(dir, "rhap")
	if err := os.Symlink(self, h.rhap); err != nil {
		h.t.Fatal(err)
	}
	h.t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func (h home) write(name, content string) {
	h.t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		h.t.Fatal(err)
	}
}

func (h home) read(name string) string {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.dir, name))
	if err != nil {
		h.t.Fatal(err)
	}
	return string(data)
}

func (h home) run(ok bool, args ...string) string {
	h.t.Helper()
	var out bytes.Buffer
	if code := cli.Run(append([]string{"setup"}, args...), &out, &out); (code == 0) != ok {
		h.t.Fatalf("%v: exit %d\n%s", args, code, &out)
	}
	return out.String()
}

func (h home) snapshot() map[string]string {
	h.t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(h.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			files[path], err = os.Readlink(path)
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return files
}

func (h home) unchanged(before map[string]string) {
	h.t.Helper()
	after := h.snapshot()
	if len(after) != len(before) {
		h.t.Fatalf("file count went from %d to %d", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			h.t.Fatalf("%s changed", path)
		}
	}
}

func commands(t *testing.T, raw, event string) []string {
	t.Helper()
	var file struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal([]byte(raw), &file); err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, group := range file.Hooks[event] {
		for _, hook := range group.Hooks {
			result = append(result, hook.Command)
		}
	}
	return result
}

func TestSetupPreservesAndRepeats(t *testing.T) {
	h := newHome(t)
	before := h.snapshot()
	h.run(true, "--dry-run")
	h.unchanged(before)

	h.run(true)
	for _, name := range []string{".claude/settings.json", ".codex/hooks.json"} {
		raw := h.read(name)
		start := commands(t, raw, "SessionStart")
		if len(start) != 2 || start[0] != "other start 2>/dev/null && true" || start[1] != h.rhap+" context --hook" {
			t.Fatal(name, start)
		}
		if stop := commands(t, raw, "Stop"); len(stop) != 2 || stop[0] != "other stop" || stop[1] != h.rhap+" context --hook" || !strings.Contains(raw, `other start 2>/dev/null && true`) || !strings.HasPrefix(raw, "{\n  \"model\": \"opus\",\n  \"permissions\"") {
			t.Fatal(name, raw)
		}
	}
	var file struct {
		Permissions struct{ Allow, Deny []string }
	}
	if err := json.Unmarshal([]byte(h.read(".claude/settings.json")), &file); err != nil {
		t.Fatal(err)
	}
	allow := file.Permissions.Allow
	if len(allow) != 10 || allow[0] != "Bash(ls:*)" || !slices.Contains(allow, "Bash(rhap checkpoint:*)") || len(file.Permissions.Deny) != 1 {
		t.Fatal(file)
	}
	if strings.Contains(h.read(".codex/hooks.json"), "rhap checkpoint") {
		t.Fatal("added Claude Code permissions to Codex")
	}
	for _, name := range []string{".claude/CLAUDE.md", ".codex/AGENTS.md"} {
		if text := h.read(name); !strings.HasPrefix(text, notes+"\n") || strings.Count(text, "Projects are tracked in Rhapsode") != 1 {
			t.Fatal(name, text)
		}
	}
	h.read(".codex/rules/rhapsode.rules")
	h.read(".claude/skills/rhapsode-sweep/SKILL.md")
	backups, _ := filepath.Glob(filepath.Join(h.dir, ".claude", "settings.json.rhapsode-backup-*"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	if data, _ := os.ReadFile(backups[0]); string(data) != settings {
		t.Fatal("backup differs from the original")
	}

	installed := h.snapshot()
	if out := h.run(true); !strings.Contains(out, "already installed") {
		t.Fatal(out)
	}
	h.unchanged(installed)
}

func TestShippedHooksAreNamed(t *testing.T) {
	data, err := agents.Files.ReadFile("hooks.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct{ StatusMessage string }
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	h := newHome(t)
	out := h.run(true)
	installed := h.read(".codex/hooks.json")
	seen := map[string]bool{}
	for event, groups := range file.Hooks {
		for _, group := range groups {
			for _, hook := range group.Hooks {
				name := hook.StatusMessage
				if !strings.Contains(name, "Rhapsode") || seen[name] {
					t.Errorf("%s hook needs a unique statusMessage naming Rhapsode, got %q", event, name)
				}
				seen[name] = true
				if !strings.Contains(installed, name) || !strings.Contains(out, event+": "+name) {
					t.Errorf("%s hook %q was not installed and listed for trust", event, name)
				}
			}
		}
	}
}

func TestSetupUpdatesInPlace(t *testing.T) {
	h := newHome(t)
	h.run(true)
	current := h.read(".claude/CLAUDE.md")
	h.write(".claude/CLAUDE.md", strings.Replace(current, "Projects are tracked in Rhapsode", "Older wording", 1)+"\nAdded later\n")
	h.write(".codex/hooks.json", strings.Replace(h.read(".codex/hooks.json"), "Loading Rhapsode project status", "Old name", 1))
	h.write(".claude/settings.json", `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "/old/rhap context"}]}]}}`)
	spaced := filepath.Join(t.TempDir(), "my tools")
	if err := os.Mkdir(spaced, 0700); err != nil {
		t.Fatal(err)
	}
	h.install(spaced)
	moved := strings.ReplaceAll(h.rhap, " ", `\ `)
	h.run(true)
	if text := h.read(".claude/CLAUDE.md"); text != current+"\nAdded later\n" {
		t.Fatal(text)
	}
	if start := commands(t, h.read(".claude/settings.json"), "SessionStart"); len(start) != 1 || start[0] != moved+" context --hook" {
		t.Fatal(start)
	}
	hooks := h.read(".codex/hooks.json")
	if strings.Contains(hooks, "Old name") || strings.Count(hooks, "Loading Rhapsode project status") != 1 {
		t.Fatal(hooks)
	}
	start := commands(t, hooks, "SessionStart")
	if len(start) != 2 || start[1] != moved+" context --hook" {
		t.Fatal(start)
	}
	if out := h.run(true); !strings.Contains(out, "already installed") {
		t.Fatal(out)
	}
}

func TestSetupNeedsThisCopyOnPath(t *testing.T) {
	h := newHome(t)
	before := h.snapshot()
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "rhap"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", other+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out := h.run(false); !strings.Contains(out, other) {
		t.Fatal(out)
	}
	t.Setenv("PATH", t.TempDir())
	h.run(false)
	h.unchanged(before)
}

func TestSetupWithASharedSkillsFolder(t *testing.T) {
	h := newHome(t)
	shared := filepath.Join(h.dir, ".agents", "skills")
	if err := os.MkdirAll(shared, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(h.dir, ".claude", "skills")); err != nil {
		t.Fatal(err)
	}
	h.run(true)
	if out := h.run(true); !strings.Contains(out, "already installed") {
		t.Fatal(out)
	}
}

func TestSetupKeepsWhatItDoesNotOwn(t *testing.T) {
	h := newHome(t)
	h.write(".claude/skills/rhapsode-sweep/SKILL.md", "custom")
	h.write(".claude/CLAUDE.md", "Projects are tracked in Rhapsode, pasted by hand.\n")
	h.write("dotfiles/hooks.json", settings)
	link := filepath.Join(h.dir, ".codex", "hooks.json")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h.dir, "dotfiles", "hooks.json"), link); err != nil {
		t.Fatal(err)
	}
	h.run(true)
	if h.read(".claude/skills/rhapsode-sweep/SKILL.md") != "custom" || strings.Contains(h.read(".claude/CLAUDE.md"), "rhapsode:begin") {
		t.Fatal("replaced hand-made content")
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 || len(commands(t, h.read("dotfiles/hooks.json"), "SessionStart")) != 2 {
		t.Fatal("linked settings were not updated in place", err)
	}
}

func TestSetupRefusesDamagedFiles(t *testing.T) {
	for name, content := range map[string]string{
		".codex/hooks.json":     `{"hooks": `,
		".claude/settings.json": `{"hooks": {"SessionStart": "text"}}`,
		".codex/AGENTS.md":      "<!-- rhapsode:begin -->\nno end\n",
		".claude/CLAUDE.md":     "<!-- rhapsode:end -->\nmine\n<!-- rhapsode:begin -->\nmine too\n",
	} {
		h := newHome(t)
		h.write(name, content)
		before := h.snapshot()
		h.run(false)
		h.unchanged(before)
	}
}

func TestSetupWithOneAgent(t *testing.T) {
	h := newHome(t)
	if err := os.RemoveAll(filepath.Join(h.dir, ".codex")); err != nil {
		t.Fatal(err)
	}
	h.run(true)
	if _, err := os.Stat(filepath.Join(h.dir, ".codex")); !os.IsNotExist(err) {
		t.Fatal("created settings for an agent that is not installed")
	}
}
