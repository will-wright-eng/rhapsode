# 0002. Project identity comes from the Git remote

## Context

Several agents work on the same project from different checkouts and worktrees. Their checkpoints must reach one project without the agent choosing it, and unrelated projects must not be mixed. The first checkpoint may be made offline, before anyone has registered the project.

## Decision

An exact match on the normalised Git remote is the only automatic way to find a project.

- **Remotes are normalised to `host/path`**, so SSH and HTTPS URLs for one repository match. The CLI does this before sending, which keeps credentials in a URL on the machine. The server does it again.
- **A remote belongs to at most one live project.** A project can have several remotes.
- **A checkpoint from an unknown remote creates a project.** It needs no approval. Reads never create one.
- **Work without a usable remote needs an explicit project**, given as an argument or through a local link.
- **Joining projects is explicit and permanent.** Someone adds a remote to a project or merges two projects. After a merge, the old ids and slugs lead to the surviving project for reads and new checkpoints, and other writes through them are refused.

## Alternatives

| Alternative | Why not |
|---|---|
| Matching by name, folder or commit | Names and folders repeat across unrelated work, and forks share commits |
| Registering a project before its first checkpoint | An offline checkpoint would need a lookup it can't make |
| An id file in each repository | It adds a Rhapsode file to every project |
| Reversible merges | Remotes, tags and references are combined, so the server would need to record where each came from |

## Consequences

- A fork or a renamed remote starts as a separate project until someone joins it to the original.
- A wrong merge can't be undone. `rhap merge` is therefore for the owner only.
- One repository is one project, so projects within a monorepo can't be tracked separately.
- Links live in the CLI configuration, so they don't carry over to another machine.
- Changing how remotes are normalised could stop stored remotes from matching, so it would need a data migration.

## References

- [`internal/api/remote.go`](../../internal/api/remote.go): normalisation, shared by the CLI and server
- [`internal/server/projects.go`](../../internal/server/projects.go): matching, ownership of remotes and merging
- [`internal/cli/config.go`](../../internal/cli/config.go): choosing the remote and resolving local links
- [`internal/server/server_test.go`](../../internal/server/server_test.go): `TestMergeChain`
