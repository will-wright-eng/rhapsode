package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

const contextCheckpoints = 3

// A session hook runs this in every folder, so failures stay silent and rhap doctor explains them.
func (a *app) context(_ *cobra.Command, _ []string) (any, error) {
	var d api.Details
	key, err := a.project(nil)
	if err == nil {
		err = a.get(projectPath(key), &d)
	}
	if err != nil {
		if a.json {
			return map[string]string{"context": ""}, nil
		}
		return nil, nil
	}
	return map[string]string{"context": describe(d)}, nil
}

func describe(d api.Details) string {
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	status := "has no reported status"
	if d.Project.Status != nil {
		status = "is " + *d.Project.Status
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Rhapsode project ledger: %s (%s) %s.", oneLine(d.Project.Name), d.Project.Slug, status)
	recent := []string{}
	for _, cp := range d.Checkpoints {
		if cp.CorrectedBy == nil && len(recent) < contextCheckpoints {
			recent = append(recent, fmt.Sprintf("- %s, %s by %s, %s: %s", cp.OccurredAt.Format(time.DateOnly), cp.Source, oneLine(cp.Agent), cp.Status, oneLine(cp.Summary)))
		}
	}
	if len(recent) > 0 {
		b.WriteString("\nRecent checkpoints, newest first:\n" + strings.Join(recent, "\n"))
	}
	return b.String()
}
