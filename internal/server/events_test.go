package server_test

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func TestStatusFollowsEvents(t *testing.T) {
	c := open(t, ":memory:")
	at := time.Now().UTC().Add(-24 * time.Hour)
	for _, step := range [][2]string{
		{"decided", "active"}, {"paused", "paused"}, {"decided", "paused"}, {"started", "active"}, {"blocked", "blocked"},
		{"delivered", "active"}, {"shipped", "shipped"}, {"decided", "shipped"}, {"delivered", "active"}, {"abandoned", "abandoned"},
	} {
		at = at.Add(time.Minute)
		req := checkpoint("github.com/acme/widget")
		req.Event, req.OccurredAt = step[0], at
		if got := c.record(req, 201); *got.Project.Status != step[1] || got.Checkpoint.Event != step[0] {
			t.Fatalf("%s: got %s, want %s", step[0], *got.Project.Status, step[1])
		}
	}
	var decisions api.Page[api.Checkpoint]
	c.call("GET", "checkpoints?event=decided", nil, 200, &decisions)
	if len(decisions.Items) != 3 {
		t.Fatal(decisions)
	}
	c.call("GET", "checkpoints?event=progress", nil, 422, nil)
	html := c.scoreFor("week")
	if strings.Count(html, `<path class="mark decided"`) != 4 || !strings.Contains(html, `<circle class="mark shipped"`) {
		t.Fatal("events are not drawn")
	}
}

func TestInferredDecisionIsNotAMismatch(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("github.com/acme/widget")
	req.OccurredAt = time.Now().UTC().Add(-time.Hour)
	c.record(req, 201)
	seen := checkpoint("github.com/acme/widget")
	seen.Event, seen.Source, seen.OccurredAt = "decided", "inferred", time.Now().UTC()
	c.record(seen, 201)
	var stale struct{ Items []api.Stale }
	c.call("GET", "stale", nil, 200, &stale)
	if len(stale.Items) != 0 {
		t.Fatal(stale)
	}
}

func TestStatusIsStillAccepted(t *testing.T) {
	c := open(t, ":memory:")
	send := func(event, status string, code int) (r api.RecordResponse) {
		req := checkpoint("github.com/acme/widget")
		req.Event, req.Status, req.OccurredAt = event, status, time.Now().UTC()
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		c.call("POST", "checkpoints", string(data), code, &r)
		return r
	}
	for _, status := range []string{"active", "shipped"} {
		if r := send("", status, 201); r.Checkpoint.Event != status || *r.Project.Status != status {
			t.Fatal(r)
		}
	}
	send("active", "", 422)
	send("progress", "", 422)
	send("", "progress", 422)
	send("", "", 422)
	send("started", "active", 422)
}

func TestOldCheckpointsKeepTheirLabel(t *testing.T) {
	path := t.TempDir() + "/ledger.db"
	c := open(t, path)
	req := checkpoint("github.com/acme/widget")
	req.OccurredAt = time.Now().UTC().Add(-time.Hour)
	c.record(req, 201)
	exec(t, path, `UPDATE checkpoints SET entry=json_set(json_remove(entry,'$.event'),'$.status','active')`)
	var history api.Page[api.Checkpoint]
	c.call("GET", "checkpoints?event=active", nil, 200, &history)
	if len(history.Items) != 1 || history.Items[0].Event != "active" {
		t.Fatal(history)
	}
	var d api.Details
	c.call("GET", "projects/widget", nil, 200, &d)
	if *d.Project.Status != "active" || !strings.Contains(c.score(), `<circle class="mark active"`) {
		t.Fatal(d)
	}
}

func exec(t *testing.T, path, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(query); err != nil {
		t.Fatal(err)
	}
}
