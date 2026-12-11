package story

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	yaml "gopkg.in/yaml.v3"
)

// Plot is a decoded plot file that has not been checked against a
// world yet. Compile is the check. Keeping the two apart is what lets
// a bad handle fail before any row exists.
type Plot struct {
	Version string
	Kind    string
	World   string
	Name    string
	Steps   []Step
}

// Step is one verb call. Do is set only for the shell forms that wrap
// a body: repeat, pick, and chance. A world verb leaves it nil. Args
// holds the mapping under the verb key, with dates already reduced by
// Compile rather than here.
type Step struct {
	Verb string
	Args map[string]any
	Do   []Step
}

// UnmarshalYAML requires a single-key mapping. A step with two verbs
// would not say which one runs first, and the file would not match the
// list the design shows.
func (s *Step) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode || len(n.Content) != 2 {
		return fmt.Errorf("%w: a step is one verb", ErrDecoding)
	}
	key := n.Content[0].Value
	val := n.Content[1]
	switch key {
	case "repeat":
		var body struct {
			N  yaml.Node `yaml:"n"`
			Do []Step    `yaml:"do"`
		}
		if err := decodeKnown(val, &body, "n", "do"); err != nil {
			return err
		}
		// n is an int or the name of an int. Decoding straight into an
		// int would reject the name, which is how a drawn kid count
		// becomes the loop.
		n, err := nodeAny(&body.N)
		if err != nil {
			return err
		}
		*s = Step{Verb: "repeat", Args: map[string]any{"n": n}, Do: body.Do}
	case "pick":
		var body struct {
			Bind string   `yaml:"bind"`
			From []string `yaml:"from"`
			Do   []Step   `yaml:"do"`
		}
		if err := decodeKnown(val, &body, "bind", "from", "do"); err != nil {
			return err
		}
		*s = Step{
			Verb: "pick",
			Args: map[string]any{"bind": body.Bind, "from": body.From},
			Do:   body.Do,
		}
	case "draw":
		if err := allowKeys(val, "bind", "min", "max", "weighted", "from", "to"); err != nil {
			return err
		}
		args, err := decodeArgs(val)
		if err != nil {
			return err
		}
		*s = Step{Verb: "draw", Args: args}
	case "chance":
		if err := allowKeys(val, "p", "add", "when", "do"); err != nil {
			return err
		}
		rest, doNode, err := mappingWithout(val, "do")
		if err != nil {
			return err
		}
		args, err := decodeArgs(rest)
		if err != nil {
			return err
		}
		var do []Step
		if doNode != nil {
			if err := doNode.Decode(&do); err != nil {
				return fmt.Errorf("%w: %v", ErrDecoding, err)
			}
		}
		*s = Step{Verb: "chance", Args: args, Do: do}
	default:
		args, err := decodeArgs(val)
		if err != nil {
			return err
		}
		*s = Step{Verb: key, Args: args}
	}
	return nil
}

// decodeArgs reads a verb's mapping into map[string]any. Unknown keys
// are kept: the verb signature, not the decoder, knows which keys are
// legal, and that signature lives on the world.
func decodeArgs(n *yaml.Node) (map[string]any, error) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return map[string]any{}, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w: verb arguments are a mapping", ErrDecoding)
	}
	var args map[string]any
	if err := n.Decode(&args); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDecoding, err)
	}
	if args == nil {
		args = map[string]any{}
	}
	return args, nil
}

// decodeKnown rejects a key the shell form does not have. yaml's
// KnownFields flag does not apply inside a hand-written unmarshaler,
// so repeat: { n, do, weight } would otherwise ignore weight.
func decodeKnown(n *yaml.Node, dest any, allowed ...string) error {
	if err := allowKeys(n, allowed...); err != nil {
		return err
	}
	if err := n.Decode(dest); err != nil {
		return fmt.Errorf("%w: %v", ErrDecoding, err)
	}
	return nil
}

// allowKeys rejects a key the shell form does not have. Draw and
// chance decode into map[string]any afterwards, which would keep an
// unknown key for compile to miss.
func allowKeys(n *yaml.Node, allowed ...string) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("%w: expected a mapping", ErrDecoding)
	}
	ok := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		ok[a] = true
	}
	for i := 0; i < len(n.Content); i += 2 {
		k := n.Content[i].Value
		if !ok[k] {
			return fmt.Errorf("%w: unknown field %q", ErrDecoding, k)
		}
	}
	return nil
}

// mappingWithout copies a mapping with one key removed, and returns
// that key's value. Chance's do is a step list, and the generic map
// decoder would turn it into nested maps instead.
func mappingWithout(n *yaml.Node, drop string) (*yaml.Node, *yaml.Node, error) {
	if n.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("%w: expected a mapping", ErrDecoding)
	}
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	var found *yaml.Node
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == drop {
			found = n.Content[i+1]
			continue
		}
		out.Content = append(out.Content, n.Content[i], n.Content[i+1])
	}
	return out, found, nil
}

// nodeAny decodes a scalar node into the concrete value yaml would
// give a map[string]any field. A missing node is a nil, which compile
// reports as a bad value rather than a decode error.
func nodeAny(n *yaml.Node) (any, error) {
	if n == nil || n.Kind == 0 {
		return nil, nil
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDecoding, err)
	}
	return v, nil
}

// plotFile is the YAML shape before a world is consulted.
// Checking the world here would make a bad handle look like a
// syntax error, and those are not the same failure.
type plotFile struct {
	Version string `yaml:"version"`
	Kind    string `yaml:"kind"`
	World   string `yaml:"world"`
	Name    string `yaml:"name"`
	Steps   []Step `yaml:"steps"`
}

// popFile is the population envelope before mix entries are
// compiled. The split is what lets a bad weight name the plot
// instead of the YAML line.
type popFile struct {
	Version string     `yaml:"version"`
	Kind    string     `yaml:"kind"`
	World   string     `yaml:"world"`
	Name    string     `yaml:"name"`
	Seed    int64      `yaml:"seed"`
	Params  paramsNode `yaml:"params"`
	Mix     []mixFile  `yaml:"mix"`
	Catalog []Step     `yaml:"catalog"`
}

// paramsNode keeps the params mapping as a node. Decoding it into
// yaml.Node directly makes KnownFields look for a field named start,
// and the parameter names would have to be declared in Go.
type paramsNode struct {
	Node *yaml.Node
}

// UnmarshalYAML stores the node. A population with no params leaves
// Node nil, which is an empty parameter set.
func (p *paramsNode) UnmarshalYAML(n *yaml.Node) error {
	p.Node = n
	return nil
}

// mixFile uses pointers so an omitted weight is not a zero.
// Zero would look like a draw that generates nothing, and
// "left out" has to be its own error.
type mixFile struct {
	Plot   string `yaml:"plot"`
	Weight *int   `yaml:"weight"`
	Count  *int   `yaml:"count"`
}

// decodeYAML rejects a key this version does not know. A removed
// field has to fail here, or it sits in the file looking like it
// still does something.
func decodeYAML(data []byte, dest any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(dest); err != nil {
		return fmt.Errorf("%w: %v", ErrDecoding, err)
	}
	return nil
}

// checkEnvelope accepts only mockagen/v1 and the kind the caller
// asked for. There is no older plot file to keep reading.
func checkEnvelope(version, kind, want string) error {
	if version != Version {
		return fmt.Errorf("%w: version %q", ErrDecoding, version)
	}
	if kind != want {
		return fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	return nil
}

// ReadPlot decodes one plot file and does not compile it. LoadPopulation
// compiles a plot only after the catalog's handles are known; compiling
// here would reject a school name the population file is about to bind.
func ReadPlot(path string) (Plot, error) {
	data, err := readYAML(path)
	if err != nil {
		return Plot{}, err
	}
	return decodePlot(data)
}

// decodePlot requires a world and a name. A plot that names
// neither cannot be compiled later without guessing.
func decodePlot(data []byte) (Plot, error) {
	var f plotFile
	if err := decodeYAML(data, &f); err != nil {
		return Plot{}, err
	}
	if err := checkEnvelope(f.Version, f.Kind, "Plot"); err != nil {
		return Plot{}, err
	}
	if f.World == "" || f.Name == "" {
		return Plot{}, fmt.Errorf("%w: plot needs a world and a name", ErrDecoding)
	}
	return Plot{Version: f.Version, Kind: "Plot", World: f.World, Name: f.Name, Steps: f.Steps}, nil
}

// readYAML accepts YAML only. A JSON plot would be a second
// grammar for the same steps.
func readYAML(path string) ([]byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".yaml" && ext != ".yml" {
		return nil, fmt.Errorf("%w: %s", ErrFormat, ext)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// LoadPopulation reads a population file and the plot files it names.
// A mix entry `plot: ordinary` loads ordinary.plot.yaml beside it, and
// the plot's own name has to match that stem so the two cannot drift.
func LoadPopulation(path string) (*Population, error) {
	data, err := readYAML(path)
	if err != nil {
		return nil, err
	}
	var f popFile
	if err := decodeYAML(data, &f); err != nil {
		return nil, err
	}
	if err := checkEnvelope(f.Version, f.Kind, "Population"); err != nil {
		return nil, err
	}
	if f.World == "" || f.Name == "" {
		return nil, fmt.Errorf("%w: population needs a world and a name", ErrDecoding)
	}
	w, ok := Lookup(f.World)
	if !ok {
		return nil, &Error{Plot: f.Name, Step: -1, Err: fmt.Errorf("%w: %s", ErrUnknownWorld, f.World)}
	}
	dir := filepath.Dir(path)
	plots := make(map[string]Plot, len(f.Mix))
	for _, m := range f.Mix {
		if m.Plot == "" {
			return nil, &Error{Plot: f.Name, Step: -1, Err: fmt.Errorf("%w: mix entry has no plot", ErrBadMix)}
		}
		if _, seen := plots[m.Plot]; seen {
			continue
		}
		p, err := ReadPlot(filepath.Join(dir, m.Plot+".plot.yaml"))
		if err != nil {
			return nil, err
		}
		if p.Name != m.Plot {
			return nil, &Error{Plot: p.Name, Step: -1, Err: fmt.Errorf("%w: file stem %s", ErrBadValue, m.Plot)}
		}
		if p.World != f.World {
			return nil, &Error{Plot: p.Name, Step: -1, Err: fmt.Errorf("%w: %s", ErrUnknownWorld, p.World)}
		}
		plots[m.Plot] = p
	}
	params, err := decodeParams(f.Params.Node)
	if err != nil {
		return nil, &Error{Plot: f.Name, Step: -1, Err: err}
	}
	return compilePopulation(w, f, plots, params)
}
