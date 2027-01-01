package cli

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed interpret.txt
var interpretation string

const evidenceShown = 8

type evidence struct {
	Commits          []string `json:"commits"`
	CommitCount      int      `json:"commit_count"`
	ChangedFiles     []string `json:"changed_files"`
	ChangedFileCount int      `json:"changed_file_count"`
}

func gatherEvidence(dir string, since time.Time, revisions ...string) evidence {
	e := evidence{Commits: []string{}, ChangedFiles: []string{}}
	if len(revisions) > 0 {
		log := gitAt(dir, append([]string{"log", "--format=%h %s"}, revisions...)...)
		for _, line := range strings.Split(log, "\n") {
			if line != "" {
				e.CommitCount++
				if len(e.Commits) < evidenceShown {
					e.Commits = append(e.Commits, shorten(line))
				}
			}
		}
	}
	root := gitAt(dir, "rev-parse", "--show-toplevel")
	status := gitAt(dir, "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames")
	for _, entry := range strings.Split(status, "\x00") {
		if len(entry) < 4 {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, entry[3:]))
		if err != nil || info.IsDir() || !info.ModTime().After(since) {
			continue
		}
		e.ChangedFileCount++
		if len(e.ChangedFiles) < evidenceShown {
			e.ChangedFiles = append(e.ChangedFiles, shorten(entry[3:]))
		}
	}
	return e
}

// A commit recorded on another machine may not be in this checkout, so its time has to stand in for it.
func after(dir, commit string, recorded time.Time) []string {
	switch {
	case commit == "":
		return []string{"HEAD"}
	case gitAt(dir, "rev-parse", "--verify", "--quiet", commit+"^{commit}") == "":
		return []string{"--since=" + recorded.Format(time.RFC3339), "HEAD"}
	}
	return []string{"HEAD", "^" + commit}
}

func shorten(s string) string {
	runes := []rune(strings.Join(strings.Fields(s), " "))
	if len(runes) > 100 {
		return string(runes[:99]) + "…"
	}
	return string(runes)
}

func (e evidence) empty() bool { return e.CommitCount+e.ChangedFileCount == 0 }

func (e evidence) counts() string {
	var parts []string
	if e.CommitCount > 0 {
		parts = append(parts, plural(e.CommitCount, "commit"))
	}
	if e.ChangedFileCount > 0 {
		parts = append(parts, plural(e.ChangedFileCount, "changed file")+" not yet committed")
	}
	return strings.Join(parts, " and ")
}

func (e evidence) list() string {
	var b strings.Builder
	section := func(title string, items []string, count int) {
		if count == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s:\n- %s", title, strings.Join(items, "\n- "))
		if more := count - len(items); more > 0 {
			fmt.Fprintf(&b, "\n- and %d more", more)
		}
	}
	section("Commits", e.Commits, e.CommitCount)
	section("Changed files not yet committed", e.ChangedFiles, e.ChangedFileCount)
	return b.String()
}

func plural(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}
