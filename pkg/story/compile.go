package story

import (
	"fmt"
	"time"
)

// maxRepeat is how many times one cast may loop. A repeat is inside a
// single cast, which has to stay small enough to drop. A million
// iterations is a population, and that is the mix's job, not the plot's.
const maxRepeat = 10000

// Program is a plot whose verbs, arguments, and handles have been
// checked. Running it does not look at the world table again.
// scalars and tables are the population parameters this plot was
// compiled against. They are installed at the start of each cast.
type Program struct {
	name    string
	steps   []compiled
	scalars map[string]scalar
	tables  map[string][]kv
}

// Name is the plot name a run error quotes.
func (p *Program) Name() string {
	if p == nil {
		return ""
	}
	return p.name
}

// stepKind separates a world verb from the shell forms. They sit
// in one list, and the runner must not ask the world which is
// which after compile.
type stepKind uint8

// The step shapes. A world cannot register the shell's four, so
// the names here are the whole shell vocabulary.
const (
	stepVerb stepKind = iota
	stepRepeat
	stepPick
	stepDraw
	stepChance
)

// compiled is a step whose signature has already been checked.
// Running it does not look up verbs again, so a world registered
// later cannot change a program already built.
type compiled struct {
	kind   stepKind
	verb   Verb
	args   []boundArg
	n      int
	nRef   string
	bind   string
	from   []string
	do     []compiled
	draw   drawSpec
	chance chanceSpec
}

// boundArg is one coerced argument. A handle stays a name until
// run, because the object it points at does not exist yet. ref is
// the same idea for an int or a date the plot drew: s is that
// name, and the number is filled in when the step runs.
type boundArg struct {
	name string
	kind Kind
	ref  bool
	s    string
	list []string
	n    int
	t    time.Time
}

// Population is a compiled catalog plus the mix. Pinned counts run
// before weighted draws, whatever order the file wrote them in, so a
// short run still contains every plot that asked for a count.
type Population struct {
	name     string
	world    *World
	seed     int64
	catalog  *Program
	pinned   []slot
	weighted []slot
	mix      []MixItem
}

// slot is one mix entry after the plot has been compiled.
type slot struct {
	plot *Program
	n    int
}

// MixItem is one mix line as the file wrote it, for tests that need
// to see the weight without running the district.
type MixItem struct {
	Plot   string
	Weight int
	Count  int
}

// Name is the population name.
func (p *Population) Name() string { return p.name }

// World is the world the file named.
func (p *Population) World() *World { return p.world }

// Seed is the story seed stored in the file.
func (p *Population) Seed() int64 { return p.seed }

// Catalog is the program run once before any cast, or nil when the
// file has no catalog. An empty catalog must not consume a cast index,
// or a ledger run and a school run would not both start at zero.
func (p *Population) Catalog() *Program { return p.catalog }

// Mix is the file's mix, pinned and weighted together, in file order.
func (p *Population) Mix() []MixItem { return append([]MixItem(nil), p.mix...) }

// Plot returns a compiled mix plot by name.
func (p *Population) Plot(name string) (*Program, bool) {
	for _, s := range p.pinned {
		if s.plot.name == name {
			return s.plot, true
		}
	}
	for _, s := range p.weighted {
		if s.plot.name == name {
			return s.plot, true
		}
	}
	return nil, false
}

// Compile checks steps against w. locked names are already bound and
// may not be bound again: the school catalog is locked before a
// household plot is compiled, so a step cannot reuse "north" for a
// child.
func Compile(w *World, name string, steps []Step, locked []string) (*Program, error) {
	return compileIn(w, name, steps, locked, paramSet{})
}

// compileIn is Compile with the population's parameters already in
// scope. A plot names unenroll; the number lives on the population,
// so the same plot compiles against more than one file.
func compileIn(w *World, name string, steps []Step, locked []string, params paramSet) (*Program, error) {
	if w == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownWorld, name)
	}
	bound := map[string]bool{}
	lock := map[string]bool{}
	for _, n := range locked {
		bound[n] = true
		lock[n] = true
	}
	sc := newScope()
	if err := params.install(bound, lock, sc); err != nil {
		return nil, &Error{Plot: name, Step: -1, Err: err}
	}
	cs, err := walk(w, name, steps, bound, lock, sc, false)
	if err != nil {
		return nil, err
	}
	return &Program{name: name, steps: cs, scalars: params.scalars, tables: params.tables}, nil
}

// walk checks a step list in order. Handles a step introduces
// are visible only to later steps, which is what makes a use
// before a bind a compile error.
func walk(w *World, plot string, steps []Step, bound, locked map[string]bool, sc *valScope, inRepeat bool) ([]compiled, error) {
	out := make([]compiled, 0, len(steps))
	for i, st := range steps {
		var (
			c   compiled
			err error
		)
		switch st.Verb {
		case "repeat":
			c, err = compileRepeat(w, plot, i, st, bound, locked, sc)
		case "pick":
			c, err = compilePick(w, plot, i, st, bound, locked, sc, inRepeat)
		case "draw":
			c, err = compileDraw(plot, i, st, bound, locked, sc, inRepeat)
		case "chance":
			c, err = compileChance(w, plot, i, st, bound, locked, sc, inRepeat)
		default:
			c, err = compileVerb(w, plot, i, st, bound, locked, sc, inRepeat)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// compileRepeat caps n. A repeat is inside one cast, and a cast
// has to stay small enough to drop. A huge loop is a population,
// which is the mix's job.
func compileRepeat(w *World, plot string, i int, st Step, bound, locked map[string]bool, sc *valScope) (compiled, error) {
	if len(st.Args) != 1 {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: repeat", ErrUnknownArg))
	}
	if len(st.Do) == 0 {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: repeat has no do", ErrBadValue))
	}
	// The body may rebind names it introduces. Locked catalog names
	// and population parameters stay locked, or one iteration could
	// rename a school or replace a rate.
	out := compiled{kind: stepRepeat}
	if n, ok := asInt(st.Args["n"]); ok {
		if n < 1 || n > maxRepeat {
			return compiled{}, wrap(plot, i, fmt.Errorf("%w: repeat n", ErrBadValue))
		}
		out.n = n
	} else if name, ok := st.Args["n"].(string); ok && sc.ints[name] {
		// n is a count this cast draws. The cap is checked at run,
		// because the number does not exist yet.
		out.nRef = name
	} else {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: repeat n", ErrBadValue))
	}
	body, err := walk(w, plot, st.Do, bound, locked, sc, true)
	if err != nil {
		return compiled{}, err
	}
	out.do = body
	return out, nil
}

// compilePick requires every name in from to be bound already.
// The name it introduces is new. A missing from-name is a file
// error; a missing pick result at run is the other one.
func compilePick(w *World, plot string, i int, st Step, bound, locked map[string]bool, sc *valScope, inRepeat bool) (compiled, error) {
	bind, ok := st.Args["bind"].(string)
	if !ok || bind == "" {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: pick bind", ErrBadValue))
	}
	from, ok := asStrings(st.Args["from"])
	if !ok || len(from) == 0 {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: pick from", ErrBadValue))
	}
	for _, h := range from {
		if !bound[h] {
			return compiled{}, wrap(plot, i, &Error{Step: -1, Handle: h, Err: ErrUnbound})
		}
	}
	if err := claim(bound, locked, inRepeat, bind); err != nil {
		return compiled{}, wrap(plot, i, err)
	}
	if len(st.Do) == 0 {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: pick has no do", ErrBadValue))
	}
	body, err := walk(w, plot, st.Do, bound, locked, sc, inRepeat)
	if err != nil {
		return compiled{}, err
	}
	return compiled{kind: stepPick, bind: bind, from: from, do: body}, nil
}

// compileVerb checks the world's signature, not the decoder's.
// The legal keys live on the verb, and a removed key has to fail
// against that list.
func compileVerb(w *World, plot string, i int, st Step, bound, locked map[string]bool, sc *valScope, inRepeat bool) (compiled, error) {
	verb, ok := w.verbs[st.Verb]
	if !ok {
		return compiled{}, wrap(plot, i, fmt.Errorf("%w: %s", ErrUnknownVerb, st.Verb))
	}
	args := st.Args
	if args == nil {
		args = map[string]any{}
	}
	allowed := make(map[string]Param, len(verb.Params))
	for _, p := range verb.Params {
		allowed[p.Name] = p
	}
	for k := range args {
		if _, ok := allowed[k]; !ok {
			return compiled{}, wrap(plot, i, fmt.Errorf("%w: %s", ErrUnknownArg, k))
		}
	}
	out := make([]boundArg, 0, len(verb.Params))
	var binds []string
	for _, p := range verb.Params {
		raw, ok := args[p.Name]
		if !ok || raw == nil {
			if p.Required {
				return compiled{}, wrap(plot, i, fmt.Errorf("%w: %s", ErrMissingArg, p.Name))
			}
			continue
		}
		bv, err := coerce(p, raw, sc)
		if err != nil {
			return compiled{}, wrap(plot, i, err)
		}
		if p.Kind == KindHandle && !bound[bv.s] {
			return compiled{}, wrap(plot, i, &Error{Step: -1, Handle: bv.s, Err: ErrUnbound})
		}
		switch p.Kind {
		case KindBind:
			binds = append(binds, bv.s)
		case KindBindList:
			binds = append(binds, bv.list...)
		}
		out = append(out, bv)
	}
	seen := map[string]bool{}
	for _, name := range binds {
		if name == "" {
			return compiled{}, wrap(plot, i, fmt.Errorf("%w: empty handle", ErrBadValue))
		}
		if seen[name] {
			return compiled{}, wrap(plot, i, &Error{Step: -1, Handle: name, Err: ErrRebind})
		}
		seen[name] = true
		if err := claim(bound, locked, inRepeat, name); err != nil {
			return compiled{}, wrap(plot, i, err)
		}
	}
	return compiled{kind: stepVerb, verb: verb, args: out}, nil
}

// claim records a handle this step introduces. Locked names stay
// locked inside a repeat: rebinding a school to a child would change
// the catalog for one iteration and leave it wrong afterwards.
func claim(bound, locked map[string]bool, inRepeat bool, name string) error {
	if locked[name] || (bound[name] && !inRepeat) {
		return &Error{Step: -1, Handle: name, Err: ErrRebind}
	}
	bound[name] = true
	return nil
}

// coerce rejects a float where an int belongs. Truncating a
// quantity would turn one story into a different one.
func coerce(p Param, raw any, sc *valScope) (boundArg, error) {
	bv := boundArg{name: p.Name, kind: p.Kind}
	switch p.Kind {
	case KindString, KindBind, KindHandle:
		s, ok := raw.(string)
		if !ok || (p.Kind != KindString && s == "") {
			return boundArg{}, fmt.Errorf("%w: %s", ErrBadValue, p.Name)
		}
		bv.s = s
	case KindBindList:
		list, ok := asStrings(raw)
		if !ok || len(list) == 0 {
			return boundArg{}, fmt.Errorf("%w: %s", ErrBadValue, p.Name)
		}
		bv.list = list
	case KindInt:
		if n, ok := asInt(raw); ok {
			bv.n = n
			break
		}
		// A string is the name of an int this cast already drew, or a
		// population parameter. A quoted number is not that name, and
		// it is not an int either.
		name, ok := raw.(string)
		if !ok || name == "" || !sc.ints[name] {
			return boundArg{}, fmt.Errorf("%w: %s", ErrBadValue, p.Name)
		}
		bv.ref = true
		bv.s = name
	case KindDate:
		if t, ok := asDate(raw); ok {
			bv.t = civil(t)
			break
		}
		name, ok := raw.(string)
		if !ok || name == "" || !sc.dates[name] {
			return boundArg{}, fmt.Errorf("%w: %s", ErrBadValue, p.Name)
		}
		bv.ref = true
		bv.s = name
	default:
		return boundArg{}, fmt.Errorf("%w: %s", ErrBadValue, p.Name)
	}
	return bv, nil
}

// asInt accepts the integer types YAML hands back for an any
// target. A float is not one of them.
func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case uint64:
		return int(n), true
	default:
		return 0, false
	}
}

// asStrings accepts a Go test's []string and YAML's []any. Both
// are a bind list; only the decoder's default type differs.
func asStrings(v any) ([]string, bool) {
	switch list := v.(type) {
	case []string:
		out := append([]string(nil), list...)
		return out, true
	case []any:
		out := make([]string, len(list))
		for i, item := range list {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[i] = s
		}
		return out, true
	default:
		return nil, false
	}
}

// asDate accepts a timestamp YAML already parsed and a date
// written as text. Compile reduces both to a civil day.
func asDate(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case string:
		parsed, err := time.Parse(DateLayout, t)
		if err != nil {
			return time.Time{}, false
		}
		return parsed, true
	default:
		return time.Time{}, false
	}
}

// compilePopulation splits count from weight. File order must
// not decide which runs first: pinned plots run first so a short
// draw still contains every one of them.
func compilePopulation(w *World, f popFile, plots map[string]Plot, params paramSet) (*Population, error) {
	pop := &Population{name: f.Name, world: w, seed: f.Seed}
	var locked []string
	if len(f.Catalog) > 0 {
		cat, err := Compile(w, f.Name, f.Catalog, nil)
		if err != nil {
			return nil, err
		}
		pop.catalog = cat
		locked = bindNames(cat.steps)
	}
	for _, m := range f.Mix {
		item := MixItem{Plot: m.Plot}
		switch {
		case m.Weight != nil && m.Count != nil:
			return nil, &Error{Plot: f.Name, Step: -1, Err: fmt.Errorf("%w: %s", ErrBadMix, m.Plot)}
		case m.Weight != nil:
			if *m.Weight < 1 {
				return nil, &Error{Plot: f.Name, Step: -1, Err: fmt.Errorf("%w: %s weight", ErrBadMix, m.Plot)}
			}
			item.Weight = *m.Weight
		case m.Count != nil:
			if *m.Count < 1 {
				return nil, &Error{Plot: f.Name, Step: -1, Err: fmt.Errorf("%w: %s count", ErrBadMix, m.Plot)}
			}
			item.Count = *m.Count
		default:
			return nil, &Error{Plot: f.Name, Step: -1, Err: fmt.Errorf("%w: %s", ErrBadMix, m.Plot)}
		}
		src, ok := plots[m.Plot]
		if !ok {
			return nil, &Error{Plot: m.Plot, Step: -1, Err: fmt.Errorf("%w: %s", ErrUnbound, m.Plot)}
		}
		prog, err := compileIn(w, src.Name, src.Steps, locked, params)
		if err != nil {
			return nil, err
		}
		pop.mix = append(pop.mix, item)
		if item.Count > 0 {
			pop.pinned = append(pop.pinned, slot{plot: prog, n: item.Count})
		} else {
			pop.weighted = append(pop.weighted, slot{plot: prog, n: item.Weight})
		}
	}
	return pop, nil
}

// bindNames lists handles a compiled program introduces. The catalog's
// names become the locked set for every plot in the population.
func bindNames(steps []compiled) []string {
	var out []string
	for _, st := range steps {
		switch st.kind {
		case stepPick:
			out = append(out, st.bind)
			out = append(out, bindNames(st.do)...)
		case stepRepeat, stepChance:
			// A drawn n is not known here. The body still binds names
			// the next iteration has to be allowed to reuse.
			out = append(out, bindNames(st.do)...)
		case stepDraw:
			out = append(out, st.bind)
		default:
			for _, a := range st.args {
				switch a.kind {
				case KindBind:
					out = append(out, a.s)
				case KindBindList:
					out = append(out, a.list...)
				}
			}
		}
	}
	return out
}
