package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/agents"
)

const (
	blockBegin = "<!-- rhapsode:begin -->"
	blockEnd   = "<!-- rhapsode:end -->"
	sweepSkill = "rhapsode-sweep"
)

type setupChange struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
	Diff   string `json:"diff,omitempty"`
	Backup string `json:"backup,omitempty"`

	content []byte
	target  string
}

type setupReport struct {
	Setup  []*setupChange `json:"setup"`
	DryRun bool           `json:"dry_run"`
	Trust  []trustedHook  `json:"trust,omitempty"`
}

type trustedHook struct {
	Event   string `json:"event"`
	Name    string `json:"name"`
	Command string `json:"command"`
}

type shippedHook struct {
	event string
	entry orderedObject
}

func (a *app) setup(cmd *cobra.Command, _ []string) (any, error) {
	rhap, err := installedBinary()
	if err != nil {
		return nil, err
	}
	report, err := planSetup(rhap+" context --hook", flagBool(cmd, "dry-run"))
	if err != nil || report.DryRun {
		return report, err
	}
	stamp := time.Now().Format("20060102T150405")
	for i, change := range report.Setup {
		if err := change.apply(stamp); err != nil {
			report.Setup, report.Trust = report.Setup[:i], nil
			return nil, errors.Join(a.print(report), local("internal", "Stopped early: "+err.Error()))
		}
	}
	return report, nil
}

// Agents run whichever rhap is first on PATH. Its path is kept as found, because a package manager's link outlives the version behind it.
func installedBinary() (string, error) {
	found, err := exec.LookPath("rhap")
	if err != nil {
		return "", local("setup_failed", "Agents need rhap on PATH. Install it there first")
	}
	if found, err = filepath.Abs(found); err != nil {
		return "", err
	}
	running, err := os.Executable()
	if err != nil {
		return "", err
	}
	first, err := os.Stat(found)
	if err != nil {
		return "", err
	}
	self, err := os.Stat(running)
	if err != nil {
		return "", err
	}
	if !os.SameFile(first, self) {
		return "", local("setup_failed", "Agents would run "+found+", which is not this copy of rhap. Update it or change PATH first")
	}
	return unsafeShell.ReplaceAllString(found, `\$0`), nil
}

// Backslashes keep the command recognisable to ownHook, which quotes around the path would not.
var unsafeShell = regexp.MustCompile(`[^A-Za-z0-9_@%+=:,./-]`)

func planSetup(command string, dryRun bool) (*setupReport, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	claude := cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude"))
	codex := cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(home, ".codex"))
	skill := filepath.Join(home, ".agents", "skills", sweepSkill)
	hasClaude, hasCodex := isDir(claude), isDir(codex)
	if !hasClaude && !hasCodex {
		return nil, local("setup_failed", "Found neither "+claude+" nor "+codex)
	}
	hooks, trust, err := shippedHooks(command)
	if err != nil {
		return nil, err
	}
	report := &setupReport{DryRun: dryRun}
	add := func(change *setupChange, err error) error {
		report.Setup = append(report.Setup, change)
		return err
	}
	if err := add(planFile(filepath.Join(skill, "SKILL.md"), shipped("skills/"+sweepSkill+"/SKILL.md"))); err != nil {
		return nil, err
	}
	if hasClaude {
		var permissions struct {
			Permissions struct{ Allow []string }
		}
		data, err := agents.Files.ReadFile("claude/permissions.json")
		if err == nil {
			err = json.Unmarshal(data, &permissions)
		}
		if err != nil {
			return nil, err
		}
		if err := errors.Join(
			add(planFile(filepath.Join(claude, "CLAUDE.md"), withInstructions)),
			add(planFile(filepath.Join(claude, "settings.json"), withSettings(append(hooks, allow(permissions.Permissions.Allow))...))),
			add(planLink(filepath.Join(claude, "skills", sweepSkill), skill)),
		); err != nil {
			return nil, err
		}
	} else {
		add(&setupChange{Path: claude, Action: "skip", Detail: "does not exist"}, nil)
	}
	if hasCodex {
		settings, err := planFile(filepath.Join(codex, "hooks.json"), withSettings(hooks...))
		if err := errors.Join(
			add(planFile(filepath.Join(codex, "AGENTS.md"), withInstructions)),
			add(planFile(filepath.Join(codex, "rules", "rhapsode.rules"), shipped("codex/rhapsode.rules"))),
			add(settings, err),
		); err != nil {
			return nil, err
		}
		if settings.Action == "update" {
			report.Trust = trust
		}
	} else {
		add(&setupChange{Path: codex, Action: "skip", Detail: "does not exist"}, nil)
	}
	return report, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func shippedHooks(command string) (edits []func(*orderedObject) error, trust []trustedHook, err error) {
	data, err := agents.Files.ReadFile("hooks.json")
	if err != nil {
		return nil, nil, err
	}
	var file struct{ Hooks orderedObject }
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, nil, err
	}
	for _, event := range file.Hooks {
		var groups []struct{ Hooks []orderedObject }
		if err := json.Unmarshal(event.value, &groups); err != nil {
			return nil, nil, err
		}
		for _, group := range groups {
			for _, entry := range group.Hooks {
				var name string
				if err := errors.Join(entry.set("command", command), entry.decode("statusMessage", &name)); err != nil {
					return nil, nil, err
				}
				edits = append(edits, shippedHook{event.key, entry}.install)
				trust = append(trust, trustedHook{event.key, name, command})
			}
		}
	}
	return edits, trust, nil
}

type edit func(before []byte) (after []byte, detail string, err error)

func shipped(name string) edit {
	return func([]byte) ([]byte, string, error) {
		data, err := agents.Files.ReadFile(name)
		return data, "", err
	}
}

func withSettings(edits ...func(*orderedObject) error) edit {
	return func(before []byte) ([]byte, string, error) {
		after, err := editSettings(before, edits...)
		return after, "", err
	}
}

func withInstructions(before []byte) ([]byte, string, error) {
	lines := strings.SplitAfter(string(before), "\n")
	count := func(marker string) (n, at int) {
		for i, line := range lines {
			if strings.TrimSuffix(line, "\n") == marker {
				n, at = n+1, i
			}
		}
		return n, at
	}
	begins, begin := count(blockBegin)
	ends, end := count(blockEnd)
	body := strings.TrimSpace(instructions) + "\n"
	switch {
	case begins == 1 && ends == 1 && begin < end:
		return []byte(strings.Join(lines[:begin+1], "") + body + strings.Join(lines[end:], "")), "", nil
	case begins+ends > 0:
		return nil, "", errors.New("the Rhapsode markers are damaged. Fix or remove them first")
	case bytes.Contains(before, []byte("Projects are tracked in Rhapsode")):
		return before, "already has a hand-pasted Rhapsode instruction", nil
	}
	text := string(before)
	if text != "" {
		text = strings.TrimSuffix(text, "\n") + "\n\n"
	}
	return []byte(text + blockBegin + "\n" + body + blockEnd + "\n"), "", nil
}

func planFile(path string, edit edit) (*setupChange, error) {
	before, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, local("setup_failed", err.Error())
	}
	after, detail, err := edit(before)
	if err != nil {
		return nil, local("setup_failed", "Nothing was changed. Could not update "+path+": "+err.Error())
	}
	change := &setupChange{Path: path, Action: "unchanged", Detail: detail, content: after}
	switch {
	case detail != "":
		change.Action = "keep"
	case !exists || !bytes.Equal(before, after):
		change.Action = "update"
		change.Diff, err = diff(before, after)
	}
	return change, err
}

func planLink(path, target string) (*setupChange, error) {
	change := &setupChange{Path: path, Action: "link", target: target}
	if linked(path, target) {
		change.Action = "unchanged"
	} else if _, err := os.Lstat(path); err == nil {
		change.Action, change.Detail = "keep", "exists and is not the Rhapsode link"
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, local("setup_failed", err.Error())
	}
	return change, nil
}

// The two paths are also the same folder when a whole skills folder is shared between agents.
func linked(path, target string) bool {
	if current, err := os.Readlink(path); err == nil && current == target {
		return true
	}
	a, errA := os.Stat(path)
	b, errB := os.Stat(target)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func (c *setupChange) changes() bool { return c.Action == "update" || c.Action == "link" }

func (c *setupChange) apply(stamp string) error {
	if !c.changes() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0755); err != nil {
		return err
	}
	if c.Action == "link" {
		if linked(c.Path, c.target) {
			c.Action = "unchanged"
			return nil
		}
		return os.Symlink(c.target, c.Path)
	}
	before, err := os.ReadFile(c.Path)
	if err == nil {
		info, err := os.Stat(c.Path)
		if err != nil {
			return err
		}
		backup := c.Path + ".rhapsode-backup-" + stamp
		if err := os.WriteFile(backup, before, info.Mode().Perm()); err != nil {
			return err
		}
		c.Backup = backup
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Writing in place follows symlinks and keeps permissions, so linked dotfiles survive.
	return os.WriteFile(c.Path, c.content, 0644)
}

func diff(before, after []byte) (string, error) {
	dir, err := os.MkdirTemp("", "rhap-setup-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := errors.Join(
		os.WriteFile(filepath.Join(dir, "before"), before, 0600),
		os.WriteFile(filepath.Join(dir, "after"), after, 0600),
	); err != nil {
		return "", err
	}
	cmd := exec.Command("git", "diff", "--no-index", "--no-ext-diff", "--no-color", "before", "after")
	cmd.Dir = dir
	// Exit status 1 only means the files differ.
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return "", fmt.Errorf("git diff: %w", err)
	}
	_, hunks, _ := strings.Cut(string(out), "\n@@")
	return "@@" + hunks, nil
}

func (r *setupReport) print(w io.Writer) {
	changes := 0
	backup := ""
	for _, c := range r.Setup {
		line := fmt.Sprintf("%-10s %s", c.Action, c.Path)
		if c.Action == "link" {
			line += " -> " + c.target
		}
		if c.Detail != "" {
			line += " " + c.Detail
		}
		fmt.Fprintln(w, line)
		if c.Diff != "" {
			fmt.Fprintln(w, "    "+strings.ReplaceAll(strings.TrimSuffix(c.Diff, "\n"), "\n", "\n    "))
		}
		if c.changes() {
			changes++
		}
		if c.Backup != "" {
			backup = c.Backup[len(c.Path):]
		}
	}
	if len(r.Trust) > 0 && !r.DryRun {
		fmt.Fprintln(w, "Open /hooks in Codex and trust these hooks. Codex skips new or changed hooks until then.")
		for _, hook := range r.Trust {
			fmt.Fprintf(w, "    %s: %s\n        %s\n", hook.Event, hook.Name, hook.Command)
		}
	}
	switch {
	case changes == 0:
		fmt.Fprintln(w, "Everything is already installed.")
	case r.DryRun:
		fmt.Fprintln(w, plural(changes, "change")+" planned. Nothing was written.")
	default:
		fmt.Fprintln(w, plural(changes, "change")+" made.")
		if backup != "" {
			fmt.Fprintln(w, "Each replaced file has a copy beside it ending in "+backup)
		}
	}
}
