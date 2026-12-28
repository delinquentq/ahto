---
kind: study
number: 156
title: Agents that asked at once took each other's memory
status: built
date: 2026-12-29
public: false
summary: "explain_symbol answered resource_exhausted when several agents asked at the same time: DuckDB bounds the memory of the engine, not of a query. The built-ins now take turns, as many as the engine's memory holds, and one that still runs short is asked once more alone. Sixteen questions at once: nine failures before, none after, in the same time."
---

# What was asked

Diagram: art-3a5c3d0e8a66d2b381fd (artifacts/diagrams/built-ins-take-turns.json)

On 2026-12-28 two `explain_symbol` calls failed with "the gateway had no memory left for this query" on a large Swift
and Rust repository. A person runs many agents side by side, so this has to hold when all of them ask.

# What was found

A copy of that lake, `query_memory` 2GB (the engine gets 1 GB of it), Apple M4 Pro, a fresh gateway for each row,
`explain_symbol` for sixteen names, main at `f022c036`:

| At once | Failed | All answered in | Median | Slowest |
|---|---|---|---|---|
| 1 | 0 | 4.9 s | 0.30 s | 0.34 s |
| 2 | 0 | 2.9 s | 0.35 s | 0.45 s |
| 4 | 0 | 2.4 s | 0.56 s | 0.74 s |
| 8 | 8 | 4.9 s | 1.68 s | 3.50 s |
| 16 | 9 | 4.1 s | 2.65 s | 4.00 s |

- One question is small. DuckDB bounds the engine only (`memory_limit`), so questions that run together share the limit
  and each fails for the others.
- More at once is not faster either: past four they wait for the same few threads.
- Places for client SQL exist in public mode only (`admitQuery`, RFC 0032). Built-ins had no bound in any mode.

# What was decided

- **Turns** (`src/source/turns.go`). A built-in computes in a turn; the rest wait, first come, first served, as long as
  their call lasts. There are as many turns as the engine's memory holds at 300 MiB each, at least one and at most one
  per processor. An engine without a limit has one per processor.
- **Once more, alone.** A question that still runs out of memory is asked a second time with every turn, so no other
  built-in runs beside it. One that is too large alone says so, as before.
- **A turn ends when the engine has computed the answer**, before the rows go out, so a slow reader holds none. An answer
  that is kept needs no turn.
- 300 MiB is measured. With 224 MiB (four turns) three to six of sixteen had to be asked again and eight at once took
  6.5 to 10.7 s; with 300 (three turns) none, in 3.3 s.

Not chosen: a memory limit for each query, which DuckDB does not have; more memory by default, which moves the number of
agents and not the fault; an engine for each question, which reads the lake's metadata again each time.

# What it gives

The same measurement with the change:

| At once | Failed | All answered in | Median | Slowest |
|---|---|---|---|---|
| 8 | 0 | 3.3 s | 1.30 s | 2.32 s |
| 16 | 0 | 4.0 s | 3.08 s | 3.93 s |

On kubernetes the same sixteen names, eight at once: 0.8 s before and 0.9 s after, no failure either way. One question alone
costs one uncontended lock more.

# Limits

- Client SQL and the engine's own upkeep take no turn, so a very large query can still take the memory. The second try
  covers part of that.
- A slow built-in can hold a turn while a quick one waits.

# Tests

`TestTurnsOfMemory`, `TestTurnsAskAgainAlone` (never more at once than turns; a second try alone) and
`TestTurnsWaitEndsWithTheCall`.
