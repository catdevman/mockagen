// Package education is the school world. A plot can move a child
// between schools in the middle of the year by withdrawing one
// enrollment and opening another. The shell does not know that; it
// only runs these verbs.
//
// Attendance is not a verb. A plot should not have to ask for the
// boring days, so Finish stamps one row per weekday inside each span
// after the last step. There is no district calendar in the file, so
// a weekday is the whole definition of a school day. A holiday list
// would be a catalog the population does not carry.
package education

import (
	"fmt"
	"time"

	"github.com/catdevman/mockagen/pkg/story"
)

// world is registered for the name "education". Tests and LoadPopulation
// both look that name up, so the value has to be the one init published.
var world = newWorld()

// init publishes the world under the name plots write. A test
// that forgets the import gets an unknown world instead of an
// empty verb list.
func init() { story.Register(world) }

// school is the object a catalog handle points at. The plot says
// "north"; the enrollment row stores the id.
type school struct {
	id   string
	name string
}

// child is the object a household handle points at. Birth is here
// because enroll has to reject a start on or before it, and the row
// is text by then.
type child struct {
	id        string
	household string
	birth     time.Time
	family    string
}

// home is the object an open household handle points at. oldest is
// drawn once, and each child is a year after the previous, so a
// repeat that adds children one at a time still has an older child.
type home struct {
	id       string
	family   string
	guardian string
	oldest   time.Time
	n        int
}

// newWorld is the closed education vocabulary. Attendance is a
// finish pass, not a verb, so it is not in this list.
func newWorld() *story.World {
	w := story.NewWorld(
		"education",
		[]string{"organization", "person", "guardian_relationship", "enrollment", "attendance"},
		[]string{"organization"},
	)
	w.Verb(story.Verb{
		Name: "schools",
		Params: []story.Param{
			{Name: "n", Kind: story.KindInt, Required: true},
			{Name: "bind", Kind: story.KindBindList, Required: true},
		},
		Call: schools,
	})
	w.Verb(story.Verb{
		Name: "household",
		Params: []story.Param{
			// bind and children stay a pair. as opens an empty
			// household so a later repeat can add one child per pass.
			// The shell cannot require one of those two shapes.
			{Name: "bind", Kind: story.KindBindList},
			{Name: "children", Kind: story.KindInt},
			{Name: "as", Kind: story.KindBind},
		},
		Call: household,
	})
	w.Verb(story.Verb{
		Name: "child",
		Params: []story.Param{
			{Name: "household", Kind: story.KindHandle, Required: true},
			{Name: "bind", Kind: story.KindBind, Required: true},
		},
		Call: addChild,
	})
	w.Verb(story.Verb{
		Name: "enroll",
		Params: []story.Param{
			{Name: "who", Kind: story.KindHandle, Required: true},
			{Name: "school", Kind: story.KindHandle, Required: true},
			// Grade is a number so a chance can compare it. The column
			// is still text, which is what a writer emits.
			{Name: "grade", Kind: story.KindInt},
			{Name: "from", Kind: story.KindDate, Required: true},
		},
		Call: enroll,
	})
	w.Verb(story.Verb{
		Name: "withdraw",
		Params: []story.Param{
			{Name: "who", Kind: story.KindHandle, Required: true},
			{Name: "on", Kind: story.KindDate, Required: true},
		},
		Call: withdraw,
	})
	w.Finish(finish)
	return w
}

// schools builds the catalog once. n and bind have to agree because
// the population file is the only place that says how many schools
// the run contains, and a shorter bind list would leave a handle the
// plots were compiled against pointing at nothing.
func schools(c *story.Cast, a story.Args) error {
	if len(c.Rows("organization")) > 0 {
		return fmt.Errorf("%w: schools already exist", story.ErrInvariant)
	}
	names := a.Names("bind")
	n := a.Int("n")
	if n != len(names) || n < 1 {
		return fmt.Errorf("%w: n is %d but bind has %d names", story.ErrInvariant, n, len(names))
	}
	for _, name := range names {
		id := newID(c)
		if err := c.Bind(name, &school{id: id, name: name}); err != nil {
			return err
		}
		if err := c.Append("organization", map[string]story.Cell{
			"id":   story.Text(id),
			"name": story.Text(name),
		}); err != nil {
			return err
		}
	}
	return nil
}

// families is the closed list a household draws a shared surname from.
// The story seed picks it, so two runs of the same plot share a name
// and filler does not get to give the children different ones.
var families = []string{"Chen", "Adler", "Okoye", "Singh", "Berg"}

// household writes the people who share a household id. With a bind
// list it writes every child. With as it writes only the guardian, and
// child adds one child per call, which is how a drawn count becomes a
// family. The street is left unset on purpose: filler owns it. The
// first bind name is the older child, because that is the only order
// the plot has expressed.
func household(c *story.Cast, a story.Args) error {
	// as alone opens the household and binds no children. A repeat
	// then calls child once per drawn count. Mixing as with a bind
	// list would make one step do both jobs, and the plot would not
	// say which names are the children.
	if a.Has("as") {
		if a.Has("children") || a.Has("bind") {
			return fmt.Errorf("%w: household as stands alone", story.ErrInvariant)
		}
		return openHome(c, a.Name("as"))
	}
	names := a.Names("bind")
	n := a.Int("children")
	if n != len(names) || n < 1 {
		return fmt.Errorf("%w: children is %d but bind has %d names", story.ErrInvariant, n, len(names))
	}
	hid := newID(c)
	family := families[c.Uint64()%uint64(len(families))]
	gid := newID(c)
	// Guardians are adults relative to the 2026 plots. The window is
	// wide and still ends before those children are born, so a later
	// verb that compared the two would not have to special-case it.
	gborn := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(c.Uint64()%8000))
	if err := c.Append("person", map[string]story.Cell{
		"id":           story.Text(gid),
		"household_id": story.Text(hid),
		"role":         story.Text("guardian"),
		"family_name":  story.Text(family),
		"birth_date":   story.Date(gborn),
	}); err != nil {
		return err
	}
	births := childBirths(c, n)
	for i, name := range names {
		pid := newID(c)
		ch := &child{id: pid, household: hid, birth: births[i], family: family}
		if err := c.Bind(name, ch); err != nil {
			return err
		}
		if err := c.Append("person", map[string]story.Cell{
			"id":           story.Text(pid),
			"household_id": story.Text(hid),
			"role":         story.Text("child"),
			"family_name":  story.Text(family),
			"birth_date":   story.Date(births[i]),
		}); err != nil {
			return err
		}
		if err := c.Append("guardian_relationship", map[string]story.Cell{
			"id":           story.Text(newID(c)),
			"household_id": story.Text(hid),
			"guardian_id":  story.Text(gid),
			"child_id":     story.Text(pid),
		}); err != nil {
			return err
		}
	}
	return nil
}

// openHome writes the guardian and binds the household. Children come
// from child, one per repeat pass, so the plot can draw a grade for
// each of them.
func openHome(c *story.Cast, name string) error {
	h := &home{
		id:       newID(c),
		family:   families[c.Uint64()%uint64(len(families))],
		guardian: newID(c),
	}
	// Same adult window household uses. The two forms have to be able
	// to enroll a child in 2026 without one of them failing the birth
	// check on seeds the other accepts.
	gborn := time.Date(1975, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(c.Uint64()%8000))
	origin := time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)
	h.oldest = origin.AddDate(0, 0, int(c.Uint64()%(8*365)))
	if err := c.Bind(name, h); err != nil {
		return err
	}
	return c.Append("person", map[string]story.Cell{
		"id":           story.Text(h.guardian),
		"household_id": story.Text(h.id),
		"role":         story.Text("guardian"),
		"family_name":  story.Text(h.family),
		"birth_date":   story.Date(gborn),
	})
}

// addChild binds one child onto a household opened with as. The birth
// date is a year after the previous child, oldest first, which is the
// order a counted household already uses.
func addChild(c *story.Cast, a story.Args) error {
	h, ok := a.Ref("household").(*home)
	if !ok {
		return story.Fail(a.Name("household"), fmt.Errorf("%w: household is not a household", story.ErrInvariant))
	}
	birth := h.oldest.AddDate(h.n, 0, 0)
	h.n++
	pid := newID(c)
	ch := &child{id: pid, household: h.id, birth: birth, family: h.family}
	if err := c.Bind(a.Name("bind"), ch); err != nil {
		return err
	}
	if err := c.Append("person", map[string]story.Cell{
		"id":           story.Text(pid),
		"household_id": story.Text(h.id),
		"role":         story.Text("child"),
		"family_name":  story.Text(h.family),
		"birth_date":   story.Date(birth),
	}); err != nil {
		return err
	}
	return c.Append("guardian_relationship", map[string]story.Cell{
		"id":           story.Text(newID(c)),
		"household_id": story.Text(h.id),
		"guardian_id":  story.Text(h.guardian),
		"child_id":     story.Text(pid),
	})
}

// childBirths returns n birthdays, oldest first. The window sits
// entirely before the 2026 school year the checked-in plots enroll
// into. A date after that start would make those plots fail the birth
// check on some seeds and pass on others.
func childBirths(c *story.Cast, n int) []time.Time {
	origin := time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)
	oldest := origin.AddDate(0, 0, int(c.Uint64()%(8*365)))
	out := make([]time.Time, n)
	for i := 0; i < n; i++ {
		out[i] = oldest.AddDate(i, 0, 0)
	}
	return out
}

// enroll opens a span. A second open span for the same child is a
// story bug: withdraw is how a span closes, and a transfer verb beside
// these two would drift from them.
func enroll(c *story.Cast, a story.Args) error {
	ch, ok := a.Ref("who").(*child)
	if !ok {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: who is not a child", story.ErrInvariant))
	}
	sch, ok := a.Ref("school").(*school)
	if !ok {
		return story.Fail(a.Name("school"), fmt.Errorf("%w: school is not a school", story.ErrInvariant))
	}
	from := a.Date("from")
	if !from.After(ch.birth) {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: enroll %s is not after birth %s",
			story.ErrInvariant, from.Format(story.DateLayout), ch.birth.Format(story.DateLayout)))
	}
	var lastEnd time.Time
	var closed bool
	for _, row := range c.Rows("enrollment") {
		if row.Text("person_id") != ch.id {
			continue
		}
		end, open := spanEnd(row)
		if open {
			return story.Fail(a.Name("who"), fmt.Errorf("%w: enrollment is already open", story.ErrInvariant))
		}
		if !closed || end.After(lastEnd) {
			lastEnd = end
			closed = true
		}
	}
	if closed && !from.After(lastEnd) {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: enroll %s overlaps a span that closed %s",
			story.ErrInvariant, from.Format(story.DateLayout), lastEnd.Format(story.DateLayout)))
	}
	cells := map[string]story.Cell{
		"id":              story.Text(newID(c)),
		"person_id":       story.Text(ch.id),
		"organization_id": story.Text(sch.id),
		"start_date":      story.Date(from),
		// Null, not absent. An absent end date would be filled with a
		// random day and the open span would quietly close.
		"end_date": story.Null(),
	}
	if a.Has("grade") {
		cells["grade"] = story.Text(fmt.Sprintf("%d", a.Int("grade")))
	} else {
		// The plot omitted the grade. Inventing one would say the
		// child changed grades when the file did not.
		cells["grade"] = story.Blank()
	}
	return c.Append("enrollment", cells)
}

// withdraw closes the one open span. Two open spans are a bug in an
// earlier step; none open means this step has nothing to close.
func withdraw(c *story.Cast, a story.Args) error {
	ch, ok := a.Ref("who").(*child)
	if !ok {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: who is not a child", story.ErrInvariant))
	}
	on := a.Date("on")
	found := -1
	rows := c.Rows("enrollment")
	for i, row := range rows {
		if row.Text("person_id") != ch.id {
			continue
		}
		if _, open := spanEnd(row); !open {
			continue
		}
		if found >= 0 {
			return story.Fail(a.Name("who"), fmt.Errorf("%w: two open enrollments", story.ErrInvariant))
		}
		found = i
	}
	if found < 0 {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: no open enrollment", story.ErrInvariant))
	}
	start, err := story.ParseDate(rows[found].Text("start_date"))
	if err != nil {
		return err
	}
	if on.Before(start) {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: withdraw %s is before start %s",
			story.ErrInvariant, on.Format(story.DateLayout), start.Format(story.DateLayout)))
	}
	return c.Set("enrollment", found, "end_date", story.Date(on))
}

// spanEnd reports the close day. The second result is true when the
// span is still open, which is a NULL end_date and not an empty one.
func spanEnd(row story.Row) (time.Time, bool) {
	cell, ok := row.Cell("end_date")
	if !ok || cell.Null {
		return time.Time{}, true
	}
	t, err := story.ParseDate(cell.Text)
	if err != nil {
		return time.Time{}, true
	}
	return t, false
}

// finish stamps attendance for every span in the cast. An open span
// runs through the latest day the plot mentioned, so a cast whose only
// date is the start still gets that day when it is a weekday, and does
// not invent the rest of a school year the file never named.
func finish(c *story.Cast) error {
	rows := c.Rows("enrollment")
	type span struct {
		person, enr string
		start, end  time.Time
		open        bool
	}
	var spans []span
	var max time.Time
	for _, row := range rows {
		start, err := story.ParseDate(row.Text("start_date"))
		if err != nil {
			return err
		}
		if start.After(max) {
			max = start
		}
		sp := span{person: row.Text("person_id"), enr: row.Text("id"), start: start}
		end, open := spanEnd(row)
		if open {
			sp.open = true
		} else {
			sp.end = end
			if end.After(max) {
				max = end
			}
		}
		spans = append(spans, sp)
	}
	for _, sp := range spans {
		end := sp.end
		if sp.open {
			end = max
		}
		for d := sp.start; !d.After(end); d = d.AddDate(0, 0, 1) {
			if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				continue
			}
			if err := c.Append("attendance", map[string]story.Cell{
				"id":            story.Text(newID(c)),
				"person_id":     story.Text(sp.person),
				"enrollment_id": story.Text(sp.enr),
				"on":            story.Date(d),
				"status":        story.Text("present"),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// newID formats one draw from the story seed. Each world does this
// itself. A helper on the shell would be an identity policy, and the
// shell is not supposed to have one.
func newID(c *story.Cast) string {
	return fmt.Sprintf("%016x", c.Uint64())
}
