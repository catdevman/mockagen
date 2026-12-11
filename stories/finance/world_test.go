package finance

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/catdevman/mockagen/pkg/schema"
	"github.com/catdevman/mockagen/pkg/story"
)

func TestDistrictYear(t *testing.T) {
	// One chance wraps every supplies and purchased-service line at a
	// school. A per-account roll would let one of those lines overspend
	// while its neighbor stayed inside the budget. Two runs of this
	// seed have to match, including the rows overrun rewrote.
	first := runDistrict(t)
	second := runDistrict(t)
	if !reflect.DeepEqual(first.rows, second.rows) {
		t.Fatal("two runs diverged")
	}
	checkDistrictYear(t, first.rows)
}

func TestFinanceSchemasAcceptRows(t *testing.T) {
	// Identity would drop the key from the file, and a generator type
	// would let filler invent a dimension the chart left NULL.
	rows := runDistrict(t).rows
	dir := filepath.Join("..", "..", "test_data", "story", "finance", "schema")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, ent := range ents {
		path := filepath.Join(dir, ent.Name())
		sch, err := schema.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if sch.Name != sch.Source.Table || sch.Source.Dialect != "postgres" {
			t.Fatalf("%s names %q table %q dialect %q", ent.Name(), sch.Name, sch.Source.Table, sch.Source.Dialect)
		}
		for _, col := range sch.Columns {
			if col.Type != "" || col.Identity {
				t.Fatalf("%s.%s type %q identity %v", sch.Name, col.Name, col.Type, col.Identity)
			}
		}
		proj, err := story.Project(sch)
		if err != nil {
			t.Fatal(err)
		}
		got := rows[sch.Name]
		if len(got) == 0 {
			t.Fatalf("schema %s has no rows", sch.Name)
		}
		for i, row := range got {
			if _, err := proj.Values(row); err != nil {
				t.Fatalf("%s row %d: %v", sch.Name, i, err)
			}
		}
		seen[sch.Name] = true
	}
	for _, table := range world.Flush() {
		if !seen[table] {
			t.Fatalf("flush table %s has no schema", table)
		}
	}
	if len(seen) != len(world.Flush()) {
		t.Fatalf("schemas %d, flush %d", len(seen), len(world.Flush()))
	}
}

func runDistrict(t *testing.T) *memSink {
	t.Helper()
	pop, err := story.LoadPopulation("../../test_data/story/finance/district.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sink := &memSink{}
	if _, err := story.Run(pop, story.Options{Sink: sink}); err != nil {
		t.Fatal(err)
	}
	return sink
}

func checkDistrictYear(t *testing.T, rows map[string][]story.Row) {
	t.Helper()
	// Twelve is the chart that still touches every dimension. Fewer
	// would drop a dimension; more has to be added here on purpose.
	if len(chart) != 12 {
		t.Fatalf("chart has %d accounts", len(chart))
	}
	lea := rows["local_education_agency"]
	if len(lea) != 1 {
		t.Fatalf("agencies %d", len(lea))
	}
	districtID := lea[0].Text("education_organization_id")
	mustDecimalID(t, districtID)
	if lea[0].Text("name_of_institution") != "Example District" {
		t.Fatalf("agency %q", lea[0].Text("name_of_institution"))
	}
	if lea[0].Text("education_organization_category_descriptor") != descriptorNS+"LocalEducationAgency" {
		t.Fatalf("agency category %s", lea[0].Text("education_organization_category_descriptor"))
	}

	checkFlags(t)
	checkDimensions(t, rows, districtID)
	checkChartRows(t, rows["chart_of_accounts"], districtID)

	schools := rows["school"]
	if len(schools) != 10 {
		t.Fatalf("schools %d", len(schools))
	}
	unitOf := map[string]string{}
	seenSchool := map[string]bool{}
	for i, sch := range schools {
		id := sch.Text("education_organization_id")
		mustDecimalID(t, id)
		if seenSchool[id] || id == districtID {
			t.Fatalf("school id %s", id)
		}
		seenSchool[id] = true
		if sch.Text("name_of_institution") != schoolNames[i] {
			t.Fatalf("school %d name %q", i, sch.Text("name_of_institution"))
		}
		if sch.Text("local_education_agency_id") != districtID {
			t.Fatal("school is not in the district")
		}
		if sch.Text("education_organization_category_descriptor") != descriptorNS+"School" {
			t.Fatalf("school category %s", sch.Text("education_organization_category_descriptor"))
		}
		unitOf[id] = fmt.Sprintf("%02d", i+1)
	}
	units := rows["operational_unit_dimension"]
	if len(units) != 10 {
		t.Fatalf("operational units %d", len(units))
	}
	for i, unit := range units {
		if unit.Text("code") != fmt.Sprintf("%02d", i+1) || unit.Text("code_name") != schoolNames[i] {
			t.Fatalf("unit %d %+v", i, unit.Cells)
		}
		if unit.Text("education_organization_id") != districtID || unit.Text("fiscal_year") != "2026" {
			t.Fatalf("unit publisher %+v", unit.Cells)
		}
	}

	if len(rows["local_account"]) != 10*len(chart) {
		t.Fatalf("local accounts %d", len(rows["local_account"]))
	}
	if len(rows["local_budget"]) != 10*len(chart) || len(rows["local_actual"]) != 10*len(chart) {
		t.Fatalf("budgets %d actuals %d", len(rows["local_budget"]), len(rows["local_actual"]))
	}
	locals := map[string]localAcct{}
	perChart := map[string]int{}
	for _, row := range rows["local_account"] {
		ident := row.Text("account_identifier")
		if _, ok := locals[ident]; ok {
			t.Fatalf("duplicate local account %s", ident)
		}
		chartIdent := row.Text("chart_account_identifier")
		schoolID := row.Text("education_organization_id")
		if !seenSchool[schoolID] {
			t.Fatalf("local account %s school %s", ident, schoolID)
		}
		if row.Text("chart_education_organization_id") != districtID || row.Text("chart_fiscal_year") != "2026" {
			t.Fatalf("chart reference %+v", row.Cells)
		}
		if row.Text("operational_unit_code") != unitOf[schoolID] || row.Text("fiscal_year") != "2026" {
			t.Fatalf("local account unit %+v", row.Cells)
		}
		if row.Text("reporting_tag_descriptor") != descriptorNS+"ESSA" {
			t.Fatalf("reporting tag %s", row.Text("reporting_tag_descriptor"))
		}
		if ident != schoolID+"-"+chartIdent {
			t.Fatalf("local identifier %s", ident)
		}
		locals[ident] = localAcct{chart: chartIdent, school: schoolID}
		perChart[chartIdent]++
	}
	for _, acct := range chart {
		if perChart[acct.ident] != 10 {
			t.Fatalf("chart %s used %d times", acct.ident, perChart[acct.ident])
		}
	}

	checkAsOf(t, rows["local_budget"], "2025-07-01")
	for _, table := range []string{"local_actual", "local_encumbrance", "local_payroll", "local_contracted_staff"} {
		checkAsOf(t, rows[table], "2026-06-30")
	}
	budgets := indexAmounts(t, rows["local_budget"], locals)
	actuals := indexAmounts(t, rows["local_actual"], locals)
	encs := indexAmounts(t, rows["local_encumbrance"], locals)
	pays := indexAmounts(t, rows["local_payroll"], locals)
	cons := indexAmounts(t, rows["local_contracted_staff"], locals)

	byIdent := map[string]acct{}
	nEnc, nPay, nCon := 0, 0, 0
	for _, acct := range chart {
		byIdent[acct.ident] = acct
		if acct.encumber {
			nEnc++
		}
		if acct.payroll {
			nPay++
		}
		if acct.contracted {
			nCon++
		}
	}
	if len(encs) != 10*nEnc || len(pays) != 10*nPay || len(cons) != 10*nCon {
		t.Fatalf("enc %d pay %d contracted %d", len(encs), len(pays), len(cons))
	}

	overSchools, underSchools := 0, 0
	bySchool := map[string][]string{}
	for ident, loc := range locals {
		bySchool[loc.school] = append(bySchool[loc.school], ident)
	}
	for school, ids := range bySchool {
		var flaggedOver, flaggedUnder int
		for _, id := range ids {
			acct := byIdent[locals[id].chart]
			budget, bok := budgets[id]
			actual, aok := actuals[id]
			if !bok || !aok {
				t.Fatalf("%s missing a budget or an actual", id)
			}
			if acct.overspend {
				if actual > budget {
					flaggedOver++
					extra := budget * overPct / 100
					if extra < 1 {
						extra = 1
					}
					if actual != budget+extra {
						t.Fatalf("%s actual %d budget %d", id, actual, budget)
					}
					enc, eok := encs[id]
					if !eok || enc != 0 {
						t.Fatalf("%s encumbrance %d after overrun", id, enc)
					}
				} else {
					flaggedUnder++
					if actual >= budget {
						t.Fatalf("%s actual %d budget %d", id, actual, budget)
					}
					if encs[id] < 1 || actual+encs[id] > budget {
						t.Fatalf("%s actual %d enc %d budget %d", id, actual, encs[id], budget)
					}
				}
			} else if actual >= budget {
				t.Fatalf("%s actual %d is not under budget %d", id, actual, budget)
			} else if acct.encumber {
				if encs[id] < 1 || actual+encs[id] > budget {
					t.Fatalf("%s actual %d enc %d budget %d", id, actual, encs[id], budget)
				}
			} else if _, ok := encs[id]; ok {
				t.Fatalf("%s has an encumbrance", id)
			}
			if acct.payroll {
				if pays[id] != actual {
					t.Fatalf("%s payroll %d actual %d", id, pays[id], actual)
				}
			} else if _, ok := pays[id]; ok {
				t.Fatalf("%s has payroll", id)
			}
			if acct.contracted {
				if cons[id] != actual {
					t.Fatalf("%s contracted %d actual %d", id, cons[id], actual)
				}
			} else if _, ok := cons[id]; ok {
				t.Fatalf("%s has contracted staff", id)
			}
		}
		if flaggedOver > 0 && flaggedUnder > 0 {
			t.Fatalf("school %s split its overspend accounts", school)
		}
		if flaggedOver > 0 {
			overSchools++
		} else {
			underSchools++
		}
	}
	if overSchools == 0 || underSchools == 0 {
		t.Fatalf("over %d under %d, seed 20260630 is not a mix", overSchools, underSchools)
	}
}

// overPct is the population's over_pct. overrun adds that share of
// the budget on top of the budget, which is why a low actual cannot
// stay under budget once the chance fires.
const overPct = 20

type localAcct struct {
	chart  string
	school string
}

func checkFlags(t *testing.T) {
	t.Helper()
	// Supplies (600) and purchased services (300, 500) are the lines
	// allowed to cross the budget. Salaries stay inside it, and the
	// facilities line can be encumbered without being allowed over.
	want := map[string]acctFlag{
		"10-600-1000": {over: true, enc: true},
		"10-300-2400": {over: true, enc: true, con: true},
		"10-600-2600": {over: true, enc: true},
		"10-500-2700": {over: true, enc: true},
		"50-700-4000": {enc: true},
		"10-100-1000": {pay: true},
		"10-100-2400": {pay: true},
		"20-100-1000": {pay: true},
	}
	for _, acct := range chart {
		got := acctFlag{over: acct.overspend, enc: acct.encumber, pay: acct.payroll, con: acct.contracted}
		if got != want[acct.ident] {
			t.Fatalf("%s flags %+v, want %+v", acct.ident, got, want[acct.ident])
		}
	}
}

type acctFlag struct {
	over, enc, pay, con bool
}

func checkDimensions(t *testing.T, rows map[string][]story.Row, districtID string) {
	t.Helper()
	cases := []struct {
		table string
		want  [][2]string
	}{
		{"fund_dimension", [][2]string{
			{"10", "General Fund"},
			{"20", "Special Revenue Funds"},
			{"50", "Capital Projects Funds"},
			{"40", "Debt Service Funds"},
		}},
		{"function_dimension", [][2]string{
			{"1000", "Instruction"},
			{"2400", "Support Services - School Administration"},
			{"2600", "Operation and Maintenance of Plant"},
			{"2700", "Student Transportation"},
			{"4000", "Facilities Acquisition and Construction"},
			{"5100", "Debt Service"},
		}},
		{"object_dimension", [][2]string{
			{"100", "Personal Services - Salaries"},
			{"200", "Personal Services - Employee Benefits"},
			{"600", "Supplies"},
			{"300", "Purchased Professional and Technical Services"},
			{"500", "Other Purchased Services"},
			{"700", "Property"},
			{"800", "Debt Service and Miscellaneous"},
		}},
		{"program_dimension", [][2]string{
			{"100", "Regular Education"},
			{"410", "Title I"},
		}},
		{"project_dimension", [][2]string{{"010", "Facilities Bond"}}},
		{"source_dimension", [][2]string{{"1000", "Revenue From Local Sources"}}},
		{"balance_sheet_dimension", [][2]string{{"101", "Cash in Bank"}}},
	}
	for _, tc := range cases {
		got := rows[tc.table]
		if len(got) != len(tc.want) {
			t.Fatalf("%s has %d rows, want %d", tc.table, len(got), len(tc.want))
		}
		for i, want := range tc.want {
			row := got[i]
			if row.Text("code") != want[0] || row.Text("code_name") != want[1] {
				t.Fatalf("%s[%d] %s %s", tc.table, i, row.Text("code"), row.Text("code_name"))
			}
			if row.Text("fiscal_year") != "2026" || row.Text("education_organization_id") != districtID {
				t.Fatalf("%s[%d] is not the district's for 2026", tc.table, i)
			}
		}
	}
}

func checkChartRows(t *testing.T, rows []story.Row, districtID string) {
	t.Helper()
	if len(rows) != len(chart) {
		t.Fatalf("chart rows %d", len(rows))
	}
	for i, acct := range chart {
		row := rows[i]
		if row.Text("account_identifier") != acct.ident || row.Text("id") != districtID+":"+acct.ident {
			t.Fatalf("chart row %d %s", i, row.Text("account_identifier"))
		}
		if row.Text("account_name") != acct.name || row.Text("fiscal_year") != "2026" {
			t.Fatalf("chart %s name %q year %s", acct.ident, row.Text("account_name"), row.Text("fiscal_year"))
		}
		if row.Text("education_organization_id") != districtID {
			t.Fatal("chart is not the district's")
		}
		if row.Text("account_type_descriptor") != descriptorNS+acct.kind {
			t.Fatalf("%s type %s", acct.ident, row.Text("account_type_descriptor"))
		}
		if row.Text("reporting_tag_descriptor") != descriptorNS+"ESSA" {
			t.Fatalf("%s tag %s", acct.ident, row.Text("reporting_tag_descriptor"))
		}
		requireCode(t, row, "fund_code", acct.fund)
		requireCode(t, row, "function_code", acct.function)
		requireCode(t, row, "object_code", acct.object)
		requireCode(t, row, "program_code", acct.program)
		requireCode(t, row, "project_code", acct.project)
		requireCode(t, row, "source_code", acct.source)
		requireCode(t, row, "balance_sheet_code", acct.balance)
	}
}

func checkAsOf(t *testing.T, rows []story.Row, asOf string) {
	t.Helper()
	for _, row := range rows {
		if row.Text("as_of_date") != asOf || row.Text("fiscal_year") != "2026" {
			t.Fatalf("as of %s year %s, want %s 2026", row.Text("as_of_date"), row.Text("fiscal_year"), asOf)
		}
		if row.Text("financial_collection_descriptor") != descriptorNS+"Annual" {
			t.Fatalf("collection %s", row.Text("financial_collection_descriptor"))
		}
	}
}

func indexAmounts(t *testing.T, rows []story.Row, locals map[string]localAcct) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, row := range rows {
		id := row.Text("local_account_identifier")
		loc, ok := locals[id]
		if !ok || row.Text("education_organization_id") != loc.school {
			t.Fatalf("amount %s is not on its local account", id)
		}
		if _, dup := out[id]; dup {
			t.Fatalf("duplicate amount %s", id)
		}
		n, err := strconv.Atoi(row.Text("amount"))
		if err != nil {
			t.Fatal(err)
		}
		out[id] = n
	}
	return out
}

func requireCode(t *testing.T, row story.Row, col, code string) {
	t.Helper()
	cell, ok := row.Cell(col)
	if code == "" {
		if !ok || !cell.Null {
			t.Fatalf("%s on %s is not null", col, row.Text("account_identifier"))
		}
		return
	}
	if !ok || cell.Null || cell.Text != code {
		t.Fatalf("%s on %s is %q, want %q", col, row.Text("account_identifier"), row.Text(col), code)
	}
}

func mustDecimalID(t *testing.T, id string) {
	t.Helper()
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 0 {
		t.Fatalf("id %q", id)
	}
}

type memSink struct {
	rows map[string][]story.Row
}

func (m *memSink) Write(table string, row story.Row) error {
	if m.rows == nil {
		m.rows = map[string][]story.Row{}
	}
	m.rows[table] = append(m.rows[table], row)
	return nil
}
