package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

const contextCheckpoints = 3

// A session hook runs this in every folder, so failures stay silent and rhap doctor explains them.
func (a *app) context(cmd *cobra.Command, _ []string) (any, error) {
	if flagBool(cmd, "hook") {
		return a.hook(cmd)
	}
	return a.contextResult(), nil
}

func (a *app) contextResult() any {
	text := a.contextText()
	if text == "" && !a.json {
		return nil
	}
	return map[string]string{"context": text}
}

func (a *app) contextText() string {
	sel, err := a.selector(nil)
	if err != nil {
		return ""
	}
	var d api.Details
	key, err := a.project(nil)
	if err == nil {
		err = a.get(projectPath(key), &d)
	}
	if err != nil {
		var p *api.Problem
		if sel.ID == "" && !a.deliveryStopped && errors.As(err, &p) && p.Code == "not_found" {
			return fmt.Sprintf("Rhapsode project ledger: %s has no project yet. The first checkpoint creates one.", sel.Name)
		}
		return ""
	}
	text := describe(d)
	if !a.deliveryStopped {
		if activity := activitySince(d.Checkpoints); !activity.empty() {
			text += "\nThere has been activity in this checkout since the latest checkpoint (" + activity.counts() + "), so the status above may be out of date."
		}
	}
	return text
}

func activitySince(newestFirst []api.Checkpoint) evidence {
	var since time.Time
	var revisions []string
	for _, cp := range newestFirst {
		if cp.CorrectedBy != nil {
			continue
		}
		if since.IsZero() {
			since = cp.OccurredAt
		}
		if cp.Commit != nil {
			revisions = after("", *cp.Commit, cp.OccurredAt)
			break
		}
	}
	if since.IsZero() {
		return evidence{}
	}
	return gatherEvidence("", since, revisions...)
}

func describe(d api.Details) string {
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	status := "has no reported status"
	if d.Project.Status != nil {
		status = "is " + *d.Project.Status
		if reported := d.Project.ReportedStatus; reported != nil && *reported != *d.Project.Status {
			status += fmt.Sprintf(", demoted from %s after no checkpoint since %s", *reported, d.Project.LastCheckpointAt.Format(time.DateOnly))
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Rhapsode project ledger: %s (%s) %s.", oneLine(d.Project.Name), d.Project.Slug, status)
	recent := []string{}
	for _, cp := range d.Checkpoints {
		if cp.CorrectedBy == nil && len(recent) < contextCheckpoints {
			recent = append(recent, fmt.Sprintf("- %s, %s by %s, %s: %s", cp.OccurredAt.Format(time.DateOnly), cp.Source, oneLine(cp.Agent), cp.Event, oneLine(cp.Summary)))
		}
	}
	if len(recent) > 0 {
		b.WriteString("\nRecent checkpoints, newest first:\n" + strings.Join(recent, "\n"))
	}
	return b.String()
}
