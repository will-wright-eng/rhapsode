package cli

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

type config struct {
	Server string            `json:"server"`
	Links  map[string]string `json:"links"`
}

func (a *app) configPath() string { return filepath.Join(a.dir, "config.json") }
func (a *app) queuePath() string  { return filepath.Join(a.dir, "queue") }

func (a *app) load() error {
	a.config.Server = "http://127.0.0.1:7337"
	data, err := os.ReadFile(a.configPath())
	if err == nil {
		err = json.Unmarshal(data, &a.config)
	}
	if a.config.Links == nil {
		a.config.Links = map[string]string{}
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func save(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(value); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type repository struct {
	root, checkout, remote, link string
	git                          bool
}

func gitAt(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	data, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(data), "\n")
}

func selectedRemote(dir string) string {
	remotes := strings.Split(gitAt(dir, "remote"), "\n")
	name := ""
	for _, remote := range remotes {
		if remote == "origin" || len(remotes) == 1 {
			name = remote
			break
		}
	}
	if name == "" {
		return ""
	}
	remote, _ := api.Remote(gitAt(dir, "remote", "get-url", "--", name))
	return remote
}

func (a *app) repository() (*repository, error) {
	if a.repo != nil {
		return a.repo, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}
	a.repo = a.repositoryAt(cwd)
	return a.repo, nil
}

func (a *app) repositoryAt(cwd string) *repository {
	repo := &repository{root: cwd}
	if root := gitAt(cwd, "rev-parse", "--show-toplevel"); root != "" {
		repo.git = true
		repo.checkout = root
		first, _, _ := strings.Cut(gitAt(cwd, "worktree", "list", "--porcelain", "-z"), "\x00")
		if main, ok := strings.CutPrefix(first, "worktree "); ok {
			root = main
		}
		repo.root = root
		repo.remote = selectedRemote(cwd)
	}
	for dir := repo.root; ; dir = filepath.Dir(dir) {
		repo.link = a.config.Links[dir]
		if repo.link != "" || repo.git || filepath.Dir(dir) == dir {
			break
		}
	}
	return repo
}

func (a *app) link(id string) error {
	repo, err := a.repository()
	if err != nil {
		return err
	}
	if id == "" {
		delete(a.config.Links, repo.root)
	} else {
		a.config.Links[repo.root] = id
	}
	return save(a.configPath(), a.config)
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
