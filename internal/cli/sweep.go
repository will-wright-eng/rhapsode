package cli

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

//go:embed sweep.txt
var sweepInstructions string

type observation struct {
	Path       string  `json:"path"`
	Branch     *string `json:"branch"`
	Commit     string  `json:"commit"`
	ProjectID  string  `json:"project_id,omitempty"`
	Slug       string  `json:"slug,omitempty"`
	Status     *string `json:"status"`
	LastCommit *string `json:"last_commit"`
	Reason     string  `json:"reason"`
}

func (a *app) sweep(cmd *cobra.Command, paths []string) (any, error) {
	if len(paths) == 0 && !flagBool(cmd, "linked") {
		paths = []string{"."}
	}
	explicit := len(paths)
	if flagBool(cmd, "linked") {
		paths = append(paths, slices.Sorted(maps.Keys(a.config.Links))...)
	}
	checkouts := map[string]bool{}
	commits := map[[2]string]bool{}
	items := []observation{}
	for i, path := range paths {
		dir, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			if i >= explicit && os.IsNotExist(err) {
				fmt.Fprintf(a.errOut, "Skipping missing link %q\n", path)
				continue
			}
			return nil, err
		}
		repo := a.repositoryAt(dir)
		if !repo.git || checkouts[repo.checkout] || (i >= explicit && repo.root != dir) {
			continue
		}
		checkouts[repo.checkout] = true
		if repo.link == "" && repo.remote == "" {
			continue
		}
		head := gitAt(dir, "rev-parse", "--verify", "HEAD")
		if head == "" {
			continue
		}
		item := observation{Path: repo.checkout, Branch: optional(gitAt(dir, "symbolic-ref", "--short", "-q", "HEAD")), Commit: head}
		if err := a.compare(repo, &item); err != nil {
			return nil, err
		}
		if item.Reason == "" {
			continue
		}
		if item.ProjectID != "" {
			key := [2]string{item.ProjectID, head}
			if commits[key] {
				continue
			}
			commits[key] = true
		}
		items = append(items, item)
	}
	return map[string]any{"items": items}, nil
}

func (a *app) compare(repo *repository, item *observation) error {
	var project api.Project
	var err error
	if repo.link != "" {
		var d api.Details
		err = a.get(projectPath(repo.link), &d)
		project = d.Project
	} else {
		err = a.get("resolve?remote="+url.QueryEscape(repo.remote), &project)
	}
	if a.deliveryStopped {
		return local("unreachable", "Pending checkpoints could not be delivered. Retry the sweep after delivery.")
	}
	if err != nil {
		var p *api.Problem
		if !errors.As(err, &p) || p.Code != "not_found" {
			return err
		}
		item.Reason = "unknown_remote"
		if repo.link != "" {
			item.Reason = "missing_project"
		}
		return nil
	}
	item.ProjectID = project.ID
	item.Slug = project.Slug
	item.Status = project.Status
	q := url.Values{"project": {project.ID}, "limit": {"200"}}
	for {
		var page api.Page[api.Checkpoint]
		if err := a.get("checkpoints?"+q.Encode(), &page); err != nil {
			return err
		}
		for _, cp := range page.Items {
			if cp.CorrectedBy != nil || cp.Commit == nil {
				continue
			}
			if *cp.Commit == item.Commit {
				return nil
			}
			if item.LastCommit == nil {
				item.LastCommit = cp.Commit
			}
		}
		if page.NextCursor == nil {
			break
		}
		q.Set("cursor", *page.NextCursor)
	}
	item.Reason = "unrecorded_commit"
	return nil
}
