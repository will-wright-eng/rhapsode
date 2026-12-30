package server_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/will-wright-eng/rhapsode/internal/api"
)

func TestOpenUpgradesOlderLedgers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE projects (
 id TEXT PRIMARY KEY,
 slug TEXT UNIQUE NOT NULL,
 live TEXT NOT NULL REFERENCES projects(id),
 confirmed INTEGER NOT NULL,
 created TEXT NOT NULL,
 details TEXT NOT NULL
);
INSERT INTO projects VALUES('old','old','old',0,'2026-12-01T00:00:00.000000000Z','{"name":"Old"}');
CREATE TABLE refs (
 id TEXT PRIMARY KEY,
 project TEXT NOT NULL REFERENCES projects(id),
 type TEXT NOT NULL,
 uri TEXT NOT NULL,
 label TEXT NOT NULL,
 UNIQUE(project,type,uri)
);
INSERT INTO refs VALUES('ref','old','doc','https://example.org','')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		c := open(t, path)
		c.record(checkpoint("github.com/acme/"+name), 201)
		var old api.Project
		c.call("GET", "projects/old", nil, 200, &old)
	}
}
