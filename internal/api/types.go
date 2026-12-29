package api

import "time"

type Problem struct {
	Status    int    `json:"status,omitempty"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	Code      string `json:"code"`
	Field     string `json:"field,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
}

func (p *Problem) Error() string { return p.Detail }

type Identity struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type ProjectInput struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Kind        *string    `json:"kind"`
	Tags        []string   `json:"tags"`
	Identities  []Identity `json:"identities"`
}

type Project struct {
	ProjectInput
	ID               string     `json:"id"`
	Slug             string     `json:"slug"`
	Confirmed        bool       `json:"confirmed"`
	Status           *string    `json:"status"`
	StatusAt         *time.Time `json:"status_at"`
	LastCheckpointAt *time.Time `json:"last_checkpoint_at"`
	CreatedAt        time.Time  `json:"created_at"`
}

type Selector struct {
	ID         string     `json:"id,omitempty"`
	Name       string     `json:"name,omitempty"`
	Identities []Identity `json:"identities,omitempty"`
}

type Entry struct {
	ID         string    `json:"id"`
	Status     string    `json:"status"`
	Summary    string    `json:"summary"`
	Source     string    `json:"source"`
	Agent      string    `json:"agent"`
	Session    *string   `json:"session"`
	Branch     *string   `json:"branch"`
	Commit     *string   `json:"commit"`
	Corrects   *string   `json:"corrects"`
	OccurredAt time.Time `json:"occurred_at"`
}

type RecordRequest struct {
	Entry
	Project Selector `json:"project"`
}

type Checkpoint struct {
	Entry
	ProjectID   string    `json:"project_id"`
	CorrectedBy *string   `json:"corrected_by"`
	Machine     string    `json:"machine"`
	RecordedAt  time.Time `json:"recorded_at"`
}

type RecordResponse struct {
	Checkpoint     Checkpoint `json:"checkpoint"`
	Project        Project    `json:"project"`
	ProjectCreated bool       `json:"project_created"`
}

type ReferenceInput struct {
	Type  string `json:"type"`
	URI   string `json:"uri"`
	Label string `json:"label"`
}

type Reference struct {
	ID string `json:"id"`
	ReferenceInput
}

type Details struct {
	Project     Project      `json:"project"`
	References  []Reference  `json:"references"`
	Checkpoints []Checkpoint `json:"checkpoints"`
	MergedFrom  []string     `json:"merged_from"`
}

type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type Stale struct {
	Project Project `json:"project"`
	Reason  string  `json:"reason"`
	Detail  string  `json:"detail"`
}
