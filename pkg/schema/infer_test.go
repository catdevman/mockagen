package schema_test

import (
	"slices"
	"testing"

	"github.com/catdevman/mockagen/pkg/mockagen/types"
	"github.com/catdevman/mockagen/pkg/schema"
)

// TestInferRules drives every inference rule, including the integer
// primary key and the numeric column. A type string that is not in the
// catalog does not fail on its own: generation looks it up by exact
// text and fills the column with random strings. The lookup in this
// test is that guard.
func TestInferRules(t *testing.T) {
	enums := []string{"active", "suspended", "closed"}
	cases := []struct {
		name       string
		col        schema.Column
		wantType   string
		wantID     string
		wantValues []string
	}{
		{
			name:     "uuid primary key is a text key",
			col:      schema.Column{Name: "id", SQLType: "uuid", PrimaryKey: true},
			wantType: "GUID",
			wantID:   "key:text-pk",
		},
		{
			name:     "unique email is a key before it is a name",
			col:      schema.Column{Name: "email", SQLType: "varchar(255)", Unique: true},
			wantType: "GUID",
			wantID:   "key:text-pk",
		},
		{
			name:     "email",
			col:      schema.Column{Name: "email", SQLType: "varchar(255)"},
			wantType: "Email Address",
			wantID:   "name:email",
		},
		{
			name:     "email_address",
			col:      schema.Column{Name: "Email_Address", SQLType: "text"},
			wantType: "Email Address",
			wantID:   "name:email",
		},
		{
			name:     "suffix _email",
			col:      schema.Column{Name: "user_email", SQLType: "text"},
			wantType: "Email Address",
			wantID:   "name:email",
		},
		{
			name:     "notemail is not an email",
			col:      schema.Column{Name: "notemail", SQLType: "text"},
			wantType: "Sentence",
			wantID:   "type:text",
		},
		{
			name:     "first_name",
			col:      schema.Column{Name: "first_name", SQLType: "text"},
			wantType: "First Name",
			wantID:   "name:first_name",
		},
		{
			name:     "fname",
			col:      schema.Column{Name: "fname", SQLType: "varchar(40)"},
			wantType: "First Name",
			wantID:   "name:first_name",
		},
		{
			name:     "given_name",
			col:      schema.Column{Name: "given_name", SQLType: "character varying(40)"},
			wantType: "First Name",
			wantID:   "name:first_name",
		},
		{
			name:     "created_at",
			col:      schema.Column{Name: "created_at", SQLType: "text"},
			wantType: "Datetime",
			wantID:   "name:*_at",
		},
		{
			name:     "signed_up_at prefers the name over the type",
			col:      schema.Column{Name: "signed_up_at", SQLType: "timestamp with time zone"},
			wantType: "Datetime",
			wantID:   "name:*_at",
		},
		{
			name:     "integer primary key is a row number",
			col:      schema.Column{Name: "id", SQLType: "integer", PrimaryKey: true, Type: "Sentence", InferredBy: "type:text"},
			wantType: "Row Number",
			wantID:   "key:int-pk",
		},
		{
			name:     "integer primary key does not fall through to its name",
			col:      schema.Column{Name: "created_at", SQLType: "bigint", PrimaryKey: true},
			wantType: "Row Number",
			wantID:   "key:int-pk",
		},
		{
			name: "plain integer stays unresolved",
			col:  schema.Column{Name: "login_count", SQLType: "integer", Nullable: true},
		},
		{
			name:       "enum copies the catalog labels",
			col:        schema.Column{Name: "status", SQLType: "user_status", EnumValues: enums},
			wantType:   "Custom List",
			wantID:     "rule:enum",
			wantValues: enums,
		},
		{
			name:       "enum beats a name",
			col:        schema.Column{Name: "email", SQLType: "user_status", EnumValues: enums},
			wantType:   "Custom List",
			wantID:     "rule:enum",
			wantValues: enums,
		},
		{
			name:     "boolean",
			col:      schema.Column{Name: "active", SQLType: "boolean"},
			wantType: "Boolean",
			wantID:   "type:bool",
		},
		{
			name:     "bit",
			col:      schema.Column{Name: "active", SQLType: "bit"},
			wantType: "Boolean",
			wantID:   "type:bool",
		},
		{
			name:     "tinyint(1)",
			col:      schema.Column{Name: "active", SQLType: "tinyint(1)"},
			wantType: "Boolean",
			wantID:   "type:bool",
		},
		{
			name:     "tinyint(1) primary key is an integer key",
			col:      schema.Column{Name: "id", SQLType: "tinyint(1)", PrimaryKey: true},
			wantType: "Row Number",
			wantID:   "key:int-pk",
		},
		{
			name: "tinyint without the width is not a bool",
			col:  schema.Column{Name: "n", SQLType: "tinyint"},
		},
		{
			name:     "timestamp",
			col:      schema.Column{Name: "when", SQLType: "timestamp"},
			wantType: "Datetime",
			wantID:   "type:timestamp",
		},
		{
			name:     "datetime2",
			col:      schema.Column{Name: "when", SQLType: "datetime2(7)"},
			wantType: "Datetime",
			wantID:   "type:timestamp",
		},
		{
			name:     "date",
			col:      schema.Column{Name: "born", SQLType: "date"},
			wantType: "Datetime",
			wantID:   "type:timestamp",
		},
		{
			name: "time is not a timestamp rule",
			col:  schema.Column{Name: "born", SQLType: "time"},
		},
		{
			name:     "numeric is a number",
			col:      schema.Column{Name: "balance", SQLType: "numeric(12,2)"},
			wantType: "Number",
			wantID:   "type:numeric",
		},
		{
			name:     "decimal is the same number rule",
			col:      schema.Column{Name: "balance", SQLType: "decimal(12,2)"},
			wantType: "Number",
			wantID:   "type:numeric",
		},
		{
			name:     "numeric named created_at still follows the name",
			col:      schema.Column{Name: "created_at", SQLType: "numeric(12,2)"},
			wantType: "Datetime",
			wantID:   "name:*_at",
		},
		{
			name: "float matches no rule",
			col:  schema.Column{Name: "ratio", SQLType: "float"},
		},
		{
			name:     "text",
			col:      schema.Column{Name: "note", SQLType: "text"},
			wantType: "Sentence",
			wantID:   "type:text",
		},
		{
			name:     "character varying",
			col:      schema.Column{Name: "note", SQLType: "character varying(255)"},
			wantType: "Sentence",
			wantID:   "type:text",
		},
		{
			name:     "character",
			col:      schema.Column{Name: "code", SQLType: "character(2)"},
			wantType: "Sentence",
			wantID:   "type:text",
		},
		{
			name:     "nvarchar",
			col:      schema.Column{Name: "note", SQLType: "nvarchar(max)"},
			wantType: "Sentence",
			wantID:   "type:text",
		},
		{
			name:     "nchar",
			col:      schema.Column{Name: "code", SQLType: "nchar(2)"},
			wantType: "Sentence",
			wantID:   "type:text",
		},
		{
			name: "jsonb email is a document",
			col:  schema.Column{Name: "email", SQLType: "jsonb"},
		},
		{
			name: "json",
			col:  schema.Column{Name: "payload", SQLType: "json"},
		},
		{
			name:     "jsonb array is not a document",
			col:      schema.Column{Name: "email", SQLType: "jsonb[]"},
			wantType: "Email Address",
			wantID:   "name:email",
		},
		{
			name:     "unique uuid",
			col:      schema.Column{Name: "token", SQLType: "uuid", Unique: true},
			wantType: "GUID",
			wantID:   "key:text-pk",
		},
		{
			name:     "bare uuid",
			col:      schema.Column{Name: "token", SQLType: "uuid"},
			wantType: "GUID",
			wantID:   "type:uuid",
		},
		{
			name:     "uniqueidentifier",
			col:      schema.Column{Name: "token", SQLType: "uniqueidentifier"},
			wantType: "GUID",
			wantID:   "type:uuid",
		},
		{
			name: "bit varying is not a flag",
			col:  schema.Column{Name: "mask", SQLType: "bit varying"},
		},
		{
			name:       "user decision is kept",
			col:        schema.Column{Name: "email", SQLType: "varchar(255)", Type: "Word", InferredBy: "user", Values: []string{"a"}},
			wantType:   "Word",
			wantID:     "user",
			wantValues: []string{"a"},
		},
		{
			name:     "a previous guess is replaced",
			col:      schema.Column{Name: "email", SQLType: "varchar(255)", Type: "Sentence", InferredBy: "type:text", Values: []string{"stale"}},
			wantType: "Email Address",
			wantID:   "name:email",
		},
	}
	seen := map[string]string{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := schema.Infer(schema.Schema{Columns: []schema.Column{tc.col}})
			if len(got.Columns) != 1 {
				t.Fatalf("columns = %d, want 1", len(got.Columns))
			}
			col := got.Columns[0]
			if col.Type != tc.wantType || col.InferredBy != tc.wantID {
				t.Fatalf("type %q by %q, want %q by %q", col.Type, col.InferredBy, tc.wantType, tc.wantID)
			}
			if !slices.Equal(col.Values, tc.wantValues) {
				t.Fatalf("values %#v, want %#v", col.Values, tc.wantValues)
			}
			if tc.wantType != "" {
				if _, ok := types.Lookup(tc.wantType); !ok {
					t.Fatalf("type %q is not in the catalog", tc.wantType)
				}
			}
		})
		if tc.wantID != "" && tc.wantID != "user" {
			if prev, ok := seen[tc.wantID]; ok && prev != tc.wantType {
				t.Errorf("rule %s emitted %q and %q", tc.wantID, prev, tc.wantType)
			}
			seen[tc.wantID] = tc.wantType
		}
	}
	for _, id := range []string{
		"key:int-pk", "key:text-pk", "rule:enum", "name:email", "name:first_name",
		"name:*_at", "type:uuid", "type:bool", "type:timestamp", "type:numeric",
		"type:text",
	} {
		if _, ok := seen[id]; !ok {
			t.Errorf("no case emitted rule %s", id)
		}
	}
}

// TestInferJSONDocumentKeepsSQLType pins the exemption the name rules
// would otherwise undo. A jsonb column called email is not an email
// address, and the sql_type has to stay jsonb so a field map can still
// tell a document from text.
func TestInferJSONDocumentKeepsSQLType(t *testing.T) {
	in := schema.Schema{Columns: []schema.Column{{
		Name: "email", SQLType: "jsonb",
	}}}
	got := schema.Infer(in)
	if len(got.Columns) != 1 {
		t.Fatalf("columns = %d", len(got.Columns))
	}
	col := got.Columns[0]
	if col.SQLType != "jsonb" || col.Type != "" || col.InferredBy != "" {
		t.Fatalf("column = %+v", col)
	}
}

// TestInferDoesNotAlias clones the value list. The caller's enum slice
// is a fact, and editing the decision must not change it.
func TestInferDoesNotAlias(t *testing.T) {
	enums := []string{"active", "closed"}
	in := schema.Schema{Columns: []schema.Column{{
		Name: "status", SQLType: "user_status", EnumValues: enums,
	}}}
	got := schema.Infer(in)
	got.Columns[0].Values[0] = "changed"
	if enums[0] != "active" {
		t.Fatalf("enum fact changed to %q", enums[0])
	}
	if in.Columns[0].Type != "" {
		t.Fatalf("input type = %q, want empty", in.Columns[0].Type)
	}
}

func TestInferNumericBounds(t *testing.T) {
	p12, s2 := int64(12), int64(2)
	cases := []struct {
		name         string
		col          schema.Column
		wantDecimals int64
		wantMin      string
		wantMax      string
	}{
		{
			name:         "numeric(12,2)",
			col:          schema.Column{Name: "balance", SQLType: "numeric(12,2)"},
			wantDecimals: 2,
			wantMin:      "0",
			wantMax:      "9999999999.99",
		},
		{
			name:         "numeric(4,0)",
			col:          schema.Column{Name: "qty", SQLType: "numeric(4,0)"},
			wantDecimals: 0,
			wantMin:      "0",
			wantMax:      "9999",
		},
		{
			name:         "numeric(2,2)",
			col:          schema.Column{Name: "ratio", SQLType: "numeric(2,2)"},
			wantDecimals: 2,
			wantMin:      "0",
			wantMax:      "0.99",
		},
		{
			name: "precision and scale pointers win over a bare type",
			col: schema.Column{
				Name: "balance", SQLType: "numeric",
				NumericPrecision: &p12, NumericScale: &s2,
			},
			wantDecimals: 2,
			wantMin:      "0",
			wantMax:      "9999999999.99",
		},
		{
			name:         "bare numeric leaves the range to the generator",
			col:          schema.Column{Name: "balance", SQLType: "numeric"},
			wantDecimals: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := schema.Infer(schema.Schema{Columns: []schema.Column{tc.col}})
			col := got.Columns[0]
			if col.Type != "Number" || col.InferredBy != "type:numeric" {
				t.Fatalf("type %q by %q", col.Type, col.InferredBy)
			}
			if col.Decimals != tc.wantDecimals || col.Min != tc.wantMin || col.Max != tc.wantMax {
				t.Fatalf("decimals %d min %q max %q, want %d %q %q",
					col.Decimals, col.Min, col.Max, tc.wantDecimals, tc.wantMin, tc.wantMax)
			}
		})
	}
}

// TestInferNullableStartsAtTen guards the starting null percentage.
// Zero never emits a null, so a nullable column left at zero hides
// the fact the catalog reported.
func TestInferNullableStartsAtTen(t *testing.T) {
	cases := []struct {
		name string
		col  schema.Column
		want int64
	}{
		{
			name: "nullable text",
			col:  schema.Column{Name: "note", SQLType: "text", Nullable: true},
			want: 10,
		},
		{
			name: "nullable integer with no type",
			col:  schema.Column{Name: "login_count", SQLType: "integer", Nullable: true},
			want: 10,
		},
		{
			name: "nullable with a default stays at zero",
			col:  schema.Column{Name: "note", SQLType: "text", Nullable: true, Default: "''"},
			want: 0,
		},
		{
			name: "not nullable",
			col:  schema.Column{Name: "note", SQLType: "text"},
			want: 0,
		},
		{
			name: "user percentage is kept",
			col: schema.Column{
				Name: "note", SQLType: "text", Nullable: true,
				Type: "Word", InferredBy: "user", NullPercentage: 40,
			},
			want: 40,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := schema.Infer(schema.Schema{Columns: []schema.Column{tc.col}})
			col := got.Columns[0]
			if col.NullPercentage != tc.want {
				t.Fatalf("null_percentage = %d, want %d", col.NullPercentage, tc.want)
			}
			if tc.col.InferredBy == "user" && col.Type != "Word" {
				t.Fatalf("type = %q, want the user decision", col.Type)
			}
			if tc.col.Default != "" && col.Type != "Sentence" {
				t.Fatalf("type = %q, want Sentence", col.Type)
			}
		})
	}
}

// TestInferClearsStaleNumber guards a re-infer of a column that used
// to be numeric. Leaving min and decimals in place would make the next
// render look like a Number decision on a text column.
func TestInferClearsStaleNumber(t *testing.T) {
	got := schema.Infer(schema.Schema{Columns: []schema.Column{{
		Name: "note", SQLType: "text",
		Type: "Number", InferredBy: "type:numeric",
		Min: "0", Max: "10", Decimals: 2, NullPercentage: 40,
	}}})
	col := got.Columns[0]
	if col.Type != "Sentence" || col.InferredBy != "type:text" {
		t.Fatalf("type %q by %q", col.Type, col.InferredBy)
	}
	if col.Min != "" || col.Max != "" || col.Decimals != 0 || col.NullPercentage != 0 {
		t.Fatalf("stale decision survived: min %q max %q decimals %d null %d",
			col.Min, col.Max, col.Decimals, col.NullPercentage)
	}
}

func TestUpdatePreservesUserAndReportsDrift(t *testing.T) {
	prev := schema.Schema{Columns: []schema.Column{
		{Name: "email", SQLType: "varchar(50)", Type: "Word", InferredBy: "user", Min: "1"},
		{Name: "label", SQLType: "varchar(20)", Type: "Sentence", InferredBy: "type:text"},
		{Name: "gone", SQLType: "text", Type: "Sentence", InferredBy: "type:text"},
	}}
	fresh := schema.Schema{Columns: []schema.Column{
		{Name: "email", SQLType: "varchar(50)", Nullable: true},
		{Name: "label", SQLType: "varchar(100)"},
		{Name: "extra", SQLType: "text"},
	}}
	got, drift := schema.Update(prev, fresh)
	if len(got.Columns) != 3 {
		t.Fatalf("columns = %d, want 3", len(got.Columns))
	}
	email := got.Columns[0]
	if email.Type != "Word" || email.InferredBy != "user" || email.Min != "1" {
		t.Fatalf("email = %+v, want the user decision", email)
	}
	if email.SQLType != "varchar(50)" || !email.Nullable {
		t.Fatalf("email facts = type %q nullable %v", email.SQLType, email.Nullable)
	}
	label := got.Columns[1]
	if label.SQLType != "varchar(100)" || label.Type != "Sentence" || label.InferredBy != "type:text" {
		t.Fatalf("label = %+v", label)
	}
	extra := got.Columns[2]
	if extra.Type != "Sentence" || extra.InferredBy != "type:text" {
		t.Fatalf("extra = %+v", extra)
	}
	wantDrift := []string{
		`column "label" sql_type "varchar(20)" is now "varchar(100)"`,
		`column "extra" added`,
		`column "gone" dropped`,
	}
	if !slices.Equal(drift, wantDrift) {
		t.Fatalf("drift = %#v, want %#v", drift, wantDrift)
	}
}
