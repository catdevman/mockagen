---
name: write-story
description: >-
  Guides authoring mockagen stories: Go worlds under stories/, YAML plots and
  populations under test_data/story/, and matching schema files. Use when the
  user asks to add a new story world, write a plot or population YAML, add
  story schemas, or extend an existing domain's verbs.
---

# Writing Mockagen Stories

Before authoring anything, read the canonical design and examples so your code
matches the current `pkg/story` API and YAML grammar:

- Design & rationale: `docs/design/stories.md`
- Shell API & errors: `pkg/story/story.go`
- Smallest world template: `stories/ledger/world.go`
- Parameterized plot/population example: `test_data/story/commerce/tier.plot.yaml`
  and `test_data/story/commerce/tiers.population.yaml`
- Story schema example: `test_data/story/education/schema/enrollment.schema.yaml`

## Decide Which Layer to Touch

1. **New scenario in an existing world** (`commerce`, `education`, `finance`,
   `ledger`): write YAML only (`*.plot.yaml`, `*.population.yaml`, and any
   needed `*.schema.yaml`). Do not add Go verbs unless the domain truly lacks
   the action.
2. **New domain**: create a Go world under `stories/<domain>/`, wire it into
   the CLI and meta-tests, then add YAML plots, populations, and schemas under
   `test_data/story/<domain>/`.

## Design Rules

- **Keep the verb list small and closed.** A plot that varies counts, dates,
  rates, or tiers uses shell forms (`draw`, `chance`, `repeat`, `pick`) and
  population `params` + `lookup`, not a new verb per scenario.
- **Derive state from rows; do not cache it on handles.** Storing a running
  balance or count on a handle lets handle state drift from appended rows
  (see `stories/ledger/world.go`).
- **Separate catalog (`keep`) tables from per-cast tables.** Reference data
  built once per run goes in `keep` and is created in the population's
  `catalog:` section; per-cast rows are flushed and dropped after each cast
  so memory stays bounded.
- **Flush order is explicit.** Pass `flushOrder` (parents before children) to
  `story.NewWorld`; the shell does not topologically sort foreign keys.
- **Dates are `story.DateLayout` (`2006-01-02`) text cells.** Never hide
  `time.Time` values in rows.
- **Fail loudly on domain invariant violations.** Return
  `story.Fail(handleName, fmt.Errorf("%w: ...", story.ErrInvariant))`. Never
  silently clamp or drop a bad step.

## Workflow: Adding a New World

1. **Create `stories/<domain>/world.go`:**
   - Define `var world = newWorld()` and register it in `func init() {
     story.Register(world) }`.
   - Call `story.NewWorld("<domain>", flushOrder, keepTables)`.
   - Register each verb with typed `story.Param` entries (`KindString`,
     `KindInt`, `KindDate`, `KindBind`, `KindBindList`, `KindHandle`).
   - Use `story.Text(...)` for values and `story.Null()` for deliberate SQL
     `NULL` / JSON `null` cells (e.g. open-ended spans).
   - Follow `AGENTS.md`: doc comment on every non-test declaration explaining
     *why*, wrapped at 79 columns.
2. **Wire the world into the binary and meta-tests:**
   - Add a blank import `_ "github.com/catdevman/mockagen/stories/<domain>"`
     in `cmd/mockagen/story.go`.
   - Add the world's blank import, verb list, `flush`, and `keep` slices to
     `TestVocabularies` in `stories/examples_test.go`.
3. **Write `stories/<domain>/world_test.go`:**
   - Use standard library `testing` only, table-driven where appropriate.
   - Test valid multi-row relationships and every `story.ErrInvariant` failure
     path.
   - Test deterministic output for a fixed seed.

## Workflow: Writing Plots, Populations, and Schemas

1. **Plot (`test_data/story/<domain>/<name>.plot.yaml`):**
   - Envelope: `version: mockagen/v1`, `kind: Plot`, `world: <domain>`,
     `name: <name>`.
   - Prefer `params` + `draw` / `chance` / `lookup` over hardcoding numbers
     that belong to a population run.
2. **Population (`test_data/story/<domain>/<name>.population.yaml`):**
   - Envelope: `version: mockagen/v1`, `kind: Population`, `world: <domain>`,
     `name: <name>`, `seed: <int>`.
   - Each `mix` entry sets **either** `count:` (exact pinned casts, emitted
     first) **or** `weight:` (relative draw), never both.
   - Add the population file to `TestPopulationsCompile` in
     `stories/examples_test.go`.
3. **Schemas (`test_data/story/<domain>/schema/<table>.schema.yaml`):**
   - One `kind: Schema` file per table you want `mockagen story` to emit;
     tables without a schema are not written.
   - **Omit `type:` on story-owned columns** so an unset cell fails the run
     instead of being silently faked.
   - Include `type:` only on filler columns the story leaves blank.
   - Set `nullable: true` on any column where a verb writes `story.Null()`.
   - Keep schema files in their own subdirectory (not mixed with plot files,
     because `mockagen story -schemas <dir>` loads every YAML/JSON file in
     that directory as a `Schema`).

## Verification

Run all of these before finishing:

1. **Formatting and vet:**
   ```bash
   test -z "$(gofmt -l ./cmd ./pkg ./scripts ./stories)"
   go vet ./...
   go vet -tags=integration ./...
   ```
2. **Unit and example tests:**
   ```bash
   go test ./...
   ```
3. **CLI smoke test (when schemas exist):**
   ```bash
   go run ./cmd/mockagen story \
     -population test_data/story/<domain>/<name>.population.yaml \
     -schemas test_data/story/<domain>/schema \
     -format sql \
     -out "$(mktemp -d)"
   ```
   Repeat with `-format json` and inspect the generated rows for expected
   `NULL`/`null` handling, relationships, and filler values.
