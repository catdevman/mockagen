package story

import (
	"errors"
	"testing"

	"github.com/catdevman/mockagen/pkg/schema"
)

// TestValuesRejectsACellTheSchemaWillNotHold is the gate in front of
// the writers. A null end on a non-nullable date would be inserted as
// a day, and a scale miss would load and then fail inside the database
// instead of at the plot.
func TestValuesRejectsACellTheSchemaWillNotHold(t *testing.T) {
	scale := int64(2)
	prec := int64(4)
	width := int64(3)
	cases := []struct {
		name string
		col  schema.Column
		cell Cell
		want string
	}{
		{
			name: "null on a required column",
			col:  schema.Column{Name: "end_date", SQLType: "date"},
			cell: Null(),
			want: `column does not fit the schema: column "end_date" is null`,
		},
		{
			name: "unset on a required column",
			col:  schema.Column{Name: "grade", SQLType: "text"},
			cell: Cell{},
			want: `column does not fit the schema: column "grade" is unset`,
		},
		{
			name: "date that is not a civil day",
			col:  schema.Column{Name: "start_date", SQLType: "date", Nullable: false},
			cell: Text("yesterday"),
			want: `column does not fit the schema: column "start_date" date "yesterday"`,
		},
		{
			name: "integer text",
			col:  schema.Column{Name: "grade", SQLType: "integer", Nullable: false},
			cell: Text("nine"),
			want: `column does not fit the schema: column "grade" value "nine" is not an integer`,
		},
		{
			name: "enum",
			col: schema.Column{
				Name: "tier", SQLType: "text", Nullable: false,
				EnumValues: []string{"low", "medium", "high"},
			},
			cell: Text("huge"),
			want: `column does not fit the schema: column "tier" value "huge" is not allowed`,
		},
		{
			name: "length",
			col: schema.Column{
				Name: "note", SQLType: "text", Nullable: false, MaxLength: &width,
			},
			cell: Text("abcd"),
			want: `column does not fit the schema: column "note" length 4 exceeds 3`,
		},
		{
			name: "scale",
			col: schema.Column{
				Name: "spent", SQLType: "numeric", Nullable: false, NumericScale: &scale,
			},
			cell: Text("1.255"),
			want: `column does not fit the schema: column "spent" scale 3 exceeds 2`,
		},
		{
			name: "precision",
			col: schema.Column{
				Name: "spent", SQLType: "numeric(4,2)", Nullable: false,
				NumericPrecision: &prec, NumericScale: &scale,
			},
			cell: Text("123.45"),
			want: `column does not fit the schema: column "spent" precision 5 exceeds 4`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Projection{Name: "t", Table: "t", Columns: []schema.Column{tc.col}}
			row := Row{Cells: map[string]Cell{}}
			if tc.cell.Present {
				row.Cells[tc.col.Name] = tc.cell
			}
			_, err := p.Values(row)
			if err == nil || err.Error() != tc.want || !errors.Is(err, ErrColumn) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// TestValuesKeepsNullAndBlank is the enrollment case. An open end is
// NULL, a blank grade is an empty string, and neither is a missing cell
// the filler may replace.
func TestValuesKeepsNullAndBlank(t *testing.T) {
	p := Projection{Columns: []schema.Column{
		{Name: "grade", SQLType: "text", Nullable: false},
		{Name: "start_date", SQLType: "date", Nullable: false},
		{Name: "end_date", SQLType: "date", Nullable: true},
	}}
	row := Row{Cells: map[string]Cell{
		"grade":      Blank(),
		"start_date": Text("2026-08-12"),
		"end_date":   Null(),
	}}
	got, err := p.Values(row)
	if err != nil {
		t.Fatal(err)
	}
	if got[0] == nil || *got[0] != "" {
		t.Fatalf("grade %#v", got[0])
	}
	if got[1] == nil || *got[1] != "2026-08-12" {
		t.Fatalf("start %#v", got[1])
	}
	if got[2] != nil {
		t.Fatalf("end %#v, want NULL", *got[2])
	}
}

// TestProjectOmitsIdentityAndSortsOrdinals guards the insert list. An
// identity column that leaked into the list would override the database
// default. A captured schema is sorted only when every ordinal is set,
// because a zero would sort ahead of the real first column.
func TestProjectOmitsIdentityAndSortsOrdinals(t *testing.T) {
	sorted, err := Project(schema.Schema{
		Name: "enrollment",
		Columns: []schema.Column{
			{Name: "grade", Ordinal: 2},
			{Name: "id", Identity: true, Ordinal: 1},
			{Name: "end_date", Ordinal: 3},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sorted.Table != "enrollment" {
		t.Fatalf("table %q", sorted.Table)
	}
	got := make([]string, len(sorted.Columns))
	for i, c := range sorted.Columns {
		got[i] = c.Name
	}
	want := []string{"grade", "end_date"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("columns %q, want %q", got, want)
	}

	fileOrder, err := Project(schema.Schema{
		Name:   "enrollment",
		Source: schema.Source{Table: "public.enrollment", Dialect: "postgres"},
		Columns: []schema.Column{
			{Name: "end_date", Ordinal: 3},
			{Name: "grade"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fileOrder.Table != "public.enrollment" || fileOrder.Dialect != "postgres" {
		t.Fatalf("table %q dialect %q", fileOrder.Table, fileOrder.Dialect)
	}
	if fileOrder.Columns[0].Name != "end_date" || fileOrder.Columns[1].Name != "grade" {
		t.Fatalf("file order lost: %s then %s", fileOrder.Columns[0].Name, fileOrder.Columns[1].Name)
	}
}

func TestProjectRejectsABadSchema(t *testing.T) {
	_, err := Project(schema.Schema{Columns: []schema.Column{{Name: "grade"}}})
	if !errors.Is(err, ErrColumn) {
		t.Fatalf("missing name: %v", err)
	}
	_, err = Project(schema.Schema{
		Name: "enrollment",
		Columns: []schema.Column{
			{Name: "grade"},
			{Name: "grade"},
		},
	})
	if !errors.Is(err, ErrColumn) {
		t.Fatalf("duplicate: %v", err)
	}
	_, err = Project(schema.Schema{
		Name:    "enrollment",
		Columns: []schema.Column{{Name: "id", Identity: true}},
	})
	if !errors.Is(err, ErrColumn) {
		t.Fatalf("only identity: %v", err)
	}
}

// TestEnrollmentSchemaKeepsAnOpenEnd guards the checked-in schema. The
// file is what `mockagen story` reads. If end_date stops being nullable,
// an open span fails the run or, worse, gets a filled day.
func TestEnrollmentSchemaKeepsAnOpenEnd(t *testing.T) {
	sch, err := schema.Load("../../test_data/story/education/schema/enrollment.schema.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Project(sch)
	if err != nil {
		t.Fatal(err)
	}
	wantCols := []string{"id", "person_id", "organization_id", "grade", "start_date", "end_date"}
	if len(p.Columns) != len(wantCols) {
		t.Fatalf("columns %d, want %d", len(p.Columns), len(wantCols))
	}
	for i, name := range wantCols {
		if p.Columns[i].Name != name {
			t.Fatalf("column %d %q, want %q", i, p.Columns[i].Name, name)
		}
	}
	if p.Columns[len(p.Columns)-1].Name != "end_date" || !p.Columns[len(p.Columns)-1].Nullable {
		t.Fatal("end_date must stay nullable")
	}
	row := Row{Cells: map[string]Cell{
		"id":              Text("p"),
		"person_id":       Text("c"),
		"organization_id": Text("s"),
		"grade":           Text("4"),
		"start_date":      Text("2026-08-12"),
		"end_date":        Null(),
	}}
	got, err := p.Values(row)
	if err != nil {
		t.Fatal(err)
	}
	if got[3] == nil || *got[3] != "4" || got[4] == nil || *got[4] != "2026-08-12" || got[5] != nil {
		t.Fatalf("grade/start/end = %#v %#v %#v", got[3], got[4], got[5])
	}
}
