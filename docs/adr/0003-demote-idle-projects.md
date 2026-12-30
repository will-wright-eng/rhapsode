# 0003. Idle projects are demoted over time

## Context

Agents report when work starts but rarely when it fades out, so projects stay active long after anyone touched them.

## Decision

A project's status is demoted when it goes without checkpoints: active to paused after 14 days, blocked to paused after 30, and paused to abandoned after 60 more. Shipped and abandoned are final.

- **Demotion is calculated on read.** It writes no checkpoint, so the ledger still holds only what was reported or inferred.
- **Any checkpoint restarts the clock**, including an inferred one, because it is evidence of activity. Only a reported one changes the status.
- **`status` is the demoted status and `reported_status` is what was last reported.** `status_at` is when the current status began.

## Alternatives

| Alternative | Why not |
|---|---|
| A scheduled job that records demotions | It adds entries for work nobody did, and depends on the server running |
| Demoting only in the score view | The CLI and agents would see a different status |

## Consequences

- Status filters and session context use the demoted status.
- `rhap stale` uses the reported status, so it still lists quiet projects after they are demoted.
- Changing a time limit also changes the status of projects that are already idle.

## References

- [`internal/server/demotion.go`](../../internal/server/demotion.go): steps and time limits
- [`internal/server/score_test.go`](../../internal/server/score_test.go): `TestStatusDemotesWithoutCheckpoints`
- [ADR 0001](0001-append-only-checkpoints.md): status is derived, never stored
