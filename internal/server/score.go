package server

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

//go:embed score.html
var scoreHTML string

var scoreTemplate = template.Must(template.New("score").Parse(scoreHTML))

var scorePolicy = fmt.Sprintf("default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-%s'; connect-src 'self'; frame-ancestors 'none'", scriptHash(scoreHTML))

func scriptHash(html string) string {
	_, rest, _ := strings.Cut(html, `<script id="script">`)
	script, _, _ := strings.Cut(rest, "</script>")
	sum := sha256.Sum256([]byte(script))
	return base64.StdEncoding.EncodeToString(sum[:])
}

const (
	day        = 24 * time.Hour
	quietDays  = 14
	scoreWidth = 720.0
)

type scoreRange struct {
	Name, Label string
	span, tick  time.Duration
	tickFormat  string
}

var scoreRanges = []scoreRange{
	{"halfday", "12 hours", 12 * time.Hour, 2 * time.Hour, "15:04"},
	{"day", "day", day, 4 * time.Hour, "15:04"},
	{"week", "week", 7 * day, day, "Mon 2"},
	{"month", "month", 30 * day, 5 * day, "Jan 2"},
	{"quarter", "12 weeks", 84 * day, 14 * day, "Jan 2"},
	{"year", "year", 365 * day, 73 * day, "Jan 2"},
}

const defaultScoreRange = "day"

func (r *request) scoreRange() scoreRange {
	name := defaultScoreRange
	if cookie, err := r.Cookie("range"); err == nil {
		name = cookie.Value
	}
	named := func(name string) int {
		return slices.IndexFunc(scoreRanges, func(s scoreRange) bool { return s.Name == name })
	}
	i := named(name)
	if i < 0 {
		i = named(defaultScoreRange)
	}
	return scoreRanges[i]
}

type document []byte

type scoreRow struct {
	Project              api.Project
	Status, StatusDetail string
	Summary              string
	Repos                []scoreRepo
	Marks                []scoreMark
}

type scoreRepo struct{ Name, URL string }

type scoreMark struct {
	api.Checkpoint
	X    float64
	Date string
}

type scoreTick struct {
	X     float64
	Label string
}

func isQuiet(p api.Project, now time.Time, days int) bool {
	return p.ReportedStatus != nil && *p.ReportedStatus == "active" && int(now.Sub(*p.LastCheckpointAt)/day) >= days
}

func dateTime(t time.Time) string { return t.Local().Format("Jan 2, 15:04") }

func (r *request) score() (any, error) {
	ids, err := r.liveIDs()
	if err != nil {
		return nil, err
	}
	shown := r.scoreRange()
	rows := []scoreRow{}
	for _, id := range ids {
		p, err := r.project(id)
		if err != nil {
			return nil, err
		}
		history, err := r.entries("live=? AND corrected_by IS NULL", []any{id}, -1, 0)
		if err != nil {
			return nil, err
		}
		rows = append(rows, scoreProject(p, history, r.now, shown.span))
	}
	ticks := []scoreTick{}
	for ago := shown.span - shown.tick; ago > 0; ago -= shown.tick {
		label := r.now.Add(-ago).Local().Format(shown.tickFormat)
		ticks = append(ticks, scoreTick{X: scoreWidth * float64(shown.span-ago) / float64(shown.span), Label: label})
	}
	var out bytes.Buffer
	err = scoreTemplate.Execute(&out, map[string]any{
		"Machine": r.machine, "Now": r.now.Local().Format("Jan 2 2006, 15:04"), "Range": shown, "Ranges": scoreRanges,
		"Rows": rows, "Ticks": ticks,
		"Statuses": []string{"active", "shipped", "paused", "blocked", "abandoned"},
	})
	return document(out.Bytes()), err
}

// The axis ends at the next whole minute so that the page only changes between polls when the ledger does.
func scoreX(t, now time.Time, span time.Duration) float64 {
	start := now.Truncate(time.Minute).Add(time.Minute - span)
	return scoreWidth * min(1, max(0, float64(t.Sub(start))/float64(span)))
}

// Other hosts may be SSH aliases or serve no web page, so they get no URL.
func repoURL(remote string) string {
	switch host, _, _ := strings.Cut(remote, "/"); host {
	case "github.com", "gitlab.com", "bitbucket.org":
		return "https://" + remote
	}
	return ""
}

func scoreProject(p api.Project, newestFirst []api.Checkpoint, now time.Time, span time.Duration) scoreRow {
	row := scoreRow{Project: p, Status: "no status"}
	if p.Status != nil {
		row.Status = *p.Status
		row.StatusDetail = "Since " + dateTime(*p.StatusAt)
		if *p.Status != *p.ReportedStatus {
			row.StatusDetail = fmt.Sprintf("Demoted from %s, no checkpoint since %s", *p.ReportedStatus, dateTime(*p.LastCheckpointAt))
		}
	}
	for _, identity := range p.Identities {
		row.Repos = append(row.Repos, scoreRepo{identity.Value, repoURL(identity.Value)})
	}
	start := now.Add(-span)
	for _, cp := range slices.Backward(newestFirst) {
		if !cp.OccurredAt.Before(start) {
			row.Marks = append(row.Marks, scoreMark{cp, scoreX(cp.OccurredAt, now, span), dateTime(cp.OccurredAt)})
		}
		if cp.Source == "reported" {
			row.Summary = cp.Summary
		}
	}
	return row
}
