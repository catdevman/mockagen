package story

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/catdevman/mockagen/pkg/schema"
)

// ErrColumn is a cell the schema will not accept. The run aborts on
// it. Skipping the row would drop the cast the population asked to
// see, and the file would look complete.
var ErrColumn = errors.New("column does not fit the schema")

// Projection is the column list one schema asks a writer to emit.
// Identity columns are absent. The insert list is one shape for every
// row, and naming an identity column would override the database
// default the schema recorded. A world that needs the value in a later
// row puts it in an ordinary column.
type Projection struct {
	// Name is the world's table name. The schema's name has to match
	// it, or the sink cannot tell which bag the file describes.
	Name string
	// Table is what the INSERT names. A qualified name stays qualified.
	Table string
	// Dialect is the schema's source dialect. Empty leaves the writer
	// on its default, which is postgres.
	Dialect string
	Columns []schema.Column
}

// Project builds the emit list for sch. Hand-written story schemas have
// no ordinals and stay in file order, which is the only order anyone
// stated. A captured schema whose every column has an ordinal is sorted
// into the database's order, the same rule as schema.Render: a bulk
// load maps fields by position, and a reordered list loads every value
// into the wrong column.
func Project(sch schema.Schema) (Projection, error) {
	name := strings.TrimSpace(sch.Name)
	table := strings.TrimSpace(sch.Source.Table)
	if name == "" {
		name = table
	}
	if table == "" {
		table = name
	}
	if name == "" {
		return Projection{}, fmt.Errorf("%w: schema has no name", ErrColumn)
	}
	if strings.ContainsAny(name, `/\`) {
		return Projection{}, fmt.Errorf("%w: schema name %q", ErrColumn, name)
	}

	seen := map[string]bool{}
	for _, col := range sch.Columns {
		if col.Name == "" || seen[col.Name] {
			return Projection{}, fmt.Errorf("%w: duplicate or empty column %q", ErrColumn, col.Name)
		}
		seen[col.Name] = true
	}

	ordered := slices.Clone(sch.Columns)
	if len(ordered) > 0 && !slices.ContainsFunc(ordered, func(c schema.Column) bool {
		return c.Ordinal <= 0
	}) {
		slices.SortStableFunc(ordered, func(a, b schema.Column) int {
			return cmp.Compare(a.Ordinal, b.Ordinal)
		})
	}

	cols := make([]schema.Column, 0, len(ordered))
	for _, col := range ordered {
		if col.Identity {
			continue
		}
		cols = append(cols, col)
	}
	if len(cols) == 0 {
		return Projection{}, fmt.Errorf("%w: schema %q has no columns", ErrColumn, name)
	}
	return Projection{
		Name:    name,
		Table:   table,
		Dialect: strings.TrimSpace(sch.Source.Dialect),
		Columns: cols,
	}, nil
}

// Values checks row against the projection and returns one pointer per
// column. A nil pointer is NULL. A pointer to an empty string is a
// deliberate blank, which is not NULL. An unset nullable column is
// NULL too: filler has already run, so anything still unset was left
// unset on purpose or has no generator type and the run would already
// have failed. Story text is not rewritten. The importer's coerce would
// turn a civil day into RFC3339, and the next reader would not see the
// day the world wrote.
func (p Projection) Values(row Row) ([]*string, error) {
	out := make([]*string, len(p.Columns))
	for i, col := range p.Columns {
		cell, ok := row.Cell(col.Name)
		if !ok || cell.Null {
			if !col.Nullable {
				why := "is unset"
				if ok && cell.Null {
					why = "is null"
				}
				return nil, fmt.Errorf("%w: column %q %s", ErrColumn, col.Name, why)
			}
			continue
		}
		if err := checkCell(col, cell.Text); err != nil {
			return nil, err
		}
		// s has to be this iteration's variable. One variable reused
		// across the row would make every pointer the last column.
		s := cell.Text
		out[i] = &s
	}
	return out, nil
}

// checkCell reports the schema facts a writer cannot see. Enum first,
// then the sql type. Length applies to text only: a date's limit is
// the civil layout, not a character count that would reject a valid day
// spelled with the wrong width.
func checkCell(col schema.Column, text string) error {
	if len(col.EnumValues) > 0 {
		ok := false
		for _, v := range col.EnumValues {
			if text == v {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("%w: column %q value %q is not allowed", ErrColumn, col.Name, text)
		}
	}
	switch kindOf(col.SQLType) {
	case colDate:
		if _, err := time.Parse(DateLayout, strings.TrimSpace(text)); err != nil {
			return fmt.Errorf("%w: column %q date %q", ErrColumn, col.Name, text)
		}
	case colInt:
		if _, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64); err != nil {
			return fmt.Errorf("%w: column %q value %q is not an integer", ErrColumn, col.Name, text)
		}
	case colNum:
		return checkNumber(col, text)
	default:
		if col.MaxLength != nil {
			n := utf8.RuneCountInString(text)
			if int64(n) > *col.MaxLength {
				return fmt.Errorf("%w: column %q length %d exceeds %d", ErrColumn, col.Name, n, *col.MaxLength)
			}
		}
	}
	return nil
}

type colKind uint8

const (
	colText colKind = iota
	colDate
	colInt
	colNum
)

// kindOf reads the sql type the schema recorded. Only the shapes a
// story cell can violate are distinguished. A timestamp stays text:
// the world writes a civil day, the writer quotes it, and the database
// coerces the literal. Reclassifying it here would reject that day.
func kindOf(sqlType string) colKind {
	t := strings.ToLower(strings.TrimSpace(sqlType))
	if i := strings.IndexByte(t, '('); i >= 0 {
		t = strings.TrimSpace(t[:i])
	}
	switch t {
	case "date":
		return colDate
	case "smallint", "integer", "int", "bigint", "tinyint", "mediumint",
		"serial", "bigserial", "smallserial", "int2", "int4", "int8",
		"serial2", "serial4", "serial8":
		return colInt
	case "numeric", "decimal", "number":
		return colNum
	default:
		return colText
	}
}

// checkNumber enforces scale and precision when the column states them.
// A bare "numeric" states neither. Treating that as scale 0 would reject
// every fractional value the column was willing to hold.
func checkNumber(col schema.Column, text string) error {
	scale, hasScale := scaleOf(col)
	prec, hasPrec := precOf(col)
	intDigits, fracDigits, err := splitDecimal(text)
	if err != nil {
		return fmt.Errorf("%w: column %q value %q is not numeric", ErrColumn, col.Name, text)
	}
	if hasScale && int64(fracDigits) > scale {
		return fmt.Errorf("%w: column %q scale %d exceeds %d", ErrColumn, col.Name, fracDigits, scale)
	}
	if !hasPrec {
		return nil
	}
	limit := prec
	if hasScale {
		if scale < 0 {
			scale = 0
		}
		limit = prec - scale
		if int64(intDigits) > limit {
			return fmt.Errorf("%w: column %q precision %d exceeds %d",
				ErrColumn, col.Name, intDigits+fracDigits, prec)
		}
		return nil
	}
	if int64(intDigits+fracDigits) > limit {
		return fmt.Errorf("%w: column %q precision %d exceeds %d",
			ErrColumn, col.Name, intDigits+fracDigits, prec)
	}
	return nil
}

func scaleOf(col schema.Column) (int64, bool) {
	if col.NumericScale != nil {
		return *col.NumericScale, true
	}
	return parenArg(col.SQLType, 1)
}

func precOf(col schema.Column) (int64, bool) {
	if col.NumericPrecision != nil {
		return *col.NumericPrecision, true
	}
	return parenArg(col.SQLType, 0)
}

// parenArg reads one side of numeric(12,2). idx 0 is precision and 1
// is scale. A type with no parenthesis has neither.
func parenArg(sqlType string, idx int) (int64, bool) {
	t := strings.ToLower(sqlType)
	open := strings.IndexByte(t, '(')
	if open < 0 {
		return 0, false
	}
	inner := t[open+1:]
	if c := strings.IndexByte(inner, ')'); c >= 0 {
		inner = inner[:c]
	}
	parts := strings.Split(inner, ",")
	if idx >= len(parts) {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(parts[idx]), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// splitDecimal counts digits the way a scale check has to. Trailing
// zeros after the point are not significant, or "1.50" would fail a
// scale of 2 once the zero is counted and pass once it is not,
// depending on who rendered the text.
func splitDecimal(s string) (intDigits, fracDigits int, err error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "+")
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return 0, 0, fmt.Errorf("empty")
	}
	intPart := s
	frac := ""
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		if strings.IndexByte(s[dot+1:], '.') >= 0 {
			return 0, 0, fmt.Errorf("two dots")
		}
		intPart = s[:dot]
		frac = s[dot+1:]
	}
	if intPart == "" {
		intPart = "0"
	}
	for _, c := range intPart + frac {
		if c < '0' || c > '9' {
			return 0, 0, fmt.Errorf("not numeric")
		}
	}
	frac = strings.TrimRight(frac, "0")
	intPart = strings.TrimLeft(intPart, "0")
	return len(intPart), len(frac), nil
}
