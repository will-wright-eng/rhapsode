package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func (c client) score() string {
	c.t.Helper()
	return c.scoreFor("")
}

func (c client) scoreFor(name string) string {
	c.t.Helper()
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "127.0.0.1:7337"
	if name != "" {
		r.AddCookie(&http.Cookie{Name: "range", Value: name})
	}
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
			if got := strings.Contains(section, "<h3>"+name+"<"); got != (title == want) {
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

func TestScoreRangeFollowsTheCookie(t *testing.T) {
	c := open(t, ":memory:")
	now := time.Now().UTC()
	for summary, age := range map[string]time.Duration{
		"hours": 2 * time.Hour, "overnight": 18 * time.Hour, "days": 72 * time.Hour, "weeks": 20 * 24 * time.Hour,
		"months": 60 * 24 * time.Hour, "seasons": 200 * 24 * time.Hour, "years": 500 * 24 * time.Hour,
	} {
		req := checkpoint("github.com/acme/widget")
		req.Summary, req.OccurredAt = summary, now.Add(-age)
		c.record(req, 201)
	}
	for name, want := range map[string]struct {
		label string
		marks int
	}{
		"halfday": {"12 hours", 1}, "day": {"day", 2}, "week": {"week", 3}, "month": {"month", 4},
		"quarter": {"12 weeks", 5}, "year": {"year", 6}, "": {"day", 2}, "bogus": {"day", 2},
	} {
		html := c.scoreFor(name)
		if got := strings.Count(html, "<tr data-checkpoint="); got != want.marks {
			t.Errorf("%q shows %d checkpoints, want %d", name, got, want.marks)
		}
		if !strings.Contains(html, " selected>Last "+want.label+"</option>") || !strings.Contains(html, "· last "+want.label+" to ") {
			t.Errorf("%q does not present the last %s", name, want.label)
		}
		if !strings.Contains(html, `<rect class="active" x="0"`) {
			t.Errorf("%q drops the status carried into the range", name)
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
	if html := c.score(); strings.Count(html, "<script") != 1 || !strings.Contains(html, "&lt;script&gt;summary") {
		t.Fatal(html)
	}
}

func TestScorePolicyAllowsOnlyTheServedScript(t *testing.T) {
	c := open(t, ":memory:")
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "127.0.0.1:7337"
	w := httptest.NewRecorder()
	c.ServeHTTP(w, r)
	_, rest, _ := strings.Cut(w.Body.String(), `<script id="script">`)
	script, _, found := strings.Cut(rest, "</script>")
	sum := sha256.Sum256([]byte(script))
	want := "script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "';"
	if policy := w.Header().Get("Content-Security-Policy"); !found || !strings.Contains(policy, want) {
		t.Fatalf("policy %q does not contain %q", policy, want)
	}
}

func TestScoreIsStableWithinAMinute(t *testing.T) {
	c := open(t, ":memory:")
	req := checkpoint("github.com/acme/widget")
	req.OccurredAt = time.Now().UTC()
	c.record(req, 201)
	for range 3 {
		start := time.Now().Truncate(time.Minute)
		first, second := c.score(), c.score()
		if !time.Now().Truncate(time.Minute).Equal(start) {
			continue
		}
		if first != second {
			t.Fatal("page changed without a ledger change")
		}
		if !strings.Contains(first, `<rect class="active" x="7`) {
			t.Fatal("a new checkpoint has no status bar")
		}
		return
	}
	t.Fatal("no two renders fell within one minute")
}
