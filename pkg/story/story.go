// Package story turns a plot into rows a writer already understands.
//
// generateFakes draws each column on its own, so two rows cannot share a
// household or point a refund at the purchase it undoes. This package is
// the missing piece: a shell that binds handles, keeps one cast of rows,
// and fills only the columns the plot left blank. The shell has no
// household type and no account type. A use case is a World of verbs in
// another package. By the time a row leaves, it is text cells keyed by
// column name, which is the shape the existing writers already emit.
package story

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// Version is the only envelope version a plot or a population may
	// name. There is no older file to keep reading.
	Version = "mockagen/v1"

	// DateLayout is how a world writes a day into a cell. Writers emit
	// text, so a date the next verb has to compare must be this layout
	// and not a time.Time hiding in the row.
	DateLayout = "2006-01-02"
)

var (
	// ErrUnknownVerb is a step whose name the world did not register
	// and which is not one of the shell's own forms.
	ErrUnknownVerb = errors.New("unknown verb")

	// ErrUnknownArg is a key the verb's signature does not take.
	// A removed argument has to fail here, or it sits in the file
	// looking like it still does something.
	ErrUnknownArg = errors.New("unknown argument")

	// ErrMissingArg is a required argument the step left out.
	ErrMissingArg = errors.New("missing argument")

	// ErrUnbound is a handle or a scalar used before any step bound
	// it. Compile reports this when the name is written in the file.
	// Run reports it when a repeat dropped it and the body did not
	// bind it again.
	ErrUnbound = errors.New("unbound handle")

	// ErrRebind is a handle bound twice. A repeat may bind the same
	// name on purpose; a straight-line plot may not, because the
	// second binding would make the earlier line lie.
	ErrRebind = errors.New("handle already bound")

	// ErrBadMix is a population entry that sets both weight and count,
	// or neither. Weight is a draw and count is exact, and one entry
	// cannot be both.
	ErrBadMix = errors.New("mix entry needs weight or count")

	// ErrUnknownWorld is a world name nothing registered.
	ErrUnknownWorld = errors.New("unknown world")

	// ErrUnknownKind is an envelope kind other than Plot or Population.
	ErrUnknownKind = errors.New("unknown kind")

	// ErrBadValue is an argument that does not match the verb's kind:
	// a date where an int belongs, a handle list of the wrong length
	// at runtime, a repeat count the shell will not run.
	ErrBadValue = errors.New("bad argument")

	// ErrInvariant is a rule the world refused. The shell wraps it
	// with the plot, the step, and the handle, then aborts the run.
	// Skipping the cast would hide the few copies of the plot the
	// population asked for by count.
	ErrInvariant = errors.New("invariant")

	// ErrDecoding is a file that is not the YAML shape a plot has.
	ErrDecoding = errors.New("decoding story")

	// ErrFormat is a file extension this package does not read.
	// Plots are YAML, same as the design's envelope, and a JSON plot
	// would be a second grammar for the same steps.
	ErrFormat = errors.New("unsupported story format")
)

// Kind is the shape of one verb argument. The shell coerces YAML to
// these and nothing else, so a world cannot sneak a nested structure
// in through an untyped map.
type Kind uint8

const (
	// KindString is text the world stores as a column.
	KindString Kind = iota
	// KindInt is a count or an amount. Floats are rejected so a
	// quantity cannot be truncated into a different story.
	KindInt
	// KindDate is a civil day. The clock does not survive compile.
	KindDate
	// KindBind is one handle name this step introduces.
	KindBind
	// KindBindList is several handle names this step introduces.
	// Household binds one name per child this way.
	KindBindList
	// KindHandle is a name some earlier step bound. The verb receives
	// the value that step stored, not the name.
	KindHandle
)

// Param is one named argument of a verb. Required is enforced at
// compile, before a row is drawn.
type Param struct {
	Name     string
	Kind     Kind
	Required bool
}

// Verb is one word a world publishes. Call appends or amends rows.
// The shell has already checked the signature and resolved handles.
type Verb struct {
	Name   string
	Params []Param
	Call   func(*Cast, Args) error
}

// World is one use case: a closed verb list and the order its tables
// flush in. keep tables survive across casts (a school catalog). Every
// other table is dropped when the cast flushes, which is what keeps a
// long population from resident memory.
type World struct {
	name   string
	flush  []string
	known  map[string]bool
	keep   map[string]bool
	verbs  map[string]Verb
	finish func(*Cast) error
}

// NewWorld builds a world that has not registered any verbs yet.
// flush is the only table order the rows will ever leave in. A keep
// name that is not in that list is a programmer error: the catalog
// would sit in memory and never reach a writer.
func NewWorld(name string, flush []string, keep []string) *World {
	if name == "" {
		panic("story: world has no name")
	}
	if len(flush) == 0 {
		panic("story: world " + name + " has no flush order")
	}
	known := make(map[string]bool, len(flush))
	order := make([]string, 0, len(flush))
	for _, t := range flush {
		if t == "" || known[t] {
			panic("story: world " + name + " has a bad flush name")
		}
		known[t] = true
		order = append(order, t)
	}
	kept := make(map[string]bool, len(keep))
	for _, t := range keep {
		if !known[t] {
			panic("story: world " + name + " keeps " + t + " which is not flushed")
		}
		kept[t] = true
	}
	return &World{
		name:  name,
		flush: order,
		known: known,
		keep:  kept,
		verbs: map[string]Verb{},
	}
}

// Name is the string a plot file's world key has to match.
func (w *World) Name() string { return w.name }

// Flush is the table order, catalog tables included. Callers that
// guard the vocabulary against a quiet new table compare this list.
func (w *World) Flush() []string { return append([]string(nil), w.flush...) }

// Keep is the subset of Flush that survives a cast. Schools do.
// People do not.
func (w *World) Keep() []string {
	var out []string
	for _, t := range w.flush {
		if w.keep[t] {
			out = append(out, t)
		}
	}
	return out
}

// Verbs is the closed list. The order is not the registration order;
// a test that wants a stable line sorts the names.
func (w *World) Verbs() []string {
	out := make([]string, 0, len(w.verbs))
	for name := range w.verbs {
		out = append(out, name)
	}
	return out
}

// Verb publishes v. repeat, pick, draw, and chance are shell forms,
// so a world that registers one would make the file's meaning depend
// on which package was imported. A duplicate name is the same class
// of mistake.
func (w *World) Verb(v Verb) {
	if v.Name == "" || reservedVerb(v.Name) {
		panic("story: verb name is empty or reserved")
	}
	if v.Call == nil {
		panic("story: verb " + v.Name + " has no call")
	}
	if _, ok := w.verbs[v.Name]; ok {
		panic("story: duplicate verb " + v.Name)
	}
	seen := map[string]bool{}
	for _, p := range v.Params {
		if p.Name == "" || seen[p.Name] {
			panic("story: verb " + v.Name + " has a bad param")
		}
		seen[p.Name] = true
		switch p.Kind {
		case KindString, KindInt, KindDate, KindBind, KindBindList, KindHandle:
		default:
			panic("story: verb " + v.Name + " has an unknown param kind")
		}
	}
	w.verbs[v.Name] = v
}

// reservedVerb reports a name the shell parses itself. A world verb
// with one of these names would hide the form, or the form would hide
// the verb, depending on import order.
func reservedVerb(name string) bool {
	switch name {
	case "repeat", "pick", "draw", "chance":
		return true
	default:
		return false
	}
}

// Finish is a pass the world runs after the last step and before
// filler. Education stamps attendance here. It is not a verb because
// a plot should not have to ask for the boring days.
func (w *World) Finish(fn func(*Cast) error) { w.finish = fn }

// Cell is one column the world has decided. Present distinguishes an
// unset column, which filler may draw, from a deliberate blank or
// NULL, which filler must leave alone. Text is what a writer emits.
type Cell struct {
	Present bool
	Null    bool
	Text    string
}

// Text is a set column. An empty string is a deliberate blank, so
// callers that want NULL use Null instead.
func Text(s string) Cell { return Cell{Present: true, Text: s} }

// Blank is a set empty string. Filler will not replace it.
func Blank() Cell { return Cell{Present: true} }

// Null is a deliberate SQL NULL. An open enrollment's end date is
// Null rather than absent, because an absent column would be filled
// with a random day and the span would quietly close.
func Null() Cell { return Cell{Present: true, Null: true} }

// Date formats a civil day in DateLayout.
func Date(t time.Time) Cell {
	return Text(civil(t).Format(DateLayout))
}

// ParseDate reads a cell written by Date.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: date %q", ErrBadValue, s)
	}
	return t, nil
}

// civil drops the clock. A YAML timestamp and a time.Time a test built
// have to compare equal as days, or the same plot would withdraw on
// two different dates depending on which parser built it.
func civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Row is one record. Cells is keyed by column name because the plot
// does not emit columns in writer order; a later emitter walks the
// schema for that.
type Row struct {
	Cells map[string]Cell
}

// Cell returns the column and whether the world or the filler set it.
func (r Row) Cell(col string) (Cell, bool) {
	c, ok := r.Cells[col]
	if !ok || !c.Present {
		return Cell{}, false
	}
	return c, true
}

// Text is the column's text, or empty when it is unset or NULL.
func (r Row) Text(col string) string {
	c, ok := r.Cell(col)
	if !ok || c.Null {
		return ""
	}
	return c.Text
}

// Args is the coerced argument list of one step. A missing optional
// argument is not in the map; Has reports that, so a zero amount can
// still be told from an amount the plot did not mention.
type Args struct {
	vals map[string]argVal
}

// argVal is one storage for every argument kind. A field per
// world would put those worlds in the shell.
type argVal struct {
	kind Kind
	s    string
	list []string
	n    int
	t    time.Time
	ref  any
}

// Has reports whether the step wrote this argument.
func (a Args) Has(name string) bool {
	_, ok := a.vals[name]
	return ok
}

// String is a KindString value.
func (a Args) String(name string) string { return a.vals[name].s }

// Name is a KindBind or KindHandle name as it appeared in the file.
// The bound object is Ref, not Name.
func (a Args) Name(name string) string { return a.vals[name].s }

// Names is a KindBindList.
func (a Args) Names(name string) []string { return a.vals[name].list }

// Int is a KindInt value.
func (a Args) Int(name string) int { return a.vals[name].n }

// Date is a KindDate value, already reduced to a civil day.
func (a Args) Date(name string) time.Time { return a.vals[name].t }

// Ref is the value a KindHandle was bound to.
func (a Args) Ref(name string) any { return a.vals[name].ref }

// Cast is one pass through a plot. Handles bound here die when the
// cast flushes. Handles bound while the catalog was built live on the
// session and stay visible to Lookup.
type Cast struct {
	sess    *Session
	rng     rng
	handles map[string]any
	values  map[string]scalar
	bags    map[string][]Row
}

// rng is the story-seed stream for one cast. It is an interface so a
// test can see draws without exporting the PCG.
type rng interface {
	Uint64() uint64
	IntN(int) int
}

// Uint64 draws from the story seed. Worlds format their own ids from
// it. The shell has no identity policy: a schema identity column stays
// unset so the database can fill it, and a world that must write the
// id into a later foreign key makes the text itself.
func (c *Cast) Uint64() uint64 { return c.rng.Uint64() }

// Bind stores v under name for the rest of this cast. A catalog name
// is not overwritable: a plot that binds "north" would make the school
// catalog lie for every later step.
func (c *Cast) Bind(name string, v any) error {
	if name == "" {
		return fmt.Errorf("%w: empty handle", ErrBadValue)
	}
	if _, ok := c.sess.catalog[name]; ok {
		return &Error{Handle: name, Step: -1, Err: ErrRebind}
	}
	if _, ok := c.handles[name]; ok {
		return &Error{Handle: name, Step: -1, Err: ErrRebind}
	}
	if c.handles == nil {
		c.handles = map[string]any{}
	}
	c.handles[name] = v
	return nil
}

// Lookup resolves a handle from the cast and then the catalog.
func (c *Cast) Lookup(name string) (any, bool) {
	if v, ok := c.handles[name]; ok {
		return v, true
	}
	v, ok := c.sess.catalog[name]
	return v, ok
}

// Append adds one row. keep tables go to the session, because a school
// has to outlive the cast that built the catalog. Any other table stays
// on the cast and is dropped after flush. An unknown table is refused
// so a typo cannot build a bag the flush list will never write.
func (c *Cast) Append(table string, cells map[string]Cell) error {
	if !c.sess.world.known[table] {
		return fmt.Errorf("%w: table %q is not flushed", ErrInvariant, table)
	}
	row := Row{Cells: cloneCells(cells)}
	if c.sess.world.keep[table] {
		c.sess.keep[table] = append(c.sess.keep[table], row)
		return nil
	}
	if c.bags == nil {
		c.bags = map[string][]Row{}
	}
	c.bags[table] = append(c.bags[table], row)
	return nil
}

// Rows is the live bag for table. A keep table returns the catalog.
// The slice is the shell's own, so a world amends through Set rather
// than by appending to what it was handed.
func (c *Cast) Rows(table string) []Row {
	if c.sess.world.keep[table] {
		return c.sess.keep[table]
	}
	return c.bags[table]
}

// Set writes one cell of a cast row. Catalog rows are refused: the
// population built them once, and a later cast must not rewrite a
// school while flushing a household.
func (c *Cast) Set(table string, i int, col string, cell Cell) error {
	if c.sess.world.keep[table] {
		return fmt.Errorf("%w: table %q is catalog", ErrInvariant, table)
	}
	rows := c.bags[table]
	if i < 0 || i >= len(rows) {
		return fmt.Errorf("%w: row %d of %q", ErrInvariant, i, table)
	}
	if rows[i].Cells == nil {
		rows[i].Cells = map[string]Cell{}
	}
	rows[i].Cells[col] = cell
	return nil
}

// cloneCells copies the map passed to Append. Sharing it would
// let the next row overwrite the previous one.
func cloneCells(in map[string]Cell) map[string]Cell {
	out := make(map[string]Cell, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Error is a compile or run failure that can name the plot, the step,
// and the handle. Step is -1 when the failure is not a step.
type Error struct {
	Plot   string
	Step   int
	Handle string
	Err    error
}

// Error renders the fields the design says a run failure must name.
func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("story:")
	if e.Plot != "" {
		b.WriteString(" plot ")
		b.WriteString(e.Plot)
	}
	if e.Step >= 0 {
		fmt.Fprintf(&b, " step %d", e.Step)
	}
	if e.Handle != "" {
		b.WriteString(" handle ")
		b.WriteString(e.Handle)
	}
	b.WriteString(": ")
	if e.Err != nil {
		b.WriteString(e.Err.Error())
	}
	return b.String()
}

// Unwrap lets errors.Is see ErrInvariant and the other sentinels.
func (e *Error) Unwrap() error { return e.Err }

// Fail is how a verb attaches the handle a rule was about. The runner
// fills in the plot and the step, which the verb does not know.
func Fail(handle string, err error) error {
	return &Error{Step: -1, Handle: handle, Err: err}
}

// wrap fills in the plot and the step on an error that already
// names a handle. It does not replace a step an inner call set.
func wrap(plot string, step int, err error) error {
	if err == nil {
		return nil
	}
	var se *Error
	if errors.As(err, &se) {
		if se.Plot == "" {
			se.Plot = plot
		}
		if se.Step < 0 {
			se.Step = step
		}
		return se
	}
	return &Error{Plot: plot, Step: step, Err: err}
}
