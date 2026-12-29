# Rhapsode: API and CLI contract

Status: draft v1, nothing built. The reasoning behind it is in [DESIGN.md](DESIGN.md).

This covers the proof of concept. The sweep, score view, MCP mode and `rhap setup` are not included.

## Conventions

| Topic | Rule |
|---|---|
| Base path | `/v1` |
| Format | JSON in UTF-8, field names in `snake_case` |
| Times | RFC 3339 in UTC, such as `2026-12-28T19:05:11Z` |
| Ids | UUIDv7. Clients generate checkpoint ids; the server generates all others |
| Project in a path | Either the id or the slug |
| Lists | `items` and `next_cursor`, which is null on the last page. `limit` defaults to 50, maximum 200 |
| Compatibility | Within v1, fields may be added but not removed or redefined. Clients ignore fields they don't know |

### Caller identity

The server identifies the calling machine from the tailnet connection and stamps it on each checkpoint. A client can't choose its machine.

In local mode the server listens on loopback only, and takes the machine name from the `Rhapsode-Machine` header instead.

There are no user roles. Any machine the tailnet rules admit can call every operation, so "owner only" below is a convention for agents to follow, not something the server enforces.

## Records

### Project

| Field | Type | Notes |
|---|---|---|
| `id` | id | |
| `slug` | string | Unique, derived from the name, with a number added on a clash |
| `name` | string | 1 to 100 characters |
| `description` | string | Up to 300 characters, may be empty |
| `kind` | string or null | One of the server's kinds. Null until someone sets it |
| `tags` | string[] | `key:value`, lower case. A key may repeat, such as `lang:go` and `lang:sql` |
| `confirmed` | boolean | False when created by a checkpoint |
| `identities` | object[] | `type` (`remote` or `root_commit`) and `value` |
| `status` | string or null | Derived, never set directly |
| `status_at` | time or null | When the current status took effect |
| `last_checkpoint_at` | time or null | Latest checkpoint from any source |
| `created_at` | time | |

### Checkpoint

| Field | Type | Set by | Notes |
|---|---|---|---|
| `id` | id | Client | |
| `project_id` | id | Server | The project it was recorded against |
| `status` | string | Client | `active`, `paused`, `blocked`, `shipped` or `abandoned` |
| `summary` | string | Client | 1 to 500 characters |
| `source` | string | Client | `reported` or `inferred` |
| `agent` | string | Client | Such as `claude-code`, `codex` or `human` |
| `session` | string or null | Client | The agent's own session id, not interpreted |
| `branch`, `commit` | string or null | Client | |
| `corrects` | id or null | Client | An earlier checkpoint this one replaces |
| `corrected_by` | id or null | Server | The checkpoint that replaced this one |
| `occurred_at` | time | Client | When it happened |
| `machine` | string | Server | The machine's friendly name |
| `recorded_at` | time | Server | When the server received it |

Checkpoints can't be edited or deleted. `corrected_by` and `machine` are looked up when read, so filling them in does not change the stored record.

### Reference

| Field | Type | Notes |
|---|---|---|
| `id` | id | |
| `type` | string | `repo`, `doc`, `deployment`, `session` or `other` |
| `uri` | string | Must not contain a username or password |
| `label` | string | Up to 100 characters, may be empty |

### Machine

| Field | Type | Notes |
|---|---|---|
| `id` | id | |
| `name` | string | Friendly name, unique. Starts as the tailnet name |
| `node_names` | string[] | Tailnet names that count as this machine |
| `last_seen_at` | time | |

## Rules

### Current status

A project's status comes from its latest checkpoint that is `reported` and has not been corrected. Latest means the greatest `occurred_at`, then `recorded_at`, then `id`. A late offline update therefore can't replace a newer status.

An `inferred` checkpoint never sets the status. A project with no qualifying checkpoint has a null status.

### Matching a repository to a project

1. Match on `remote`.
2. If nothing matches, match on `root_commit`, but only against projects that have no remote. The new remote is then added to that project.
3. If nothing matches, create an unconfirmed project.

Two repositories with different remotes are never joined automatically, because forks and templates share a first commit.

**Remote values** are normalised to `host/path`. The scheme, credentials, port and `.git` are removed, and the host is lower-cased. The path is lower-cased for `github.com`, `gitlab.com` and `bitbucket.org` only. For example, `git@github.com:Acme/Widget.git` becomes `github.com/acme/widget`. The CLI normalises before sending, so credentials in a remote URL never leave the machine. The server normalises again.

**Root commit** is the earliest commit with no parent, reachable from `HEAD`. It is left out for shallow clones, where it would be wrong.

### Corrections

- A correction may belong to a different project, which fixes a checkpoint recorded in the wrong place.
- A checkpoint can be corrected once. To change it again, correct the correction.
- An `inferred` checkpoint can't correct a `reported` one.

## Errors

Errors use `application/problem+json` with `status`, `title`, `detail` and a stable `code`. Validation errors add `field`.

| HTTP | `code` | Meaning |
|---|---|---|
| 400 | `malformed_request` | Not valid JSON, or an unknown query parameter |
| 403 | `unknown_caller` | The tailnet could not identify the machine |
| 404 | `not_found` | No such record |
| 409 | `id_conflict` | This checkpoint id exists with different content |
| 409 | `already_corrected` | The target already has a correction |
| 409 | `name_taken` | The slug or machine name is in use |
| 409 | `identity_taken` | Another project has this repository |
| 409 | `invalid_merge` | Merging into itself, or into a project already merged away |
| 422 | `invalid_field` | A value breaks a rule in this document |
| 422 | `invalid_time` | `occurred_at` is more than 5 minutes in the future |
| 422 | `invalid_correction` | The target does not exist, or the source rule is broken |
| 500 | `internal` | Server fault, safe to retry |

```json
{
  "status": 422,
  "title": "Invalid field",
  "detail": "summary must be 1 to 500 characters",
  "code": "invalid_field",
  "field": "summary"
}
```

## API operations

| Operation | Purpose |
|---|---|
| `GET /v1/health` | Check the server and who it thinks you are |
| `GET /v1/kinds` | List the top-level kinds |
| `GET /v1/projects` | Search projects |
| `POST /v1/projects` | Create a project explicitly |
| `GET /v1/projects/{project}` | Read one project |
| `PATCH /v1/projects/{project}` | Change its details |
| `POST /v1/projects/{project}/merge` | Fold it into another project |
| `POST /v1/projects/{project}/references` | Add a reference |
| `DELETE /v1/projects/{project}/references/{reference}` | Remove a reference |
| `GET /v1/resolve` | Find the project for a repository |
| `POST /v1/checkpoints` | Record a checkpoint |
| `GET /v1/checkpoints` | Read history, for one project or all |
| `GET /v1/stale` | List projects that need attention |
| `GET /v1/machines` | List machines |
| `PATCH /v1/machines/{machine}` | Rename or combine machines |

Any operation may also return `malformed_request`, `unknown_caller` or `internal`.

### `POST /v1/checkpoints`

The central operation. It finds or creates the project and records the checkpoint in one step, so a checkpoint made offline needs no earlier lookup.

`project` holds either `id`, or `identities` with a `name` to use if the project is new.

```json
{
  "id": "019b66f2-7c1e-7a40-9d52-3f0c8a1be711",
  "project": {
    "identities": [
      {"type": "remote", "value": "github.com/acme/widget"},
      {"type": "root_commit", "value": "4b825dc642cb6eb9a060e54bf8d69288fbee4904"}
    ],
    "name": "widget"
  },
  "status": "shipped",
  "summary": "Released the new import flow. Old importer removed.",
  "source": "reported",
  "agent": "claude-code",
  "session": null,
  "branch": "main",
  "commit": "9fceb02d0ae598e95dc970b74767f19372d61af8",
  "corrects": null,
  "occurred_at": "2026-12-28T19:05:11Z"
}
```

| Response | When |
|---|---|
| `201` | Recorded |
| `200` | This id was already recorded with the same content, so nothing changed |

Both return `checkpoint`, `project` and `project_created`. A checkpoint sent to a merged-away project is recorded against the project it was merged into.

"Same content" compares the request as first received. A retry matches even if the project has since been renamed or merged.

Errors: `not_found` for an unknown project id, `id_conflict`, `already_corrected`, `invalid_field`, `invalid_time`, `invalid_correction`.

### `GET /v1/checkpoints`

Returns checkpoints, newest `occurred_at` first. Without `project`, this is the timeline across everything.

| Parameter | Meaning |
|---|---|
| `project` | Id or slug, including anything merged into it |
| `machine`, `agent`, `source`, `status` | Exact match |
| `since`, `until` | Range of `occurred_at`; `since` is inclusive, `until` exclusive |
| `limit`, `cursor` | Paging |

Errors: `not_found` for an unknown project, `invalid_field`.

### `GET /v1/projects`

Returns projects, most recent `last_checkpoint_at` first. Merged-away projects are left out.

| Parameter | Meaning |
|---|---|
| `q` | Words found in the name, slug, description, tags or remote. All must match |
| `kind`, `status` | Exact match |
| `tag` | Exact match; may repeat, and all must match |
| `machine` | Has at least one checkpoint from this machine |
| `confirmed` | `true` or `false` |
| `limit`, `cursor` | Paging |

Errors: `invalid_field`.

### `POST /v1/projects`

For work with no repository, or to register a project before its first checkpoint. The project starts confirmed.

Request: `name` (required), `description`, `kind`, `tags`, `identities`.

Returns `201` with the project. Errors: `identity_taken`, `invalid_field`.

This is not safe to retry blindly: without `identities`, a retry creates a second project.

### `GET /v1/projects/{project}`

Returns `project`, `references`, the 10 latest `checkpoints`, and `merged_from`, a list of project ids folded into this one.

A merged-away id or slug returns the project it was merged into. Errors: `not_found`.

### `PATCH /v1/projects/{project}`

Changes only the fields sent: `name`, `slug`, `description`, `kind`, `confirmed`, `add_tags`, `remove_tags`, `add_identities`. Renaming does not change the slug.

Returns `200` with the project. Errors: `not_found`, `name_taken`, `identity_taken`, `invalid_field`.

Project details are current values only. Unlike checkpoints, earlier values are not kept.

### `POST /v1/projects/{project}/merge`

Request: `into`, an id or slug. Owner only.

The target gains the source's identities, references and tags. Its own name, description and kind stay. Checkpoints keep their original `project_id` and appear in the target's history, and the target's status is worked out again from both.

Returns `200` with the target. Errors: `not_found`, `invalid_merge`.

### `POST /v1/projects/{project}/references`

Request: `type`, `uri`, `label`. Returns `201` with the reference, or `200` with the existing one if the project already has the same `type` and `uri`.

Errors: `not_found`, `invalid_field`.

### `DELETE /v1/projects/{project}/references/{reference}`

Removes the pointer, never the thing it points to. Returns `204`. Errors: `not_found`.

### `GET /v1/resolve`

Parameters: `remote`, `root_commit`, at least one. Uses the matching rules above but never creates or changes anything.

Returns `200` with the project. Errors: `not_found`, `invalid_field`.

### `GET /v1/stale`

Parameter: `quiet_days`, default 14.

Returns `items`, each with `project`, `reason` and `detail`. It is not paged.

| `reason` | Meaning |
|---|---|
| `quiet` | Status is `active`, with no checkpoint for `quiet_days` |
| `mismatch` | A later inferred checkpoint has a different status |
| `unconfirmed` | Waiting for the owner to accept it |

A project with several reasons appears once per reason. `mismatch` can't occur until the sweep exists. Errors: `invalid_field`.

### `GET /v1/kinds`

Returns `items`, a list of names. Kinds are set in the server's configuration, so agents can't add them. The starting list is `app`, `tool`, `infrastructure`, `research`, `content` and `experiment`.

### `GET /v1/machines`

Returns `items`, a list of machines. It is not paged.

### `PATCH /v1/machines/{machine}`

Request: `name`, `add_node_names`. Owner only. Adding a node name that belongs to another machine moves it, along with its checkpoints. A machine left with no node names is removed.

Returns `200` with the machine. Errors: `not_found`, `name_taken`, `invalid_field`.

### `GET /v1/health`

Returns `version`, `mode` (`tailnet` or `local`), `machine` (the caller's friendly name) and `time`.

## CLI commands

### Shared behaviour

| Topic | Rule |
|---|---|
| `--json` | Prints the API response body unchanged on stdout. Errors print the problem document on stderr |
| Default output | Short text for people, not a stable format |
| Messages | Warnings and progress go to stderr |
| `--server <url>` | Overrides the configured server for one call |
| Prompts | Never, except for commands marked owner only. Those ask in a terminal, and need `--yes` elsewhere |

**Choosing the project.** Commands taking `[project]` use the first that applies:

1. The id or slug given.
2. A link made for this folder, or its nearest linked parent, with `rhap link`.
3. The git repository containing this folder, using the remote `origin`, or the only remote if there is just one.

If none applies, the command exits with code 3 and suggests `rhap add`. A worktree resolves to the same project as its main checkout.

**Choosing the agent.** `--agent`, then the `RHAP_AGENT` variable, then `human` in a terminal, otherwise `unknown`.

| Exit code | Meaning |
|---|---|
| 0 | Success, including a checkpoint queued offline |
| 1 | Unexpected failure |
| 2 | Wrong usage |
| 3 | Not found |
| 4 | Conflict |
| 5 | Server unreachable |
| 6 | Rejected as invalid, or caller not recognised |

### Everyday commands

| Command | Does | API |
|---|---|---|
| `rhap checkpoint [project] --status <s> --summary <text>` | Records a checkpoint | `POST /v1/checkpoints` |
| `rhap get [project]` | Shows status, details, references and recent history | `GET /v1/resolve`, `GET /v1/projects/{project}` |
| `rhap find [words]` | Searches projects | `GET /v1/projects` |
| `rhap log [project]` | Shows history. `--all` covers every project | `GET /v1/checkpoints` |
| `rhap stale` | Lists projects needing attention. `--days <n>` | `GET /v1/stale` |

**`rhap checkpoint` options:** `--agent`, `--session`, `--corrects <id>`, `--at <time>` and `--inferred`. The CLI fills in the id, time, branch, commit and repository. When `[project]` is a slug, it is looked up first, so that form can't be queued offline.

**`rhap find` options:** `--kind`, `--status`, `--tag` (may repeat), `--machine`, `--unconfirmed`, `--limit`.

**`rhap log` options:** `--machine`, `--agent`, `--source`, `--status`, `--since`, `--until`, `--limit`. Times accept a date or an age such as `30d`.

### Managing projects

| Command | Does | API |
|---|---|---|
| `rhap add <name>` | Creates a project and links this folder to it. `--no-link` skips the link | `POST /v1/projects` |
| `rhap edit [project]` | Changes details: `--name`, `--slug`, `--description`, `--kind`, `--tag`, `--untag` | `PATCH /v1/projects/{project}` |
| `rhap confirm [project]` | Accepts a project. Owner only | `PATCH /v1/projects/{project}` |
| `rhap merge <project> --into <project>` | Folds one into another. Owner only | `POST /v1/projects/{project}/merge` |
| `rhap ref add [project] --type <t> --uri <u>` | Adds a reference. `--label` | `POST /v1/projects/{project}/references` |
| `rhap ref rm [project] --id <id>` | Removes a reference | `DELETE /v1/projects/{project}/references/{reference}` |
| `rhap link <project>` | Ties this folder to a project, on this machine only | `GET /v1/projects/{project}` |
| `rhap unlink` | Removes that tie | None |
| `rhap kinds` | Lists the kinds | `GET /v1/kinds` |

`rhap add` includes the repository's identities when run inside one. Links are kept in the CLI's configuration, so no file is added to the project folder.

### Machine and client

| Command | Does | API |
|---|---|---|
| `rhap machine list` | Lists machines | `GET /v1/machines` |
| `rhap machine edit <machine>` | `--name`, `--add-node <name>`. Owner only | `PATCH /v1/machines/{machine}` |
| `rhap config set server <url>` | Sets the server address | None |
| `rhap config show` | Shows configuration and file locations | None |
| `rhap queue list` | Shows waiting and rejected checkpoints | None |
| `rhap queue flush` | Sends waiting checkpoints now | `POST /v1/checkpoints` |
| `rhap queue drop <id>` | Discards one that never reached the server. Owner only | None |
| `rhap doctor` | Checks the connection, machine identity, clock, queue and project match | `GET /v1/health`, `GET /v1/resolve` |
| `rhap instructions` | Prints the custom instruction | None |
| `rhap version` | Prints the CLI version | None |

### Offline queue

- Only checkpoints are queued. Other commands exit with code 5 when the server is unreachable.
- A checkpoint is written to the queue before it is sent, and removed once the server confirms it. A crash can't lose it, and its id prevents a duplicate.
- Any later `rhap` command that reaches the server first sends what is waiting, oldest first, for up to 2 seconds.
- A timeout, connection failure or `internal` error leaves the item waiting.
- Any other error moves it to rejected, where it stays until you drop it. `rhap doctor` and every checkpoint warn while rejected items exist.

Nothing runs in the background, so a queued checkpoint waits until `rhap` is next used on that machine.

## Acceptance checks

| # | Check |
|---|---|
| 1 | Sending the same checkpoint twice returns `201` then `200`, and history has one entry |
| 2 | Reusing its id with a different summary returns `id_conflict` |
| 3 | A checkpoint from yesterday arriving today does not replace today's status |
| 4 | Correcting the latest checkpoint changes the status and keeps both in history |
| 5 | An inferred `shipped` leaves an `active` project active, and lists it as `mismatch` |
| 6 | The same repository on two machines, over SSH and HTTPS, gives one project |
| 7 | A fork with a different remote gives a second project |
| 8 | A remote URL containing a token is never sent or stored with it |
| 9 | A checkpoint made offline keeps its original time, machine and commit when it arrives |
| 10 | After a merge, both old slugs open the same project with the full history |
| 11 | No API operation can edit or delete a checkpoint |

## Open questions

| Question | Assumed here |
|---|---|
| Are the six kinds right? | Yes, and they can change in configuration |
| Are the five statuses enough? | Yes. Changing direction is an `active` checkpoint with a summary |
| How is a secret removed from a summary? | Not through the API. It needs a manual redaction on the server, still to be designed |
| Should project edits keep history? | No, only checkpoints do |
| Can a merge be undone? | Not in v1, though original project ids are kept |

## References

- [Rhapsode design](DESIGN.md)
- [RFC 9457: Problem Details for HTTP APIs](https://www.rfc-editor.org/rfc/rfc9457)
- [RFC 9562: UUIDs, including version 7](https://www.rfc-editor.org/rfc/rfc9562)
- [RFC 3339: Timestamps](https://www.rfc-editor.org/rfc/rfc3339)
- [Tailscale `tsnet`](https://pkg.go.dev/tailscale.com/tsnet)
