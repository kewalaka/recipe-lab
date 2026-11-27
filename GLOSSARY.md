# Recipe Lab

A recipe library and cooking lab for storing recipes, running cooking experiments, and tracking planned and past meals — initially for a private household, with potential to scale wider in a later phase.

## Language

**Recipe**:
A named dish in the household library, comprising its current Active version, any saved Variants, Experiments, History, Sources, and cooking history.
_Avoid_: Dish, entry, meal

**Recipe Version**:
A complete, self-contained snapshot of a Recipe's ingredients, steps, timings, servings, and notes, holding one role: Active, Variant, Experiment, or Archived.
_Avoid_: Revision, snapshot, fork, patch

**Source**:
An attribution reference for a Recipe — such as a web URL, archived Wayback URL, book, or person. A Recipe may combine multiple Sources.
_Avoid_: Link, origin, citation

**Active**:
The current go-to Recipe Version cooked by default.
_Avoid_: Canonical, HEAD, master, primary

**Experiment**:
An in-progress cooking trial forked from an Active version or Variant to test specific changes across one or more cooks, holding a full editable copy alongside a summary of what changed.
_Avoid_: Trial, branch, draft, PR

**Variant**:
A permanently kept, named alternative Recipe Version (such as "Air-fryer" or "Dairy-free") stored alongside the Active version.
_Avoid_: Fork, flavour, sub-recipe

**History**:
Previous Active versions (superseded when an Experiment or Variant is Made Active) and Archived Experiments kept as an immutable record of what was tried.
_Avoid_: Revisions, log, trash

**Untried / Tried**:
Whether the household has cooked a Recipe before — imported recipes start as Untried and become Tried either by logging a Cooked Meal Entry or by manually toggling Tried without a date.
_Avoid_: Uncooked, backlog, verified

**Retired**:
A Recipe removed from active household rotation while keeping its record and history intact.
_Avoid_: Deleted, soft-deleted, trashed

**Cook Next**:
A dateless household shortlist of Recipes to consider cooking soon, before committing them to a specific date. Automatically cleared for a Recipe once it is logged as Cooked.
_Avoid_: Queue, backlog, wishlist

**Meal Entry**:
A dated record (`YYYY-MM-DD`) linking a Recipe (and the specific Recipe Version used) to a calendar date as Planned, Cooked, or Skipped, with optional cook notes and who cooked it.
_Avoid_: Menu, meal plan, cook log
