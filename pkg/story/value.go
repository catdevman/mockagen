package story

import (
	"fmt"
	"math"
	"time"

	yaml "gopkg.in/yaml.v3"
)

// valueKind is the scalar a plot can name. A handle stays a world
// object. These are the numbers and days a later step reads back,
// which a row cell cannot be: the shell never reads a cell.
type valueKind uint8

const (
	valInt valueKind = iota
	valLabel
	valDate
)

// scalar is one named value. Tables stay beside it: a rate table is
// not a value a verb argument can take, it is only something a draw
// or a chance looks up.
type scalar struct {
	kind valueKind
	n    int
	s    string
	t    time.Time
}

// kv is one entry of a parameter table, in file order. Map iteration
// would make a weighted draw depend on the runtime's bucket order.
type kv struct {
	label string
	n     int
}

// paramSet is the population's named numbers. Scalars and tables share
// a namespace with handles, so a parameter cannot quietly hide a school.
type paramSet struct {
	scalars map[string]scalar
	tables  map[string][]kv
}

// valScope is which scalars are visible at this point in the plot.
// Params start out in it and locked. A draw adds a name for later steps.
type valScope struct {
	ints   map[string]bool
	labels map[string]bool
	dates  map[string]bool
	tables map[string]bool
}

// newScope builds an empty scope. Compile always has one, so a missing
// parameter and a missing draw fail the same way.
func newScope() *valScope {
	return &valScope{
		ints:   map[string]bool{},
		labels: map[string]bool{},
		dates:  map[string]bool{},
		tables: map[string]bool{},
	}
}

// has reports whether name is any scalar or table. Handle bindings live
// in the walk's own map; this one is only values.
func (sc *valScope) has(name string) bool {
	return sc.ints[name] || sc.labels[name] || sc.dates[name] || sc.tables[name]
}

// set records the kind a draw just introduced. A repeat body is compiled
// once, so a name it rebinds keeps the kind of that single walk.
func (sc *valScope) set(name string, kind valueKind) {
	delete(sc.ints, name)
	delete(sc.labels, name)
	delete(sc.dates, name)
	switch kind {
	case valInt:
		sc.ints[name] = true
	case valLabel:
		sc.labels[name] = true
	case valDate:
		sc.dates[name] = true
	}
}

// drawShape is which of the three draws a step is. One shell form
// covers them so a world does not grow a verb per distribution.
type drawShape uint8

const (
	drawInt drawShape = iota
	drawLabel
	drawDate
)

// amount is a number that may still be a name. A literal is known at
// compile. A ref and a lookup are known when the step runs, because
// the cast has drawn the key by then.
type amount struct {
	mode  amountMode
	n     int
	ref   string
	table string
	key   string
}

type amountMode uint8

const (
	amtLiteral amountMode = iota
	amtRef
	amtLookup
)

// dateEdge is one side of a date window. The base is a civil day, and
// months and days are added with time.AddDate so "three months after
// the enroll date" survives a population that changes the enroll date.
type dateEdge struct {
	ref    string
	t      time.Time
	months amount
	days   amount
}

// drawSpec is a compiled draw. The shape says which fields are live.
type drawSpec struct {
	shape      drawShape
	min        amount
	max        amount
	weights    []kv
	weightFrom string
	from       dateEdge
	to         dateEdge
}

// chanceSpec is a compiled chance. add is applied only when when
// matches. A chance with neither is a flat percent.
type chanceSpec struct {
	p      amount
	hasAdd bool
	add    amount
	when   *compareSpec
}

// compareSpec is the only condition the shell has. The two stories
// need "grade above a cut" and a rate looked up by label. The lookup
// is the amount. This is the comparison.
type compareSpec struct {
	name  string
	op    string
	right amount
}

// decodeParams reads the population's params mapping. Key order of a
// table is the order the file wrote, which is the order a weighted
// draw walks.
func decodeParams(n *yaml.Node) (paramSet, error) {
	ps := paramSet{scalars: map[string]scalar{}, tables: map[string][]kv{}}
	if n == nil || n.Kind == 0 {
		return ps, nil
	}
	if n.Kind != yaml.MappingNode {
		return paramSet{}, fmt.Errorf("%w: params", ErrDecoding)
	}
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i].Value
		if key == "" || ps.named(key) || ps.hasTable(key) {
			return paramSet{}, fmt.Errorf("%w: param %s", ErrBadValue, key)
		}
		val := n.Content[i+1]
		switch val.Kind {
		case yaml.ScalarNode:
			sc, err := decodeScalar(val)
			if err != nil {
				return paramSet{}, err
			}
			ps.scalars[key] = sc
		case yaml.MappingNode:
			table, err := decodeTable(val)
			if err != nil {
				return paramSet{}, err
			}
			ps.tables[key] = table
		default:
			return paramSet{}, fmt.Errorf("%w: param %s", ErrBadValue, key)
		}
	}
	return ps, nil
}

// named reports whether key was already stored. The zero scalar is a
// real int zero, so the scalars map's presence has to be checked
// separately from the kind.
func (ps paramSet) named(key string) bool {
	_, ok := ps.scalars[key]
	return ok
}

func (ps paramSet) hasTable(key string) bool {
	_, ok := ps.tables[key]
	return ok
}

// decodeScalar accepts an int, a civil date, or a label. A float is
// rejected so a rate cannot be truncated into a different story.
func decodeScalar(n *yaml.Node) (scalar, error) {
	var v any
	if err := n.Decode(&v); err != nil {
		return scalar{}, fmt.Errorf("%w: %v", ErrDecoding, err)
	}
	if i, ok := asInt(v); ok {
		return scalar{kind: valInt, n: i}, nil
	}
	if t, ok := asDate(v); ok {
		return scalar{kind: valDate, t: civil(t)}, nil
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return scalar{}, fmt.Errorf("%w: param", ErrBadValue)
	}
	return scalar{kind: valLabel, s: s}, nil
}

// decodeTable reads a label-to-int mapping in file order. A negative
// entry is refused here. Zero is allowed, because a return rate of
// zero is a real rate; a weight of zero is refused when a draw uses
// the table.
func decodeTable(n *yaml.Node) ([]kv, error) {
	if len(n.Content) == 0 {
		return nil, fmt.Errorf("%w: empty table", ErrBadValue)
	}
	out := make([]kv, 0, len(n.Content)/2)
	seen := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		label := n.Content[i].Value
		if label == "" || seen[label] {
			return nil, fmt.Errorf("%w: table key %q", ErrBadValue, label)
		}
		seen[label] = true
		var v any
		if err := n.Content[i+1].Decode(&v); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDecoding, err)
		}
		num, ok := asInt(v)
		if !ok || num < 0 {
			return nil, fmt.Errorf("%w: table %s", ErrBadValue, label)
		}
		out = append(out, kv{label: label, n: num})
	}
	return out, nil
}

// install copies parameters into the scope and locks their names.
// A draw that reuses unenroll would make the rate a cast just wrote
// look like the population's rate.
func (ps paramSet) install(bound, locked map[string]bool, sc *valScope) error {
	for name, v := range ps.scalars {
		if bound[name] {
			return fmt.Errorf("%w: param %s", ErrRebind, name)
		}
		bound[name] = true
		locked[name] = true
		sc.set(name, v.kind)
	}
	for name := range ps.tables {
		if bound[name] || sc.has(name) {
			return fmt.Errorf("%w: param %s", ErrRebind, name)
		}
		bound[name] = true
		locked[name] = true
		sc.tables[name] = true
	}
	return nil
}

// compileAmount accepts a literal int, the name of an int already in
// scope, or a table lookup keyed by a label already in scope.
func compileAmount(v any, sc *valScope) (amount, error) {
	if n, ok := asInt(v); ok {
		return amount{mode: amtLiteral, n: n}, nil
	}
	if s, ok := v.(string); ok && s != "" {
		if sc.ints[s] {
			return amount{mode: amtRef, ref: s}, nil
		}
		return amount{}, fmt.Errorf("%w: %s", ErrBadValue, s)
	}
	m, ok := stringMap(v)
	if !ok {
		return amount{}, fmt.Errorf("%w: amount", ErrBadValue)
	}
	if len(m) != 2 {
		return amount{}, fmt.Errorf("%w: amount", ErrBadValue)
	}
	table, ok := m["lookup"].(string)
	key, ok2 := m["key"].(string)
	if !ok || !ok2 || table == "" || key == "" || !sc.tables[table] || !sc.labels[key] {
		return amount{}, fmt.Errorf("%w: lookup", ErrBadValue)
	}
	return amount{mode: amtLookup, table: table, key: key}, nil
}

// compileEdge accepts a civil day, the name of a date, or a date plus
// a day and month offset. The offset is what lets a withdraw window
// move when the population changes the enroll date.
func compileEdge(v any, sc *valScope) (dateEdge, error) {
	if t, ok := asDate(v); ok {
		return dateEdge{t: civil(t)}, nil
	}
	if s, ok := v.(string); ok && s != "" {
		if sc.dates[s] {
			return dateEdge{ref: s}, nil
		}
		return dateEdge{}, fmt.Errorf("%w: %s", ErrBadValue, s)
	}
	m, ok := stringMap(v)
	if !ok {
		return dateEdge{}, fmt.Errorf("%w: date", ErrBadValue)
	}
	for k := range m {
		switch k {
		case "date", "months", "days":
		default:
			return dateEdge{}, fmt.Errorf("%w: date field %s", ErrBadValue, k)
		}
	}
	base, ok := m["date"]
	if !ok {
		return dateEdge{}, fmt.Errorf("%w: date", ErrBadValue)
	}
	// The base of an offset is a day, not another offset. Accepting a
	// nested mapping would stack two windows and the file would not
	// say which one wins.
	if _, nested := stringMap(base); nested {
		return dateEdge{}, fmt.Errorf("%w: nested date offset", ErrBadValue)
	}
	edge, err := compileEdge(base, sc)
	if err != nil {
		return dateEdge{}, err
	}
	if raw, ok := m["months"]; ok {
		edge.months, err = compileAmount(raw, sc)
		if err != nil {
			return dateEdge{}, err
		}
	}
	if raw, ok := m["days"]; ok {
		edge.days, err = compileAmount(raw, sc)
		if err != nil {
			return dateEdge{}, err
		}
	}
	return edge, nil
}

// stringMap accepts the map a YAML decoder builds and the map a Go
// test builds. Both are a draw argument; only the concrete type differs.
func stringMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	default:
		return nil, false
	}
}

// compileDraw checks that the step is exactly one of the three shapes.
// A draw that set both a range and a weight would not say which value
// the name holds.
func compileDraw(plot string, i int, st Step, bound, locked map[string]bool, sc *valScope, inRepeat bool) (compiled, error) {
	bind, _ := st.Args["bind"].(string)
	if bind == "" {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: draw bind", ErrBadValue))
	}
	_, hasMin := st.Args["min"]
	_, hasMax := st.Args["max"]
	_, hasW := st.Args["weighted"]
	_, hasFrom := st.Args["from"]
	_, hasTo := st.Args["to"]
	shapes := 0
	if hasMin || hasMax {
		shapes++
	}
	if hasW {
		shapes++
	}
	if hasFrom || hasTo {
		shapes++
	}
	if shapes != 1 {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: draw shape", ErrBadValue))
	}
	d := drawSpec{}
	var kind valueKind
	var err error
	switch {
	case hasMin || hasMax:
		if !hasMin || !hasMax {
			return compiled{}, wrap(plot, i, fmt.Errorf("%w: draw range", ErrBadValue))
		}
		d.shape = drawInt
		kind = valInt
		d.min, err = compileAmount(st.Args["min"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
		d.max, err = compileAmount(st.Args["max"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
	case hasW:
		d.shape = drawLabel
		kind = valLabel
		d.weights, d.weightFrom, err = compileWeights(st.Args["weighted"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
	default:
		if !hasFrom || !hasTo {
			return compiled{}, wrap(plot, i, fmt.Errorf("%w: draw date", ErrBadValue))
		}
		d.shape = drawDate
		kind = valDate
		d.from, err = compileEdge(st.Args["from"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
		d.to, err = compileEdge(st.Args["to"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
	}
	if err := claimValue(bind, kind, bound, locked, sc, inRepeat); err != nil {
		return compiled{}, wrap(plot, i, err)
	}
	return compiled{kind: stepDraw, bind: bind, draw: d}, nil
}

// compileWeights accepts a parameter table's name or an inline list.
// The list keeps the order the file wrote. A Go map would not.
func compileWeights(v any, sc *valScope) ([]kv, string, error) {
	if s, ok := v.(string); ok && s != "" {
		if !sc.tables[s] {
			return nil, "", fmt.Errorf("%w: weighted %s", ErrBadValue, s)
		}
		return nil, s, nil
	}
	list, ok := asList(v)
	if !ok || len(list) == 0 {
		return nil, "", fmt.Errorf("%w: weighted", ErrBadValue)
	}
	out := make([]kv, 0, len(list))
	seen := map[string]bool{}
	for _, item := range list {
		m, ok := stringMap(item)
		if !ok {
			return nil, "", fmt.Errorf("%w: weighted", ErrBadValue)
		}
		label, _ := m["label"].(string)
		n, ok := asInt(m["weight"])
		if label == "" || !ok || n < 1 || seen[label] {
			return nil, "", fmt.Errorf("%w: weighted %s", ErrBadValue, label)
		}
		seen[label] = true
		out = append(out, kv{label: label, n: n})
	}
	return out, "", nil
}

// asList accepts a YAML list and a Go test's slice of maps.
func asList(v any) ([]any, bool) {
	switch list := v.(type) {
	case []any:
		return list, true
	case []map[string]any:
		out := make([]any, len(list))
		for i := range list {
			out[i] = list[i]
		}
		return out, true
	default:
		return nil, false
	}
}

// claimValue records a scalar this step introduces. Locked names stay
// locked inside a repeat: rebinding unenroll would change the rate
// for one iteration and leave it wrong afterwards.
func claimValue(name string, kind valueKind, bound, locked map[string]bool, sc *valScope, inRepeat bool) error {
	if locked[name] || (bound[name] && !inRepeat) {
		return &Error{Step: -1, Handle: name, Err: ErrRebind}
	}
	bound[name] = true
	sc.set(name, kind)
	return nil
}

// compileChance checks p, the optional adjustment, and the body.
// add without when would be a second way to write p.
func compileChance(w *World, plot string, i int, st Step, bound, locked map[string]bool, sc *valScope, inRepeat bool) (compiled, error) {
	if _, ok := st.Args["p"]; !ok {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: chance p", ErrMissingArg))
	}
	p, err := compileAmount(st.Args["p"], sc)
	if err != nil {
		return compiled{}, wrap(plot, i, err)
	}
	if p.mode == amtLiteral && (p.n < 0 || p.n > 100) {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: chance p %d", ErrBadValue, p.n))
	}
	ch := chanceSpec{p: p}
	_, hasAdd := st.Args["add"]
	_, hasWhen := st.Args["when"]
	if hasAdd != hasWhen {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: chance add", ErrBadValue))
	}
	if hasAdd {
		ch.add, err = compileAmount(st.Args["add"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
		ch.hasAdd = true
	}
	if hasWhen {
		ch.when, err = compileCompare(st.Args["when"], sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
	}
	if len(st.Do) == 0 {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: chance has no do", ErrBadValue))
	}
	body, err := walk(w, plot, st.Do, bound, locked, sc, inRepeat)
	if err != nil {
		return compiled{}, err
	}
	return compiled{kind: stepChance, chance: ch, do: body}, nil
}

// compileCompare accepts one comparison of a bound int with a number.
// A label's rate is a lookup on p, not a comparison, so eq here is
// still numeric.
func compileCompare(v any, sc *valScope) (*compareSpec, error) {
	m, ok := stringMap(v)
	if !ok {
		return nil, fmt.Errorf("%w: when", ErrBadValue)
	}
	name, _ := m["name"].(string)
	if name == "" || !sc.ints[name] {
		return nil, fmt.Errorf("%w: when name", ErrBadValue)
	}
	var op string
	var raw any
	for _, candidate := range []string{"gt", "ge", "lt", "le", "eq"} {
		if val, ok := m[candidate]; ok {
			if op != "" {
				return nil, fmt.Errorf("%w: when", ErrBadValue)
			}
			op = candidate
			raw = val
		}
	}
	if op == "" || len(m) != 2 {
		return nil, fmt.Errorf("%w: when", ErrBadValue)
	}
	right, err := compileAmount(raw, sc)
	if err != nil {
		return nil, err
	}
	return &compareSpec{name: name, op: op, right: right}, nil
}

// resolveAmount evaluates a compiled amount against the cast.
func (s *Session) resolveAmount(a amount) (int, error) {
	switch a.mode {
	case amtLiteral:
		return a.n, nil
	case amtRef:
		sc, ok := s.scalar(a.ref)
		if !ok || sc.kind != valInt {
			return 0, Fail(a.ref, fmt.Errorf("%w: int", ErrBadValue))
		}
		return sc.n, nil
	default:
		sc, ok := s.scalar(a.key)
		if !ok || sc.kind != valLabel {
			return 0, Fail(a.key, fmt.Errorf("%w: label", ErrBadValue))
		}
		for _, e := range s.tables[a.table] {
			if e.label == sc.s {
				return e.n, nil
			}
		}
		return 0, Fail(sc.s, fmt.Errorf("%w: %s has no %s", ErrBadValue, a.table, sc.s))
	}
}

// resolveEdge evaluates one side of a date window.
func (s *Session) resolveEdge(e dateEdge) (time.Time, error) {
	var t time.Time
	if e.ref != "" {
		sc, ok := s.scalar(e.ref)
		if !ok || sc.kind != valDate {
			return time.Time{}, Fail(e.ref, fmt.Errorf("%w: date", ErrBadValue))
		}
		t = sc.t
	} else {
		t = e.t
	}
	months, err := s.resolveAmount(e.months)
	if err != nil {
		return time.Time{}, err
	}
	days, err := s.resolveAmount(e.days)
	if err != nil {
		return time.Time{}, err
	}
	return civil(t.AddDate(0, months, days)), nil
}

// scalar looks up a name the cast drew, then a population parameter.
// Parameters are not stored on the cast, so a repeat cannot drop them.
func (s *Session) scalar(name string) (scalar, bool) {
	if s.cast != nil {
		if v, ok := s.cast.values[name]; ok {
			return v, true
		}
	}
	v, ok := s.scalars[name]
	return v, ok
}

// setValue binds a scalar for the rest of this cast. A parameter name
// is refused: the population wrote it, and one iteration must not
// replace it.
func (s *Session) setValue(name string, v scalar) error {
	if _, ok := s.scalars[name]; ok {
		return Fail(name, ErrRebind)
	}
	if _, ok := s.tables[name]; ok {
		return Fail(name, ErrRebind)
	}
	if _, ok := s.catalog[name]; ok {
		return Fail(name, ErrRebind)
	}
	if s.cast.values == nil {
		s.cast.values = map[string]scalar{}
	}
	if _, ok := s.cast.values[name]; ok {
		return Fail(name, ErrRebind)
	}
	if _, ok := s.cast.handles[name]; ok {
		return Fail(name, ErrRebind)
	}
	s.cast.values[name] = v
	return nil
}

// drawInt draws uniformly from min through max. A span of one does
// not touch the story seed, so a fixed count does not move later ids.
func (s *Session) drawInt(min, max int) (int, error) {
	if min > max {
		return 0, fmt.Errorf("%w: range %d..%d", ErrBadValue, min, max)
	}
	span := int64(max) - int64(min) + 1
	if span < 1 || span > int64(math.MaxInt) {
		return 0, fmt.Errorf("%w: range %d..%d", ErrBadValue, min, max)
	}
	if span == 1 {
		return min, nil
	}
	return min + s.cast.rng.IntN(int(span)), nil
}

// drawLabel walks weights in file order. A zero weight is not a
// choice the file can express; leaving it in would change the total
// without ever being picked.
func (s *Session) drawLabel(weights []kv) (string, error) {
	total := 0
	for _, w := range weights {
		if w.n < 1 {
			return "", fmt.Errorf("%w: weight %s", ErrBadValue, w.label)
		}
		total += w.n
	}
	if total < 1 {
		return "", fmt.Errorf("%w: weighted", ErrBadValue)
	}
	n := s.cast.rng.IntN(total)
	for _, w := range weights {
		n -= w.n
		if n < 0 {
			return w.label, nil
		}
	}
	return weights[len(weights)-1].label, nil
}

// drawDate draws a civil day from `from` through `to`. One day does
// not touch the story seed, same as a one-value int range.
func (s *Session) drawDate(from, to time.Time) (time.Time, error) {
	from, to = civil(from), civil(to)
	if to.Before(from) {
		return time.Time{}, fmt.Errorf("%w: date %s after %s", ErrBadValue,
			from.Format(DateLayout), to.Format(DateLayout))
	}
	span := int(to.Sub(from)/(24*time.Hour)) + 1
	if span < 1 {
		return time.Time{}, fmt.Errorf("%w: date window", ErrBadValue)
	}
	if span == 1 {
		return from, nil
	}
	return from.AddDate(0, 0, s.cast.rng.IntN(span)), nil
}

// chanceP is the percent the body runs at. when adds add only on a
// match. The result has to stay inside 0..100; clamping would turn
// one rate into a different story.
func (s *Session) chanceP(ch chanceSpec) (int, error) {
	p, err := s.resolveAmount(ch.p)
	if err != nil {
		return 0, err
	}
	if ch.when != nil && ch.hasAdd {
		ok, err := s.compare(ch.when)
		if err != nil {
			return 0, err
		}
		if ok {
			add, err := s.resolveAmount(ch.add)
			if err != nil {
				return 0, err
			}
			p += add
		}
	}
	if p < 0 || p > 100 {
		return 0, fmt.Errorf("%w: chance %d", ErrBadValue, p)
	}
	return p, nil
}

// compare evaluates the one numeric condition. The name was checked
// at compile; a repeat that dropped it is a run failure.
func (s *Session) compare(c *compareSpec) (bool, error) {
	left, ok := s.scalar(c.name)
	if !ok || left.kind != valInt {
		return false, Fail(c.name, fmt.Errorf("%w: int", ErrBadValue))
	}
	right, err := s.resolveAmount(c.right)
	if err != nil {
		return false, err
	}
	switch c.op {
	case "gt":
		return left.n > right, nil
	case "ge":
		return left.n >= right, nil
	case "lt":
		return left.n < right, nil
	case "le":
		return left.n <= right, nil
	case "eq":
		return left.n == right, nil
	default:
		return false, fmt.Errorf("%w: when %s", ErrBadValue, c.op)
	}
}
