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
	a.command(set, "server <url>", "Set the loopback server URL", cobra.ExactArgs(1), func(_ *cobra.Command, args []string) (any, error) {
		raw := strings.TrimSuffix(args[0], "/")
		if !validServer(raw) {
			return nil, usage("Use a loopback HTTP or HTTPS server URL")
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
	a.command(root, "doctor", "Check the connection, clock, queue and project", cobra.NoArgs, a.doctor)
	help := a.command(root, "instructions [sweep]", "Print agent instructions", cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs), func(_ *cobra.Command, args []string) (any, error) {
		text := instructions
		if len(args) > 0 {
			text = sweepInstructions
		}
		return map[string]string{"instructions": strings.TrimSpace(text)}, nil
	})
	help.ValidArgs = []string{"sweep"}
	a.command(root, "version", "Print the CLI version", cobra.NoArgs, func(_ *cobra.Command, _ []string) (any, error) {
		return map[string]string{"version": "v1"}, nil
	})
}

func (a *app) doctor(_ *cobra.Command, _ []string) (any, error) {
	defer a.warnRejected()
	host, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	var health struct {
		Machine string    `json:"machine"`
		Mode    string    `json:"mode"`
		Version string    `json:"version"`
		Time    time.Time `json:"time"`
	}
	if err = a.get("health", &health); err != nil {
		return nil, err
	}
	offset := time.Since(health.Time)
	items, err := a.entries()
	if err != nil {
		return nil, err
	}
	counts := map[string]int{"waiting": 0, "rejected": 0}
	for _, item := range items {
		counts[item.State]++
	}
	match, err := a.project(nil)
	if err != nil {
		var p *api.Problem
		if !errors.As(err, &p) || p.Code != "project_required" && p.Code != "not_found" {
			return nil, err
		}
		match = p.Code
	}
	return map[string]any{"health": health, "hostname": host, "hostname_matches": host == health.Machine, "clock_offset_ms": offset.Milliseconds(), "clock_ok": offset.Abs() <= 5*time.Minute, "queue": counts, "project": match}, nil
}
