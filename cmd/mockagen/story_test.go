package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestStoryFormatIsJSONOrSQL refuses a format that cannot hold NULL.
// csv would write an open end date as an empty field, and the span
// would look closed.
func TestStoryFormatIsJSONOrSQL(t *testing.T) {
	var stderr bytes.Buffer
	code := runStory([]string{
		"-population", "x",
		"-schemas", "y",
		"-format", "csv",
		"-out", t.TempDir(),
	}, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "json or sql") {
		t.Fatalf("code %d stderr %q", code, stderr.String())
	}

	stderr.Reset()
	code = runStory(nil, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "-population") {
		t.Fatalf("code %d stderr %q", code, stderr.String())
	}
}

// TestStoryEnrollmentIsJSONOrSQL runs the risk population through the
// enrollment schema twice, once per format. Grade, start, and end are
// the columns the plot drew. An open end is JSON null and SQL NULL, not
// a day the filler invented. The rate is fixed: above 8th grade leaves
// inside the window, and every other grade stays open.
func TestStoryEnrollmentIsJSONOrSQL(t *testing.T) {
	pop := filepath.Join("..", "..", "test_data", "story", "education", "risk.population.yaml")
	schemas := filepath.Join("..", "..", "test_data", "story", "education", "schema")
	jsonDir := t.TempDir()
	sqlDir := t.TempDir()
	for _, tc := range []struct {
		format string
		dir    string
	}{
		{"json", jsonDir},
		{"sql", sqlDir},
	} {
		var stderr bytes.Buffer
		code := runStory([]string{
			"-population", pop,
			"-schemas", schemas,
			"-format", tc.format,
			"-out", tc.dir,
		}, &bytes.Buffer{}, &stderr)
		if code != 0 {
			t.Fatalf("%s: code %d %s", tc.format, code, stderr.String())
		}
	}

	ents, err := os.ReadDir(jsonDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 || ents[0].Name() != "enrollment.json" {
		t.Fatalf("json files %v", ents)
	}
	raw, err := os.ReadFile(filepath.Join(jsonDir, "enrollment.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]*string
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no enrollment rows")
	}
	windowStart, _ := time.Parse(time.DateOnly, "2026-11-12")
	windowEnd, _ := time.Parse(time.DateOnly, "2026-12-12")
	var open, closed int
	for i, row := range rows {
		grade, ok := row["grade"]
		start, sok := row["start_date"]
		end, eok := row["end_date"]
		if !ok || grade == nil || !sok || start == nil || !eok {
			t.Fatalf("row %d missing grade, start, or end: %#v", i, row)
		}
		if *start != "2026-08-12" {
			t.Fatalf("start %s", *start)
		}
		g, err := strconv.Atoi(*grade)
		if err != nil || g < 1 || g > 12 {
			t.Fatalf("grade %q", *grade)
		}
		if g > 8 {
			if end == nil {
				t.Fatalf("grade %d has a null end", g)
			}
			day, err := time.Parse(time.DateOnly, *end)
			if err != nil || day.Before(windowStart) || day.After(windowEnd) {
				t.Fatalf("grade %d left on %s", g, *end)
			}
			closed++
		} else if end != nil {
			t.Fatalf("grade %d end %s, want null", g, *end)
		} else {
			open++
		}
	}
	if open == 0 || closed == 0 {
		t.Fatalf("open %d closed %d", open, closed)
	}

	sqlRaw, err := os.ReadFile(filepath.Join(sqlDir, "enrollment.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sql := string(sqlRaw)
	header := `INSERT INTO "enrollment" ("id", "person_id", "organization_id", "grade", "start_date", "end_date") VALUES`
	if !strings.Contains(sql, header) {
		t.Fatalf("sql header missing:\n%s", sql[:min(len(sql), 400)])
	}
	if got := strings.Count(sql, "NULL"); got != open {
		t.Fatalf("sql NULL %d, json null ends %d", got, open)
	}
	if strings.Count(sql, "\n\t(") != len(rows) {
		t.Fatalf("sql rows %d, json rows %d", strings.Count(sql, "\n\t("), len(rows))
	}
}

// TestStoryFinanceIsJSONOrSQL is the blank import in story.go. Dropping
// stories/finance makes this an unknown world. A revenue line keeps a
// null function code, which csv could not hold.
func TestStoryFinanceIsJSONOrSQL(t *testing.T) {
	pop := filepath.Join("..", "..", "test_data", "story", "finance", "district.population.yaml")
	schemas := filepath.Join("..", "..", "test_data", "story", "finance", "schema")
	jsonDir := t.TempDir()
	sqlDir := t.TempDir()
	for _, tc := range []struct {
		format string
		dir    string
	}{
		{"json", jsonDir},
		{"sql", sqlDir},
	} {
		var stderr bytes.Buffer
		code := runStory([]string{
			"-population", pop,
			"-schemas", schemas,
			"-format", tc.format,
			"-out", tc.dir,
		}, &bytes.Buffer{}, &stderr)
		if code != 0 {
			t.Fatalf("%s: code %d %s", tc.format, code, stderr.String())
		}
	}

	ents, err := os.ReadDir(schemas)
	if err != nil {
		t.Fatal(err)
	}
	jsonEnts, err := os.ReadDir(jsonDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(jsonEnts) != len(ents) {
		t.Fatalf("json files %d, schemas %d", len(jsonEnts), len(ents))
	}
	sqlEnts, err := os.ReadDir(sqlDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sqlEnts) != len(ents) {
		t.Fatalf("sql files %d, schemas %d", len(sqlEnts), len(ents))
	}

	raw, err := os.ReadFile(filepath.Join(jsonDir, "chart_of_accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var chartRows []map[string]*string
	if err := json.Unmarshal(raw, &chartRows); err != nil {
		t.Fatal(err)
	}
	if len(chartRows) != 12 {
		t.Fatalf("chart rows %d", len(chartRows))
	}
	var revenue bool
	for _, row := range chartRows {
		ident := row["account_identifier"]
		if ident == nil || *ident != "10-SRC-1000" {
			continue
		}
		revenue = true
		if row["function_code"] != nil || row["fund_code"] == nil || *row["fund_code"] != "10" {
			t.Fatalf("revenue dimensions %#v", row)
		}
		if row["source_code"] == nil || *row["source_code"] != "1000" {
			t.Fatalf("revenue source %#v", row["source_code"])
		}
	}
	if !revenue {
		t.Fatal("chart has no local revenue account")
	}

	schools, err := os.ReadFile(filepath.Join(jsonDir, "school.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schoolRows []map[string]*string
	if err := json.Unmarshal(schools, &schoolRows); err != nil {
		t.Fatal(err)
	}
	if len(schoolRows) != 10 {
		t.Fatalf("schools %d", len(schoolRows))
	}
	actuals, err := os.ReadFile(filepath.Join(jsonDir, "local_actual.json"))
	if err != nil {
		t.Fatal(err)
	}
	var actualRows []map[string]*string
	if err := json.Unmarshal(actuals, &actualRows); err != nil {
		t.Fatal(err)
	}
	if len(actualRows) != 120 {
		t.Fatalf("actuals %d", len(actualRows))
	}
	for i, row := range actualRows {
		amt := row["amount"]
		if amt == nil {
			t.Fatalf("actual %d has no amount", i)
		}
		if _, err := strconv.Atoi(*amt); err != nil {
			t.Fatalf("actual amount %q", *amt)
		}
	}

	sqlRaw, err := os.ReadFile(filepath.Join(sqlDir, "chart_of_accounts.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sql := string(sqlRaw)
	if !strings.Contains(sql, "NULL") || !strings.Contains(sql, "10-SRC-1000") {
		t.Fatalf("sql missing a null revenue dimension:\n%s", sql[:min(len(sql), 400)])
	}
}
