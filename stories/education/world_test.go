package education

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/catdevman/mockagen/pkg/story"
)

func loadDistrict(t *testing.T) *story.Population {
	t.Helper()
	pop, err := story.LoadPopulation("../../test_data/story/education/district.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return pop
}

func play(t *testing.T, pop *story.Population, name string) story.Snapshot {
	t.Helper()
	s := story.NewSession(pop.World(), story.Options{StorySeed: pop.Seed()})
	if cat := pop.Catalog(); cat != nil {
		if err := s.Catalog(cat); err != nil {
			t.Fatal(err)
		}
	}
	prog, ok := pop.Plot(name)
	if !ok {
		t.Fatalf("plot %s not in population", name)
	}
	snap, err := s.Play(prog)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestMidYearMove(t *testing.T) {
	pop := loadDistrict(t)
	first := play(t, pop, "mid-year-move")
	second := play(t, pop, "mid-year-move")
	if !reflect.DeepEqual(first.Tables, second.Tables) {
		t.Fatal("same story seed produced different rows")
	}
	assertMidYear(t, first)
}

func TestGoPlotMatchesFile(t *testing.T) {
	pop := loadDistrict(t)
	fromFile := play(t, pop, "mid-year-move")
	prog, err := story.Compile(pop.World(), "mid-year-move", []story.Step{
		{Verb: "household", Args: map[string]any{"bind": []string{"older", "younger"}, "children": 2}},
		{Verb: "enroll", Args: map[string]any{
			"who": "older", "school": "north", "grade": 9,
			"from": time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC),
		}},
		{Verb: "withdraw", Args: map[string]any{
			"who": "older", "on": time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
		}},
		{Verb: "enroll", Args: map[string]any{
			"who": "older", "school": "south",
			"from": time.Date(2027, 1, 6, 0, 0, 0, 0, time.UTC),
		}},
	}, []string{"north", "south"})
	if err != nil {
		t.Fatal(err)
	}
	fromGo := playProgram(t, pop, prog)
	if !reflect.DeepEqual(fromFile.Tables, fromGo.Tables) {
		t.Fatalf("file rows:\n%v\ngo rows:\n%v", fromFile.Tables, fromGo.Tables)
	}
}

func playProgram(t *testing.T, pop *story.Population, prog *story.Program) story.Snapshot {
	t.Helper()
	s := story.NewSession(pop.World(), story.Options{StorySeed: pop.Seed()})
	if err := s.Catalog(pop.Catalog()); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Play(prog)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func assertMidYear(t *testing.T, snap story.Snapshot) {
	t.Helper()
	older := snap.Handles["older"].(*child)
	younger := snap.Handles["younger"].(*child)
	north := snap.Handles["north"].(*school)
	south := snap.Handles["south"].(*school)
	if !older.birth.Before(younger.birth) {
		t.Fatalf("births older %s younger %s", older.birth.Format(story.DateLayout), younger.birth.Format(story.DateLayout))
	}
	if older.household != younger.household || older.family != younger.family {
		t.Fatal("children do not share a household and a family name")
	}
	people := 0
	for _, row := range snap.Tables["person"] {
		if row.Text("household_id") != older.household {
			continue
		}
		people++
		if row.Text("family_name") != older.family {
			t.Fatalf("family name %q, want %q", row.Text("family_name"), older.family)
		}
	}
	if people != 3 {
		t.Fatalf("household has %d people, want 3", people)
	}

	var spans []story.Row
	for _, row := range snap.Tables["enrollment"] {
		switch row.Text("person_id") {
		case older.id:
			spans = append(spans, row)
		case younger.id:
			t.Fatal("younger has an enrollment")
		}
	}
	if len(spans) != 2 {
		t.Fatalf("older has %d enrollments, want 2", len(spans))
	}
	closed, open := spans[0], spans[1]
	if closed.Text("organization_id") != north.id ||
		closed.Text("start_date") != "2026-08-12" ||
		closed.Text("end_date") != "2026-11-02" ||
		closed.Text("grade") != "9" {
		t.Fatalf("closed span: id %s org %s %s..%s grade %q",
			closed.Text("person_id"), closed.Text("organization_id"),
			closed.Text("start_date"), closed.Text("end_date"), closed.Text("grade"))
	}
	end, ok := open.Cell("end_date")
	if open.Text("organization_id") != south.id ||
		open.Text("start_date") != "2027-01-06" ||
		!ok || !end.Null {
		t.Fatalf("open span: org %s start %s end %#v", open.Text("organization_id"), open.Text("start_date"), end)
	}
	grade, ok := open.Cell("grade")
	if !ok || grade.Text != "" || grade.Null {
		t.Fatalf("omitted grade was filled: %#v", grade)
	}

	seen := map[string]bool{}
	for _, row := range snap.Tables["attendance"] {
		if row.Text("person_id") != older.id {
			t.Fatalf("attendance for %s", row.Text("person_id"))
		}
		on := row.Text("on")
		seen[on] = true
		day, err := story.ParseDate(on)
		if err != nil {
			t.Fatal(err)
		}
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			t.Fatalf("weekend attendance %s", on)
		}
		inClosed := !day.Before(dayOf(2026, 8, 12)) && !day.After(dayOf(2026, 11, 2))
		inOpen := day.Equal(dayOf(2027, 1, 6))
		if !inClosed && !inOpen {
			t.Fatalf("attendance outside a span: %s", on)
		}
	}
	if len(seen) == 0 {
		t.Fatal("no attendance was stamped")
	}
	for _, outside := range []string{"2026-08-11", "2026-11-03", "2026-12-01", "2027-01-07"} {
		if seen[outside] {
			t.Fatalf("attendance on %s", outside)
		}
	}

	rels := 0
	guardian := ""
	for _, row := range snap.Tables["guardian_relationship"] {
		if row.Text("household_id") != older.household {
			continue
		}
		rels++
		if guardian == "" {
			guardian = row.Text("guardian_id")
		} else if row.Text("guardian_id") != guardian {
			t.Fatal("children do not share a guardian")
		}
	}
	if rels != 2 || guardian == "" {
		t.Fatalf("relationships %d guardian %q", rels, guardian)
	}
}

func dayOf(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestSecondOpenEnrollmentIsABug(t *testing.T) {
	pop := loadDistrict(t)
	prog, err := story.Compile(pop.World(), "twice", []story.Step{
		{Verb: "household", Args: map[string]any{"bind": []string{"older"}, "children": 1}},
		{Verb: "enroll", Args: map[string]any{
			"who": "older", "school": "north", "from": dayOf(2026, 8, 12),
		}},
		{Verb: "enroll", Args: map[string]any{
			"who": "older", "school": "south", "from": dayOf(2026, 9, 1),
		}},
	}, []string{"north", "south"})
	if err != nil {
		t.Fatal(err)
	}
	sink := &countSink{}
	s := story.NewSession(pop.World(), story.Options{StorySeed: pop.Seed(), Sink: sink})
	if err := s.Catalog(pop.Catalog()); err != nil {
		t.Fatal(err)
	}
	before := sink.n
	_, err = s.Play(prog)
	if !errors.Is(err, story.ErrInvariant) {
		t.Fatalf("got %v, want invariant", err)
	}
	got := err.Error()
	for _, part := range []string{"twice", "step 2", "older"} {
		if !strings.Contains(got, part) {
			t.Fatalf("error %q", got)
		}
	}
	if sink.n != before {
		t.Fatalf("failed cast wrote %d rows", sink.n-before)
	}
}

func TestRiskFollowsTheRates(t *testing.T) {
	// unenroll is 0 and extra is 100, so the grade cut is exact: a
	// child above 8th grade leaves inside the window, and every other
	// child stays. A roll would make this flicker.
	pop, err := story.LoadPopulation("../../test_data/story/education/risk.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sink := &memSink{}
	if _, err := story.Run(pop, story.Options{Sink: sink}); err != nil {
		t.Fatal(err)
	}
	again := &memSink{}
	if _, err := story.Run(pop, story.Options{Sink: again}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sink.rows, again.rows) {
		t.Fatal("two runs of the same seed diverged")
	}
	start := "2026-08-12"
	windowFrom := dayOf(2026, 11, 12)
	windowTo := dayOf(2026, 12, 12)
	kids := map[string][]story.Row{}
	guardians := 0
	for _, row := range sink.rows["person"] {
		switch row.Text("role") {
		case "guardian":
			guardians++
		case "child":
			kids[row.Text("household_id")] = append(kids[row.Text("household_id")], row)
		default:
			t.Fatalf("role %q", row.Text("role"))
		}
	}
	if guardians != 50 || len(kids) != 50 {
		t.Fatalf("guardians %d households %d", guardians, len(kids))
	}
	enrByPerson := map[string]story.Row{}
	for _, row := range sink.rows["enrollment"] {
		id := row.Text("person_id")
		if _, ok := enrByPerson[id]; ok {
			t.Fatalf("person %s enrolled twice", id)
		}
		enrByPerson[id] = row
	}
	sizes := map[int]int{}
	for hid, children := range kids {
		if n := len(children); n < 1 || n > 3 {
			t.Fatalf("household %s has %d children", hid, n)
		} else {
			sizes[n]++
		}
		births := make([]time.Time, len(children))
		for i, ch := range children {
			b, err := story.ParseDate(ch.Text("birth_date"))
			if err != nil {
				t.Fatal(err)
			}
			births[i] = b
		}
		sortTimes(births)
		for i := 1; i < len(births); i++ {
			if !births[i].Equal(births[i-1].AddDate(1, 0, 0)) {
				t.Fatalf("household %s births %v", hid, births)
			}
		}
		for _, ch := range children {
			enr, ok := enrByPerson[ch.Text("id")]
			if !ok {
				t.Fatalf("child %s has no enrollment", ch.Text("id"))
			}
			if enr.Text("start_date") != start {
				t.Fatalf("start %s", enr.Text("start_date"))
			}
			grade, err := strconvGrade(enr.Text("grade"))
			if err != nil || grade < 1 || grade > 12 {
				t.Fatalf("grade %q", enr.Text("grade"))
			}
			end, open := spanEnd(enr)
			if grade > 8 {
				if open || end.Before(windowFrom) || end.After(windowTo) {
					t.Fatalf("grade %d left on %s open=%v", grade, enr.Text("end_date"), open)
				}
			} else if !open {
				t.Fatalf("grade %d left on %s", grade, enr.Text("end_date"))
			}
		}
	}
	for _, n := range []int{1, 2, 3} {
		if sizes[n] == 0 {
			t.Fatalf("no household has %d children", n)
		}
	}
}

func sortTimes(in []time.Time) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j].Before(in[j-1]); j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}

func strconvGrade(s string) (int, error) {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New(s)
		}
		n = n*10 + int(c-'0')
	}
	if s == "" {
		return 0, errors.New("empty")
	}
	return n, nil
}

type memSink struct {
	rows map[string][]story.Row
}

func (m *memSink) Write(table string, row story.Row) error {
	if m.rows == nil {
		m.rows = map[string][]story.Row{}
	}
	m.rows[table] = append(m.rows[table], row)
	return nil
}

type countSink struct{ n int }

func (c *countSink) Write(string, story.Row) error {
	c.n++
	return nil
}
