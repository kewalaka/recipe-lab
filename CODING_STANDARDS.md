# Coding Standards

> Mechanical rules should be enforced by CI or linting, this file holds the judgement calls only.

Read before writing code and again at review.

## The best part is no part

- Does it need to exist? you can push back on requirements
- Prefer deletion. Remove dead code, redundant validators and speculative options first, then build.
- Consume components already in this codebase, don't reinvent the wheel
- YAGNI ("You Aren't Gonna Need It") you should not build features or add functionality until they are actually needed
- When evolving a system, remove complexity first, then build. Default to subtraction.

## Strategic Coding

- Prioritise long-term system design, maintainability, and low complexity

## Writing for humans

- Any part of the UI or system that a human interacts with must be "unsloped"

## Laziness Protocol

- Minimize the diff. Make the smallest change that solves the problem. Fewer lines beat "elegant" boilerplate.

## Make Operations Idempotent

- Derive each step from the state that exists, not from what the previous run meant to do. Read the current state, compare it to the goal, and apply only the difference.
- Anything a run leaves behind (a lock, a temporary file, a half-written record, a claimed job) must be recognizable as stale by the next run, by evidence that holds wherever the previous run could have stopped. Write to a temporary path and rename it into place.
- The test: what happens if this runs twice? What if the previous run crashed at every possible point? If the answer depends on what was left behind, add a reconciliation step.

## Data

- Get the data shape right before writing logic
- Document the data model and make sure you agree with the human before implementation

## Prove it works

- Verify every output by checking the real thing directly: run the feature, read the actual value, inspect the diff. Proxies (file mtimes, self-reports, cached output, "it compiles") do not count
- Script the check when you can. A deterministic script that reruns the comparison beats a one-time look

## Deep Modules

- Design **deep modules**: put a lot of behaviour behind a small interface, placed at a clean seam, testable through that interface. Use this language and these principles wherever code is being designed or restructured. The aim is leverage for callers, locality for maintainers, and testability for everyone.

## Commits & Pull Requests

- Use **Conventional Commits** (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`, etc.) for all commit messages and pull request titles.

