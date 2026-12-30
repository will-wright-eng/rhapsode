package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestScoreShowsTheStateBesideEachProject(t *testing.T) {
	c := open(t, ":memory:")
	if !strings.Contains(c.score(), "No projects yet") {
		t.Fatal("missing empty state")
	}
	now := time.Now().UTC()
	for name, daysAgo := range map[string]int{"fresh": 1, "idle": 20} {
		req := checkpoint("github.com/acme/" + name)
		req.Project.Name = name
		req.OccurredAt = now.AddDate(0, 0, -daysAgo)
		c.record(req, 201)
	}
	html := c.scoreFor("month")
	if strings.Index(html, "<h2>fresh<") > strings.Index(html, "<h2>idle<") {
		t.Error("projects are not ordered by latest checkpoint")
	}
	for name, status := range map[string]string{"fresh": "active", "idle": "paused"} {
		_, row, _ := strings.Cut(html, "<h2>"+name+"<")
		row, _, _ = strings.Cut(row, "</details>")
		if !strings.Contains(row, "</svg>"+status+"</span>") {
			t.Errorf("%s is not shown as %s", name, status)
		}
		if strings.Contains(row, "Demoted from active") != (name == "idle") {
			t.Errorf("%s has the wrong status detail", name)
		}
		if !strings.Contains(row, `<circle class="mark started"`) {
			t.Errorf("%s event is not shown as started", name)
		}
	}
}

func TestStatusDemotesWithoutCheckpoints(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		status  string
		daysAgo int
		want    string
		since   int
	}{
		{"active", 13, "active", 13}, {"active", 14, "paused", 0}, {"active", 73, "paused", 59}, {"active", 74, "abandoned", 0},
		{"blocked", 29, "blocked", 29}, {"blocked", 30, "paused", 0}, {"blocked", 90, "abandoned", 0},
		{"paused", 59, "paused", 59}, {"paused", 60, "abandoned", 0},
		{"shipped", 900, "shipped", 900}, {"abandoned", 900, "abandoned", 900},
	} {
		c := open(t, ":memory:")
		req := checkpoint("github.com/acme/widget")
		req.Event, req.OccurredAt = strings.Replace(tc.status, "active", "started", 1), now.Add(-time.Duration(tc.daysAgo)*24*time.Hour)
		p := c.record(req, 201).Project
		since := now.Add(-time.Duration(tc.since) * 24 * time.Hour)
		if *p.Status != tc.want || *p.ReportedStatus != tc.status || !p.StatusAt.Equal(since) {
			t.Errorf("%s after %d days is %s since %s, want %s since %s", tc.status, tc.daysAgo, *p.Status, p.StatusAt, tc.want, since)
		}
	}
}

func TestAnyCheckpointPostponesDemotion(t *testing.T) {
	c := open(t, ":memory:")
	now := time.Now().UTC()
	req := checkpoint("github.com/acme/widget")
	req.OccurredAt = now.Add(-40 * 24 * time.Hour)
	c.record(req, 201)
	seen := checkpoint("github.com/acme/widget")
	seen.Source, seen.OccurredAt = "inferred", now.Add(-2*24*time.Hour)
	if p := c.record(seen, 201).Project; *p.Status != "active" || !p.StatusAt.Equal(req.OccurredAt) {
		t.Fatal(*p.Status, p.StatusAt)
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
	}
}

func TestScoreLinksToTheRepository(t *testing.T) {
	c := open(t, ":memory:")
	c.record(checkpoint("git@github.com:Acme/Widget.git"), 201)
	c.record(checkpoint("git@work-alias:acme/gadget.git"), 201)
	html := c.score()
	if !strings.Contains(html, `<a href="https://github.com/acme/widget" target="_blank" rel="noreferrer">github.com/acme/widget</a>`) {
		t.Error("missing GitHub link")
	}
	if !strings.Contains(html, ">work-alias/acme/gadget</span>") || strings.Contains(html, "https://work-alias") {
		t.Error("a host without a known web page should be plain text")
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
		return
	}
	t.Fatal("no two renders fell within one minute")
}
