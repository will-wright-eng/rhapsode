package cli

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func (a *app) everyday(root *cobra.Command) {
	one := cobra.MaximumNArgs(1)
	sweep := a.command(root, "sweep [paths...]", "Find Git checkouts with activity since their latest checkpoint", cobra.ArbitraryArgs, a.sweep)
	sweep.Flags().Bool("linked", false, "Include all locally linked Git repositories")
	a.command(root, "get [project]", "Show project details and recent history", one, func(_ *cobra.Command, args []string) (any, error) {
		key, err := a.project(args)
		if err != nil {
			return nil, err
		}
		return a.request("GET", projectPath(key), nil)
	})
	cp := a.command(root, "checkpoint [project]", "Record how a project moved", one, a.checkpoint)
	f := cp.Flags()
	f.String("event", "", "What happened: "+strings.Join(api.Events, ", "))
	f.String("status", "", "Replaced by --event")
	f.MarkHidden("status")
	f.String("summary", "", "One or two sentences about the change")
	f.String("agent", "", "Agent name (defaults to RHAP_AGENT, then the detected agent)")
	f.String("session", "", "Agent session id (detected in Claude Code and Codex)")
	f.String("corrects", "", "Id of the checkpoint to replace")
	f.String("at", "", "Occurrence time in RFC 3339")
	f.Bool("inferred", false, "Record an inference without changing the project's status")
	cp.MarkFlagRequired("summary")
	find := a.command(root, "find [words...]", "Search projects", cobra.ArbitraryArgs, a.list)
	find.Flags().String("kind", "", "Project kind")
	find.Flags().String("status", "", "active, paused, blocked, shipped or abandoned")
	find.Flags().StringArray("tag", nil, "Required key:value tag (repeatable)")
	log := a.command(root, "log [project]", "Show checkpoint history", one, a.list)
	log.Flags().Bool("all", false, "Show all projects")
	log.Flags().String("agent", "", "Agent name")
	log.Flags().String("event", "", "What happened, such as decided or shipped")
	log.Flags().String("source", "", "reported or inferred")
	log.Flags().String("since", "", "Inclusive date, timestamp or age such as 30d")
	log.Flags().String("until", "", "Exclusive date, timestamp or age such as 30d")
	for _, cmd := range []*cobra.Command{find, log} {
		cmd.Flags().String("machine", "", "Machine name")
		cmd.Flags().Int("limit", 50, "Maximum items per page")
		cmd.Flags().String("cursor", "", "Continue from a previous page")
	}
	stale := a.command(root, "stale", "Show projects needing attention", cobra.NoArgs, func(cmd *cobra.Command, _ []string) (any, error) {
		days, _ := cmd.Flags().GetInt("days")
		return a.request("GET", "stale?quiet_days="+strconv.Itoa(days), nil)
	})
	stale.Flags().Int("days", 14, "Days without a checkpoint")
}

func (a *app) selector(args []string) (api.Selector, error) {
	if len(args) > 0 {
		if args[0] == "" {
			return api.Selector{}, usage("Empty project")
		}
		return api.Selector{ID: args[0]}, nil
	}
	repo, err := a.repository()
	if err != nil {
		return api.Selector{}, err
	}
	if repo.link != "" {
		return api.Selector{ID: repo.link}, nil
	}
	if repo.remote == "" {
		return api.Selector{}, local("project_required", "Specify a project or run rhap add <name> to link this folder")
	}
	name := []rune(path.Base(repo.remote))
	return api.Selector{Name: string(name[:min(100, len(name))]), Identities: []api.Identity{{Type: "remote", Value: repo.remote}}}, nil
}

func (a *app) project(args []string) (string, error) {
	sel, err := a.selector(args)
	if err != nil || sel.ID != "" {
		return sel.ID, err
	}
	var p api.Project
	err = a.get("resolve?remote="+url.QueryEscape(sel.Identities[0].Value), &p)
	return p.ID, err
}

func flagString(cmd *cobra.Command, key string) string { v, _ := cmd.Flags().GetString(key); return v }
func flagBool(cmd *cobra.Command, key string) bool     { v, _ := cmd.Flags().GetBool(key); return v }

var sessionVariables = map[string]string{
	"claude-code": "CLAUDE_CODE_SESSION_ID",
	"codex":       "CODEX_THREAD_ID",
}

func chooseAgent(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if agent := os.Getenv("RHAP_AGENT"); agent != "" {
		return agent
	}
	claude, codex := os.Getenv("CLAUDECODE") != "", os.Getenv("CODEX_THREAD_ID") != ""
	switch {
	case claude && codex:
		// One agent launched the other, and the environment doesn't say which is inner.
		return "unknown"
	case claude:
		return "claude-code"
	case codex:
		return "codex"
	case terminal():
		return "human"
	}
	return "unknown"
}

func (a *app) checkpoint(cmd *cobra.Command, args []string) (any, error) {
	defer a.warnRejected()
	event, status := flagString(cmd, "event"), flagString(cmd, "status")
	switch {
	case status != "" && event == "":
		fmt.Fprintln(a.errOut, "--status is replaced by --event, which says what happened:", strings.Join(api.Events, ", "))
	case status != "" || !api.ValidEvent(event):
		return nil, usage("Say what happened with --event: " + strings.Join(api.Events, ", "))
	}
	now := time.Now().UTC()
	if cmd.Flags().Changed("at") {
		t, err := time.Parse(time.RFC3339Nano, flagString(cmd, "at"))
		if err != nil {
			return nil, usage("Expected an RFC 3339 timestamp for --at")
		}
		now = t.UTC()
	}
	sel, err := a.selector(args)
	if err != nil {
		return nil, err
	}
	if sel.ID != "" {
		if id, err := uuid.Parse(sel.ID); err == nil && len(sel.ID) == 36 {
			sel.ID = id.String()
		} else {
			var d api.Details
			if err = a.get(projectPath(sel.ID), &d); err != nil {
				return nil, err
			}
			sel.ID = d.Project.ID
		}
	}
	agent := chooseAgent(flagString(cmd, "agent"))
	session := flagString(cmd, "session")
	if session == "" {
		session = os.Getenv(sessionVariables[agent])
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	e := api.Entry{
		ID:         id.String(),
		Event:      event,
		Summary:    flagString(cmd, "summary"),
		Source:     "reported",
		Agent:      agent,
		Session:    optional(session),
		Corrects:   optional(flagString(cmd, "corrects")),
		OccurredAt: now,
	}
	if flagBool(cmd, "inferred") {
		e.Source = "inferred"
	}
	e.Branch = optional(gitAt("", "symbolic-ref", "--short", "-q", "HEAD"))
	e.Commit = optional(gitAt("", "rev-parse", "--verify", "HEAD"))
	machine, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	return a.flush(&api.RecordRequest{Entry: e, Status: status, Machine: machine, Project: sel}, false)
}

func parseTime(raw string, now time.Time) (time.Time, error) {
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		n, err := strconv.Atoi(days)
		if err == nil && n >= 0 && n <= 365000 {
			return now.AddDate(0, 0, -n), nil
		}
	}
	if t, err := time.Parse(time.DateOnly, raw); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return t, usage("Expected a date, timestamp or age such as 30d")
	}
	return t.UTC(), nil
}

func (a *app) list(cmd *cobra.Command, args []string) (any, error) {
	q := url.Values{}
	for _, key := range []string{"kind", "agent", "source", "machine", "status", "event", "limit", "cursor"} {
		if f := cmd.Flags().Lookup(key); f != nil && f.Changed {
			q.Set(key, f.Value.String())
		}
	}
	endpoint := "projects"
	if cmd.Name() == "find" {
		if len(args) > 0 {
			q.Set("q", strings.Join(args, " "))
		}
		q["tag"], _ = cmd.Flags().GetStringArray("tag")
	} else {
		endpoint = "checkpoints"
		now := time.Now().UTC()
		for _, key := range []string{"since", "until"} {
			if cmd.Flags().Changed(key) {
				t, err := parseTime(flagString(cmd, key), now)
				if err != nil {
					return nil, err
				}
				q.Set(key, t.Format(time.RFC3339Nano))
			}
		}
		if flagBool(cmd, "all") {
			if len(args) != 0 {
				return nil, usage("Cannot combine --all and a project")
			}
		} else {
			key, err := a.project(args)
			if err != nil {
				return nil, err
			}
			q.Set("project", key)
		}
	}
	return a.request("GET", endpoint+"?"+q.Encode(), nil)
}
