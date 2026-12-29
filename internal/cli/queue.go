package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

type pending struct {
	ID      string          `json:"id"`
	URL     string          `json:"url"`
	State   string          `json:"state"`
	Problem *api.Problem    `json:"problem,omitempty"`
	Request json.RawMessage `json:"request,omitempty"`
}

func (a *app) entries() ([]pending, error) {
	result := []pending{}
	files, err := os.ReadDir(a.queuePath())
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(a.queuePath(), file.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var item pending
		if json.Unmarshal(data, &item) != nil || item.ID+".json" != file.Name() || len(item.Request) == 0 {
			return nil, errors.New("Invalid queue file " + file.Name())
		}
		result = append(result, item)
	}
	return result, nil
}

func (a *app) lock(ctx context.Context) (*os.File, error) {
	if err := os.MkdirAll(a.queuePath(), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(a.queuePath(), ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			file.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			file.Close()
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (a *app) drop(id string) error {
	lock, err := a.lock(context.Background())
	if err != nil {
		return err
	}
	defer lock.Close()
	items, err := a.entries()
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.ID == id {
			return os.Remove(filepath.Join(a.queuePath(), id+".json"))
		}
	}
	return usage("No queued checkpoint with that id")
}

func (a *app) warnRejected() {
	items, err := a.entries()
	if err != nil {
		return
	}
	for _, item := range items {
		if item.State == "rejected" {
			fmt.Fprintln(a.errOut, "Warning: rejected checkpoints remain. Run rhap queue list.")
			return
		}
	}
}

func (a *app) flush(foreground *api.RecordRequest, explicit bool) (any, error) {
	ctx := context.Background()
	if !explicit {
		var cancel context.CancelFunc
		start := time.Now()
		defer func() { a.budget -= time.Since(start); a.flushed = true }()
		ctx, cancel = context.WithTimeout(ctx, a.budget)
		defer cancel()
	}
	lock, err := a.lock(ctx)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	if lock != nil {
		defer lock.Close()
	}
	var result any
	if foreground != nil {
		raw, err := json.Marshal(foreground)
		if err != nil {
			return nil, err
		}
		item := pending{ID: foreground.ID, URL: a.server, State: "waiting", Request: raw}
		if err := save(filepath.Join(a.queuePath(), item.ID+".json"), item); err != nil {
			return nil, err
		}
		result = map[string]any{"queued": true, "id": item.ID}
	}
	if lock == nil || a.deliveryStopped {
		a.deliveryStopped = true
		return result, nil
	}
	items, err := a.entries()
	if err != nil {
		return nil, err
	}
	var rejected *api.Problem
	for _, item := range items {
		if item.URL != a.server || item.State != "waiting" {
			continue
		}
		current := foreground != nil && item.ID == foreground.ID
		if a.flushed && !current {
			continue
		}
		path := filepath.Join(a.queuePath(), item.ID+".json")
		data, err := a.send(ctx, "POST", "checkpoints", item.Request)
		if err == nil {
			if err = os.Remove(path); err != nil {
				return nil, err
			}
			if current {
				result = data
			}
			continue
		}
		var p *api.Problem
		if !errors.As(err, &p) || p.Code == "unreachable" || p.Code == "internal" || p.Status >= 500 {
			if explicit {
				return nil, local("unreachable", "Checkpoint delivery unavailable")
			}
			a.deliveryStopped = true
			break
		}
		item.State = "rejected"
		item.Problem = p
		if err = save(path, item); err != nil {
			return nil, err
		}
		if current {
			return nil, p
		}
		rejected = p
	}
	if explicit {
		if rejected != nil {
			return nil, rejected
		}
		return map[string]any{}, nil
	}
	return result, nil
}
