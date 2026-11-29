package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/catdevman/mockagen/pkg/importer"
	"github.com/catdevman/mockagen/pkg/mockagen"
	"github.com/catdevman/mockagen/pkg/schema"
)

// TestRoundTripPerDialect generates one batch and compares, per dialect,
// the SQL file the generator writes with the SQL file import writes from
// the CSV of those same records. The comparison is the bytes.
func TestRoundTripPerDialect(t *testing.T) {
	p := int64(8)
	s0 := int64(0)
	s2 := int64(2)
	base := schema.Schema{
		Version: "mockagen/v1",
		Kind:    "Schema",
		Name:    "orders",
		Source:  schema.Source{Dialect: "postgres", Table: "orders"},
		Columns: []schema.Column{
			{Name: "id", SQLType: "integer", PrimaryKey: true},
			{
				Name: "qty", SQLType: "numeric(8,0)",
				NumericPrecision: &p, NumericScale: &s0,
			},
			{
				Name: "price", SQLType: "numeric(8,2)",
				NumericPrecision: &p, NumericScale: &s2,
			},
			{
				Name: "label", SQLType: "text",
				EnumValues: []string{"a:b", "x,y", "it's"},
			},
			{Name: "note", SQLType: "text", Nullable: true},
		},
	}
	sch := schema.Infer(base)
	cfg, err := schema.Render(sch, schema.RenderOptions{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	wantTypes := []string{"Row Number", "Number", "Number", "Custom List", "Sentence"}
	if len(cfg.Columns) != len(wantTypes) {
		t.Fatalf("columns = %d, want %d", len(cfg.Columns), len(wantTypes))
	}
	for i, typ := range wantTypes {
		if cfg.Columns[i].Type != typ {
			t.Fatalf("column %s type %q, want %q", cfg.Columns[i].Name, cfg.Columns[i].Type, typ)
		}
	}
	if cfg.Columns[1].Decimals != 0 || cfg.Columns[1].Max != "99999999" {
		t.Fatalf("qty bounds decimals %d max %q", cfg.Columns[1].Decimals, cfg.Columns[1].Max)
	}
	if cfg.Columns[2].Decimals != 2 || cfg.Columns[2].Min != "0" {
		t.Fatalf("price decimals %d min %q", cfg.Columns[2].Decimals, cfg.Columns[2].Min)
	}
	// numeric(8,2) infers a max near a million. Most of that range is
	// not a float64 whose shortest spelling still has two fractional
	// digits, so generation would fall back to 0. 0..10 still fits
	// the column the importer checks.
	cfg.Columns[2].Max = "10"
	// Ten is the inference default. One hundred makes NULL appear in
	// every row, which a short sample of ten percent might miss.
	if cfg.Columns[4].NullPercentage != 10 {
		t.Fatalf("note null_percentage = %d, want 10", cfg.Columns[4].NullPercentage)
	}
	cfg.Columns[4].NullPercentage = 100
	const n = 32
	cfg.NumberOfRecords = n
	cfg.FileFormat = "csv"

	ch, structArr, err := generateFakes(cfg)
	if err != nil {
		t.Fatal(err)
	}
	records := make([]any, 0, n)
	for rec := range ch {
		records = append(records, rec)
	}
	if len(records) != n {
		t.Fatalf("got %d records, want %d", len(records), n)
	}

	dir := t.TempDir()
	csvPath := filepath.Join(dir, "orders.csv")
	if err := writeGenerated(cfg, structArr, csvPath, records); err != nil {
		t.Fatal(err)
	}
	names := []string{"id", "qty", "price", "label", "note"}
	fields := make([]importer.Field, len(names))
	for i, name := range names {
		fields[i] = importer.Field{
			Target: name,
			Source: name,
			NullIf: []string{""},
		}
	}
	m := importer.FieldMap{
		Version: "mockagen/v1",
		Kind:    "FieldMap",
		Name:    "orders",
		Source: importer.SourceSpec{
			Format:    "csv",
			HasHeader: true,
			Fields:    names,
		},
		Fields: fields,
	}

	sawNull := false
	for _, dialect := range []string{"postgres", "mysql", "sqlite", "mssql"} {
		t.Run(dialect, func(t *testing.T) {
			sqlCfg := cfg
			sqlCfg.FileFormat = "sql"
			sqlCfg.Dialect = dialect
			sqlPath := filepath.Join(dir, dialect+".sql")
			if err := writeGenerated(sqlCfg, structArr, sqlPath, records); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(sqlPath)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(got, []byte("NULL")) {
				sawNull = true
			}

			sch.Source.Dialect = dialect
			plan, diags := importer.Compile(sch, m)
			if len(diags) > 0 {
				t.Fatalf("compile: %v", diags)
			}
			src, err := importer.OpenSource(csvPath, m.Source)
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			var buf bytes.Buffer
			sink := importer.NewSQLSink(&buf)
			rep, err := importer.Run(context.Background(), src, plan, sink, importer.Options{})
			if err != nil {
				t.Fatalf("import: %v", err)
			}
			if len(rep.Errors) > 0 {
				t.Fatalf("row errors: %v", rep.Errors)
			}
			if rep.Written != int64(n) {
				t.Fatalf("wrote %d rows, want %d", rep.Written, n)
			}
			if !bytes.Equal(got, buf.Bytes()) {
				t.Fatalf("generated:\n%s\nimported:\n%s", got, buf.Bytes())
			}
		})
	}
	if !sawNull {
		t.Fatal("no dialect wrote NULL")
	}
}

func writeGenerated(cfg mockagen.MockagenConfig, fields []reflect.StructField, path string, records []any) error {
	w, err := newRecordWriter(cfg, fields, path)
	if err != nil {
		return err
	}
	for _, rec := range records {
		if err := w.WriteRecord(rec); err != nil {
			return err
		}
	}
	return w.Close()
}
