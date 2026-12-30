package cli

import (
	"errors"
	"fmt"
	"strconv"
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
		if count := unrecordedCount(d.Checkpoints); count > 0 {
			text += "\nThis checkout has " + commits(count) + "."
		}
	}
	return text
}

func unrecordedCount(newestFirst []api.Checkpoint) int {
	for _, cp := range newestFirst {
		if cp.CorrectedBy != nil || cp.Commit == nil {
			continue
		}
		count, _ := strconv.Atoi(gitAt("", "rev-list", "--count", "HEAD", "^"+*cp.Commit))
		return count
	}
	return 0
}

func commits(count int) string {
	if count == 1 {
		return "1 commit that the latest checkpoint does not cover"
	}
	return fmt.Sprintf("%d commits that the latest checkpoint does not cover", count)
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
			recent = append(recent, fmt.Sprintf("- %s, %s by %s, %s: %s", cp.OccurredAt.Format(time.DateOnly), cp.Source, oneLine(cp.Agent), cp.Status, oneLine(cp.Summary)))
		}
	}
	if len(recent) > 0 {
		b.WriteString("\nRecent checkpoints, newest first:\n" + strings.Join(recent, "\n"))
	}
	return b.String()
}
