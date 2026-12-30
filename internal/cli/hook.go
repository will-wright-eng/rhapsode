package cli

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

const sessionLifetime = 30 * 24 * time.Hour

type hookInput struct {
	Event      string `json:"hook_event_name"`
	Session    string `json:"session_id"`
	StopActive bool   `json:"stop_hook_active"`
}

type hookSession struct {
	Start    string `json:"start"`
	Reminded bool   `json:"reminded"`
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
	if path == "" || session.Reminded || input.StopActive {
		return stopDecision{}
	}
	if count := gitAt("", "rev-list", "--count", "HEAD", "^"+session.Start); count == "" || count == "0" {
		return stopDecision{}
	}
	key, err := a.project(nil)
	if err != nil {
		return stopDecision{}
	}
	var d api.Details
	if a.get(projectPath(key), &d) != nil || a.deliveryStopped || recordedBy(d.Checkpoints, input.Session) {
		return stopDecision{}
	}
	count := unrecordedCount(d.Checkpoints)
	if count == 0 {
		return stopDecision{}
	}
	session.Reminded = true
	if save(path, session) != nil {
		return stopDecision{}
	}
	return stopDecision{"block", fmt.Sprintf("Rhapsode: commits were added to this checkout during this session, and %s has %s. "+
		"If you completed a feature, fix or decision its owner would want to see, record it now with rhap checkpoint. "+
		"Otherwise say in one sentence why no checkpoint is needed. This reminder appears once per session.", d.Project.Slug, commits(count))}
}

func recordedBy(checkpoints []api.Checkpoint, session string) bool {
	for _, cp := range checkpoints {
		if cp.Session != nil && *cp.Session == session {
			return true
		}
	}
	return false
}

// The first hook of a session in a checkout stores HEAD. Resuming or compacting must not move it.
func (a *app) session(id string) (hookSession, string) {
	repo, err := a.repository()
	head := gitAt("", "rev-parse", "--verify", "HEAD")
	if id == "" || err != nil || head == "" {
		return hookSession{}, ""
	}
	dir := filepath.Join(a.dir, "sessions")
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(id+"\x00"+repo.checkout))))
	var session hookSession
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &session) == nil && session.Start != "" {
		return session, path
	}
	forgetSessions(dir)
	session = hookSession{Start: head}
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
