package cli

import (
	_ "embed"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

//go:embed instructions.txt
var instructions string

func (a *app) clientCommands(root *cobra.Command) {
	config := group(root, "config", "Manage local configuration")
	set := group(config, "set", "Change a setting")
	a.command(set, "server <url>", "Set the server URL", cobra.ExactArgs(1), func(_ *cobra.Command, args []string) (any, error) {
		raw := strings.TrimSuffix(args[0], "/")
		if !validServer(raw) {
			return nil, usage(invalidServer)
		}
		a.config.Server = raw
		return map[string]any{}, save(a.configPath(), a.config)
	})
	a.command(config, "show", "Show configuration and file locations", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		return map[string]any{"server": a.config.Server, "links": a.config.Links, "config_path": a.configPath(), "queue_path": a.queuePath()}, nil
	})
	queue := group(root, "queue", "Manage offline checkpoints")
	a.command(queue, "list", "List waiting and rejected checkpoints", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		items, err := a.entries()
		for i := range items {
			items[i].Request = nil
		}
		return map[string]any{"items": items}, err
	})
	a.command(queue, "flush", "Deliver waiting checkpoints to this server", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		return a.flush(nil, true)
	})
	a.owner(a.command(queue, "drop <id>", "Discard a queued checkpoint", cobra.ExactArgs(1), func(_ *cobra.Command, args []string) (any, error) {
		return map[string]any{}, a.drop(args[0])
	}))
	setup := a.command(root, "setup", "Connect Claude Code and Codex, keeping existing settings", cobra.NoArgs, a.setup)
	setup.Flags().Bool("dry-run", false, "Show what would change without writing")
	a.command(root, "doctor", "Check the connection, clock, queue and project", cobra.NoArgs, a.doctor)
	contextCmd := a.command(root, "context", "Print project status for a session hook, or nothing if unavailable", cobra.NoArgs, a.context)
	contextCmd.Flags().Bool("hook", false, "Answer a session-start or stop hook described by JSON on standard input")
	help := a.command(root, "instructions [sweep]", "Print agent instructions", cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs), func(_ *cobra.Command, args []string) (any, error) {
		text := instructions
		if len(args) > 0 {
			text = strings.TrimSpace(sweepInstructions) + "\n\n" + interpretation
		}
		return map[string]string{"instructions": strings.TrimSpace(text)}, nil
	})
	help.ValidArgs = []string{"sweep"}
	a.command(root, "version", "Print the CLI version", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		return map[string]string{"version": Version}, nil
	})
}

type health struct {
	Machine string    `json:"machine"`
	Mode    string    `json:"mode"`
	Version string    `json:"version"`
	Time    time.Time `json:"time"`
}

func (a *app) doctor(_ *cobra.Command, _ []string) (any, error) {
	defer a.warnRejected()
	host, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	var server health
	serverErr := a.get("health", &server)
	offset := time.Since(server.Time)
	items, err := a.entries()
	if err != nil {
		return nil, err
	}
	counts := map[string]int{"waiting": 0, "rejected": 0}
	for _, item := range items {
		counts[item.State]++
	}
	report := map[string]any{"health": nil, "hostname": host, "hostname_matches": nil, "clock_offset_ms": nil, "clock_ok": nil, "queue": counts, "project": nil}
	if serverErr != nil {
		sel, err := a.selector(nil)
		if err == nil && sel.ID != "" {
			report["project"] = sel.ID
		}
		if err := a.print(report); err != nil {
			return nil, err
		}
		return nil, serverErr
	}
	match, err := a.project(nil)
	if err != nil {
		var p *api.Problem
		if !errors.As(err, &p) || p.Code != "project_required" && p.Code != "not_found" {
			return nil, err
		}
		match = p.Code
	}
	report["health"] = server
	report["hostname_matches"] = host == server.Machine
	report["clock_offset_ms"] = offset.Milliseconds()
	report["clock_ok"] = offset.Abs() <= 5*time.Minute
	report["project"] = match
	return report, nil
}
