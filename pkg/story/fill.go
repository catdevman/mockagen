package story

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"

	"github.com/catdevman/mockagen/pkg/mockagen/types"
	"github.com/catdevman/mockagen/pkg/schema"
	"github.com/go-faker/faker/v4"
)

// Filler draws columns a verb left unset. A column the world set stays,
// including a deliberate blank or NULL. Identity columns stay absent
// so an insert omits them and the database default fires.
type Filler interface {
	Fill(table string, row *Row) error
}

// Catalog fills from schema generator decisions. Custom List draws use
// the filler seed. Every other registered type goes through faker, and
// that path is not seeded: faker's source is process-global, and
// replacing it would change generateFakes in every other test in the
// same process. A test that needs the filler seed to replay uses a
// Custom List column.
type Catalog struct {
	schemas map[string]schema.Schema
	rng     *rand.Rand
	types   map[string]reflect.Type
}

// NewCatalog builds a filler whose Custom List stream is seed.
// schemas is keyed by the world's table name, not by the schema's
// own name: the flush list is the only name the rows have.
func NewCatalog(schemas map[string]schema.Schema, seed int64) *Catalog {
	a := splitmix(uint64(seed), 1)
	b := splitmix(a, 2)
	return &Catalog{
		schemas: schemas,
		rng:     rand.New(rand.NewPCG(a, b)),
		types:   map[string]reflect.Type{},
	}
}

// Fill writes unset, non-identity columns. An unknown table is left
// as the world wrote it: a story with no schema still runs, and the
// plot's columns are already set.
func (c *Catalog) Fill(table string, row *Row) error {
	sch, ok := c.schemas[table]
	if !ok {
		return nil
	}
	if row.Cells == nil {
		row.Cells = map[string]Cell{}
	}
	for _, col := range sch.Columns {
		if cell := row.Cells[col.Name]; cell.Present {
			continue
		}
		// Identity stays unset on purpose. Filling it would put a
		// value in a column the importer is documented to omit.
		if col.Identity {
			continue
		}
		text, err := c.draw(col)
		if err != nil {
			return err
		}
		row.Cells[col.Name] = Text(text)
	}
	return nil
}

// draw turns one unset column into text. Identity columns never
// reach it. An empty or unknown type uses the sentinel Render
// already returns, and a story does not soften that.
func (c *Catalog) draw(col schema.Column) (string, error) {
	name := strings.TrimSpace(col.Type)
	if name == "" {
		return "", fmt.Errorf("%w: column %q", schema.ErrUnresolvedType, col.Name)
	}
	spec, ok := types.Lookup(name)
	if !ok {
		return "", fmt.Errorf("%w: column %q has type %q", schema.ErrUnknownType, col.Name, name)
	}
	if spec.RequiresValues {
		values := col.Values
		if len(values) == 0 {
			values = col.EnumValues
		}
		if len(values) == 0 {
			return "", fmt.Errorf("%w: column %q has type %q", schema.ErrMissingValues, col.Name, name)
		}
		return values[c.rng.IntN(len(values))], nil
	}
	// Blank is a real catalog type whose value is the empty string.
	// Going through faker for it would still be empty, and would take
	// the process-global source for no reason.
	if name == "Blank" {
		return "", nil
	}
	return c.fake(spec.FakerTag)
}

// fake builds a one-field struct for a catalog tag. The type is
// cached because StructOf takes a process-wide lock, the same
// reason generateFakes builds its record type once.
func (c *Catalog) fake(tag string) (string, error) {
	typ, ok := c.types[tag]
	if !ok {
		// StructOf walks the field list and takes a process-wide lock.
		// generateFakes builds its record type once for the same reason.
		typ = reflect.StructOf([]reflect.StructField{{
			Name: "V",
			Type: reflect.TypeOf(""),
			Tag:  reflect.StructTag(`faker:"` + tag + `"`),
		}})
		c.types[tag] = typ
	}
	ptr := reflect.New(typ).Interface()
	if err := faker.FakeData(ptr); err != nil {
		return "", err
	}
	return reflect.ValueOf(ptr).Elem().Field(0).String(), nil
}
