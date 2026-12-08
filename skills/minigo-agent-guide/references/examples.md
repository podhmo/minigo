# Examples map

Canonical orientation: [examples/README.md](https://github.com/podhmo/minigo/blob/main/examples/README.md).
Read that file before copying an example. This reference only helps choose
the right one.

## Choose by use case

| Use case | Example | What it demonstrates |
| --- | --- | --- |
| mage-like task runner | [examples/task-run](https://github.com/podhmo/minigo/tree/main/examples/task-run) | plain Go task files interpreted by minigo; host-backed task intrinsics |
| struct conversion generator | [examples/convert-define](https://github.com/podhmo/minigo/tree/main/examples/convert-define) | special forms / quoted Go; declarations as data |
| package metadata scan plus writeback | [examples/gen-sync](https://github.com/podhmo/minigo/tree/main/examples/gen-sync) | inspect-driven scan and managed source edits |
| JSON schema extraction | [examples/extract-schema](https://github.com/podhmo/minigo/tree/main/examples/extract-schema) | package walker itself implemented as a minigo script |
| interpreted generate directives | [examples/minigo-generate](https://github.com/podhmo/minigo/tree/main/examples/minigo-generate) | `//minigo:generate` runner without building/spawning tool binaries |
| server-rendered preview states | [examples/storybook](https://github.com/podhmo/minigo/tree/main/examples/storybook) | calling story functions by name and rendering pages without app server state |
| changed-test selection experiment | [examples/test-detect](https://github.com/podhmo/minigo/tree/main/examples/test-detect) | Go source as data with lightweight import scanning; not an interpreter example |

## How to use examples safely

- Treat them as use-case demonstrations, not proof of full Go compatibility.
- Run each example from its own module directory unless its README says
  otherwise.
- Prefer copying the shape of the host/script boundary, not implementation
  details that are visible in current code.
- If an example depends on special forms, understand whether the call syntax
  is the data. Do not replace it with ordinary evaluation accidentally.

## Verification habits

Examples are separate modules. The repository root documents individual test
commands in AGENTS.md; use the example's own README/Makefile first. For a
small experiment, copy the smallest script into a scratch directory rather
than editing the example in place.
