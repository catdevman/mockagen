# Stories

mockagen can fill a column, and it can map a file onto one table. Neither of
those can make two rows belong to the same family, or make a refund point at
the order it undoes. This document designs the layer that does: a domain-empty
shell, a world written in Go once per use case, and plots that call a closed
list of verbs. The writers and the schema files stay the way out.

The shell, the worlds, and `mockagen story` for json and sql are in
the tree. Loading that SQL into postgres, the integration test in
[Phases](#phases), is not.

## Prior art

The idea of "fake rows that relate" is old. The idea of a reusable shell that
runs a plot you name, inside a population, and then hands ordinary rows to an
existing emitter, is not a product anyone ships. Building the first half
again would be a waste. Building the second half is the part that fits this
repo.

| Already exists | What it actually does | What it does not do |
|---|---|---|
| [Mockaroo](https://www.mockaroo.com/), Faker, today's mockagen | A plausible value per column. Mockaroo's relational path is generate a parent, upload it, and reference it. | A named situation. A child who left in November and came back in January. |
| factory_boy, factory_bot, Foundry, Laravel factories | Code that builds a parent and its children inside a test. | A saved plot, a mix of "10,000 ordinary and exactly 25 of this one," or output through four SQL dialects and a bulk loader. The story lives in the test suite. |
| [Benerator](https://www.benerator.de/) | A model-driven generator. Entities reference each other, distributions are declared, files and databases come out. The closest general-purpose ancestor. | A closed verb list with handles. A pinned plot inside an otherwise ordinary population. It is an XML application framework, and the story is the entity model. |
| TPC-H `dbgen`, TPC-DS | One compiled-in retail story. Customers, orders, and line items, with skew, at benchmark scale. | A second story. The school case would be a fork of the generator. |
| [Synthea](https://github.com/synthetichealth/synthea) | The closest cousin. One synthetic patient at a time, from birth, through disease modules that are state machines. Clinical states append to the record. Export to FHIR and CSV is a separate step. Seeds are first-class. A keep-module can discard patients who do not match. | Any domain but healthcare. The modules, the record, and the FHIR exporter are the product. |
| SDV, MOSTLY AI, Tonic, Gretel | Learn a joint distribution from a real extract and emit tables that correlate, sometimes with foreign keys intact. | A named plot. A run with no source data. Safe to point at a student table. |

Godog and Cucumber are not data generators. They are the binding pattern this
design copies: a runner that does not know the domain, and verbs implemented
once in code. Gherkin itself is the wrong grammar. A regex over English has
no handles, and a generative plot needs "the older child" to be a value the
next line can take.

## Why a mockagen version is worth it

Three properties have to be true together, or this should not be built.

The output of a story is an ordinary bag of rows for a table
[`schema.Schema`](../../pkg/schema/schema.go) already describes. From there,
[`importer.Sink`](../../pkg/importer/sink.go) and the
[`recordWriter`](../../cmd/mockagen/writer.go) implementations are the
emitter. A story does not grow a second SQL dialect, a second bulk loader, or
a second CSV writer. Synthea grows an exporter per standard because FHIR is
the product. Here the writers are already the product, and the integration
tests already prove the bytes load.

A plot is data. The Chen withdrawal is a file that calls four verbs. It is
checked in next to the schema files, it takes a seed, and the same run can
ask for that plot twenty-five times and for an ordinary household ten
thousand times. Factories can do the first. Benchmark generators can do the
second. Neither file is the same file.

The shell contains no `Household` and no `Invoice`. A new use case is a new
Go package that registers verbs and appends to bags. If the shell grows a
concept of family, the sales ledger cannot use it, and the claim that the
emitter is generic was false.

What is explicitly not a reason to build it: foreign-key-correct filler.
Benerator and the factory libraries already load. A medical simulator.
Synthea already simulates. Learning correlations from production. That needs
a real extract, and for a school it is the wrong tool on privacy grounds
alone.

## The three pieces

```
  plot file                         world (Go, once per domain)
  mid-year.move ------------.       enroll, withdraw, household
                            |            |
                            v            v
                      +------------------------+
                      |  shell                 |
                      |  values, seeds,        |
                      |  draw / chance,        |
                      |  repeat / pick, bags   |
                      +-----------+------------+
                                  |
                                  |  partial rows, one cast at a time
                                  v
                      schema files (facts + filler decisions)
                                  |
                                  v
                      existing writers: json, sql, csv, bulk, parquet, ...
```

**Shell.** Domain-empty. It holds the handle table, the scalars a plot
draws, the two seeds, the mix of weights and pinned counts, and one bag
of rows per table. It flushes bags in an order the world declared, then
drops the cast. It does not know why a row exists.

**World.** One Go package per use case. It publishes a closed verb list. Each
verb appends or amends rows. It owns the invariants: no attendance outside an
enrollment span, no refund quantity above the line it names. It declares the
flush order of its tables.

**Plot.** A file of verb calls. Handles are names the next call can use.
`repeat`, `pick`, `draw`, and `chance` are shell operations, not world
verbs, so every world gets them without reimplementing them.

The emitter stays generic because it never sees a verb. By the time it runs,
both a district and a ledger are bags of column values. The improbable
reading — one emitter that understands families and invoices — is not the
design.

## What already exists, and the gap it leaves

[`docs/design/import-tooling.md`](import-tooling.md) made the load-bearing
call: a schema file is one table, foreign keys are captured on
[`schema.ForeignKey`](../../pkg/schema/schema.go) and nothing orders a load,
and the importer writes files rather than opening a transaction. Stories do
not reopen that. A story produces several one-table bags. The schema files
stay one table each. Flush order is the world's list, not a graph walk of
those foreign keys. A walk would give referential integrity and no plot.

[`MockagenColumn.Formula`](../../pkg/mockagen/config.go) is parsed and
ignored. That is intra-row derivation, and it is still the right tool for
"email from the name you already chose" once someone builds it. A story that
needs a sibling does not go through `formula`. The household is several rows.

[`recordWriter`](../../cmd/mockagen/writer.go) takes one record at a time and
is documented to hold no more than that. The shell has to honor the same
bound. The cast for one household, or one customer, is resident. A million
students is a few hundred thousand households, one at a time. Attendance, the
table that is actually large, is stamped from spans the cast already decided.
It is not a second simulation.

Generation today is
[`generateFakes`](../../cmd/mockagen/main.go): each column draws on its own.
Story-written columns must not go through that path. Columns the plot did not
set still should, so a plot does not have to name a street. See [Filler](#filler).

## A plot

A plot file is YAML, same envelope as a schema file and a field map. The verb
set is whatever the named world registered. Unknown verbs fail at compile
time, before a row is drawn. There is no English and no regex.

```yaml
version: mockagen/v1
kind: Plot
world: education
name: mid-year-move
steps:
  - household: { bind: [older, younger], children: 2 }
  - enroll: { who: older, school: north, grade: 9, from: 2026-08-12 }
  - withdraw: { who: older, on: 2026-11-02 }
  - enroll: { who: older, school: south, from: 2027-01-06 }
```

`older` is a handle. It lives in the shell's table for the duration of one
cast and is not a column unless the world copies it into one. `north` and
`south` are handles the world bound while building the school catalog, which
happens once, before any household, and stays for the run. A verb receives
its arguments already resolved: the step `who: older` arrives as the child
the `household` verb stored under that name. A missing handle is a compile
error when the name is written in the file, and a runtime error when it is
produced by `pick`.

`repeat` and `pick` are shell forms, written as steps the world does not
implement:

```yaml
version: mockagen/v1
kind: Population
world: education
name: district-2026
seed: 20261102
mix:
  - plot: ordinary
    weight: 10000
  - plot: mid-year-move
    count: 25
catalog:
  - schools: { n: 2, bind: [north, south] }
```

`weight` is a relative draw. `count` is exact, and those casts are produced
first so a short run still contains every pinned plot. `seed` is the story
seed. The filler seed is derived from it and stored beside it in the run
record, so a failure can be replayed without reproducing the whole
population.

This is the Godog split with a closed vocabulary. New prose does not add a
verb. A plot that needs a verb the world has not published is a change to the
world, reviewed as Go. If every plot adds a function, the file format bought
nothing.

## Draws and chances

A plot that is one script can be run fifty times, and every copy withdraws
on the day the file wrote. "Up to three children, leave at this rate, more
often after 8th grade" is not a second script. The numbers are population
parameters. The plot only names them. The same shape is a shop: a tier is a
weighted label, the spend is an int drawn from the range named for that
label, and the return rate is the table entry for the label.

`draw` binds a scalar for the rest of the cast. An int is uniform between
`min` and `max`, both ends included. A label is a weighted choice, either
an inline list or a parameter table, walked in file order. A date is a
civil day between `from` and `to`. Either edge may be a date plus a day or
month offset, so the window moves when the population changes the enroll
date. `chance` runs its body with probability `p` percent. `p` may be a
number, a parameter, or `{ lookup, key }` against a table. `when` adds
`add` to `p` when a bound int compares with a number (`gt`, `ge`, `lt`,
`le`, `eq`). A result outside 0..100 fails the cast. A sure chance, 0 or
100, does not draw, so moving a rate between those two does not shift
later ids.

A verb argument and `repeat`'s `n` may name a scalar instead of a literal.
Compile still checks the kind. The world receives the number or the day.

The risk population sets the rates. `unenroll` is 0 and `extra` is 100, so
a child in grade 8 or below stays and a child above 8 leaves on a day three
to four months after `start`. The household is opened with `as`, and
`child` adds one child per pass of a `repeat` whose `n` is the drawn count.
The tier population sets a spend range and a return rate per label. Medium
returns. The other two tiers do not. Editing the parameter changes the
story. The verbs do not.

```yaml
# education/risk.plot.yaml
- draw: { bind: kids, min: kids_min, max: kids_max }
- repeat:
    n: kids
    do:
      - child: { household: home, bind: kid }
      - draw: { bind: grade, min: grade_min, max: grade_max }
      - enroll: { who: kid, school: north, grade: grade, from: start }
      - chance:
          p: unenroll
          add: extra
          when: { name: grade, gt: grade_cut }
          do:
            - draw:
                bind: left
                from: { date: start, months: months_min }
                to: { date: start, months: months_max }
            - withdraw: { who: kid, on: left }
```

```yaml
# commerce/tier.plot.yaml
- draw: { bind: tier, weighted: tier_weight }
- draw:
    bind: spent
    min: { lookup: spend_min, key: tier }
    max: { lookup: spend_max, key: tier }
- line: { order: ord, sku: mug, qty: spent, bind: line }
- chance:
    p: { lookup: return_rate, key: tier }
    do:
      - draw:
          bind: returned
          from: { date: start, days: return_min_days }
          to: { date: start, days: return_max_days }
      - refund: { line: line, qty: 1, on: returned }
```

## A world

A world registers verbs and a flush order. The education world, sketched at
the size that proves the shell, publishes:

| Verb | Handles it binds | Rows it touches | Invariant |
|---|---|---|---|
| `schools` | the names in `bind` | `organization` | Run once, before households. |
| `household` | one handle per child, or `as` | `person`, `guardian_relationship` | Children share the household id. `as` opens an empty household. |
| `child` | the child | `person`, `guardian_relationship` | One child on a household opened with `as`. Births are a year apart, oldest first. |
| `enroll` | none | `enrollment` | `from` is after the child's birth date. The span is open. Grade is an int. |
| `withdraw` | none | `enrollment` | Closes the open span for that child. A second open span is a story bug, returned as an error. |

Attendance and marks are not verbs in the first cut. They are a pass the
world runs at the end of the cast: for each closed or open span, one
attendance row per school day inside the span. That pass is still world code.
It is not a verb, because a plot should not have to ask for the boring days.
A later verb can override a single day ("absent on 2026-09-14") by amending a
row the pass already staged.

The commerce world is the evidence the shell is empty. It publishes
`customer`, `order`, `line`, and `refund`. A purchase is an order plus
its lines. A return is a refund of one line, and it refuses a quantity
above what that line still has. Flush order is product, customer,
order, line, refund. Nothing in the shell changes between this package
and the education package.

The ledger world is the check that those two shapes were not the
shell. A household shares an id. A refund caps a number on one row a
handle already names. A transfer does neither: it appends two entry
rows that carry the same transfer id, and it will not do that until
it has added the entries already written on the source account. The
balance is that sum. It is not a column, and the shell does not keep
one. The verbs are `customer`, `account`, `deposit`, and `transfer`.
Flush order is customer, account, entry.

```yaml
version: mockagen/v1
kind: Plot
world: ledger
name: move-to-savings
steps:
  - customer: { bind: chen }
  - account: { who: chen, kind: checking, bind: checking, opening: 500 }
  - account: { who: chen, kind: savings, bind: savings }
  - deposit: { account: checking, amount: 200, on: 2026-03-01 }
  - transfer: { from: checking, to: savings, amount: 150, on: 2026-03-04 }
```

`opening` is an entry, not a balance stored on the account. A later
verb that trusted a column would drift from the entries the moment a
transfer wrote only one of its legs.

The finance world is a district chart in the Ed-Fi finance shape.
The catalog publishes the agency, the dimension codes, and one shared
chart. Each cast is a school: one local account per chart account,
then budget and actual, and encumbrance, payroll, or contracted staff
where that account calls for them. Payroll and contracted staff are
sums of transactions, not a staff roster. The shell keeps a whole
table or none of it, so a school is its own table rather than another
row of the agency. Actuals start under the budget. `overrun` is a
world verb. The plot reaches it through `chance`, and only the
supplies and purchased-service lines are flagged, so a salary cannot
cross its budget. The shell still has no notion of a balance.

The columns are the Ed-Fi fields, flattened. Writers emit a column
bag, so a chart reference is `chart_account_identifier` and
`chart_fiscal_year` rather than a nested object. Account identifiers
follow the Ed-Fi example: fund, object, then function, with NCES
titles on the dimension rows.

Amounts are whole dollars. The fiscal year closes on June 30, and the
budget is dated July 1 of the year before. A dimension the account
does not use is NULL. An absent cell would be filled, and the account
would gain a fund it does not have. `district-fy2026` draws ten
schools against a chart of twelve. The year and the encumbrance
percent are literals on the catalog step: the catalog is compiled
before population params are in scope. School size and the overspend
chance stay in params, which is where a rate belongs.

These worlds were written against the same shell. No shared base
type appeared, so nothing was extracted. A later world that needs a
shell change has to justify it against them. Finance did not need
one: the overspend rule lives in `overrun`.

Ids are assigned by the world, from the story seed, and stored on the rows.
The shell does not have an identity policy. Identity columns that the schema
marks `identity: true` stay unset, matching the importer's rule that an
identity column is omitted so the database default fires. A world that needs
the value later in the cast, to put into a foreign key, assigns its own id
into a normal column and does not use a database identity for that column.
This split should be stated on the verb's doc comment the first time it
comes up, because it is the interaction most likely to be "fixed" differently
in each world.

## Filler

A verb writes the columns that carry the plot. A household verb sets ids,
names it intends to share, and birth dates. It does not set a street. The
shell fills the remaining columns from the schema file's generator decisions,
using the filler seed, through the same type catalog
[`schema.Render`](../../pkg/schema/schema.go) already checks.

Rules, in order:

- A column the world set is left alone, including a deliberate blank.
- An identity column the world left unset is omitted, not filled.
- Any other column is drawn from its generator type. An unresolved type is
  `schema.ErrUnresolvedType`, the same error Render already returns. A story
  does not soften that.
- Filler draws happen after the world has finished the cast, so a faker call
  cannot run before the plot has decided the row exists.

The filler is what keeps plots short. It is also how today's column generator
survives. `formula` staying unimplemented does not block stories. A derived
email can be a world decision later, or a formula later. It is not a shell
feature.

## Seeds and the bound on memory

Two seeds, both integers stored on the run.

The story seed feeds handle allocation, `pick`, and every value a verb
chooses: which school, which day, which template. Re-running it rebuilds the
Chen withdrawal on 2026-11-02. A profile fixture in another project can depend
on that.

The filler seed feeds only the generator catalog. Re-seeding it changes
street names and leaves the plot alone. Tests that assert the plot must not
assert filler text.

One cast is in memory at a time. Bags for large tables are flushed at cast
boundaries when the flush order allows it, which for attendance it does:
attendance references enrollment, and both belong to the cast. The school
catalog is the exception. It is built once and kept, and it is small because
the population file says how many schools there are. A world that tries to
keep every person in a map across casts will blow the bound. The shell does
not prevent that. A test with a large `weight` and a counting writer does,
by failing when resident rows grow with the population instead of with the
cast.

## Errors

Compile, then run. Compile fails on an unknown verb, a verb argument the
world's signature does not take, a handle used before it is bound, a `count`
and a `weight` on the same mix entry, and a world name that was not
registered. No rows are written.

Run fails on an invariant the world returns. The error names the plot, the
step index, and the handle. The default is abort, same spirit as a field
map's `on_error: abort`. Skipping a broken cast would hide the only twenty-five
copies of the plot someone asked to see. There is no `skip_row` in v1.

## Phases

Each phase is shippable on its own and leaves the generator's command
untouched. Tests are standard-library, table-driven, expected values inline,
in the style of [`TestSQLWriterDialects`](../../cmd/mockagen/writer_test.go).

**1. Shell and one world, no files.** A Go test builds the mid-year plot by
calling verbs directly. It asserts two enrollment spans for `older`, one
closed on 2026-11-02, a shared household, and no attendance outside a span.
A second test runs the plot twice with the same story seed and compares the
story columns. No CLI, no YAML. This is the phase that proves the world can
tell the story. If this is awkward, the file format is not the problem.

**2. Plot files.** Decode `kind: Plot` and `kind: Population` with the same
two-pass envelope as schema files. The education world registers its verbs in
a table the decoder checks. Unknown keys fail, as they do on a field map.
The phase 1 assertions move to a checked-in YAML plot and stay byte-identical
on the story columns.

**3. Emit.** `mockagen story` takes `-population`, `-schemas` (one schema
file, or a directory of them), `-format json` or `-format sql`, and
`-out`. It writes one file per schema. The schema name is the world's
table name. Columns are that file's columns, in file order, unless every
column has an ordinal, in which case the order is the database's, the
same rule as [`schema.Render`](../../pkg/schema/schema.go). An identity
column is left out of the insert list. A cell the world set is written
as the world set it. A deliberate NULL is SQL NULL and JSON null, and
filler does not replace it. The command calls the same writers as `gen`.
Only json and sql are accepted: an open end date has to stay null, and
the other writers have no null. A nil `*string` is how a story row asks
the sql writer for NULL. `generateFakes` still passes plain strings, so
a generated file is unchanged. Checks before the write are nullability,
length, numeric scale, and enums. Loading that SQL into postgres, the
way [`integration_test.go`](../../cmd/mockagen/integration_test.go)
already loads generated SQL, is still open.

**4. Mix.** `weight` and `count` in the population file. A test with
`count: 2` on the mid-year plot and `weight: 10` on ordinary asserts exactly
two withdrawals and a total household count that matches the draw. Pinned
plots are generated before weighted ones.

Commerce, ledger, and finance are in the tree beside education. They
were written with the shell, not after it, because that is the only
way to see whether another verb list bends it. They did not.
`mockagen story` writes the cells through the json and sql writers. A
postgres load of that SQL is the part still open.

A TUI is out. The import work earned a TUI by having a finished
non-interactive command first. Stories follow the same order, and they may
never need a screen. A plot file is short.

## What stays out

- Gherkin, or any step language parsed from English.
- A state-machine module builder in the Synthea sense. A verb may be
  implemented internally however it likes. The file format is calls, not
  states and transitions.
- An LLM in the run path. Drafting a plot by hand is the point of the file
  being small.
- Training on a real extract.
- A multi-table schema file, a foreign-key load-order solver, or a live
  database sink. Those were deferred in the import design and this does not
  smuggle them back.
- Sharing casts across the process. One cast, then flush, then drop.
- `on_error: skip`.

## Working on it

The shell is `pkg/story`. The example worlds sit outside that package,
under `stories/`: `education`, `commerce`, `ledger`, and `finance`.
Plot YAML lives under `test_data/story/`. The enrollment schema is
`test_data/story/education/schema/enrollment.schema.yaml`. The finance
schemas, one file per table, are `test_data/story/finance/schema/`.
`mockagen story` reads those schemas when the format is json or sql.
[`generateFakes`](../../cmd/mockagen/main.go) does not call the shell.
The story subcommand is the one place the binary imports a world, so a
story experiment still cannot change generation.
`risk`, `tier`, and `district-fy2026` keep their rates in `params`.

The first review question is whether `enroll` and `withdraw` can express the
mid-year move without a fifth verb. If they can, the vocabulary is the right
size. If the test starts adding `transfer` as sugar, keep it as sugar in the
plot file only if it compiles down to `withdraw` plus `enroll`. A sugar verb
implemented beside them will drift from the two it was meant to abbreviate.
