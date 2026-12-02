# Documentation layout

This repository keeps two kinds of documentation: durable explanations and
temporary working material. Keep them separate so a reader can tell which
documents describe the current design and which ones only supported a past
migration.

Japanese versions of maintainer-facing notes may live under `docs/ja/` or
`docs/sketch/ja/`; when both languages exist, keep them conceptually aligned
but do not require sentence-level translation.

## Directories

- `docs/*.md` — stable English documentation for users and maintainers:
  policies, cross-cutting contracts, and documentation that should remain
  accurate after individual migrations are forgotten.
- `docs/ja/*.md` — stable Japanese documentation. This is the canonical home
  for the maintainer's narrative architecture notes, usage guides, and open
  product/design questions.
- `docs/sketch/*.md` — English design sketches, plans, experiments, and
  retrospectives. These may preserve rejected alternatives and the reasons
  behind decisions even after implementation is complete.
- `docs/sketch/ja/*.md` — the Japanese equivalent of `docs/sketch/`.
  Exploratory reports and decision records usually live here.
- `docs/next/<lang>/` — temporary staging material for the next large
  update only. It is not a stable documentation directory.

## What to keep

Preserve information that code and tests cannot reconstruct cheaply:

- why a boundary or representation was chosen;
- invariants that future changes must preserve;
- rejected alternatives and the evidence that rejected them;
- conditions under which a decision should be revisited;
- user-visible or embedding-API contracts.

Do not preserve information merely because it was useful during execution.
Implementation details that are visible in current code, test names, or
merged PRs should be deleted rather than copied. Temporary measurements,
file-size inventories, task-by-task progress logs, and reproduction commands
usually belong to the migration that consumed them.

## Lifecycle of a large update

A large update may create `docs/next/<lang>/` as its working area. Such a
directory must make its owner, scope, and end condition clear from the
entry document. While the update is active, it may hold the actionable
breakdown, measurement notes, and migration-specific references.

When the update finishes:

1. promote durable rationale into `docs/`, `docs/ja/`, `docs/sketch/`, or
   `docs/sketch/ja/`;
2. move still-actionable work into the root `TODO.md`;
3. archive completed checkbox entries according to the todo-md rules;
4. remove links from source comments and stable documentation into
   `docs/next/<lang>/`;
5. delete the staging directory.

Between large updates, `docs/next/<lang>/` may be absent or may hold notes
for the next update, but it must not keep finished migration material as if
it were stable documentation.

## Linking rule

Stable documentation and source comments must not depend on temporary
migration notes. Link to the promoted durable document instead. If the code
or test is already the clearest explanation, prefer no link over a link to a
historical implementation detail.

See [godoc-policy.md](./godoc-policy.md) for Go doc-comment policy.
