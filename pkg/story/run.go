package story

import (
	"fmt"
	"sync"

	"github.com/catdevman/mockagen/pkg/schema"
)

// chooserStream is the RNG index for weighted plot picks. Casts use
// small indexes starting at zero. Sharing that sequence would make a
// household's ids depend on how the mix was drawn.
const chooserStream = 1 << 30

// registry is process-global because a world registers from
// init. The mutex keeps Lookup safe in a test binary that
// imports several worlds.
var (
	regMu    sync.Mutex
	registry = map[string]*World{}
)

// Register publishes w under its name. A second registration is a
// programmer error: a plot would silently follow whichever init ran
// last. Worlds call this from init.
func Register(w *World) {
	if w == nil || w.name == "" {
		panic("story: register empty world")
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, ok := registry[w.name]; ok {
		panic("story: world " + w.name + " registered twice")
	}
	registry[w.name] = w
}

// Lookup returns a world registered by name.
func Lookup(name string) (*World, bool) {
	regMu.Lock()
	defer regMu.Unlock()
	w, ok := registry[name]
	return w, ok
}

// Sink receives flushed rows. A nil sink still drops each cast; the
// memory bound is the shell's, not the writer's.
type Sink interface {
	Write(table string, row Row) error
}

// castBoundary is implemented by a sink that wants the gap between
// casts. Pinned plots are flushed before weighted ones, and a test
// can only see that if the sink hears the boundary.
type castBoundary interface {
	CastDone()
}

// Options is the per-run input that is not in the population file.
// StorySeed is used by NewSession. Run replaces it with the file's
// seed, because a checked-in population has to replay without a flag.
type Options struct {
	StorySeed int64
	// FillerSeed, when non-nil, replaces the seed derived from the
	// story seed. Tests that reseed streets and keep the plot pass one.
	FillerSeed *int64
	// Filler draws columns the world left unset. When it is nil and
	// Schemas is set, the session builds a Catalog from the filler seed.
	Filler Filler
	// Schemas is keyed by table name. Columns the world set are left
	// alone, including a deliberate blank.
	Schemas map[string]schema.Schema
	// WeightedDraws, when non-nil, is how many weight-mix casts to
	// draw. Nil means the sum of the weights, which is the full
	// population the file asked for.
	WeightedDraws *int
	Sink          Sink
}

// Stats counts a run without keeping its rows. Retained is resident
// rows after the last cast was dropped. MaxRetained is the high water
// of that same measurement. MaxCastRows is the largest single cast.
// A bug that keeps every household shows up as Retained growing with
// the population instead of staying at the catalog.
type Stats struct {
	Written     map[string]int
	Retained    int
	MaxRetained int
	MaxCastRows int
	StorySeed   int64
	FillerSeed  int64
}

// Session runs casts for one world. One cast is resident at a time.
type Session struct {
	world         *World
	storySeed     int64
	fillerSeed    int64
	filler        Filler
	sink          Sink
	weightedDraws *int

	catalog     map[string]any
	keep        map[string][]Row
	keepFlushed bool
	cast        *Cast
	castN       int
	scalars     map[string]scalar
	tables      map[string][]kv

	written  map[string]int
	maxAfter int
	maxCast  int
}

// NewSession starts a run that has not built a catalog yet.
func NewSession(w *World, opt Options) *Session {
	if w == nil {
		panic("story: nil world")
	}
	fs := deriveFiller(opt.StorySeed, opt.FillerSeed)
	filler := opt.Filler
	if filler == nil && len(opt.Schemas) > 0 {
		filler = NewCatalog(opt.Schemas, fs)
	}
	s := &Session{
		world:         w,
		storySeed:     opt.StorySeed,
		fillerSeed:    fs,
		filler:        filler,
		sink:          opt.Sink,
		weightedDraws: opt.WeightedDraws,
		catalog:       map[string]any{},
		keep:          map[string][]Row{},
		written:       map[string]int{},
	}
	for t := range w.keep {
		s.keep[t] = nil
	}
	return s
}

// Stats reports counters. The written map is a copy so a caller cannot
// change the session by writing into it.
func (s *Session) Stats() Stats {
	w := make(map[string]int, len(s.written))
	for k, v := range s.written {
		w[k] = v
	}
	maxAfter := s.maxAfter
	if r := s.resident(); r > maxAfter {
		maxAfter = r
	}
	return Stats{
		Written:     w,
		Retained:    s.resident(),
		MaxRetained: maxAfter,
		MaxCastRows: s.maxCast,
		StorySeed:   s.storySeed,
		FillerSeed:  s.fillerSeed,
	}
}

// Snapshot is one cast after finish and filler, plus the catalog.
// Handles still resolve, which is how a test names "older" without the
// world copying that name into a column.
type Snapshot struct {
	Tables     map[string][]Row
	Handles    map[string]any
	StorySeed  int64
	FillerSeed int64
}

// Run plays the population. The file's seed replaces Options.StorySeed
// so two runs of the same file match even when the options differ.
func Run(pop *Population, opt Options) (Stats, error) {
	if pop == nil {
		return Stats{}, fmt.Errorf("%w: population", ErrBadValue)
	}
	opt.StorySeed = pop.seed
	s := NewSession(pop.world, opt)
	err := s.Run(pop)
	return s.Stats(), err
}

// Run plays pop on this session. Catalog first, then every pinned
// count, then the weighted draws. A verb error drops the open cast
// without flushing it and returns. Earlier casts stay written.
func (s *Session) Run(pop *Population) error {
	if pop.world != s.world {
		return fmt.Errorf("%w: %s", ErrUnknownWorld, pop.world.name)
	}
	if cat := pop.Catalog(); cat != nil {
		if err := s.Catalog(cat); err != nil {
			return err
		}
	}
	for _, sl := range pop.pinned {
		for i := 0; i < sl.n; i++ {
			if _, err := s.Play(sl.plot); err != nil {
				return err
			}
		}
	}
	if len(pop.weighted) == 0 {
		return nil
	}
	draws := 0
	for _, sl := range pop.weighted {
		draws += sl.n
	}
	if s.weightedDraws != nil {
		draws = *s.weightedDraws
	}
	if draws < 1 {
		return nil
	}
	chooser := newRNG(s.storySeed, chooserStream)
	for i := 0; i < draws; i++ {
		sl := pickWeighted(chooser, pop.weighted)
		if _, err := s.Play(sl.plot); err != nil {
			return err
		}
	}
	return nil
}

// pickWeighted draws by relative weight. It uses the chooser
// stream, not the cast's RNG, so a household's ids do not depend
// on how the mix was picked.
func pickWeighted(r rng, slots []slot) slot {
	total := 0
	for _, sl := range slots {
		total += sl.n
	}
	n := r.IntN(total)
	for _, sl := range slots {
		n -= sl.n
		if n < 0 {
			return sl
		}
	}
	return slots[len(slots)-1]
}

// Catalog runs the once-per-population program, promotes its handles,
// and flushes keep tables. A second call is refused: two school
// catalogs in one run would both be "the" catalog.
func (s *Session) Catalog(p *Program) error {
	if s.keepFlushed {
		return fmt.Errorf("%w: catalog already ran", ErrInvariant)
	}
	if err := s.exec(p, true); err != nil {
		return err
	}
	if err := s.fillKeep(); err != nil {
		return err
	}
	if err := s.flushKeep(); err != nil {
		return err
	}
	s.keepFlushed = true
	if s.resident() > s.maxAfter {
		s.maxAfter = s.resident()
	}
	return nil
}

// Play runs one plot as one cast. On error the cast is dropped and
// nothing from it is written. The snapshot is taken after filler, so
// it includes streets the world did not set.
func (s *Session) Play(p *Program) (Snapshot, error) {
	if err := s.exec(p, false); err != nil {
		return Snapshot{}, err
	}
	if s.world.finish != nil {
		if err := s.world.finish(s.cast); err != nil {
			s.cast = nil
			return Snapshot{}, wrap(p.name, -1, err)
		}
	}
	if err := s.fillCast(); err != nil {
		s.cast = nil
		return Snapshot{}, wrap(p.name, -1, err)
	}
	snap := s.snapshot()
	before := s.resident()
	if err := s.flushCast(); err != nil {
		s.cast = nil
		return Snapshot{}, err
	}
	after := s.resident()
	if rows := before - after; rows > s.maxCast {
		s.maxCast = rows
	}
	if after > s.maxAfter {
		s.maxAfter = after
	}
	if b, ok := s.sink.(castBoundary); ok {
		b.CastDone()
	}
	s.cast = nil
	return snap, nil
}

// exec rolls the catalog back when a step fails. Otherwise a
// broken catalog would leave a school the next attempt thinks
// is already built.
func (s *Session) exec(p *Program, catalog bool) error {
	lens := s.keepLens()
	// Parameters belong to the population, not the cast. Installing
	// them here lets a draw read unenroll, and a repeat cannot drop
	// them because they are not in the cast's own map.
	s.scalars = p.scalars
	s.tables = p.tables
	s.cast = &Cast{
		sess:    s,
		rng:     newRNG(s.storySeed, s.castN),
		handles: map[string]any{},
		values:  map[string]scalar{},
		bags:    map[string][]Row{},
	}
	s.castN++
	if err := s.runSteps(p.steps, p.name); err != nil {
		s.restoreKeep(lens)
		s.cast = nil
		return err
	}
	if !catalog {
		return nil
	}
	for n, v := range s.cast.handles {
		if _, ok := s.catalog[n]; ok {
			s.restoreKeep(lens)
			s.cast = nil
			return &Error{Plot: p.name, Step: -1, Handle: n, Err: ErrRebind}
		}
		s.catalog[n] = v
	}
	s.cast = nil
	return nil
}

// runSteps attaches the step index. The verb does not know it,
// and a run error is supposed to name it.
func (s *Session) runSteps(steps []compiled, plot string) error {
	for i, st := range steps {
		if err := s.one(st, plot); err != nil {
			return wrap(plot, i, err)
		}
	}
	return nil
}

// one runs a single compiled step. A repeat drops the names its
// body binds at the start of each iteration, which is what makes
// the same bind legal inside a loop.
func (s *Session) one(st compiled, plot string) error {
	switch st.kind {
	case stepRepeat:
		// Dropping the body's names each iteration is what makes
		// `bind: [child]` legal inside a loop. Catalog names and
		// parameters are not in this list, and compile already
		// rejected a body that tried to bind them.
		n := st.n
		if st.nRef != "" {
			sc, ok := s.scalar(st.nRef)
			if !ok || sc.kind != valInt {
				return Fail(st.nRef, fmt.Errorf("%w: repeat n", ErrBadValue))
			}
			n = sc.n
			if n < 1 || n > maxRepeat {
				return fmt.Errorf("%w: repeat n %d", ErrBadValue, n)
			}
		}
		names := bindNames(st.do)
		for i := 0; i < n; i++ {
			s.cast.drop(names)
			if err := s.runSteps(st.do, plot); err != nil {
				return err
			}
		}
		return nil
	case stepDraw:
		return s.execDraw(st)
	case stepChance:
		return s.execChance(st, plot)
	case stepPick:
		choice := st.from[s.cast.rng.IntN(len(st.from))]
		ref, ok := s.cast.Lookup(choice)
		if !ok {
			return Fail(choice, ErrUnbound)
		}
		delete(s.cast.handles, st.bind)
		if err := s.cast.Bind(st.bind, ref); err != nil {
			return err
		}
		return s.runSteps(st.do, plot)
	default:
		args, err := s.resolve(st)
		if err != nil {
			return err
		}
		return st.verb.Call(s.cast, args)
	}
}

// resolve looks handles up at run. Compile only checked that the
// name was bound; the value is created when the verb runs.
func (s *Session) resolve(st compiled) (Args, error) {
	vals := make(map[string]argVal, len(st.args))
	for _, a := range st.args {
		v := argVal{
			kind: a.kind,
			s:    a.s,
			list: append([]string(nil), a.list...),
			n:    a.n,
			t:    a.t,
		}
		if a.kind == KindHandle {
			ref, ok := s.cast.Lookup(a.s)
			if !ok {
				return Args{}, Fail(a.s, ErrUnbound)
			}
			v.ref = ref
		}
		if a.ref {
			sc, ok := s.scalar(a.s)
			if !ok {
				return Args{}, Fail(a.s, ErrUnbound)
			}
			switch a.kind {
			case KindInt:
				if sc.kind != valInt {
					return Args{}, Fail(a.s, fmt.Errorf("%w: int", ErrBadValue))
				}
				v.n = sc.n
			case KindDate:
				if sc.kind != valDate {
					return Args{}, Fail(a.s, fmt.Errorf("%w: date", ErrBadValue))
				}
				v.t = sc.t
			default:
				return Args{}, Fail(a.s, fmt.Errorf("%w: ref", ErrBadValue))
			}
		}
		vals[a.name] = v
	}
	return Args{vals: vals}, nil
}

// drop removes cast-local names. A catalog handle is not in this
// map, so a loop cannot delete a school.
func (c *Cast) drop(names []string) {
	for _, n := range names {
		delete(c.handles, n)
		delete(c.values, n)
	}
}

// execDraw binds one scalar. The story seed is touched only when the
// range actually has more than one value, so a fixed draw does not
// move the ids of a later verb.
func (s *Session) execDraw(st compiled) error {
	switch st.draw.shape {
	case drawInt:
		min, err := s.resolveAmount(st.draw.min)
		if err != nil {
			return err
		}
		max, err := s.resolveAmount(st.draw.max)
		if err != nil {
			return err
		}
		n, err := s.drawInt(min, max)
		if err != nil {
			return err
		}
		return s.setValue(st.bind, scalar{kind: valInt, n: n})
	case drawLabel:
		weights := st.draw.weights
		if st.draw.weightFrom != "" {
			weights = s.tables[st.draw.weightFrom]
		}
		label, err := s.drawLabel(weights)
		if err != nil {
			return err
		}
		return s.setValue(st.bind, scalar{kind: valLabel, s: label})
	default:
		from, err := s.resolveEdge(st.draw.from)
		if err != nil {
			return err
		}
		to, err := s.resolveEdge(st.draw.to)
		if err != nil {
			return err
		}
		day, err := s.drawDate(from, to)
		if err != nil {
			return err
		}
		return s.setValue(st.bind, scalar{kind: valDate, t: day})
	}
}

// execChance runs the body with probability p. A sure chance, 0 or
// 100, does not draw. Changing a rate between those two then leaves
// the rest of the cast's seed stream where it was.
func (s *Session) execChance(st compiled, plot string) error {
	p, err := s.chanceP(st.chance)
	if err != nil {
		return err
	}
	if p == 0 {
		return nil
	}
	if p < 100 && s.cast.rng.IntN(100) >= p {
		return nil
	}
	return s.runSteps(st.do, plot)
}

// fillCast runs after finish, so rows the pass appended are
// filled too. Keep tables are filled when the catalog flushes,
// not on every cast.
func (s *Session) fillCast() error {
	if s.filler == nil || s.cast == nil {
		return nil
	}
	for _, table := range s.world.flush {
		if s.world.keep[table] {
			continue
		}
		rows := s.cast.bags[table]
		for i := range rows {
			if err := s.filler.Fill(table, &rows[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// fillKeep runs once, before the catalog is written. A second
// pass would only see cells that are already present.
func (s *Session) fillKeep() error {
	if s.filler == nil {
		return nil
	}
	for _, table := range s.world.flush {
		if !s.world.keep[table] {
			continue
		}
		rows := s.keep[table]
		for i := range rows {
			if err := s.filler.Fill(table, &rows[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// flushCast writes the cast and drops the bag. The sink may keep
// the rows. The shell does not.
func (s *Session) flushCast() error {
	if s.cast == nil {
		return nil
	}
	for _, table := range s.world.flush {
		if s.world.keep[table] {
			continue
		}
		for _, row := range s.cast.bags[table] {
			if err := s.write(table, row); err != nil {
				return err
			}
		}
	}
	s.cast.bags = nil
	return nil
}

// flushKeep writes catalog tables before any cast. Parents have
// to leave first, which is the world's flush order.
func (s *Session) flushKeep() error {
	for _, table := range s.world.flush {
		if !s.world.keep[table] {
			continue
		}
		for _, row := range s.keep[table] {
			if err := s.write(table, row); err != nil {
				return err
			}
		}
	}
	return nil
}

// write counts even when the sink is nil. A memory test can then
// see that the population was produced without storing it.
func (s *Session) write(table string, row Row) error {
	s.written[table]++
	if s.sink == nil {
		return nil
	}
	return s.sink.Write(table, row)
}

// snapshot copies cells. The cast is about to be dropped, and a
// test holding the live map would see it emptied.
func (s *Session) snapshot() Snapshot {
	tables := make(map[string][]Row, len(s.world.flush))
	for _, t := range s.world.flush {
		var rows []Row
		if s.world.keep[t] {
			rows = s.keep[t]
		} else if s.cast != nil {
			rows = s.cast.bags[t]
		}
		cp := make([]Row, len(rows))
		for i, r := range rows {
			cp[i] = Row{Cells: cloneCells(r.Cells)}
		}
		tables[t] = cp
	}
	handles := make(map[string]any, len(s.catalog))
	for k, v := range s.catalog {
		handles[k] = v
	}
	if s.cast != nil {
		for k, v := range s.cast.handles {
			handles[k] = v
		}
	}
	return Snapshot{
		Tables:     tables,
		Handles:    handles,
		StorySeed:  s.storySeed,
		FillerSeed: s.fillerSeed,
	}
}

// resident is the catalog plus the open cast. After a drop it is
// the catalog size, which is the memory bound.
func (s *Session) resident() int {
	n := 0
	for _, rows := range s.keep {
		n += len(rows)
	}
	if s.cast != nil {
		for _, rows := range s.cast.bags {
			n += len(rows)
		}
	}
	return n
}

// keepLens records how long each catalog bag is. A failed step
// truncates back to that, because append only adds at the end.
func (s *Session) keepLens() map[string]int {
	out := make(map[string]int, len(s.keep))
	for k, rows := range s.keep {
		out[k] = len(rows)
	}
	return out
}

// restoreKeep undoes catalog rows a failed step appended. The
// handles from that step are dropped with the cast.
func (s *Session) restoreKeep(lens map[string]int) {
	for k, rows := range s.keep {
		n := lens[k]
		if n < len(rows) {
			s.keep[k] = rows[:n]
		}
	}
}
