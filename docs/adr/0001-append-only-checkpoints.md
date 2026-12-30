# 0001. Append-only checkpoints with client-generated ids

## Context

Agents write most of the ledger, sometimes while the server is stopped. A client that loses a response can't tell whether its checkpoint was recorded, so it has to be able to send it again. Agents also make mistakes, and the owner needs to see both the mistake and the fix.

## Decision

Checkpoints are never edited or deleted.

- **The client generates each id**, a UUIDv7, before sending. The server stores a hash of the original request. The same id with the same content returns the existing checkpoint, and different content is refused as `id_conflict`.
- **A fix is a new checkpoint** that names the one it corrects. Each checkpoint can be corrected once, so a second fix corrects the first.
- **Status is derived, never stored.** A project's status comes from its latest uncorrected reported checkpoint, ordered by when the work happened, not when it arrived. [ADR 0003](0003-demote-idle-projects.md) adds demotion over time.

## Alternatives

| Alternative | Why not |
|---|---|
| Server-generated ids | A retry after a lost response would record the checkpoint twice |
| Editing checkpoints in place | It hides what an agent originally claimed |
| A status field on the project | A late offline checkpoint could overwrite a newer status |

## Consequences

- The offline queue can resend safely, but it must keep the original id, time and content on every attempt.
- A queued checkpoint that arrives late takes its place in history without replacing a newer status.
- A correction can move a checkpoint recorded against the wrong project, because it may belong to a different one.
- A correction doesn't remove the original text. The API has no way to redact a secret recorded by mistake, which is why agents are told never to include one.

## References

- [`internal/server/checkpoints.go`](../../internal/server/checkpoints.go): recording, replays and correction rules
- [`internal/server/schema.sql`](../../internal/server/schema.sql): one correction per checkpoint
- [`internal/server/server_test.go`](../../internal/server/server_test.go): `TestReplayAndCorrections` and `TestRollbackAndConcurrentDelivery`
- [RFC 9562: UUIDs, including version 7](https://www.rfc-editor.org/rfc/rfc9562)
