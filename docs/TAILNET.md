# Share the ledger across a tailnet

One machine, the host, runs the server. The others use it over [Tailscale](https://tailscale.com) with only the `rhap` CLI installed. The server keeps listening on loopback, and `tailscale serve` adds HTTPS and says who is calling.

These steps were written before the first deployment. Correct them if something differs.

## Before you start

- The tailnet needs MagicDNS and HTTPS certificates, both set on the DNS page of the Tailscale admin console.
- The other machines need a release later than v0.2.0.
- Ledgers can't be combined. Run `rhap log --all` on each machine, and decide which ledger to keep if more than one has history.
- The host must stay awake. On a Mac, `sudo pmset -a sleep 0 autorestart 1` prevents sleep and restarts it after a power cut. With FileVault on, the server still waits for someone to log in.

## Set up the host

From a checkout, with `jq` installed, run

```sh
tailscale status --json | jq '{tailnet_host: (.Self.DNSName | rtrimstr(".")), tailnet_user: .User[.Self.UserID | tostring].LoginName}' > ~/.config/rhapsode/server.json
cat ~/.config/rhapsode/server.json
make install
rhap setup
tailscale serve --bg 7337
```

The first command records the host's tailnet name and your Tailscale login. The result should look like this:

```json
{
  "tailnet_host": "<host>.<tailnet>.ts.net",
  "tailnet_user": "<you@example.com>"
}
```

Only that user is accepted. Other users, tagged devices and Funnel are refused. Never put a different proxy in front of the server, because it trusts the login that `tailscale serve` reports.

`tailscale serve --bg` resumes by itself after a restart. Leave `rhap` on the host using its default loopback address, which works even when Tailscale is down.

`make install` supports only macOS. On Linux, run `rhapsode-server` under your own service manager instead.

## Set up each other machine

```sh
go install github.com/will-wright-eng/rhapsode/cmd/rhap@latest
rhap queue flush
rhap config set server https://<host>.<tailnet>.ts.net
rhap setup
```

Flush first, because queued checkpoints belong to the address they were made for. If the flush can't reach the old server, `rhap queue list` shows what is still waiting. In Codex, open `/hooks` and trust the hooks that `rhap setup` lists.

Projects linked to a folder rather than a Git remote need `rhap link` again on each machine.

## Check that it works

| Check | Expected |
|---|---|
| `rhap doctor` on another machine | Names the host as the server and the machine as local |
| `https://<host>.<tailnet>.ts.net` in a browser | The score |
| A checkpoint made on another machine, then `rhap log --json` | `machine` is the machine that made it |
| `curl -i https://<host>.<tailnet>.ts.net/v1/health` on a tagged device | 403, or no connection if your access rules block it |

If a request from your own device gets a 403, compare `server.json` with `tailscale status --json`, then run `make install` again, since the server reads the file only when it starts. If the server doesn't start, `make logs` says why.

## Move the ledger to another host

1. Run `rhap queue flush` on every machine.
2. On the old host, run `make uninstall` and `tailscale serve --https=443 off`.
3. Copy `~/.config/rhapsode/rhapsode.db` to the same place on the new host.
4. Set up the new host as above, which writes a new `server.json`.
5. Run `rhap config set server` with the new name on every other machine. Set it on the old host too, which was using loopback.

## Stop sharing

On the host, run

```sh
tailscale serve --https=443 off
rm ~/.config/rhapsode/server.json
make install
```

The ledger stays on the host. The other machines queue checkpoints until they are given another server.

## References

- [`tailscale serve` command](https://tailscale.com/kb/1242/tailscale-serve)
- [Tailscale HTTPS certificates](https://tailscale.com/kb/1153/enabling-https)
- [MagicDNS](https://tailscale.com/kb/1081/magicdns)
