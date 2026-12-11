package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/catdevman/mockagen/pkg/mockagen"
	"github.com/catdevman/mockagen/pkg/schema"
	"github.com/catdevman/mockagen/pkg/story"

	// The story command is the one place the binary imports a world.
	// generateFakes does not. A world registers from init, so a plot
	// whose package is missing here fails as an unknown world instead
	// of writing a file of empty rows.
	_ "github.com/catdevman/mockagen/stories/commerce"
	_ "github.com/catdevman/mockagen/stories/education"
	_ "github.com/catdevman/mockagen/stories/finance"
	_ "github.com/catdevman/mockagen/stories/ledger"
)

// runStory writes one population through the schema files the caller
// named. The format is the ask: json or sql, the same writers gen uses.
// Other formats are refused because an open end date is NULL and those
// writers have no NULL. Tables with no schema are not files. A schema
// is one table, and a table nobody asked for has no column list to check.
func runStory(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("story", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var population, schemasPath, format, out, dialect string
	fs.StringVar(&population, "population", "", "population file")
	fs.StringVar(&schemasPath, "schemas", "", "schema file, or a directory of them")
	fs.StringVar(&format, "format", "", "json or sql")
	fs.StringVar(&out, "out", "", "directory to write one file per table")
	fs.StringVar(&dialect, "dialect", "", "sql dialect, overriding the schema")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "mockagen story: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if population == "" || schemasPath == "" || format == "" || out == "" {
		fmt.Fprintln(stderr, "mockagen story: -population, -schemas, -format, and -out are required")
		return 2
	}
	switch format {
	case "json", "sql":
	default:
		fmt.Fprintf(stderr, "mockagen story: -format %q: want json or sql\n", format)
		return 2
	}

	pop, err := story.LoadPopulation(population)
	if err != nil {
		fmt.Fprintf(stderr, "mockagen story: %v\n", err)
		return 1
	}
	schemas, projs, err := loadStorySchemas(schemasPath)
	if err != nil {
		fmt.Fprintf(stderr, "mockagen story: %v\n", err)
		return 1
	}
	known := map[string]bool{}
	for _, table := range pop.World().Flush() {
		known[table] = true
	}
	for name := range projs {
		if !known[name] {
			fmt.Fprintf(stderr, "mockagen story: schema %q is not a %s table\n",
				name, pop.World().Name())
			return 1
		}
	}

	writers, types, opened, err := openStoryWriters(pop.World().Flush(), projs, format, dialect, out)
	if err != nil {
		closeWriters(opened)
		fmt.Fprintf(stderr, "mockagen story: %v\n", err)
		return 1
	}
	_, err = story.Run(pop, story.Options{
		Schemas: schemas,
		Sink: &schemaSink{
			proj: projs,
			typ:  types,
			w:    writers,
		},
	})
	cerr := closeWriters(opened)
	if err != nil {
		fmt.Fprintf(stderr, "mockagen story: %v\n", err)
		return 1
	}
	if cerr != nil {
		fmt.Fprintf(stderr, "mockagen story: %v\n", cerr)
		return 1
	}
	return 0
}

// loadStorySchemas reads one schema file or every schema file in a
// directory. Plot files live next to populations, so a directory of
// schemas is not the plot directory: a plot's kind is not Schema and
// would fail here rather than be skipped quietly.
func loadStorySchemas(path string) (map[string]schema.Schema, map[string]story.Projection, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	if !info.IsDir() {
		paths = []string{path}
	} else {
		ents, err := os.ReadDir(path)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			switch ext {
			case ".yaml", ".yml", ".json":
				paths = append(paths, filepath.Join(path, e.Name()))
			}
		}
		slices.Sort(paths)
	}
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("no schema files in %s", path)
	}
	schemas := map[string]schema.Schema{}
	projs := map[string]story.Projection{}
	for _, p := range paths {
		sch, err := schema.Load(p)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", p, err)
		}
		proj, err := story.Project(sch)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", p, err)
		}
		if _, ok := projs[proj.Name]; ok {
			return nil, nil, fmt.Errorf("two schemas name table %q", proj.Name)
		}
		schemas[proj.Name] = sch
		projs[proj.Name] = proj
	}
	return schemas, projs, nil
}

// openStoryWriters opens one writer per schematized table, in the
// world's flush order, before the first row. An empty table is still a
// file: json is an empty array, sql is an empty file. Opening later
// would skip a table the schema asked for and the run happened to leave
// empty.
func openStoryWriters(flush []string, projs map[string]story.Projection, format, dialect, out string) (map[string]recordWriter, map[string]reflect.Type, []recordWriter, error) {
	writers := map[string]recordWriter{}
	types := map[string]reflect.Type{}
	var opened []recordWriter
	for _, table := range flush {
		proj, ok := projs[table]
		if !ok {
			continue
		}
		d := proj.Dialect
		if dialect != "" {
			d = dialect
		}
		fields, typ := storyRecordType(proj.Columns)
		path := filepath.Join(out, proj.Name+"."+format)
		if err := ensureOutputDir(path); err != nil {
			return nil, nil, opened, err
		}
		w, err := newRecordWriter(mockagen.MockagenConfig{
			Name:       proj.Name,
			Table:      proj.Table,
			FileFormat: format,
			Dialect:    d,
		}, fields, path)
		if err != nil {
			return nil, nil, opened, err
		}
		writers[table] = w
		types[table] = typ
		opened = append(opened, w)
	}
	return writers, types, opened, nil
}

// storyRecordType is the record the existing writers already accept.
// The field is a *string so a nil pointer can be NULL. generateFakes
// builds a struct of plain strings; this is the story path only.
func storyRecordType(cols []schema.Column) ([]reflect.StructField, reflect.Type) {
	fields := make([]reflect.StructField, len(cols))
	for i, col := range cols {
		name := col.Name
		fields[i] = reflect.StructField{
			Name: structFieldName(name, i),
			Type: reflect.TypeOf((*string)(nil)),
			Tag: reflect.StructTag(fmt.Sprintf(
				"json:%q yaml:%q csv:%q parquet:%q sql:%q",
				name, name, name, name, name)),
		}
	}
	return fields, reflect.StructOf(fields)
}

// schemaSink writes the tables the caller schematized and drops the
// rest. Attendance is still generated, because the world stamps it,
// but it is not a file unless a schema names it.
type schemaSink struct {
	proj map[string]story.Projection
	typ  map[string]reflect.Type
	w    map[string]recordWriter
}

func (s *schemaSink) Write(table string, row story.Row) error {
	proj, ok := s.proj[table]
	if !ok {
		return nil
	}
	vals, err := proj.Values(row)
	if err != nil {
		return err
	}
	rec := reflect.New(s.typ[table]).Elem()
	for i, v := range vals {
		if v == nil {
			continue
		}
		rec.Field(i).Set(reflect.ValueOf(v))
	}
	return s.w[table].WriteRecord(rec.Interface())
}

// closeWriters finishes every file a run opened. The first error is
// the one reported. Later files are still closed, or a json array
// would be left without its bracket.
func closeWriters(ws []recordWriter) error {
	var first error
	for _, w := range ws {
		if err := w.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
