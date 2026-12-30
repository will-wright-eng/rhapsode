package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/paths"
)

var Version = "dev"

type app struct {
	out, errOut     io.Writer
	json, yes       bool
	server, dir     string
	config          config
	repo            *repository
	flushed         bool
	deliveryStopped bool
	budget          time.Duration
}

func local(code, detail string) *api.Problem {
	title := strings.ReplaceAll(code, "_", " ")
	return &api.Problem{Code: code, Title: strings.ToUpper(title[:1]) + title[1:], Detail: detail}
}
func usage(detail string) error { return local("usage", detail) }
func exitCode(p *api.Problem) int {
	switch p.Status {
	case 400, 422:
		return 6
	case 404:
		return 3
	case 409:
		return 4
	}
	switch p.Code {
	case "usage":
		return 2
	case "project_required":
		return 3
	case "unreachable":
		return 5
	}
	return 1
}

func Run(args []string, out, errOut io.Writer) int {
	a := &app{out: out, errOut: errOut, budget: 2 * time.Second}
	root := &cobra.Command{Use: "rhap", Short: "Inspect and record project progress", Version: Version, SilenceUsage: true, SilenceErrors: true}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetOut(out)
	root.SetErr(errOut)
	flags := root.PersistentFlags()
	flags.BoolVar(&a.json, "json", false, "Print JSON")
	flags.StringVar(&a.server, "server", "", "Override the loopback server URL")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		dir, err := paths.Dir()
		if err != nil {
			return local("internal", err.Error())
		}
		a.dir = dir
		if err := a.load(); err != nil {
			return local("internal", err.Error())
		}
		if !cmd.Flags().Changed("server") {
			a.server = a.config.Server
		}
		a.server = strings.TrimSuffix(a.server, "/")
		if !validServer(a.server) {
			return usage("Use a loopback HTTP or HTTPS server URL")
		}
		return nil
	}
	a.everyday(root)
	a.projects(root)
	a.clientCommands(root)
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	var p *api.Problem
	if !errors.As(err, &p) {
		p = local("usage", err.Error())
	}
	if a.json || slices.Contains(args, "--json") {
		json.NewEncoder(errOut).Encode(p)
	} else {
		fmt.Fprintln(errOut, p.Detail)
	}
	if cmd != nil && cmd.CommandPath() == "rhap queue flush" && p.Status >= 400 && p.Status < 500 {
		return 6
	}
	// Exit code 2 from a Stop hook keeps the agent running, so a hook never reports failure.
	if cmd != nil && cmd.CommandPath() == "rhap context" && flagBool(cmd, "hook") {
		return 0
	}
	return exitCode(p)
}

type action func(*cobra.Command, []string) (any, error)

func (a *app) command(parent *cobra.Command, use, desc string, args cobra.PositionalArgs, run action) *cobra.Command {
	cmd := &cobra.Command{Use: use, Short: desc, Args: args, RunE: func(cmd *cobra.Command, args []string) error {
		result, err := run(cmd, args)
		if err != nil {
			var p *api.Problem
			if errors.As(err, &p) {
				return p
			}
			return local("internal", err.Error())
		}
		if result != nil {
			return a.print(result)
		}
		return nil
	}}
	parent.AddCommand(cmd)
	return cmd
}

func (a *app) print(result any) error {
	if a.json {
		return json.NewEncoder(a.out).Encode(result)
	}
	return render(a.out, result)
}

func group(parent *cobra.Command, name, desc string) *cobra.Command {
	cmd := &cobra.Command{Use: name, Short: desc}
	parent.AddCommand(cmd)
	return cmd
}

func (a *app) owner(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&a.yes, "yes", false, "Confirm this owner operation")
	run := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !a.yes {
			if !terminal() {
				return usage("Owner confirmation required. Use --yes")
			}
			description := strings.Join(args, " ")
			if cmd.Name() == "merge" {
				description += " into " + flagString(cmd, "into")
			}
			fmt.Fprintf(a.errOut, "Run %s %s? [y/N] ", cmd.CommandPath(), description)
			var answer string
			fmt.Fscanln(os.Stdin, &answer)
			if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
				return usage("Cancelled")
			}
		}
		return run(cmd, args)
	}
}
func terminal() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
