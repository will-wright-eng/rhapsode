CREATE TABLE IF NOT EXISTS projects (
 id TEXT PRIMARY KEY,
 slug TEXT UNIQUE NOT NULL,
 live TEXT NOT NULL REFERENCES projects(id),
 confirmed INTEGER NOT NULL,
 created TEXT NOT NULL,
 details TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS by_live ON projects(live);

CREATE TABLE IF NOT EXISTS refs (
 id TEXT PRIMARY KEY,
 project TEXT NOT NULL REFERENCES projects(id),
 type TEXT NOT NULL,
 uri TEXT NOT NULL,
 label TEXT NOT NULL,
 UNIQUE(project,type,uri)
);

CREATE TABLE IF NOT EXISTS checkpoints (
 id TEXT PRIMARY KEY,
 project TEXT NOT NULL REFERENCES projects(id),
 occurred TEXT NOT NULL,
 recorded TEXT NOT NULL,
 machine TEXT NOT NULL,
 corrects TEXT UNIQUE REFERENCES checkpoints(id),
 entry TEXT NOT NULL,
 request_hash BLOB NOT NULL
);
CREATE INDEX IF NOT EXISTS history ON checkpoints(project,occurred,recorded,id);
CREATE INDEX IF NOT EXISTS timeline ON checkpoints(occurred,recorded,id);

CREATE VIEW IF NOT EXISTS history_view AS
 SELECT c.*,p.live, correction.id AS corrected_by
 FROM checkpoints c JOIN projects p ON p.id=c.project
 LEFT JOIN checkpoints correction ON correction.corrects=c.id;
