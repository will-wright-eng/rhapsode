package server

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

type pagination struct {
	limit, offset int
	filter        string
}

func (p pagination) cursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%d:%s", offset, p.filter))
}

func (r *request) pagination() (pagination, error) {
	q := r.URL.Query()
	p := pagination{limit: 50}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 200 {
			return p, invalid("limit")
		}
		p.limit = n
	}
	q.Del("limit")
	q.Del("cursor")
	p.filter = fmt.Sprintf("%x", sha256.Sum256([]byte(r.URL.Path+"?"+q.Encode())))
	if r.query.Has("cursor") {
		cursor := r.query.Get("cursor")
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return p, invalid("cursor")
		}
		value, _, _ := strings.Cut(string(raw), ":")
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 || p.cursor(n) != cursor {
			return p, invalid("cursor")
		}
		p.offset = n
	}
	return p, nil
}

func page[T any](items []T, p pagination) api.Page[T] {
	result := api.Page[T]{Items: items}
	if len(items) > p.limit {
		result.Items = items[:p.limit]
		next := p.cursor(p.limit + p.offset)
		result.NextCursor = &next
	}
	return result
}

func (r *request) history() (any, error) {
	p, err := r.pagination()
	if err != nil {
		return nil, err
	}
	where := "1"
	var args []any
	q := r.query
	if q.Has("project") {
		id, err := r.lookup(q.Get("project"), followAlias)
		if err != nil {
			return nil, err
		}
		where += " AND live=?"
		args = append(args, id)
	}
	if q.Has("status") && !validStatus(q.Get("status")) {
		return nil, invalid("status")
	}
	if q.Has("source") && q.Get("source") != "reported" && q.Get("source") != "inferred" {
		return nil, invalid("source")
	}
	for _, key := range []string{"machine", "agent", "source", "status"} {
		if q.Has(key) {
			if key == "machine" {
				where += " AND machine=?"
			} else {
				where += " AND entry->>'" + key + "'=?"
			}
			args = append(args, q.Get(key))
		}
	}
	for key, op := range map[string]string{"since": ">=", "until": "<"} {
		if q.Has(key) {
			t, err := time.Parse(time.RFC3339Nano, q.Get(key))
			if err != nil || t.Location() != time.UTC {
				return nil, invalid(key)
			}
			where += " AND occurred" + op + "?"
			args = append(args, t.Format(stamp))
		}
	}
	items, err := r.entries(where, args, p.limit+1, p.offset)
	if err != nil {
		return nil, err
	}
	return page(items, p), nil
}

func (r *request) ids(query string, args ...any) ([]string, error) {
	rows, err := r.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *request) liveIDs() ([]string, error) {
	query := `SELECT p.id FROM projects p WHERE id=live`
	var args []any
	if r.query.Has("machine") {
		query += " AND EXISTS(SELECT 1 FROM history_view WHERE live=p.id AND machine=?)"
		args = append(args, r.query.Get("machine"))
	}
	return r.ids(query+" ORDER BY (SELECT max(occurred) FROM history_view WHERE live=p.id) DESC,p.id DESC", args...)
}

func (r *request) matches(project api.Project) bool {
	q := r.query
	if q.Has("kind") && (project.Kind == nil || *project.Kind != q.Get("kind")) {
		return false
	}
	if q.Has("status") && (project.Status == nil || *project.Status != q.Get("status")) {
		return false
	}
	if q.Has("confirmed") && strconv.FormatBool(project.Confirmed) != q.Get("confirmed") {
		return false
	}
	for _, tag := range q["tag"] {
		if !slices.Contains(project.Tags, tag) {
			return false
		}
	}
	fields := []string{project.Name, project.Slug, project.Description}
	fields = append(fields, project.Tags...)
	for _, i := range project.Identities {
		fields = append(fields, i.Value)
	}
	haystack := strings.ToLower(strings.Join(fields, " "))
	for _, word := range strings.Fields(strings.ToLower(q.Get("q"))) {
		if !strings.Contains(haystack, word) {
			return false
		}
	}
	return true
}

func (r *request) search() (any, error) {
	p, err := r.pagination()
	if err != nil {
		return nil, err
	}
	q := r.query
	if q.Has("confirmed") && q.Get("confirmed") != "true" && q.Get("confirmed") != "false" {
		return nil, invalid("confirmed")
	}
	if q.Has("status") && !validStatus(q.Get("status")) {
		return nil, invalid("status")
	}
	if q.Has("kind") && !slices.Contains(r.kinds, q.Get("kind")) {
		return nil, invalid("kind")
	}
	for _, tag := range q["tag"] {
		if !validTag(tag) {
			return nil, invalid("tag")
		}
	}
	ids, err := r.liveIDs()
	if err != nil {
		return nil, err
	}
	items := []api.Project{}
	skip := p.offset
	for _, id := range ids {
		project, err := r.project(id)
		if err != nil {
			return nil, err
		}
		if !r.matches(project) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		items = append(items, project)
		if len(items) > p.limit {
			break
		}
	}
	return page(items, p), nil
}

func (r *request) stale() (any, error) {
	days := 14
	if r.query.Has("quiet_days") {
		n, err := strconv.Atoi(r.query.Get("quiet_days"))
		if err != nil || n <= 0 {
			return nil, invalid("quiet_days")
		}
		days = n
	}
	ids, err := r.liveIDs()
	if err != nil {
		return nil, err
	}
	items := []api.Stale{}
	for _, id := range ids {
		p, err := r.project(id)
		if err != nil {
			return nil, err
		}
		if !p.Confirmed {
			items = append(items, api.Stale{Project: p, Reason: "unconfirmed", Detail: "Waiting for owner confirmation"})
		}
		if p.Status == nil {
			continue
		}
		if *p.Status == "active" && int(r.now.Sub(*p.LastCheckpointAt)/(24*time.Hour)) >= days {
			items = append(items, api.Stale{Project: p, Reason: "quiet", Detail: fmt.Sprintf("No checkpoint for at least %d days", days)})
		}
		latest, err := r.entries("live=? AND corrected_by IS NULL", []any{id}, 1, 0)
		if err != nil {
			return nil, err
		}
		if latest[0].Source == "inferred" && latest[0].Status != *p.Status {
			items = append(items, api.Stale{Project: p, Reason: "mismatch", Detail: fmt.Sprintf("Inferred %s after reported %s", latest[0].Status, *p.Status)})
		}
	}
	return map[string]any{"items": items}, nil
}
