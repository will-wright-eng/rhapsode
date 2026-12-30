# Rhapsode: API and CLI contract

Status: v1 for the single-machine proof of concept, verified with Claude Code and Codex. The reasoning behind it is in [DESIGN.md](DESIGN.md).

This covers the single-machine proof of concept, manual sweeps and the score view. Shared access, machine administration, permissions, recovery, MCP and setup are deferred.

## Conventions

| Topic | Rule |
|---|---|
| Base path | `/v1` |
| Format | JSON in UTF-8, field names in `snake_case` |
| Times | RFC 3339 in UTC, such as `2026-12-28T19:05:11Z` |
| Ids | UUIDv7. Clients generate checkpoint ids; the server generates all others |
| Project in a path | Either the id or the slug. A UUID is always an id |
| Paged lists | `items` and `next_cursor`, which is null on the last page. `limit` defaults to 50, maximum 200 |
| Compatibility | Within v1, fields may be added but not removed or redefined. Clients ignore fields they don't know |

Only project search and checkpoint history are paged. Pass `next_cursor` back as `cursor` with the same filters. Order ties by descending id and put null times last. Reject invalid cursors or limits outside 1–200 with `invalid_field`. Other lists are arrays or the stated `items` response. Successful reads return `200`.

### Caller identity

The server listens on `127.0.0.1:7337` by default and accepts only loopback bindings. It stamps the local hostname on each checkpoint at first receipt. This is a label. There is no machine header, authentication or permission check. “Owner only” marks commands agents should leave to the owner.

Web pages are not trusted callers. Every request must name `localhost` or a loopback IP in `Host`, which defeats DNS rebinding. Writes that a browser marks as cross-origin through `Sec-Fetch-Site` or `Origin` are refused. Callers that send neither header are unaffected.

## Records

### Project

| Field | Type | Notes |
|---|---|---|
| `id` | id | |
| `slug` | string | Unique. Lower-case the name, replace runs outside `[a-z0-9]` with a hyphen and trim edge hyphens. Use `project` if empty or UUID-shaped. Append `-2`, `-3`, … on clashes. Explicit slugs must already have this form |
| `name` | string | 1 to 100 characters |
| `description` | string | Up to 300 characters, may be empty |
| `kind` | string or null | One of the server's kinds. Null until someone sets it |
| `tags` | string[] | `key:value`, lower case. A key may repeat, such as `lang:go` and `lang:sql` |
| `confirmed` | boolean | False when created by a checkpoint |
| `identities` | object[] | Each has `type` equal to `remote` and a normalised `value` |
| `status` | string or null | Derived, never set directly |
| `status_at` | time or null | When the current status took effect |
| `last_checkpoint_at` | time or null | Greatest occurred_at from any source, including corrected entries |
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
| `machine` | string | Server | Local hostname at first receipt |
| `recorded_at` | time | Server | When the server received it |

Checkpoints can't be edited or deleted. `corrected_by` is derived when read. Optional session, branch, commit and correction fields default to null. The source defaults to `reported`.

### Reference

| Field | Type | Notes |
|---|---|---|
| `id` | id | |
| `type` | string | `repo`, `doc`, `deployment`, `session` or `other` |
| `uri` | string | Must not contain a username or password |
| `label` | string | Up to 100 characters, may be empty |

## Rules

### Current status

A project's status comes from its latest checkpoint that is `reported` and has not been corrected. Latest means the greatest `occurred_at`, then `recorded_at`, then `id`. A late offline update therefore can't replace a newer status.

An `inferred` checkpoint never sets the status. A project with no qualifying checkpoint has a null status.

### Matching a repository to a project

The only automatic match is an exact normalised Git remote. Never match by name, description, folder or commit. One remote belongs to at most one live project. A project can have several remotes after a merge or explicit edit.

- A checkpoint with an unknown remote creates an unconfirmed project. A read returns `not_found`.
- Forks and renamed remotes start separately unless someone attaches the new remote to the existing project or merges the projects.
- Without a usable remote, supply a project id. The CLI can get it from a local link or an explicit argument.

**Remote values** are normalised to `host/path`. The scheme, credentials, port and `.git` are removed, and the host is lower-cased. The path is lower-cased for `github.com`, `gitlab.com` and `bitbucket.org` only. For example, `git@github.com:Acme/Widget.git` becomes `github.com/acme/widget`. The CLI normalises before sending, so credentials in a remote URL never leave the machine. The server normalises again.

Use the fetch URL of `origin`, or of the sole remote if there is no `origin`. Treat ambiguous, local filesystem and unparseable remotes as unavailable. Strip query strings and fragments before queuing or sending. Accept canonical `host/path`, SSH shorthand and Git, SSH or HTTP(S) URLs. Never include raw URLs in diagnostics.

### Corrections

- A correction is a new checkpoint with its own occurrence time. Recompute status for both affected projects.
- A correction may belong to a different project, which fixes a checkpoint recorded in the wrong place.
- A checkpoint can be corrected once. To change it again, correct the correction.
- An `inferred` checkpoint can't correct a `reported` one.

## Errors

Errors use `application/problem+json` with `status`, `title`, `detail` and a stable `code`. Validation errors add `field`.

| HTTP | `code` | Meaning |
|---|---|---|
| 400 | `malformed_request` | Not valid JSON, or an unknown query parameter |
| 403 | `forbidden` | The `Host` is not loopback, or a browser sent a cross-origin write |
| 404 | `not_found` | No such record |
| 409 | `id_conflict` | This checkpoint id exists with different content |
| 409 | `already_corrected` | The target already has a correction |
| 409 | `name_taken` | The slug is in use |
| 409 | `identity_taken` | Another project has this repository |
| 409 | `invalid_merge` | Merging into itself or using a retired source or target |
| 409 | `project_merged` | Other write through a retired id or slug. The problem includes the live `project_id` |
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
| `GET /v1/health` | Check server health and hostname |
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

Any operation may also return `malformed_request`, `forbidden` or `internal`. Project edits and reference writes may return `project_merged`.

### `POST /v1/checkpoints`

The central operation. It finds or creates the project and records the checkpoint in one step, so a checkpoint made offline needs no earlier lookup.

`project` holds either `id` alone, or `identities` containing one remote with a `name` to use if the project is new.

```json
{
  "id": "019b66f2-7c1e-7a40-9d52-3f0c8a1be711",
  "project": {
    "identities": [
      {"type": "remote", "value": "github.com/acme/widget"}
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

Both return `checkpoint`, `project` and `project_created`. Only a newly created project sets `project_created` to true. A checkpoint sent to a merged-away project is recorded against the project it was merged into.

Compare the parsed request with the original before resolving the project or checking correction state. Ignore JSON formatting and object key order. A changed field gives `id_conflict`. A replay returns the original checkpoint with its current correction link, the current live project and `project_created: false`, even after a rename or merge.

Check the id, resolve or create the project, validate the correction and insert the checkpoint in one transaction. A failed write leaves no project behind. Concurrent retries record one checkpoint and only one correction per target can succeed.

Errors: `not_found` for an unknown project id, `id_conflict`, `already_corrected`, `invalid_field`, `invalid_time`, `invalid_correction`.

### `GET /v1/checkpoints`

Returns checkpoints, newest first by the same three fields used for current status, including corrected entries. Without `project`, this is the timeline across everything.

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
| `q` | Split on whitespace. Each word must be a case-insensitive substring of the name, slug, description, a tag or a remote |
| `kind`, `status` | Exact match |
| `tag` | Exact match; may repeat, and all must match |
| `machine` | Has at least one checkpoint from this machine |
| `confirmed` | `true` or `false` |
| `limit`, `cursor` | Paging |

Errors: `invalid_field`.

### `POST /v1/projects`

For work with no repository, or to register a project before its first checkpoint. The project starts confirmed.

Request: `name` (required), `description`, `kind`, `tags`, `identities`.

Omitted description, kind, tags and identities default to empty text, null and two empty arrays respectively. Tags and identities are sets.

Returns `201` with the project. Errors: `identity_taken`, `invalid_field`.

This is not safe to retry blindly: without `identities`, a retry creates a second project.

### `GET /v1/projects/{project}`

Returns `project`, `references`, the 10 latest `checkpoints`, and `merged_from`, a list of project ids folded into this one.

A merged-away id or slug returns the project it was merged into. Errors: `not_found`.

### `PATCH /v1/projects/{project}`

Changes only the fields sent: `name`, `slug`, `description`, `kind`, `confirmed`, `add_tags`, `remove_tags`, `add_identities`. Renaming does not change the slug. Null clears the kind. Apply tag removals before additions. Only the owner should set `confirmed`. Project edits keep no history.

Returns `200` with the project. Errors: `not_found`, `name_taken`, `identity_taken`, `invalid_field`.

### `POST /v1/projects/{project}/merge`

Request: `into`, an id or slug. Owner only.

Keep the target’s name, slug, description, kind and confirmation. Combine references, tags and remotes. For duplicate references by type and URI, keep the target copy. Checkpoints keep their original `project_id` and appear in the target's history, and the target's status is worked out again from both.

Merge atomically and permanently. Reserve retired slugs. Reads and new checkpoints follow the entire merge chain to the live target. Include all retired ids in `merged_from`. Reject edits and reference writes through retired aliases with `project_merged`. Reject merges involving a retired project with `invalid_merge`.

Returns `200` with the target. Errors: `not_found`, `invalid_merge`.

### `POST /v1/projects/{project}/references`

Request: `type`, `uri`, optional `label` (default empty). Returns `201` with the reference, or `200` with the existing one if the project already has the same `type` and `uri`.

Errors: `not_found`, `invalid_field`.

### `DELETE /v1/projects/{project}/references/{reference}`

Removes the pointer, never the thing it points to. Returns `204`. Errors: `not_found`.

### `GET /v1/resolve`

Required parameter: `remote`. Uses the matching rules above but never creates or changes anything.

Returns `200` with the project. Errors: `not_found`, `invalid_field`.

### `GET /v1/stale`

Parameter: `quiet_days`, a positive integer, default 14. Measure days as 24 hours from server time. Each detail is a short explanation for display.

Returns `items`, each with `project`, `reason` and `detail`. It is not paged.

| `reason` | Meaning |
|---|---|
| `quiet` | Status is `active`, with no checkpoint for `quiet_days` |
| `mismatch` | The latest uncorrected inference follows the current report and disagrees with it, using the status ordering. Requires a current report |
| `unconfirmed` | Waiting for the owner to accept it |

A project with several reasons appears once per reason. An agent can supply an inference with `--inferred`. Errors: `invalid_field`.

### `GET /v1/kinds`

Returns `items`, a list of names. Kinds are set in the server's configuration, so agents can't add them. The starting list is `app`, `tool`, `infrastructure`, `research`, `content` and `experiment`.

### `GET /v1/health`

Returns `version`, `mode` (`local`), `machine` (local hostname) and `time`.

## Score view

`GET /` returns a read-only HTML page covering a recent time range. It sits outside `/v1`, and its markup is not a stable interface. It takes no query parameters and loads nothing external.

A `range` cookie selects the time range. The page's range menu sets it, so each browser remembers its own choice for a year.

| `range` | Period |
|---|---|
| `day` | 24 hours |
| `week` | 7 days |
| `month` | 30 days, the default when the cookie is missing or unknown |
| `quarter` | 84 days |
| `year` | 365 days |

The range changes only the timeline and the listed checkpoints. The grouping rules below keep their 14-day limits.

One inline script, allowed by its hash in the content security policy, polls `GET /` every 5 seconds while the page is visible and swaps in changes. Output is identical within a minute unless the ledger changes. The script also filters projects, shows marker details and opens history from a marker. Without scripts, the page is a complete static view.

Each live project appears in exactly one group, using the first rule that applies:

| Group | Rule |
|---|---|
| Moved | The reported status last changed less than 14 days ago. A first reported status counts as a change |
| Quiet | The same rule as `quiet` in `GET /v1/stale`, with 14 days |
| Active | Any other project whose status is `active` |
| At rest | Everything else, including projects without a status |

Changes compare consecutive uncorrected reported checkpoints, so repeating a status is not a move and correcting a mistaken one removes it. Inferred checkpoints are drawn with a hollow marker and never move a project. Each project expands to list its uncorrected checkpoints from the period.

## CLI commands

### Shared behaviour

| Topic | Rule |
|---|---|
| `--json` | Print the final API response on stdout, empty for 204. A queued checkpoint prints `{"queued":true,"id":"…"}`. Print errors as problem documents on stderr |
| Default output | Short text for people, not a stable format |
| Messages | Warnings and progress go to stderr |
| `--server <url>` | Override the configured loopback URL for one call. Default `http://127.0.0.1:7337` |
| Prompts | Never, except for commands marked owner only. Those ask in a terminal, and need `--yes` elsewhere |

Map HTTP 400 and 422 to exit 6, 404 to 3, 409 to 4 and 500 to 1, except for queued writes. Local errors use the same problem shape with status omitted and codes `usage`, `project_required`, `unreachable` or `internal`.

**Choosing the project.** Commands taking `[project]` use the first that applies:

1. The id or slug given.
2. A local link to a project id for this repository root or, outside Git, this folder or its nearest linked parent. Never inherit a link from outside the repository.
3. The repository's normalised remote. For a checkpoint send the remote directly, using the last path component as the proposed name (truncate to 100 characters). For reads use `resolve`.

If none applies, exit 3 with CLI problem code `project_required` and suggest `rhap add`. An unknown remote on a read exits 3 with `not_found`, but the first checkpoint can create its project. Use the main checkout's root for links across worktrees. No subfolder projects within a repository.

**Choosing the agent.** `--agent`, then the `RHAP_AGENT` variable, then the agent whose environment is present, then `human` in a terminal, otherwise `unknown`. `CLAUDECODE` means `claude-code` and `CODEX_THREAD_ID` means `codex`. If both are present, one agent launched the other, so the result is `unknown` without an explicit name.

**Choosing the session.** `--session`, then `CLAUDE_CODE_SESSION_ID` when the chosen agent is `claude-code` or `CODEX_THREAD_ID` when it is `codex`, otherwise null.

| Exit code | Meaning |
|---|---|
| 0 | Success, including a checkpoint queued offline |
| 1 | Unexpected failure |
| 2 | Wrong usage |
| 3 | Not found |
| 4 | Conflict |
| 5 | Server unreachable |
| 6 | Rejected as invalid |

### Everyday commands

| Command | Does | API |
|---|---|---|
| `rhap checkpoint [project] --status <s> --summary <text>` | Records a checkpoint | `POST /v1/checkpoints` |
| `rhap get [project]` | Shows status, details, references and recent history | `GET /v1/resolve`, `GET /v1/projects/{project}` |
| `rhap find [words]` | Searches projects | `GET /v1/projects` |
| `rhap log [project]` | Shows history. `--all` covers every project | `GET /v1/checkpoints` |
| `rhap stale` | Lists projects needing attention. `--days <n>` | `GET /v1/stale` |

**`rhap checkpoint` options:** `--agent`, `--session`, `--corrects <id>`, `--at <time>` and `--inferred`. The CLI fills in the id, time, branch, commit and repository. Use the current checkout’s branch and HEAD commit when available, otherwise null for each missing value. Resolve a slug to an id before enqueueing. If lookup fails offline, exit 5 without queuing. An id or link needs no lookup.

**`rhap find` options:** `--kind`, `--status`, `--tag` (may repeat), `--machine`, `--unconfirmed`, `--limit`, `--cursor`.

**`rhap log` options:** `--machine`, `--agent`, `--source`, `--status`, `--since`, `--until`, `--limit`, `--cursor`. Times accept UTC timestamps, dates at midnight UTC or ages such as `30d` before now. Each find or log call returns one page.

### Manual sweep

`rhap sweep [paths...] [--linked] [--json]` compares local Git HEADs with project history. With no paths or flags it checks the current checkout. Each path selects one checkout, including from a subdirectory. `--linked` includes all linked Git roots. To combine those with the current directory use `rhap sweep . --linked`.

Matching uses the main checkout's link first, then the normalized remote. Each worktree supplies its own branch and HEAD. Skip non-Git folders, unborn branches and repositories with neither a link nor a usable remote. A missing directory in the link list produces a warning. There is no recursive scan.

JSON returns `items`. Each item has a local `path`, nullable `branch`, HEAD `commit`, nullable reported `status`, nullable `last_commit` and a `reason`. Matched projects also have `project_id` and `slug`.

| Reason | Meaning |
|---|---|
| `unrecorded_commit` | No uncorrected checkpoint for this project contains this HEAD. Both sources count, across all pages and merged projects. Show each project and commit pair once. `last_commit` is the newest uncorrected checkpoint commit, if any. |
| `unknown_remote` | The normalized remote has no project. |
| `missing_project` | The linked ID was not found on this server. |

A sweep creates no projects or checkpoints. The usual queue flush runs before the first lookup. If delivery stalls, the sweep exits 5 to avoid suggesting duplicate inferences. An unchanged finding stays visible until recorded. After a reported or inferred checkpoint captures that HEAD, subsequent sweeps omit it. Uncommitted changes and branch renames alone do not count as new work.

### Managing projects

| Command | Does | API |
|---|---|---|
| `rhap add <name>` | Creates a project and links this folder to it. `--no-link` skips the link | `POST /v1/projects` |
| `rhap edit [project]` | Changes details: `--name`, `--slug`, `--description`, `--kind`, `--tag`, `--untag`, `--add-remote <url>` (normalised locally) | `PATCH /v1/projects/{project}` |
| `rhap confirm [project]` | Accepts a project. Owner only | `PATCH /v1/projects/{project}` |
| `rhap merge <project> --into <project>` | Folds one into another. Owner only | `POST /v1/projects/{project}/merge` |
| `rhap ref add [project] --type <t> --uri <u>` | Adds a reference. `--label` | `POST /v1/projects/{project}/references` |
| `rhap ref rm [project] --id <id>` | Removes a reference | `DELETE /v1/projects/{project}/references/{reference}` |
| `rhap link <project>` | Ties this folder to a project, on this machine only | `GET /v1/projects/{project}` |
| `rhap unlink` | Removes that tie | None |
| `rhap kinds` | Lists the kinds | `GET /v1/kinds` |

`rhap add` includes the selected remote when available and otherwise creates a confirmed project without identities. Inside Git, add, link and unlink always act on the repository root. After publishing a linked repository, use `rhap edit --add-remote <url>` to make it discoverable from other checkouts. Links are kept in the CLI's configuration, so no file is added to the project folder.

### Client

| Command | Does | API |
|---|---|---|
| `rhap config set server <url>` | Sets the server address | None |
| `rhap config show` | Shows configuration and file locations | None |
| `rhap queue list` | Shows waiting and rejected checkpoints | None |
| `rhap queue flush` | Sends waiting checkpoints now | `POST /v1/checkpoints` |
| `rhap queue drop <id>` | Discards one that never reached the server. Owner only | None |
| `rhap doctor` | Checks the connection, local hostname, clock, queue and project match | `GET /v1/health`, `GET /v1/resolve` |
| `rhap context` | Prints status, recent history and unrecorded commits for a session hook | `GET /v1/resolve`, `GET /v1/projects/{project}` |
| `rhap instructions [sweep]` | Prints the everyday or sweep instruction | None |
| `rhap version` | Prints the CLI version | None |

For local commands, `--json` prints an object with the requested values, `items` for a list and `{}` for a successful change with no output. Doctor reports health, queue counts and project match. If the server is unavailable it still prints the report on stdout, with null for whatever needs the server, prints the problem on stderr and exits 5 when unreachable. Instructions and version use `instructions` and `version` respectively.

### Session context

`rhap context` prints the current project's name, slug, status and three latest uncorrected checkpoints as plain statements, one line per checkpoint. A session-start hook adds this text to the agent's context.

If HEAD has commits that aren't reachable from the newest uncorrected checkpoint commit among the 10 latest, a final line gives their number. Both sources count. The line is left out when that commit isn't in the local repository.

For a repository whose remote has no project, it prints one line saying so. It never creates the project. While queued checkpoints can't be delivered, it leaves out both this line and the commit count, because the queue may already cover them.

It runs in every folder an agent opens, so a folder without a remote or link, a missing linked project, an unavailable server or any other lookup failure prints nothing and exits 0. With `--json` it prints `{"context":"…"}`, empty in those cases. Use `rhap doctor` to find the cause. Like other reads, it first tries to deliver queued checkpoints.

### Offline queue

- Only checkpoints are queued. Other commands requiring the server exit with code 5 when the server is unreachable.
- Before sending, atomically save the original request and server URL in one file per checkpoint. If saving fails, exit 1. Remove it only after a 201 or 200. Never regenerate the id, time, Git metadata or project selector on retry.
- Use one sender at a time. Once per command that contacts the server, flush waiting entries for that URL only, oldest first, for up to 2 seconds. Explicit `queue flush` has no two-second budget. List entries for all URLs with their id, URL, state and any rejection problem.
- A timeout, connection failure or `internal` error leaves the item waiting and stops the flush. A newly saved checkpoint still waiting returns exit 0. Explicit flush exits 5 if delivery is unavailable.
- Any other error moves it to rejected, where it stays until you drop it. Continue with later items. Return the corresponding error for a rejected foreground checkpoint. Explicit flush exits 6 for new rejections if no items remain waiting for that URL. `rhap doctor` and every checkpoint warn while rejected items exist.

Nothing runs in the background, so a queued checkpoint waits until `rhap` is next used on that machine.

## Acceptance checks

| # | Check |
|---|---|
| 1 | Sending the same checkpoint twice returns `201` then `200`, and history has one entry |
| 2 | Reusing its id with a different summary returns `id_conflict` |
| 3 | A checkpoint from yesterday arriving today does not replace today's status |
| 4 | Correcting the latest checkpoint changes the status and keeps both in history |
| 5 | An inferred `shipped` leaves an `active` project active, and lists it as `mismatch` |
| 6 | Two local checkouts of the same remote over SSH and HTTPS give one project |
| 7 | A fork with a different remote gives a second project |
| 8 | A remote URL containing a token is never sent or stored with it |
| 9 | With the server stopped, a checkpoint returns queued JSON and exit 0. On the next server call after restart it arrives once with the original time and commit and the local hostname |
| 10 | After a merge, both old slugs open the same project with the full history |
| 11 | No API operation can edit or delete a checkpoint |
| 12 | In a repository without a remote or link, `rhap get` exits 3 without creating a project. After `rhap add`, a checkpoint from a subfolder uses the linked id |
| 13 | After A merges into B and B into C, a checkpoint to A lands on C. A direct edit to A returns `project_merged` |
| 14 | Replaying a checkpoint after a merge returns 200 and the live project, without creating a second history entry |
| 15 | A call with a different server URL leaves the original queue untouched |
| 16 | The server refuses a non-loopback bind |
| 17 | A request with a foreign `Host`, or a cross-origin browser write, returns `forbidden` and records nothing |
| 18 | With the server stopped, `rhap doctor` reports queue counts and exits 5 |
| 19 | A project appears in one score view group, and text from checkpoints is escaped. The content security policy allows only the page's own script |
| 20 | `rhap context` prints nothing and exits 0 for a folder without a remote or link, or a stopped server |
| 21 | `rhap context` reports an untracked remote without creating a project, and counts commits since the latest checkpoint |

## References

- [Rhapsode design](DESIGN.md)
- [RFC 9457: Problem Details for HTTP APIs](https://www.rfc-editor.org/rfc/rfc9457)
- [RFC 9562: UUIDs, including version 7](https://www.rfc-editor.org/rfc/rfc9562)
- [RFC 3339: Timestamps](https://www.rfc-editor.org/rfc/rfc3339)
