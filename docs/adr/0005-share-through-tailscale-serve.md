# 0005. The ledger is shared through Tailscale Serve

## Context

Agents work on several machines, and each needs the same ledger. The server has only ever accepted loopback requests and has no sign-in of its own. The host will change: it starts on a Mac and is expected to move to a Linux machine.

## Decision

One server holds the ledger. It still listens only on loopback, and `tailscale serve` on the same machine makes it reachable from the tailnet.

- **One named user is accepted.** `server.json` names the tailnet host and user, and the server compares them with the host and login that `tailscale serve` passes on. Without that file, nothing but loopback works.
- **A proxied request is never treated as local.** `tailscale serve` forwards whatever `Host` the client sent, so a tailnet device could claim `127.0.0.1`. Any request with `X-Forwarded-Host`, which `tailscale serve` always sets, must pass the user check.
- **The client names its machine.** The CLI sends its hostname with each checkpoint. It is a label, like the agent name, and proves nothing. A checkpoint without one is recorded under the server's hostname.
- **The address is a client setting.** Hooks, rules and instructions only run `rhap`, so changing host means changing `rhap config set server` on each machine. HTTP is accepted for loopback only.

## Alternatives

| Alternative | Why not |
|---|---|
| `tsnet` inside the server, as first planned | It gives Rhapsode its own hostname and verified machine names, but adds a large dependency and a second Tailscale login to keep |
| Listening on the tailnet address | Every device on the tailnet could write, including shared and tagged ones |
| Relying on tailnet access rules alone | They live outside this repository, and the default lets every device connect |
| A ledger on each machine, synchronised | Status depends on one ordered history, so it would need conflict rules for merges, slugs and corrections |
| Tokens issued by Rhapsode | Another secret to store on each machine, when Tailscale already knows who is calling |

## Consequences

- Reads fail while the host is asleep or offline. Checkpoints queue, and connections give up after 1.5 seconds so that hooks don't hold up an agent.
- Agents on tagged devices can't use the ledger, because Tailscale gives those devices no user.
- The address contains the host's name, so moving the ledger changes it on every machine. Queued checkpoints belong to the old address and must be delivered first.
- The server must not sit behind another proxy, which might pass on a forged login.
- The latest checkpoint's commit may not exist in this checkout. Evidence then counts commits since that checkpoint's time.
- Everything depends on one SQLite file, and nothing backs it up yet.

## References

- [`internal/server/server.go`](../../internal/server/server.go): which requests are accepted
- [`internal/server/server_test.go`](../../internal/server/server_test.go): `TestTailnetRequests`
- [`cmd/rhapsode-server/main.go`](../../cmd/rhapsode-server/main.go): reading `server.json`
- [`internal/cli/evidence.go`](../../internal/cli/evidence.go): commits recorded on another machine
- [ADR 0001](0001-append-only-checkpoints.md): why the offline queue can resend safely
- [Tailscale Serve](https://tailscale.com/kb/1312/serve)
- [`tsnet`](https://pkg.go.dev/tailscale.com/tsnet)
