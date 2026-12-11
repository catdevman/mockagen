package story

import (
	"errors"
	"strconv"
	"testing"
	"time"
)

// valueWorld records the int and the date a step was given. The shell
// tests need a verb that echoes a late-bound argument, and the school
// world would hide a shell bug inside attendance.
func valueWorld() *World {
	w := NewWorld("values", []string{"row"}, nil)
	w.Verb(Verb{
		Name: "mark",
		Params: []Param{
			{Name: "bind", Kind: KindBind, Required: true},
			{Name: "n", Kind: KindInt},
			{Name: "on", Kind: KindDate},
		},
		Call: func(c *Cast, a Args) error {
			cells := map[string]Cell{"name": Text(a.Name("bind"))}
			if a.Has("n") {
				cells["n"] = Text(strconv.Itoa(a.Int("n")))
			}
			if a.Has("on") {
				cells["on"] = Date(a.Date("on"))
			}
			if err := c.Bind(a.Name("bind"), a.Name("bind")); err != nil {
				return err
			}
			return c.Append("row", cells)
		},
	})
	return w
}

func TestDrawFeedsRepeatAndTheCall(t *testing.T) {
	// min and max are the same, so the draw is not a coin flip. Two
	// rows means repeat read the drawn count, and each row's n means
	// the verb received that same binding.
	prog, err := Compile(valueWorld(), "p", []Step{
		{Verb: "draw", Args: map[string]any{"bind": "kids", "min": 2, "max": 2}},
		{Verb: "repeat", Args: map[string]any{"n": "kids"}, Do: []Step{
			{Verb: "mark", Args: map[string]any{"bind": "row", "n": "kids"}},
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := NewSession(valueWorld(), Options{}).Play(prog)
	if err != nil {
		t.Fatal(err)
	}
	rows := snap.Tables["row"]
	if len(rows) != 2 || rows[0].Text("n") != "2" || rows[1].Text("n") != "2" {
		t.Fatalf("rows %v", rows)
	}
}

func TestChanceFollowsTheGrade(t *testing.T) {
	// p is 0. The body runs only when the adjustment applies, which is
	// the district rule with the rates turned all the way up and down
	// so the test does not depend on a roll.
	w := valueWorld()
	above, err := Compile(w, "above", []Step{
		{Verb: "draw", Args: map[string]any{"bind": "grade", "min": 9, "max": 9}},
		{Verb: "chance", Args: map[string]any{
			"p": 0, "add": 100, "when": map[string]any{"name": "grade", "gt": 8},
		}, Do: []Step{
			{Verb: "mark", Args: map[string]any{"bind": "hit"}},
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	below, err := Compile(w, "below", []Step{
		{Verb: "draw", Args: map[string]any{"bind": "grade", "min": 8, "max": 8}},
		{Verb: "chance", Args: map[string]any{
			"p": 0, "add": 100, "when": map[string]any{"name": "grade", "gt": 8},
		}, Do: []Step{
			{Verb: "mark", Args: map[string]any{"bind": "hit"}},
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess := NewSession(w, Options{})
	hi, err := sess.Play(above)
	if err != nil {
		t.Fatal(err)
	}
	if len(hi.Tables["row"]) != 1 {
		t.Fatalf("grade 9 wrote %d rows", len(hi.Tables["row"]))
	}
	lo, err := sess.Play(below)
	if err != nil {
		t.Fatal(err)
	}
	if len(lo.Tables["row"]) != 0 {
		t.Fatalf("grade 8 wrote %d rows", len(lo.Tables["row"]))
	}
}

func TestLookupChanceUsesTheLabel(t *testing.T) {
	// Both programs share the rate table. Only the drawn label differs,
	// so a row means the chance read the table instead of a flat percent.
	rates := paramSet{
		tables: map[string][]kv{
			"weight": {{"medium", 1}},
			"rate":   {{"low", 0}, {"medium", 100}, {"high", 0}},
		},
	}
	// The low program replaces the weight table. Medium stays in the
	// rate table so a missed lookup would fail rather than skip.
	low := rates
	low.tables = map[string][]kv{
		"weight": {{"low", 1}},
		"rate":   rates.tables["rate"],
	}
	for _, tc := range []struct {
		name string
		ps   paramSet
		rows int
	}{
		{"medium", rates, 1},
		{"low", low, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prog, err := compileIn(valueWorld(), tc.name, []Step{
				{Verb: "draw", Args: map[string]any{"bind": "tier", "weighted": "weight"}},
				{Verb: "chance", Args: map[string]any{
					"p": map[string]any{"lookup": "rate", "key": "tier"},
				}, Do: []Step{
					{Verb: "mark", Args: map[string]any{"bind": "hit"}},
				}},
			}, nil, tc.ps)
			if err != nil {
				t.Fatal(err)
			}
			snap, err := NewSession(valueWorld(), Options{}).Play(prog)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(snap.Tables["row"]); got != tc.rows {
				t.Fatalf("got %d rows, want %d", got, tc.rows)
			}
		})
	}
}

func TestDateWindowDropsTheClock(t *testing.T) {
	// The two edges are the same civil day, one of them carrying a
	// clock, so a window of one day has to survive both parsers.
	when := time.Date(2026, 11, 2, 15, 4, 0, 0, time.UTC)
	prog, err := Compile(valueWorld(), "day", []Step{
		{Verb: "draw", Args: map[string]any{"bind": "left", "from": when, "to": "2026-11-02"}},
		{Verb: "mark", Args: map[string]any{"bind": "row", "on": "left"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := NewSession(valueWorld(), Options{}).Play(prog)
	if err != nil {
		t.Fatal(err)
	}
	if got := snap.Tables["row"][0].Text("on"); got != "2026-11-02" {
		t.Fatalf("on %q", got)
	}
}

func TestDrawCompileRejects(t *testing.T) {
	w := valueWorld()
	params := paramSet{scalars: map[string]scalar{
		"unenroll": {kind: valInt, n: 0},
	}}
	cases := []struct {
		name  string
		steps []Step
		ps    paramSet
	}{
		{
			name:  "repeat names an int that was not drawn",
			steps: []Step{{Verb: "repeat", Args: map[string]any{"n": "kids"}, Do: []Step{{Verb: "mark", Args: map[string]any{"bind": "row"}}}}},
		},
		{
			name:  "draw has two shapes",
			steps: []Step{{Verb: "draw", Args: map[string]any{"bind": "x", "min": 1, "max": 2, "weighted": "nope"}}},
		},
		{
			name:  "chance add without when",
			steps: []Step{{Verb: "chance", Args: map[string]any{"p": 1, "add": 1}, Do: []Step{{Verb: "mark", Args: map[string]any{"bind": "row"}}}}},
		},
		{
			name:  "draw rebinds a parameter",
			ps:    params,
			steps: []Step{{Verb: "draw", Args: map[string]any{"bind": "unenroll", "min": 1, "max": 1}}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileIn(w, "p", tc.steps, nil, tc.ps)
			if err == nil {
				t.Fatal("compiled")
			}
			if !errors.Is(err, ErrBadValue) && !errors.Is(err, ErrRebind) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
