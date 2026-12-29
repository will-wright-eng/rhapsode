package server

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/will-wright-eng/rhapsode/internal/api"
)

const stamp = "2006-01-02T15:04:05.000000000Z"

var slugRuns = regexp.MustCompile("[^a-z0-9]+")
var uuidShape = regexp.MustCompile("(?i)^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$")
var tagShape = regexp.MustCompile(`^[^:\s]+:[^:\s]+$`)

func slugify(name string) string {
	slug := strings.Trim(slugRuns.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if slug == "" || uuidShape.MatchString(slug) {
		return "project"
	}
	return slug
}

func unique[T comparable](values []T) []T {
	seen := map[T]bool{}
	out := []T{}
	for _, v := range values {
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return out
}

func validName(name string) bool { return name != "" && utf8.RuneCountInString(name) <= 100 }
func validTag(tag string) bool   { return tagShape.MatchString(tag) && tag == strings.ToLower(tag) }

func (r *request) remoteID(remote string) (string, error) {
	var id string
	err := r.QueryRow(`SELECT p.id FROM projects p,json_each(p.details,'$.identities') i
 WHERE p.id=p.live AND i.value->>'value'=?`, remote).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

func (r *request) resolve() (any, error) {
	remote, ok := api.Remote(r.query.Get("remote"))
	if !ok {
		return nil, invalid("remote")
	}
	id, err := r.remoteID(remote)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, missing()
	}
	return r.project(id)
}

type aliasPolicy int

const (
	followAlias aliasPolicy = iota
	rejectEdit
	rejectMerge
)

func (r *request) lookup(key string, policy aliasPolicy) (string, error) {
	var id, live string
	err := r.QueryRow("SELECT id,live FROM projects WHERE id=? OR slug=?", key, key).Scan(&id, &live)
	if err == sql.ErrNoRows {
		return "", missing()
	}
	if err != nil {
		return "", err
	}
	if id != live {
		switch policy {
		case rejectMerge:
			return "", invalidMerge()
		case rejectEdit:
			p := problem(409, "project_merged", "Project has been merged")
			p.ProjectID = live
			return "", p
		}
	}
	return live, nil
}

func (r *request) project(id string) (api.Project, error) {
	var p api.Project
	var data []byte
	var created string
	var latest, at *string
	err := r.QueryRow(`SELECT p.id,p.slug,p.confirmed,p.created,p.details,
 (SELECT max(occurred) FROM history_view WHERE live=p.id),h.entry->>'status',h.occurred
 FROM projects p LEFT JOIN history_view h ON h.id=(
 SELECT id FROM history_view WHERE live=p.id AND corrected_by IS NULL AND entry->>'source'='reported'
 ORDER BY occurred DESC,recorded DESC,id DESC LIMIT 1)
 WHERE p.id=?`, id).Scan(&p.ID, &p.Slug, &p.Confirmed, &created, &data, &latest, &p.Status, &at)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(data, &p.ProjectInput); err != nil {
		return p, err
	}
	p.CreatedAt, err = time.Parse(stamp, created)
	if err != nil {
		return p, err
	}
	if latest != nil {
		t, e := time.Parse(stamp, *latest)
		if e != nil {
			return p, e
		}
		p.LastCheckpointAt = &t
	}
	if at != nil {
		t, e := time.Parse(stamp, *at)
		if e != nil {
			return p, e
		}
		p.StatusAt = &t
	}
	return p, nil
}

func (r *request) save(p api.Project) (api.Project, error) {
	if !validName(p.Name) {
		return p, invalid("name")
	}
	if utf8.RuneCountInString(p.Description) > 300 {
		return p, invalid("description")
	}
	if p.Kind != nil && !slices.Contains(r.kinds, *p.Kind) {
		return p, invalid("kind")
	}
	for _, tag := range p.Tags {
		if !validTag(tag) {
			return p, invalid("tags")
		}
	}
	for i, identity := range p.Identities {
		remote, ok := api.Remote(identity.Value)
		if identity.Type != "remote" || !ok {
			return p, invalid("identities")
		}
		owner, err := r.remoteID(remote)
		if err != nil {
			return p, err
		}
		if owner != "" && owner != p.ID {
			return p, problem(409, "identity_taken", "Remote belongs to another project")
		}
		p.Identities[i].Value = remote
	}
	p.Tags = unique(p.Tags)
	p.Identities = unique(p.Identities)
	data, err := json.Marshal(p.ProjectInput)
	if err != nil {
		return p, err
	}
	creating := p.ID == ""
	if creating {
		id, err := uuid.NewV7()
		if err != nil {
			return p, err
		}
		p.ID = id.String()
		p.CreatedAt = r.now
		p.Slug = slugify(p.Name)
	} else if p.Slug != slugify(p.Slug) {
		return p, invalid("slug")
	}
	base := p.Slug
	for i := 2; ; i++ {
		var taken bool
		err = r.QueryRow("SELECT EXISTS(SELECT 1 FROM projects WHERE slug=? AND id<>?)", p.Slug, p.ID).Scan(&taken)
		if err != nil {
			return p, err
		}
		if !taken {
			break
		}
		if !creating {
			return p, problem(409, "name_taken", "Slug is in use")
		}
		p.Slug = base + "-" + strconv.Itoa(i)
	}
	_, err = r.Exec(`INSERT INTO projects(id,live,slug,confirmed,created,details) VALUES(?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET slug=excluded.slug,confirmed=excluded.confirmed,details=excluded.details`,
		p.ID, p.ID, p.Slug, p.Confirmed, p.CreatedAt.Format(stamp), string(data))
	return p, err
}

func (r *request) create() (any, error) {
	p := api.Project{Confirmed: true}
	if err := r.decode(&p.ProjectInput); err != nil {
		return nil, err
	}
	r.status = 201
	return r.save(p)
}

func (r *request) edit() (any, error) {
	id, err := r.lookup(r.PathValue("project"), rejectEdit)
	if err != nil {
		return nil, err
	}
	p, err := r.project(id)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = r.decode(&fields); err != nil || fields == nil {
		return nil, malformed()
	}
	var add, remove []string
	var identities []api.Identity
	targets := map[string]any{"name": &p.Name, "slug": &p.Slug, "description": &p.Description, "kind": &p.Kind, "confirmed": &p.Confirmed, "add_tags": &add, "remove_tags": &remove, "add_identities": &identities}
	for k, v := range fields {
		dst, ok := targets[k]
		if !ok || k != "kind" && string(v) == "null" || json.Unmarshal(v, dst) != nil {
			return nil, invalid(k)
		}
	}
	for _, tag := range remove {
		if !validTag(tag) {
			return nil, invalid("remove_tags")
		}
	}
	p.Tags = slices.DeleteFunc(p.Tags, func(t string) bool { return slices.Contains(remove, t) })
	p.Tags = append(p.Tags, add...)
	p.Identities = append(p.Identities, identities...)
	return r.save(p)
}

func invalidMerge() error {
	return problem(409, "invalid_merge", "Merge requires two distinct live projects")
}

func (r *request) merge() (any, error) {
	var body struct {
		Into string `json:"into"`
	}
	if err := r.decode(&body); err != nil {
		return nil, err
	}
	from, err := r.lookup(r.PathValue("project"), rejectMerge)
	if err != nil {
		return nil, err
	}
	to, err := r.lookup(body.Into, rejectMerge)
	if err != nil {
		return nil, err
	}
	if from == to {
		return nil, invalidMerge()
	}
	source, err := r.project(from)
	if err != nil {
		return nil, err
	}
	if _, err = r.Exec("UPDATE projects SET live=? WHERE live=?", to, from); err != nil {
		return nil, err
	}
	if _, err = r.Exec("UPDATE OR IGNORE refs SET project=? WHERE project=?", to, from); err != nil {
		return nil, err
	}
	if _, err = r.Exec("DELETE FROM refs WHERE project=?", from); err != nil {
		return nil, err
	}
	target, err := r.project(to)
	if err != nil {
		return nil, err
	}
	target.Tags = append(target.Tags, source.Tags...)
	target.Identities = append(target.Identities, source.Identities...)
	return r.save(target)
}

func (r *request) details() (any, error) {
	id, err := r.lookup(r.PathValue("project"), followAlias)
	if err != nil {
		return nil, err
	}
	d := api.Details{References: []api.Reference{}}
	d.Project, err = r.project(id)
	if err != nil {
		return nil, err
	}
	d.MergedFrom, err = r.ids("SELECT id FROM projects WHERE live=? AND id<>? ORDER BY id", id, id)
	if err != nil {
		return nil, err
	}
	d.Checkpoints, err = r.entries("live=?", []any{id}, 10, 0)
	if err != nil {
		return nil, err
	}
	rows, err := r.Query("SELECT id,type,uri,label FROM refs WHERE project=? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref api.Reference
		if err = rows.Scan(&ref.ID, &ref.Type, &ref.URI, &ref.Label); err != nil {
			return nil, err
		}
		d.References = append(d.References, ref)
	}
	return d, rows.Err()
}

func (r *request) reference() (any, error) {
	id, err := r.lookup(r.PathValue("project"), rejectEdit)
	if err != nil {
		return nil, err
	}
	var ref api.Reference
	if err = r.decode(&ref.ReferenceInput); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"repo", "doc", "deployment", "session", "other"}, ref.Type) {
		return nil, invalid("type")
	}
	u, err := url.Parse(ref.URI)
	if err != nil || u.Scheme == "" || u.User != nil {
		return nil, invalid("uri")
	}
	if utf8.RuneCountInString(ref.Label) > 100 {
		return nil, invalid("label")
	}
	err = r.QueryRow("SELECT id,label FROM refs WHERE project=? AND type=? AND uri=?", id, ref.Type, ref.URI).Scan(&ref.ID, &ref.Label)
	if err != sql.ErrNoRows {
		return ref, err
	}
	key, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	ref.ID = key.String()
	_, err = r.Exec("INSERT INTO refs VALUES(?,?,?,?,?)", ref.ID, id, ref.Type, ref.URI, ref.Label)
	r.status = 201
	return ref, err
}

func (r *request) removeReference() (any, error) {
	id, err := r.lookup(r.PathValue("project"), rejectEdit)
	if err != nil {
		return nil, err
	}
	result, err := r.Exec("DELETE FROM refs WHERE project=? AND id=?", id, r.PathValue("reference"))
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if n == 0 {
		return nil, missing()
	}
	r.status = 204
	return nil, err
}
