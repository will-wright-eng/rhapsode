package server

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/will-wright-eng/rhapsode/internal/api"
)

const maxHostname = 255

func validStatus(s string) bool {
	switch s {
	case "active", "paused", "blocked", "shipped", "abandoned":
		return true
	}
	return false
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.Version() == 7 && id.Variant() == uuid.RFC4122 && id.String() == s
}

func (r *request) destination(sel api.Selector) (string, bool, error) {
	if sel.ID != "" {
		if !validID(sel.ID) || sel.Name != "" || sel.Identities != nil {
			return "", false, invalid("project")
		}
		id, err := r.lookup(sel.ID, followAlias)
		return id, false, err
	}
	if len(sel.Identities) != 1 || sel.Identities[0].Type != "remote" || !validName(sel.Name) {
		return "", false, invalid("project")
	}
	remote, ok := api.Remote(sel.Identities[0].Value)
	if !ok {
		return "", false, invalid("project.identities")
	}
	id, err := r.remoteID(remote)
	if err != nil || id != "" {
		return id, false, err
	}
	p, err := r.save(api.Project{ProjectInput: api.ProjectInput{Name: sel.Name, Identities: sel.Identities}})
	return p.ID, true, err
}

func (r *request) validate(e api.Entry) error {
	if e.Summary == "" || utf8.RuneCountInString(e.Summary) > 500 {
		return invalid("summary")
	}
	if e.Agent == "" {
		return invalid("agent")
	}
	if e.Source != "reported" && e.Source != "inferred" {
		return invalid("source")
	}
	if e.OccurredAt.IsZero() || e.OccurredAt.Location() != time.UTC {
		return invalid("occurred_at")
	}
	if e.OccurredAt.After(r.now.Add(5 * time.Minute)) {
		p := problem(422, "invalid_time", "Occurrence is more than five minutes in the future")
		p.Field = "occurred_at"
		return p
	}
	if e.Corrects == nil {
		return nil
	}
	var source string
	var corrected *string
	err := r.QueryRow("SELECT entry->>'source',corrected_by FROM history_view WHERE id=?", *e.Corrects).Scan(&source, &corrected)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == sql.ErrNoRows || source == "reported" && e.Source == "inferred" {
		p := problem(422, "invalid_correction", "Target is missing or cannot be corrected by this source")
		p.Field = "corrects"
		return p
	}
	if corrected != nil {
		return problem(409, "already_corrected", "Target already has a correction")
	}
	return nil
}

func (r *request) record() (any, error) {
	var parsed map[string]any
	if err := r.decode(&parsed); err != nil {
		return nil, err
	}
	key, _ := parsed["id"].(string)
	if !validID(key) {
		return nil, invalid("id")
	}
	// Compare the original JSON without retaining credentials from a raw remote.
	canonical, err := json.Marshal(parsed)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(canonical)
	machine := r.machine
	var previous []byte
	var result api.RecordResponse
	var live string
	err = r.QueryRow("SELECT request_hash,live FROM history_view WHERE id=?", key).Scan(&previous, &live)
	switch err {
	case nil:
		if !bytes.Equal(previous, hash[:]) {
			return nil, problem(409, "id_conflict", "Checkpoint id already used with different content")
		}
	case sql.ErrNoRows:
		var body api.RecordRequest
		body.Source = "reported"
		if _, ok := parsed["occurred_at"].(string); !ok {
			return nil, invalid("occurred_at")
		}
		if err = r.decode(&body); err != nil {
			return nil, err
		}
		if body.ID != key {
			return nil, invalid("id")
		}
		switch {
		case body.Status == "":
			if !api.ValidEvent(body.Event) {
				return nil, invalid("event")
			}
		case body.Event != "" || !validStatus(body.Status):
			return nil, invalid("status")
		default:
			// Agents with older instructions, and requests they queued offline, still send a status.
			body.Event = body.Status
		}
		if body.Machine != "" {
			if len(body.Machine) > maxHostname {
				return nil, invalid("machine")
			}
			machine = body.Machine
		}
		if source, ok := parsed["source"]; ok && source == nil {
			return nil, invalid("source")
		}
		selector, ok := parsed["project"].(map[string]any)
		if !ok || body.Project.ID != "" && len(selector) != 1 || body.Project.ID == "" && len(selector) != 2 {
			return nil, invalid("project")
		}
		live, result.ProjectCreated, err = r.destination(body.Project)
		if err != nil {
			return nil, err
		}
		if err = r.validate(body.Entry); err != nil {
			return nil, err
		}
		data, err := json.Marshal(body.Entry)
		if err != nil {
			return nil, err
		}
		_, err = r.Exec(`INSERT INTO checkpoints(id,project,occurred,recorded,machine,corrects,entry,request_hash)
 VALUES(?,?,?,?,?,?,?,?)`, key, live, body.OccurredAt.Format(stamp), r.now.Format(stamp), machine, body.Corrects, string(data), hash[:])
		if err != nil {
			return nil, err
		}
		r.status = 201
	default:
		return nil, err
	}
	rows, err := r.entries("id=?", []any{key}, 1, 0)
	if err != nil {
		return nil, err
	}
	result.Checkpoint = rows[0]
	result.Project, err = r.project(live)
	return result, err
}

func (r *request) entries(where string, args []any, limit, offset int) ([]api.Checkpoint, error) {
	rows, err := r.Query(`SELECT entry,project,machine,recorded,corrected_by FROM history_view WHERE `+where+
		" ORDER BY occurred DESC,recorded DESC,id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []api.Checkpoint{}
	for rows.Next() {
		var cp api.Checkpoint
		var legacy struct{ Status string }
		var entry []byte
		var recorded string
		if err = rows.Scan(&entry, &cp.ProjectID, &cp.Machine, &recorded, &cp.CorrectedBy); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(entry, &cp.Entry); err != nil {
			return nil, err
		}
		if cp.Event == "" {
			if err = json.Unmarshal(entry, &legacy); err != nil {
				return nil, err
			}
			cp.Event = legacy.Status
		}
		cp.RecordedAt, err = time.Parse(stamp, recorded)
		if err != nil {
			return nil, err
		}
		entries = append(entries, cp)
	}
	return entries, rows.Err()
}
