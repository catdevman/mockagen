package story

import (
	"errors"
	"testing"

	"github.com/catdevman/mockagen/pkg/schema"
)

func TestFillerLeavesWhatThePlotSet(t *testing.T) {
	w := NewWorld("fill", []string{"note"}, nil)
	w.Verb(Verb{
		Name: "note",
		Params: []Param{
			{Name: "bind", Kind: KindBind, Required: true},
		},
		Call: func(c *Cast, a Args) error {
			if err := c.Bind(a.Name("bind"), a.Name("bind")); err != nil {
				return err
			}
			// title is a deliberate blank. extra and body are unset
			// so the filler has something to draw. serial is absent
			// because it is an identity column.
			return c.Append("note", map[string]Cell{
				"id":    Text("fixed"),
				"title": Blank(),
			})
		},
	})
	values := []string{"oak", "elm", "pine", "ash", "bay", "fir", "yew", "fig"}
	schemas := map[string]schema.Schema{
		"note": {Columns: []schema.Column{
			{Name: "id", Type: "GUID"},
			{Name: "title", Type: "Full Name"},
			{Name: "body", Type: "Custom List", Values: values},
			{Name: "serial", Identity: true},
			{Name: "extra", Type: "Full Name"},
		}},
	}
	play := func(seed int64) Row {
		t.Helper()
		s := NewSession(w, Options{StorySeed: 5, FillerSeed: &seed, Schemas: schemas})
		prog, err := Compile(w, "p", []Step{{
			Verb: "note", Args: map[string]any{"bind": "n"},
		}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := s.Play(prog)
		if err != nil {
			t.Fatal(err)
		}
		if s.Stats().FillerSeed != seed {
			t.Fatalf("filler seed %d, want %d", s.Stats().FillerSeed, seed)
		}
		return snap.Tables["note"][0]
	}
	a := play(1)
	b := play(1)
	c := play(99)
	if a.Text("id") != "fixed" || b.Text("id") != "fixed" {
		t.Fatalf("id changed: %q", a.Text("id"))
	}
	title, ok := a.Cell("title")
	if !ok || title.Text != "" || title.Null {
		t.Fatalf("blank title became %#v", title)
	}
	if _, ok := a.Cell("serial"); ok {
		t.Fatal("identity column was filled")
	}
	if a.Text("extra") == "" {
		t.Fatal("unset column was not filled")
	}
	if a.Text("body") != b.Text("body") {
		t.Fatalf("same filler seed drew %q and %q", a.Text("body"), b.Text("body"))
	}
	if a.Text("body") == c.Text("body") {
		t.Fatalf("filler seeds 1 and 99 both drew %q", a.Text("body"))
	}
	known := map[string]bool{}
	for _, v := range values {
		known[v] = true
	}
	if !known[a.Text("body")] || !known[c.Text("body")] {
		t.Fatalf("body %q / %q is not from the list", a.Text("body"), c.Text("body"))
	}
}

func TestFillerSentinels(t *testing.T) {
	cases := []struct {
		name string
		col  schema.Column
		want error
	}{
		{"unresolved", schema.Column{Name: "a"}, schema.ErrUnresolvedType},
		{"unknown", schema.Column{Name: "a", Type: "Not A Type"}, schema.ErrUnknownType},
		{"no values", schema.Column{Name: "a", Type: "Custom List"}, schema.ErrMissingValues},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewCatalog(map[string]schema.Schema{
				"t": {Columns: []schema.Column{tc.col}},
			}, 1)
			err := c.Fill("t", &Row{Cells: map[string]Cell{}})
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}
