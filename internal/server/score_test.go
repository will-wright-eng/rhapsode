package server_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func (c client) score() string {
	c.t.Helper()
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "127.0.0.1:7337"
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		c.t.Fatal(w.Code, w.Header(), w.Body)
	}
	return w.Body.String()
}

func TestScoreGroups(t *testing.T) {
	c := open(t, ":memory:")
	if !strings.Contains(c.score(), "No projects yet") {
		t.Fatal("missing empty state")
	}
	now := time.Now().UTC()
	add := func(name, status, source string, daysAgo int) api.Checkpoint {
		req := checkpoint("github.com/acme/" + name)
		req.Project.Name = name
		req.Status, req.Source = status, source
		req.OccurredAt = now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
		return c.record(req, 201).Checkpoint
	}
	add("started", "active", "reported", 1)
	add("changed", "active", "reported", 40)
	add("changed", "blocked", "reported", 13)
	add("dormant", "active", "reported", 14)
	add("steady", "active", "reported", 40)
	add("steady", "active", "reported", 2)
	add("watched", "active", "reported", 40)
	add("watched", "shipped", "inferred", 2)
	add("finished", "shipped", "reported", 100)
	add("hint", "active", "inferred", 1)
	add("reverted", "active", "reported", 40)
	mistake := add("reverted", "shipped", "reported", 3)
	fix := checkpoint("github.com/acme/reverted")
	fix.Corrects, fix.OccurredAt = &mistake.ID, now.Add(-24*time.Hour)
	c.record(fix, 201)

	html := c.score()
	groups := map[string]string{}
	for _, section := range strings.Split(html, "<section>")[1:] {
		title, _, _ := strings.Cut(strings.SplitN(section, "<h2>", 2)[1], " · ")
		groups[title] = section
	}
	for name, want := range map[string]string{
		"started": "Moved", "changed": "Moved", "dormant": "Quiet", "steady": "Active",
		"watched": "Active", "reverted": "Active", "finished": "At rest", "hint": "At rest",
	} {
		for title, section := range groups {
			if got := strings.Contains(section, "<h3>"+name+" "); got != (title == want) {
				t.Errorf("%s in %s: %v", name, title, got)
			}
		}
	}
	for _, text := range []string{"active → blocked, ", "Started as active, ", "No checkpoint for 14 days"} {
		if !strings.Contains(html, text) {
			t.Errorf("missing %q", text)
		}
	}
}

func TestScoreEscapesCheckpoints(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("github.com/acme/widget")
	req.OccurredAt = time.Now().UTC()
	req.Project.Name = `<script>name</script>`
	req.Summary = `</title><script>summary</script>`
	req.Agent = `"><script>agent</script>`
	c.record(req, 201)
	if html := c.score(); strings.Contains(html, "<script") || !strings.Contains(html, "&lt;script&gt;summary") {
		t.Fatal(html)
	}
}
