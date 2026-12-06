---
schema_version: 1
id: ADR-0067
type: decision
scope: beads
status: proposed
created: 2026-12-06T00:00:00Z
relates_to:
  - amends:ADR-0040
  - constrains:beads
  - constrains:cli
provenance:
  commit: seed
  citation: "a pilot repo, 2026-12: every PR in one plan closed its own step's line in that plan's file, and each merge left the next PR conflicting with no code overlap; one plan file took 31 commits in three weeks, the plan store 240. nugit's own #118 and #119 conflicted the same way."
confidence: high
---

# ADR-0067 — One file per bead

## Context

ADR-0040 (decision 7) says that once the store is normalized, two agents who
edit two different beads produce "disjoint hunks that git merges by itself",
and that `-split` "removes even that overlap". Neither holds for neighbouring
beads. git's merge reports a conflict whenever the two sides change lines
that touch, even if they are different lines:

| two branches change… | git merge |
|---|---|
| neighbouring lines (steps 4 and 5) | conflict |
| lines with one unchanged line between (steps 4 and 6) | clean |
| the end of one file, each adding a line | conflict |

A plan's PRs close consecutive steps, so the conflict is the common case,
not the edge. On the pilot, each merge in one plan left the next PR in it
conflicting, with no code in common; agents merged the target in and
re-applied their own line, PR after PR. GitHub reports such a PR as
conflicting until someone does that, so the merge queue stalls on the plan,
never on the code.

## Decision

1. **`nugit plan normalize -split -per-bead` writes one file per bead**:
   `.beads/plans/<plan>/<bead-id>.jsonl`, one line each. Two PRs that change
   two different beads change two different files, so git cannot report a
   conflict between them. Adding beads is also conflict-free: each new bead
   is a new file.
2. **The directory is the plan.** The reader takes a per-bead file's plan
   from its directory, as it takes a per-plan file's from its name, and reads
   a plan's files in natural order (step 2 before step 10), the order a
   per-plan file is written in. Lint treats the directory as the plan's one
   unit when it checks that a plan is not spread across files.
3. **The layout is sticky.** An export (`-split -merge <ref>`) whose ref
   holds a per-bead store keeps the per-bead layout without the flag, so a
   script or session that predates the switch cannot fold the store back
   into per-plan files.
4. **A line kept as committed keeps its bytes when it moves** (ADR-0061), so
   a migration moves every bead without rewriting one.
5. **The per-plan layout stays readable and writable.** A repo switches with
   one `normalize -split -per-bead -write` commit; nothing else in nugit
   changes for it.

## Rejected

- **A blank line between beads.** It separates neighbouring edits, so git
  merges them, but two PRs adding beads to one plan still conflict at the
  end of the file, and a JSONL reader may refuse blank lines.
- **A custom merge driver** that merges the file bead by bead. It works in a
  local `git merge`, but GitHub's mergeability check and merge button ignore
  custom drivers, so the PR still shows as conflicting.
- **Closing a bead by commit trailer instead of in the plan file.** It removes
  the shared file from PRs, but reverses "the PR closes its own bead"
  (greenhouse ADR-0005/0010) and moves "done" out of the plan store into
  commit history, which every reader would then have to scan.

## Consequences

- A repo of 1261 beads in 165 plans becomes 1261 small files. A dry run on
  the pilot's store kept every bead's value and plan, and `nugit plan check`
  reported the same plans and counts.
- Scripts that glob `.beads/plans/*.jsonl` (export, bootstrap, checks) must
  glob `.beads/plans/**/*.jsonl` and clear `.beads/plans/*/` as well as the
  top-level files before an export.
- A reader outside nugit that lists `.beads/plans/` without recursing (such
  as greenhouse's landed-beads reader) must recurse.
- The only conflict left in the plan store is two PRs changing the same bead.
