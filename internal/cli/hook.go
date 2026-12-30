package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

const (
	sessionLifetime = 30 * 24 * time.Hour
	quietPeriod     = time.Hour
)

type hookInput struct {
	Event      string `json:"hook_event_name"`
	Session    string `json:"session_id"`
	StopActive bool   `json:"stop_hook_active"`
}

type hookSession struct {
	Since      time.Time `json:"since"`
	Head       string    `json:"head"`
	Asked      bool      `json:"asked"`
	QuietUntil time.Time `json:"quiet_until"`
}

type stopDecision struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func (a *app) hook(cmd *cobra.Command) (any, error) {
	var input hookInput
	if err := json.NewDecoder(cmd.InOrStdin()).Decode(&input); err != nil {
		return nil, nil
	}
	if input.Event == "Stop" {
		// Codex rejects plain text from a Stop hook, so even silence is JSON.
		return nil, json.NewEncoder(a.out).Encode(a.stop(input))
	}
	a.session(input.Session)
	return a.contextResult(), nil
}

func (a *app) stop(input hookInput) stopDecision {
	session, path := a.session(input.Session)
	if path == "" {
		return stopDecision{}
	}
	now := time.Now().UTC()
	head := gitAt("", "rev-parse", "--verify", "HEAD")
	if session.Asked {
		// The agent has just answered, so only later activity can raise the question again.
		save(path, hookSession{Since: now, Head: head, QuietUntil: session.QuietUntil})
		return stopDecision{}
	}
	if input.StopActive || now.Before(session.QuietUntil) {
		return stopDecision{}
	}
	activity := gatherEvidence("", session.Since, after(session.Head)...)
	if activity.empty() {
		return stopDecision{}
	}
	key, err := a.project(nil)
	if err != nil {
		return stopDecision{}
	}
	var d api.Details
	if a.get(projectPath(key), &d) != nil || a.deliveryStopped {
		return stopDecision{}
	}
	if reported(d.Checkpoints, input.Session, session.Since) {
		save(path, hookSession{Since: now, Head: head, QuietUntil: now.Add(quietPeriod)})
		return stopDecision{}
	}
	session.Asked, session.QuietUntil = true, now.Add(quietPeriod)
	if save(path, session) != nil {
		return stopDecision{}
	}
	return stopDecision{"block", fmt.Sprintf("Rhapsode: %s saw activity during this session that no checkpoint describes. "+
		"Decide whether the project moved. If it did, run\n"+
		"rhap checkpoint --status <active|paused|blocked|shipped|abandoned> --summary \"<how the project moved>\" --json\n"+
		"If not, say so in one sentence.\n\n%s\n%s",
		d.Project.Slug, strings.TrimSpace(interpretation), activity.list())}
}

func reported(checkpoints []api.Checkpoint, session string, since time.Time) bool {
	for _, cp := range checkpoints {
		if cp.RecordedAt.After(since) && (cp.Session == nil || *cp.Session == session) {
			return true
		}
	}
	return false
}

// The first hook of a session in a checkout sets the starting point. Resuming or compacting must not move it.
func (a *app) session(id string) (hookSession, string) {
	repo, err := a.repository()
	if id == "" || err != nil || !repo.git {
		return hookSession{}, ""
	}
	dir := filepath.Join(a.dir, "sessions")
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(id+"\x00"+repo.checkout))))
	var session hookSession
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &session) == nil && !session.Since.IsZero() {
		return session, path
	}
	forgetSessions(dir)
	session = hookSession{Since: time.Now().UTC(), Head: gitAt("", "rev-parse", "--verify", "HEAD")}
	if save(path, session) != nil {
		return hookSession{}, ""
	}
	return session, path
}

func forgetSessions(dir string) {
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		if info, err := file.Info(); err == nil && time.Since(info.ModTime()) > sessionLifetime {
			os.Remove(filepath.Join(dir, file.Name()))
		}
	}
}
