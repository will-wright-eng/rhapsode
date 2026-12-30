# Rhapsode: component design

> **Historical record.** This is the original design for the proof of concept, kept as it stood on 2026-12-29 and no longer updated. The code and tests define current behaviour, and later decisions are in [`docs/adr/`](adr).

Status: Single-machine proof of concept, manual sweep and score view complete. Agent integration is installed, and both agents pass the live handoff with Codex in its default sandbox plus the shipped rule. The session-start hook is confirmed in a live Claude Code session and has yet to be confirmed in Codex. The integration toolkit is deferred. The agent handoff was verified with Claude Code 2.1.358 and Codex CLI 0.180.0 on one MacBook on 2026-12-28.

Rhapsode is a single-purpose ledger of projects and how they progress, written mainly by agents. The proof of concept runs on one machine. Sharing across machines comes later. It stores references to work, never the work itself.

Every proof-of-concept operation, field and command was defined in an API and CLI contract, since retired. To read it, run `git show 1505a2e:docs/CONTRACT.md`.

## Components

| Component | Runs on | Responsibility | Priority |
|---|---|---|---|
| API server | Same machine, loopback only | Owns the database and the HTTP API | Core |
| CLI (`rhap`) | Same machine | Inspect and record work | Core |
| Custom instruction | Each agent | A few lines of text telling an agent to use `rhap` | Core |
| Session hook, sandbox rule and sweep skill | Each agent | Show status at session start, let `rhap` run in Codex's sandbox and package the manual review | Core |
| Integration toolkit | Inside the CLI | Automates connecting agents | [Appendix](#appendix-integration-toolkit-and-deferred-features) |
| Score view | API server | Read-only timeline page | Core |

### Boundaries

- The server and CLI are separate programs that share only the versioned HTTP API.
- The server treats agent names as labels. It knows nothing about agent integrations or local folders.
- The CLI never opens the database. Its only local state is configuration and an offline queue.
- The server listens on loopback only. The CLI can queue checkpoints while the server is stopped.
- The core works with any agent that can run a shell command. MCP, hooks and setup are conveniences on top.

## Data model

| Record | Fields |
|---|---|
| Project | id, slug, name, one-line description, kind, tags, Git remotes, confirmation and derived status |
| Checkpoint | id, project, status, summary, machine, agent, source, optional session, branch, commit, correction, time |
| Reference | id, project, type, URI, label |

- Checkpoints are append-only. Clients generate the id, so a retried update is recorded once.
- `source` is `reported` (by the agent that did the work) or `inferred` (from observed evidence, including a manual sweep). Current status is the latest uncorrected reported checkpoint. An inferred one only flags a possible mismatch.
- A normalised Git remote is the only automatic match. One repository maps to one project. Without a remote, use an explicit project or link the repository root or a non-Git folder. Owners can attach a remote later.
- A checkpoint from an unfamiliar remote creates an unconfirmed project. Different remotes stay separate until explicitly joined. Merges are permanent. Old ids and slugs still work for reads and checkpoints.
- Kinds start with `app`, `tool`, `infrastructure`, `research`, `content` and `experiment`. The owner configures the list. Agents may add free-form `key:value` tags.

## CLI

| Command | Purpose |
|---|---|
| `rhap find`, `rhap get`, `rhap log`, `rhap stale` | Inspect the ledger; `--json` on all of them |
| `rhap checkpoint` | Record a change, filling in repo, branch and commit; the server stamps the local hostname |
| `rhap sweep` | Report Git HEADs missing from project history |
| `rhap context` | Print status, recent checkpoints and unrecorded commits for a session hook, or that the repository is untracked |
| `rhap instructions` | Print the everyday instruction or use `rhap instructions sweep` for a manual review |
| `rhap doctor` | Check the server connection and queue |

`rhap sweep` gathers facts only. The owner selects the paths or linked repositories and launches the review. An agent running the sweep instructions decides whether a change warrants an inferred checkpoint. History records which commits have already been covered, so repeated sweeps need no separate local state.

## Agent integration

Agents use the CLI. Both Claude Code and Codex have a shell, so MCP would add a second interface to the same operations. Each need uses the lightest mechanism that meets it:

| Need | Mechanism | Why |
|---|---|---|
| Know when to record a checkpoint | Custom instruction | It is a judgement the agent makes in any session |
| See status when a session starts | `SessionStart` hook running `rhap context` | It should happen every time without the agent deciding |
| Reach the server from Codex | Codex `prefix_rule` | The sandbox blocks loopback and the offline queue |
| Run `rhap` in Claude Code without prompts | `permissions.allow` entries | Stricter permission modes ask before each command |
| Review a sweep | `rhapsode-sweep` skill | It is an occasional procedure, so it stays out of context until needed |

The files live in [`agents/`](../agents) and are installed with `make integrations`, as described in the [readme](../readme.md#connect-an-agent). The script edits only entries it owns, can be repeated safely and backs up each file it changes.

- **No checkpoints from hooks.** Stop hooks fire each turn, and only the agent knows whether something changed.
- **The hook states facts.** It prints a short note without directions. Checkpoint text comes from other agents, so it is context, never an instruction to follow.
- **The hook is optional.** It stays silent when it can't help, and the custom instruction still tells the agent to run `rhap get`.
- **The rule is narrow.** It lets everyday commands run outside the Codex sandbox. Owner-only commands and project edits still need approval. Opening network access and the queue folder for the whole sandbox would expose more.
- **The Claude Code permissions match the rule.** They add only `rhap instructions`, which the sweep skill needs. Owner-only commands and project edits still ask.
- **The skill holds no procedure.** It runs `rhap instructions sweep`, so the text always matches the installed CLI.

### Custom instruction

This text goes in `CLAUDE.md`, `AGENTS.md` or an app's custom instructions:

```text
Projects are tracked in Rhapsode through the `rhap` command.
- When starting work in a project, run `rhap get --json` to see its status,
  unless a "Rhapsode project ledger" note already shows it.
  On `not_found` for a new remote, continue working. Without a remote or link, ask which project to use.
- When something ships, pauses, blocks, starts or changes direction, run
  `rhap checkpoint --agent <your name> --status <status> --summary "<one or two sentences>" --json`.
  For --agent, use claude-code in Claude Code, codex in Codex, or your own name otherwise.
  Use active, paused, blocked, shipped or abandoned. For a change of direction,
  use active and explain the change. A queued checkpoint needs no resubmission.
- Do not record routine commits, and never include secrets.
```

This needs an agent with shell access. The build-order check for step 4 uses this text and, for Codex, the sandbox rule. Chat-only apps need the MCP mode in the appendix.

## Stack

**Go for both programs.** One repository and one module build two binaries, `rhap` and `rhapsode-server`, with the API types in a shared package.

| Need | Choice |
|---|---|
| CLI | `cobra` |
| HTTP server and client | Standard library `net/http` |
| Database | SQLite through `modernc.org/sqlite`, server only |
| Offline queue | One JSON file per pending update, so the CLI needs no database |
| Score view | `html/template`, SVG and one inline script that polls, no frontend framework |

### Why Go

- **Easy to port.** Verify that both binaries build for macOS and Linux with `CGO_ENABLED=0`.
- **Fast start.** Agents call `rhap` repeatedly, so start-up time matters more than peak speed.
- **Small surface.** The standard library covers HTTP, templates and JSON.

### Alternatives

| Language | Why not |
|---|---|
| Rust | Equally good binaries and stricter types, but slower builds, and less direct support for the planned tailnet integration |
| TypeScript | Needs a runtime or a large bundled binary on each machine |
| Python | Hardest to install consistently, and slow to start |

## Build order

### Proof of concept

| Step | Done when |
|---|---|
| 1. API contract | Every operation has a request, response and error defined |
| 2. API server | The server listens only on loopback, preserves history and records a repeated update once |
| 3. CLI | A checkpoint made with the server stopped arrives on the next server call after restart with its original time and commit |
| 4. Custom instruction | Claude Code and Codex each read status and record a correct checkpoint on the same machine from the text alone |

### Afterwards

| Step | Done when |
|---|---|
| 5. Sweep | A second run with no new work adds nothing |
| 6. Score view | Active, quiet and moved projects are visible at a glance |
| 7. Agent integration | A new session shows the project's status without a command, and Codex records a checkpoint from its default sandbox |
| 8. Integration toolkit | Deferred. See the appendix |

## Out of scope

Tasks, due dates, assignees, file storage and transcripts.

## Appendix: integration toolkit and deferred features

The following work is outside the proof of concept.

- **Shared server.** Run the API on one host such as a Mac Mini and the CLI on each machine. Use `tsnet` for tailnet access and caller identity. Revisit access rules, permissions and authentication before sharing. Plan for the database, configuration and separate `tsnet` state when moving hosts.
- **Machines.** Map node names to friendly names, support renaming and combining machines, and test offline delivery and agent instructions across two machines. Decide how cloud agents reach the ledger.
- **Operations.** Decide how to back up and restore the ledger, including whether to copy nightly SQLite snapshots to another machine. Design emergency secret redaction for the ledger, queued requests and backups. A correction leaves the original text visible.
- **Project structure.** Revisit separate projects within a monorepo and subfolder links.
- **Scheduled sweeps.** Decide which agent runs them and how often after evaluating manual reviews.

The integration toolkit moves the script in [Agent integration](#agent-integration) into the CLI, with adapters and removal, and adds MCP for apps without shell access. Build `rhap mcp` when Claude Desktop needs the ledger, and `rhap setup` when there are more machines to configure.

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
| MCP entry | Gives an app without shell access the tools |
| Standing instruction | Tells the agent when a checkpoint is warranted |
| Session-start hook | Runs `rhap context` to show the project's current status |
| Sandbox rule | Lets Codex run `rhap` outside its sandbox |
| Permissions | Let Claude Code run everyday `rhap` commands without asking |
| Sweep skill | Packages the manual review |

### Adapters

Each agent is one adapter implementing `detect`, `plan`, `apply`, `verify` and `remove`. A new agent means a new adapter and no other change.

| Agent | MCP | Instruction | Hook | Found on this MacBook |
|---|---|---|---|---|
| Claude Code | Not needed | `~/.claude/CLAUDE.md` | `SessionStart` in `~/.claude/settings.json` | Yes |
| Codex | Not needed | `~/.codex/AGENTS.md` | `SessionStart` in `~/.codex/hooks.json` | Yes |
| Claude Desktop | `claude_desktop_config.json` | MCP server instructions | None assumed | Yes |
| OpenCode | `mcp` key in `~/.config/opencode/opencode.json` | To confirm | To confirm | Config folder only |
| Any other | `rhap mcp`, or the CLI directly | Printed for pasting | None | n/a |

### Constraints

- Claude Desktop's remote connectors are called from Anthropic's cloud, so a tailnet-only server is unreachable that way. A local stdio server is not affected.
- Codex's `Stop` hook fires at the end of a turn, not a session. It must not create checkpoints, or the ledger fills with noise.
- Codex asks the user to trust new hooks. Setup must say so, because it can't finish that step.
- OpenCode V1 and V2 nest MCP servers differently, so its adapter must check the version.

## References

- [Claude custom connectors](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp.md)
- [Claude Code: choosing between CLAUDE.md, skills, hooks and MCP](https://code.claude.com/docs/en/features-overview)
- [Claude Code best practices](https://code.claude.com/docs/en/best-practices)
- [Claude Code hooks](https://code.claude.com/docs/en/hooks)
- [Codex hooks](https://learn.chatgpt.com/docs/hooks)
- [Codex rules](https://learn.chatgpt.com/docs/agent-configuration/rules)
- [Codex skills](https://learn.chatgpt.com/docs/build-skills)
- [OpenCode MCP servers](https://opencode.ai/docs/mcp-servers)
- [OpenCode V2 MCP servers](https://v2.opencode.ai/docs/mcp-servers)
- [Tailscale `tsnet`](https://pkg.go.dev/tailscale.com/tsnet)
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk)
