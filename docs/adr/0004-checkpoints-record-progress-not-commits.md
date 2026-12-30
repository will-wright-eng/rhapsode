# 0004. Checkpoints record progress, not commits

## Context

Rhapsode exists to show how projects are moving, in terms their owner cares about. Git already records every change to the code. Some commits mean nothing to the owner, and some progress, such as a decision, a blocker or finished research, has no commit at all. Commits are easy to detect, though, so tools and wording drift towards treating them as entries the ledger is missing.

## Decision

A checkpoint is a statement about the project, written by someone who understood the work.

- **An agent or the owner decides what counts as progress.** The test is whether the owner would want to know: work starting, pausing, blocking, shipping or changing direction, or a finished feature, fix or decision.
- **Commits, changed files and sessions are evidence of movement.** They can prompt someone to consider a checkpoint. They never create one or change a project's status.
- **The agent is the semantic layer.** Hooks and the sweep gather evidence and pass it on with one shared set of instructions for interpreting it. The agent turns that into a statement about the project, or into nothing.
- **A commit on a checkpoint is an optional reference** to where the code stood. It doesn't mean the checkpoint describes that commit or the ones before it.
- **Wording follows the model.** Rhapsode reports "activity since the latest checkpoint". It doesn't describe commits as missing, unrecorded or uncovered.

## Alternatives

| Alternative | Why not |
|---|---|
| A checkpoint for every commit, from a Git hook | It repeats `git log`, buries real progress and can't tell the project's status |
| Status inferred from commit activity | Frequent commits don't mean progress, and a quiet repository may be finished |
| A separate model call that summarises diffs | It sees what changed but not why, while the agent that did the work already knows |
| No use of Git at all | Agents forget to report, and Git is the cheapest sign that there may be something to say |

## Consequences

- The ledger depends on judgement, so it can miss progress. Prompts reduce that but can't remove it.
- "No checkpoint is needed" is a valid answer to the stop hook and to a sweep.
- A project with many commits and no checkpoints is still demoted, as [ADR 0003](0003-demote-idle-projects.md) describes.
- Evidence covers commits and changed files that aren't committed yet, judged by modification time. It misses deleted files, ignored files and work outside Git, which rely on the standing instruction.
- The stop hook asks at most once an hour. Changed files appear early in most sessions, so asking once per session would use up the question before there was anything to say.
- A checkpoint records the project's status and a summary, but not what kind of progress it was. That question is open.

## References

- [`internal/cli/instructions.txt`](../../internal/cli/instructions.txt): the standing instruction for agents
- [`internal/cli/interpret.txt`](../../internal/cli/interpret.txt): how to interpret evidence, shared by the stop hook and sweep
- [`internal/cli/evidence.go`](../../internal/cli/evidence.go): what counts as evidence
- [`internal/cli/hook.go`](../../internal/cli/hook.go): when the stop hook asks
- [`internal/cli/sweep.txt`](../../internal/cli/sweep.txt): how a sweep weighs evidence
- [ADR 0001](0001-append-only-checkpoints.md): how checkpoints are stored and status is derived
