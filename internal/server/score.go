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
	movedDays  = 14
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

type scoreGroup struct {
	Title, Rule string
	Rows        []scoreRow
}

type scoreRow struct {
	Project  api.Project
	Status   string
	Note     string
	Summary  string
	Segments []scoreSegment
	Marks    []scoreMark
}

type scoreSegment struct {
	Status   string
	X, Width float64
	Labelled bool
	Title    string
}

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
	return p.Status != nil && *p.Status == "active" && int(now.Sub(*p.LastCheckpointAt)/day) >= days
}

func date(t time.Time) string { return t.Local().Format("Jan 2") }

func dateTime(t time.Time) string { return t.Local().Format("Jan 2, 15:04") }

func (r *request) score() (any, error) {
	ids, err := r.liveIDs()
	if err != nil {
		return nil, err
	}
	shown := r.scoreRange()
	groups := []scoreGroup{
		{Title: "Moved", Rule: fmt.Sprintf("Status changed in the last %d days", movedDays)},
		{Title: "Quiet", Rule: fmt.Sprintf("Active, with no checkpoint for %d days", quietDays)},
		{Title: "Active", Rule: "Active with recent checkpoints and no status change"},
		{Title: "At rest", Rule: "Paused, blocked, shipped, abandoned or without a status"},
	}
	for _, id := range ids {
		p, err := r.project(id)
		if err != nil {
			return nil, err
		}
		history, err := r.entries("live=? AND corrected_by IS NULL", []any{id}, -1, 0)
		if err != nil {
			return nil, err
		}
		row, moved := scoreProject(p, history, r.now, shown.span)
		group := 3
		switch {
		case moved:
			group = 0
		case isQuiet(p, r.now, quietDays):
			group = 1
			row.Note = fmt.Sprintf("No checkpoint for %d days", int(r.now.Sub(*p.LastCheckpointAt)/day))
		case row.Status == "active":
			group = 2
		}
		groups[group].Rows = append(groups[group].Rows, row)
	}
	ticks := []scoreTick{}
	for ago := shown.span - shown.tick; ago > 0; ago -= shown.tick {
		label := r.now.Add(-ago).Local().Format(shown.tickFormat)
		ticks = append(ticks, scoreTick{X: scoreWidth * float64(shown.span-ago) / float64(shown.span), Label: label})
	}
	var out bytes.Buffer
	err = scoreTemplate.Execute(&out, map[string]any{
		"Machine": r.machine, "Now": r.now.Local().Format("Jan 2 2006, 15:04"), "Range": shown, "Ranges": scoreRanges,
		"Groups": groups, "Ticks": ticks, "Empty": len(ids) == 0,
		"Statuses": []string{"active", "shipped", "paused", "blocked", "abandoned"},
	})
	return document(out.Bytes()), err
}

// The axis ends at the next whole minute so that the page only changes between polls when the ledger does.
// Rounding down would give a checkpoint from the current minute no width.
func scoreX(t, now time.Time, span time.Duration) float64 {
	start := now.Truncate(time.Minute).Add(time.Minute - span)
	return scoreWidth * min(1, max(0, float64(t.Sub(start))/float64(span)))
}

func scoreProject(p api.Project, newestFirst []api.Checkpoint, now time.Time, span time.Duration) (scoreRow, bool) {
	row := scoreRow{Project: p, Status: "no status"}
	if p.Status != nil {
		row.Status = *p.Status
	}
	start := now.Add(-span)
	var changes []api.Checkpoint
	for _, cp := range slices.Backward(newestFirst) {
		if !cp.OccurredAt.Before(start) {
			row.Marks = append(row.Marks, scoreMark{cp, scoreX(cp.OccurredAt, now, span), dateTime(cp.OccurredAt)})
		}
		if cp.Source != "reported" {
			continue
		}
		row.Summary = cp.Summary
		if len(changes) == 0 || changes[len(changes)-1].Status != cp.Status {
			changes = append(changes, cp)
		}
	}
	for i, cp := range changes {
		end, until := scoreWidth, "now"
		if i+1 < len(changes) {
			end = scoreX(changes[i+1].OccurredAt, now, span)
			until = dateTime(changes[i+1].OccurredAt)
		}
		x := scoreX(cp.OccurredAt, now, span)
		width := end - x
		if width <= 0 {
			continue
		}
		row.Segments = append(row.Segments, scoreSegment{
			Status: cp.Status, X: x, Width: max(6, width-2),
			Labelled: width > float64(8*len(cp.Status)+12),
			Title:    fmt.Sprintf("%s, %s to %s", cp.Status, dateTime(cp.OccurredAt), until),
		})
	}
	if len(changes) == 0 {
		return row, false
	}
	last := changes[len(changes)-1]
	if now.Sub(last.OccurredAt) >= movedDays*day {
		return row, false
	}
	row.Note = "Started as " + last.Status + ", " + date(last.OccurredAt)
	if len(changes) > 1 {
		row.Note = fmt.Sprintf("%s → %s, %s", changes[len(changes)-2].Status, last.Status, date(last.OccurredAt))
	}
	return row, true
}
