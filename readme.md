# Rhapsode

Rhapsode keeps a local ledger of projects and their progress. Agents report how a project moved in terms its owner cares about, and commits are only evidence of that. The `rhap` CLI talks to a loopback HTTP server that stores project details and append-only checkpoints in SQLite.

## Run the server

Use Go 1.26 or later. Run `make` to list every command. From the repository root, run

```sh
make build
go run ./cmd/rhapsode-server
```

The server listens on `127.0.0.1:7337` and keeps its ledger in `~/.config/rhapsode/rhapsode.db`. Use `-db` to choose another path, such as a scratch ledger during development, `-listen` to change the loopback address, or `-kinds` to set a comma-separated list of project kinds.

Any program on the same machine can write to the ledger without signing in. Requests from other websites are refused, and so are other machines unless you [share the ledger](#share-the-ledger-across-a-tailnet). Keep secrets out of checkpoints, which remain in history even after correction.

### Keep it running on macOS

```sh
make install
```

This installs both binaries with `go install` and starts the server at login through a LaunchAgent named `dev.rhapsode.server`. Run it again after pulling changes to rebuild and restart. To stop the server and prevent it starting at login, run

```sh
make uninstall
```

### Share the ledger across a tailnet

One machine runs the server and the others use it over [Tailscale](https://tailscale.com). The server keeps listening on loopback, and `tailscale serve` adds HTTPS and says who is calling. MagicDNS and HTTPS certificates must be enabled for the tailnet.

On the machine that runs the server, create `~/.config/rhapsode/server.json` with its tailnet name and your Tailscale login:

```json
{"tailnet_host": "<machine>.<tailnet>.ts.net", "tailnet_user": "<you@example.com>"}
```

Then restart the server and publish it:

```sh
make install
tailscale serve --bg 7337
```

Only that user is accepted. Other users, tagged devices and Funnel are refused. Never put a different proxy in front of the server, because it trusts the login that `tailscale serve` reports.

On every other machine, install only the CLI, deliver anything still queued for the old address, and point it at the server:

```sh
go install github.com/will-wright-eng/rhapsode/cmd/rhap@latest
rhap queue flush
rhap config set server https://<machine>.<tailnet>.ts.net
rhap setup
rhap doctor
```

The server's own machine can stay on the default loopback address, which works even when Tailscale is down. If the server is unreachable, checkpoints queue as usual and session hooks stay silent. Projects linked to a folder rather than a Git remote need `rhap link` again on each machine.

To move the ledger to another machine, stop the server, copy `rhapsode.db`, and repeat these steps with the new name. Two ledgers can't be combined. On Linux, run `rhapsode-server` under your own service manager, since `make install` supports only macOS.

### Files

Everything lives in `~/.config/rhapsode`, or `$XDG_CONFIG_HOME/rhapsode` when that is set:

| Path | Contents |
|---|---|
| `rhapsode.db` | The ledger |
| `rhapsode.log` | Server log from `make install` |
| `config.json` | Server URL and linked folders |
| `server.json` | Who may use the server over a tailnet, if anyone |
| `queue/` | Checkpoints waiting for the server |
| `sessions/` | When each agent session was last asked about progress |

If you keep `~/.config` in a dotfiles repository, ignore this folder.

## See the score

Open <http://127.0.0.1:7337/> for a timeline of the last day. Use the menu to show the last 12 hours, week, month, 12 weeks or year, and your browser remembers the choice. Each mark is a checkpoint, and its colour and shape show what happened. The project's current status is beside its name, and the most recently updated projects come first. The page updates itself while it is open. Filter by text, click an event in the legend to hide it, or click a project or mark to open its history. An open project also links to its repository on GitHub, GitLab or Bitbucket.

Each checkpoint names one event, and the project's status follows from them:

| Event | Use it when | Status becomes |
|---|---|---|
| started | Work began or resumed | active |
| delivered | A feature, fix or stage is finished and work continues | active |
| decided | A choice or change of direction affects what comes next | unchanged |
| blocked | Work can't continue without something | blocked |
| paused | Work stopped on purpose | paused |
| shipped | A release or the whole goal is out | shipped |
| abandoned | Work won't resume | abandoned |

Checkpoints recorded before events existed keep their original label, so some say `active` and appear as a small dot. `rhap checkpoint --status` still works for agents with older instructions.

A project without new checkpoints is demoted in steps:

| Status | Demoted to | After |
|---|---|---|
| active | paused | 14 days |
| blocked | paused | 30 days |
| paused | abandoned | 60 more days |

Shipped and abandoned projects stay as they are. The next reported event sets the status again.

## Record progress

In another terminal at the repository root, run

```sh
./rhap doctor
./rhap checkpoint --event started --summary "Started the single-machine proof of concept."
./rhap get --json
./rhap log --since 7d
./rhap log --event decided
```

The first checkpoint for an unfamiliar Git remote creates a project. For a folder without a remote, run `rhap add "Project name"` first. This links the folder in your local configuration. Use `rhap config show` to locate the configuration and queue.

If the server is offline, a checkpoint with a remote, local link or project ID is saved for the next server call. A slug needs an online lookup first. Use `rhap queue list` to inspect waiting and rejected entries and `rhap queue flush` to retry delivery. Each server URL has its own pending deliveries.

## Connect an agent

The agent needs shell access, and `rhap` must be on PATH. Run

```sh
rhap setup --dry-run
rhap setup
```

The first command shows the changes and the second makes them. In Codex, then open `/hooks` and trust the hooks it lists. Codex titles each one with its `statusMessage`, and asks again whenever a hook changes.

| Piece | Claude Code | Codex |
|---|---|---|
| Standing instruction | Marked block in `~/.claude/CLAUDE.md` | Marked block in `~/.codex/AGENTS.md` |
| [Session-start and stop hooks](agents/hooks.json) | `~/.claude/settings.json` | `~/.codex/hooks.json` |
| [Sandbox rule](agents/codex/rhapsode.rules) | Not needed | `~/.codex/rules/rhapsode.rules` |
| [Permissions](agents/claude/permissions.json) | `~/.claude/settings.json` | Not needed |
| [Sweep skill](agents/skills/rhapsode-sweep/SKILL.md) | Link in `~/.claude/skills/` | `~/.agents/skills/rhapsode-sweep` |

The session-start hook shows the project's status. When there were new commits or changed files during the session, the stop hook gives the agent that evidence with [instructions for interpreting it](internal/cli/interpret.txt). The agent decides whether the project moved, then records a checkpoint or says why not. It asks at most once an hour, only about activity since it last asked or the session last recorded a checkpoint, and it ignores untracked projects.

Run it again after updating Rhapsode. It changes only its own entries, writes nothing when everything is current and leaves a `.rhapsode-backup-<time>` copy beside any file it replaces. It stops before writing if a settings file or its markers are damaged. An agent that isn't installed is skipped.

Without the sandbox rule, Codex's `workspace-write` mode blocks both the server and the offline queue, so checkpoints fail instead of being queued. For other agents, paste the output of `rhap instructions` into their custom instructions.

## Sweep local repositories

```sh
rhap sweep
rhap sweep --linked --json
rhap sweep ~/repos/alpha ~/repos/beta
rhap instructions sweep
```

A manual sweep checks the current checkout, linked Git roots, or the paths you supply. It reports unfamiliar projects and checkouts with new commits or changed files since their latest checkpoint, and includes both as evidence for the agent to interpret. Like other reads, it can deliver previously queued checkpoints.

Ask an agent with the `rhapsode-sweep` skill to review the findings, or give it the sweep instructions. For untracked repositories, the agent asks which to add and with what event. Commits alone do not prove a status change. If the agent records an inference from the checkout, the next sweep omits that commit and the reported status stays intact.

## Verify

```sh
make check
```

CI runs the same checks as parallel jobs for every pull request, with the tests on both Linux and macOS, and [zizmor](https://docs.zizmor.sh) audits the workflows. [govulncheck](https://go.dev/doc/security/vuln/) checks for known vulnerabilities on every pull request and weekly.

### Live agent handoff

The live test requires signed-in `claude` and `codex` CLIs on PATH. It uses both accounts' model usage and sends synthetic project updates to the agents. It runs only when explicitly enabled.

```sh
make test-live
```

The test starts a temporary loopback server with its own database, CLI configuration and queue. It gives each agent the output of `rhap instructions` in its project instruction file. Codex runs in its default sandbox with the shipped rule, so the test fails if the rule stops working. Shell startup files are skipped for Codex so that it runs the test's copy of `rhap`, not an installed one. Claude Code takes the project from active to blocked. Codex reads that handoff and records the release as shipped. The test checks the order of API calls, the previous ticket each agent reports, and the resulting checkpoint history.

## Release

Use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/). After CI passes on `main`, release-please opens or updates a release pull request with the next version and changelog. Merge it to create the tag and GitHub release. Before 1.0.0, breaking changes raise the minor version.

The repository setting **Allow GitHub Actions to create and approve pull requests** must be on. GitHub doesn't start CI for pull requests opened with the workflow's own token, so the release pull request shows no checks. CI runs again when it is merged, before the release is created.

## License

[GPL-3.0-or-later](LICENSE)

## References

- [Original component design](docs/DESIGN.md), a historical record
- [ADR 0001: Append-only checkpoints](docs/adr/0001-append-only-checkpoints.md)
- [ADR 0002: Project identity comes from the Git remote](docs/adr/0002-project-identity-from-git-remotes.md)
- [ADR 0003: Idle projects are demoted over time](docs/adr/0003-demote-idle-projects.md)
- [ADR 0004: Checkpoints record progress, not commits](docs/adr/0004-checkpoints-record-progress-not-commits.md)
- [ADR 0005: The ledger is shared through Tailscale Serve](docs/adr/0005-share-through-tailscale-serve.md)
