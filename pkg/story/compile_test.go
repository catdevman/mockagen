package story

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func shellWorld() *World {
	w := NewWorld("shell", []string{"row"}, nil)
	w.Verb(Verb{
		Name: "make",
		Params: []Param{
			{Name: "bind", Kind: KindBind, Required: true},
			{Name: "n", Kind: KindInt},
		},
		Call: func(c *Cast, a Args) error {
			if err := c.Bind(a.Name("bind"), a.Name("bind")); err != nil {
				return err
			}
			return c.Append("row", map[string]Cell{"name": Text(a.Name("bind"))})
		},
	})
	w.Verb(Verb{
		Name: "use",
		Params: []Param{
			{Name: "who", Kind: KindHandle, Required: true},
		},
		Call: func(c *Cast, a Args) error {
			v, _ := a.Ref("who").(string)
			return c.Append("row", map[string]Cell{"name": Text(v)})
		},
	})
	return w
}

func TestCompileRejects(t *testing.T) {
	w := shellWorld()
	cases := []struct {
		name  string
		steps []Step
		lock  []string
		want  error
	}{
		{
			name:  "unknown verb",
			steps: []Step{{Verb: "transfer"}},
			want:  ErrUnknownVerb,
		},
		{
			name:  "unknown argument",
			steps: []Step{{Verb: "make", Args: map[string]any{"bind": "a", "extra": 1}}},
			want:  ErrUnknownArg,
		},
		{
			name:  "missing argument",
			steps: []Step{{Verb: "make"}},
			want:  ErrMissingArg,
		},
		{
			name:  "handle used before it is bound",
			steps: []Step{{Verb: "use", Args: map[string]any{"who": "a"}}},
			want:  ErrUnbound,
		},
		{
			name: "second bind of the same name",
			steps: []Step{
				{Verb: "make", Args: map[string]any{"bind": "a"}},
				{Verb: "make", Args: map[string]any{"bind": "a"}},
			},
			want: ErrRebind,
		},
		{
			name:  "catalog name is locked",
			steps: []Step{{Verb: "make", Args: map[string]any{"bind": "north"}}},
			lock:  []string{"north"},
			want:  ErrRebind,
		},
		{
			name:  "int argument is text",
			steps: []Step{{Verb: "make", Args: map[string]any{"bind": "a", "n": "2"}}},
			want:  ErrBadValue,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile(w, "p", tc.steps, tc.lock)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestCompileRepeatAndPick(t *testing.T) {
	w := shellWorld()
	prog, err := Compile(w, "loop", []Step{
		{Verb: "make", Args: map[string]any{"bind": "a"}},
		{Verb: "make", Args: map[string]any{"bind": "b"}},
		{
			Verb: "repeat",
			Args: map[string]any{"n": 2},
			Do: []Step{{
				Verb: "pick",
				Args: map[string]any{"bind": "c", "from": []string{"a", "b"}},
				Do:   []Step{{Verb: "use", Args: map[string]any{"who": "c"}}},
			}},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := NewSession(w, Options{}).Play(prog)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(snap.Tables["row"]); got != 4 {
		t.Fatalf("got %d rows, want 4", got)
	}
	last := snap.Tables["row"][3].Text("name")
	if last != "a" && last != "b" {
		t.Fatalf("pick wrote %q", last)
	}
}

func TestDecodeRejects(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want error
	}{
		{"kind", "version: mockagen/v1\nkind: Spec\nworld: shell\nname: x\nsteps: []\n", ErrUnknownKind},
		{"version", "version: mockagen/v0\nkind: Plot\nworld: shell\nname: x\nsteps: []\n", ErrDecoding},
		{"two verbs", "version: mockagen/v1\nkind: Plot\nworld: shell\nname: x\nsteps:\n  - make: {bind: a}\n    use: {who: a}\n", ErrDecoding},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodePlot([]byte(tc.yaml))
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestMixMustBeOneOf(t *testing.T) {
	w := shellWorld()
	plot := Plot{Name: "one", World: "shell", Steps: []Step{
		{Verb: "make", Args: map[string]any{"bind": "a"}},
	}}
	both := 1
	_, err := compilePopulation(w, popFile{
		Name: "pop", World: "shell",
		Mix: []mixFile{{Plot: "one", Weight: &both, Count: &both}},
	}, map[string]Plot{"one": plot}, paramSet{})
	if !errors.Is(err, ErrBadMix) {
		t.Fatalf("got %v, want %v", err, ErrBadMix)
	}
	_, err = compilePopulation(w, popFile{
		Name: "pop", World: "shell",
		Mix: []mixFile{{Plot: "one"}},
	}, map[string]Plot{"one": plot}, paramSet{})
	if !errors.Is(err, ErrBadMix) {
		t.Fatalf("got %v, want %v", err, ErrBadMix)
	}
}

func TestUnknownWorldFailsBeforeARow(t *testing.T) {
	dir := t.TempDir()
	body := []byte("version: mockagen/v1\nkind: Population\nworld: nowhere\nname: x\nseed: 1\nmix:\n  - plot: one\n    count: 1\n")
	path := filepath.Join(dir, "x.population.yaml")
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	// The plot file is absent on purpose. Lookup happens before any
	// plot is read, so a bad world name must not depend on that file.
	_, err := LoadPopulation(path)
	if !errors.Is(err, ErrUnknownWorld) {
		t.Fatalf("got %v, want unknown world", err)
	}
}
