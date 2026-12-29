# Rhapsode: component design

Status: draft, nothing built. Checked against one MacBook on 2026-12-28.

Rhapsode is a single-purpose ledger of projects and how they progress, written mainly by agents and shared across machines on a tailnet. It stores references to work, never the work itself.

Every operation, field and command is defined in [CONTRACT.md](CONTRACT.md), which wins if the two disagree.

## Components

| Component | Runs on | Responsibility | Priority |
|---|---|---|---|
| API server | One host (Mac Mini) | Owns the database and the HTTP API | Core |
| CLI (`rhap`) | Every machine | The client for everything: inspect, record, sweep | Core |
| Custom instruction | Each agent | A few lines of text telling an agent to use `rhap` | Core |
| Integration toolkit | Inside the CLI | Automates connecting agents | [Appendix](#appendix-integration-toolkit) |
| Score view | API server | Read-only timeline page | Later |

### Boundaries

- The server and CLI are separate programs that share only the versioned HTTP API.
- The server knows nothing about agents, MCP or local folders.
- The CLI never opens the database. Its only local state is configuration and an offline queue.
- Moving the server means moving its database and changing one URL on each client.
- The core works with any agent that can run a shell command. MCP, hooks and setup are conveniences on top.

## Data model

| Record | Fields |
|---|---|
| Project | id, name, one-line description, kind, tags, confirmed or unconfirmed |
| Checkpoint | id, project, status, summary, machine, agent, source, optional session, branch, commit, correction, time |
| Reference | project, type, URI |
| Machine | name, tailnet node names |

- Checkpoints are append-only. Clients generate the id, so a retried update is recorded once.
- `source` is `reported` (by the agent that did the work) or `inferred` (by a sweep). Current status is the latest reported checkpoint. An inferred one only flags a possible mismatch.
- A project is identified by its normalised git remote, then by its first commit if it has no remote, then by a generated id.
- `kind` is a short list controlled by the owner. Tags are free-form `key:value` pairs that agents may add.

## CLI

| Command | Purpose |
|---|---|
| `rhap find`, `rhap get`, `rhap log`, `rhap stale` | Inspect the ledger; `--json` on all of them |
| `rhap checkpoint` | Record a change, filling in repo, branch and commit; the server adds the machine |
| `rhap sweep` | Report local projects that differ from the ledger (after the proof of concept) |
| `rhap instructions` | Print the custom instruction for pasting into an agent |
| `rhap doctor` | Check the server connection and queue |

`rhap sweep` gathers facts only. An agent running the sweep instructions decides what they mean and records inferred checkpoints.

## Custom instruction

The proof of concept connects agents with text alone, placed in `CLAUDE.md`, `AGENTS.md` or an app's custom instructions:

```text
Projects are tracked in Rhapsode through the `rhap` command.
- When starting work in a project, run `rhap get` to see its status.
- When something ships, pauses, blocks, starts or changes direction, run
  `rhap checkpoint --agent <your name> --status <status> --summary "<one or two sentences>"`.
  Status is one of: active, paused, blocked, shipped, abandoned.
- Do not record routine commits, and never include secrets.
```

This needs an agent with shell access. Chat-only apps need the MCP mode in the appendix.

## Stack

Proposed: **Go for both programs**, chosen on fit rather than on current habits. One repository and one module build two binaries, `rhap` and `rhapsode-server`, with the API types in a shared package.

| Need | Choice |
|---|---|
| CLI | `cobra` |
| HTTP server and client | Standard library `net/http` |
| Tailnet access and caller identity | `tsnet`, server only |
| Database | SQLite through `modernc.org/sqlite`, server only |
| Offline queue | One JSON file per pending update, so the CLI needs no database |
| Score view | `html/template` and SVG, no frontend framework |

### Why Go

- **Tailnet built in.** `tsnet` makes the server its own tailnet device and identifies the calling machine on each request. The server can move hosts and keep its name.
- **Easy to port.** Every dependency is pure Go, so one machine can build for macOS and Linux without a C toolchain.
- **Fast start.** Agents call `rhap` repeatedly, so start-up time matters more than peak speed.
- **Small surface.** The standard library covers HTTP, templates and JSON.

### Alternatives

| Language | Why not |
|---|---|
| Rust | Equally good binaries and stricter types, but slower builds, and no equivalent to `tsnet` as mature |
| TypeScript | Needs a runtime or a large bundled binary on each machine |
| Python | Hardest to install consistently, and slow to start |

## Build order

### Proof of concept

| Step | Done when |
|---|---|
| 1. API contract (drafted) | Every operation has a request, response and error defined |
| 2. API server | History can't be overwritten and a repeated update is recorded once |
| 3. CLI | A checkpoint made offline arrives later with the right machine and commit |
| 4. Custom instruction | Claude Code and Codex, on two machines, each record a correct checkpoint from the text alone |

### Afterwards

| Step | Done when |
|---|---|
| 5. Sweep | A second run with no new work adds nothing |
| 6. Score view | Active, quiet and moved projects are visible at a glance |
| 7. Integration toolkit | See the appendix |

## Out of scope

Tasks, due dates, assignees, file storage and transcripts.

## Open questions

Each has a default, so none blocks a first version except the first two.

### Decide before building

| Question | Default |
|---|---|
| Is Go the right language? | Yes, with Rust second |
| What are the top-level kinds? | app, tool, infrastructure, research, content, experiment |

### Decide during the build

| Question | Default |
|---|---|
| Which statuses exist? | active, paused, blocked, shipped, abandoned |
| Is a monorepo one project or several? | One, unless a subfolder is registered explicitly |
| Are forks and renamed remotes the same project? | Ask; merging keeps both histories |
| Can an agent create a project? | Yes, as unconfirmed until the owner accepts it |
| How is a wrong checkpoint fixed? | A new checkpoint corrects it; nothing is edited |
| Does a late offline update change current status? | Order by when it happened, not when it arrived |
| Is tailnet access enough security? | Yes. `tsnet` identifies the machine and tailnet rules control access, so no separate tokens |
| Can summaries hold sensitive details? | Instructions forbid secrets; the server does not scan for them |
| How is the ledger backed up? | Nightly SQLite snapshot copied to a second machine |

### Needs testing

- Will agents post checkpoints at the right moments from the custom instruction alone? If so, the toolkit can stay small.
- How do cloud agents reach the server: join the tailnet, or rely on a later sweep?
- Who launches the sweep, how often, and with which agent on each machine?

## Appendix: integration toolkit

Not needed for the proof of concept. It replaces pasted instructions with automated setup and adds MCP for apps without shell access.

| Command | Purpose |
|---|---|
| `rhap mcp` | Serve the CLI's operations over stdio MCP |
| `rhap setup` | Detect agents and install integrations |

Extra libraries: the official MCP Go SDK, and `hujson` for editing JSON with comments.

### Setup flow

1. **Detect** agents from their executables, apps and config folders.
2. **Plan** the changes and show them. `--dry-run` stops here.
3. **Apply** after confirmation, backing up each file first.
4. **Verify** by starting `rhap mcp` and making a test read.

Rules:

- Running setup twice changes nothing the second time.
- Existing servers, hooks and instructions are preserved. Rhapsode edits only entries it owns.
- An agent's own command is preferred over editing its files, for example `claude mcp add`.
- `rhap setup --remove` undoes exactly what setup added.
- `rhap setup <agent>` limits it to one agent.

### What gets installed

| Layer | Purpose |
|---|---|
| MCP entry | Gives the agent the tools |
| Standing instruction | Tells the agent when a checkpoint is warranted |
| Session-start hook | Shows the project's current status and a reminder |

### Adapters

Each agent is one adapter implementing `detect`, `plan`, `apply`, `verify` and `remove`. A new agent means a new adapter and no other change.

| Agent | MCP | Instruction | Hook | Found on this MacBook |
|---|---|---|---|---|
| Claude Code | `claude mcp add` | `~/.claude/CLAUDE.md` | `SessionStart` in `~/.claude/settings.json` | Yes |
| Codex | `codex mcp add` | `~/.codex/AGENTS.md` | `SessionStart` in `~/.codex/hooks.json` | Yes |
| Claude Desktop | `claude_desktop_config.json` | MCP server instructions | None assumed | Yes |
| OpenCode | `mcp` key in `~/.config/opencode/opencode.json` | To confirm | To confirm | Config folder only |
| Any other | `rhap mcp`, or the CLI directly | Printed for pasting | None | n/a |

### Constraints

- Claude Desktop's remote connectors are called from Anthropic's cloud, so a tailnet-only server is unreachable that way. A local stdio server is not affected.
- Codex's `Stop` hook fires at the end of a turn, not a session. It must not create checkpoints, or the ledger fills with noise.
- Codex asks the user to trust new hooks. Setup must say so, because it can't finish that step.
- OpenCode V1 and V2 nest MCP servers differently, so its adapter must check the version.

## References

- [Rhapsode API and CLI contract](CONTRACT.md)
- [Claude custom connectors](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp.md)
- [Codex hooks](https://developers.openai.com/codex/hooks)
- [OpenCode MCP servers](https://opencode.ai/docs/mcp-servers)
- [OpenCode V2 MCP servers](https://v2.opencode.ai/docs/mcp-servers)
- [Tailscale `tsnet`](https://pkg.go.dev/tailscale.com/tsnet)
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk)
