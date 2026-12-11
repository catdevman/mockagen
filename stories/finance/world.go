// Package finance is a district chart of accounts in the Ed-Fi finance
// shape. The catalog publishes the dimensions and the shared chart.
// Each cast is one school: local accounts mapped onto that chart, then
// the amounts the model hangs off a local account. The shell does not
// learn what a fund or an encumbrance is.
//
// Payroll and contracted staff are the sums Ed-Fi defines for those
// entities. They are not a staff roster. A person-level Staff row would
// be a second story.
package finance

import (
	"fmt"
	"strconv"
	"time"

	"github.com/catdevman/mockagen/pkg/story"
)

// world is the value init registers. Tests and LoadPopulation must
// see that same pointer.
var world = newWorld()

// init publishes the world under the name plots write. A test that
// forgets the import gets an unknown world instead of an empty verb
// list. checkChart runs first so a code with no name fails at startup
// rather than as a blank dimension in a generated file.
func init() {
	checkChart()
	story.Register(world)
}

// descriptorNS is the prefix on the example in the Ed-Fi finance
// best-practices page. The suffix is the descriptor value.
const descriptorNS = "uri://state-agency-example.edu#"

// district is the catalog handle. Schools minted later read the year
// and the encumbrance rate from it, so those numbers stay the ones the
// population file set.
type district struct {
	id       string
	year     int
	encumber int
	n        int
}

// campus is the handle overrun names. lines is keyed by the chart
// account identifier. The indexes point at this cast's rows, which
// start at zero again for the next school.
type campus struct {
	id    string
	lines map[string]*line
}

// line is one local account's amounts. encRow, payRow, and conRow are
// -1 when that entity does not apply. overrun rewrites the cells it
// already appended, which is what keeps payroll equal to the salary
// actual after a school goes over budget.
type line struct {
	budget    int
	actual    int
	overspend bool
	actualRow int
	encRow    int
	payRow    int
	conRow    int
}

// acct is one chart line. Empty dimension codes are written as NULL,
// because an absent cell would be filled and the account would gain a
// fund it does not have. The trailing bools are payroll, contracted,
// encumber, then overspend, after the codes so a new dimension cannot
// be read as a flag.
type acct struct {
	ident, name, kind                                         string
	fund, function, object, program, project, source, balance string
	base                                                      int
	payroll, contracted, encumber, overspend                  bool
}

// chart is the district chart. Twelve lines is the set that still
// touches every Ed-Fi finance dimension without inventing a second
// chart per school. Codes follow the NCES handbook names: fund,
// object, then function, which is the shape of the Ed-Fi example
// account identifier 10-100-120000.
var chart = []acct{
	{"10-100-1000", "Instruction Salaries", "Expense",
		"10", "1000", "100", "100", "", "", "", 800000,
		true, false, false, false},
	{"10-200-1000", "Instruction Benefits", "Expense",
		"10", "1000", "200", "100", "", "", "", 280000,
		false, false, false, false},
	{"10-600-1000", "Instruction Supplies", "Expense",
		"10", "1000", "600", "100", "", "", "", 40000,
		false, false, true, true},
	{"10-300-2400", "School Administration Purchased Services", "Expense",
		"10", "2400", "300", "100", "", "", "", 25000,
		false, true, true, true},
	{"10-100-2400", "School Administration Salaries", "Expense",
		"10", "2400", "100", "100", "", "", "", 180000,
		true, false, false, false},
	{"10-600-2600", "Operations Supplies", "Expense",
		"10", "2600", "600", "100", "", "", "", 60000,
		false, false, true, true},
	{"10-500-2700", "Transportation Purchased Services", "Expense",
		"10", "2700", "500", "100", "", "", "", 90000,
		false, false, true, true},
	{"20-100-1000", "Title I Instruction Salaries", "Expense",
		"20", "1000", "100", "410", "", "", "", 120000,
		true, false, false, false},
	{"50-700-4000", "Facilities Property", "Expense",
		"50", "4000", "700", "100", "010", "", "", 200000,
		false, false, true, false},
	{"40-800-5100", "Debt Service", "Expense",
		"40", "5100", "800", "100", "", "", "", 150000,
		false, false, false, false},
	{"10-SRC-1000", "Local Revenue", "Revenue",
		"10", "", "", "", "", "1000", "", 1800000,
		false, false, false, false},
	{"10-BS-101", "General Fund Cash", "BalanceSheet",
		"10", "", "", "", "", "", "101", 250000,
		false, false, false, false},
}

// Dimension names are the NCES titles. A code used on the chart and
// missing here is a typo, which checkChart refuses.
var (
	fundNames = map[string]string{
		"10": "General Fund",
		"20": "Special Revenue Funds",
		"40": "Debt Service Funds",
		"50": "Capital Projects Funds",
	}
	functionNames = map[string]string{
		"1000": "Instruction",
		"2400": "Support Services - School Administration",
		"2600": "Operation and Maintenance of Plant",
		"2700": "Student Transportation",
		"4000": "Facilities Acquisition and Construction",
		"5100": "Debt Service",
	}
	objectNames = map[string]string{
		"100": "Personal Services - Salaries",
		"200": "Personal Services - Employee Benefits",
		"300": "Purchased Professional and Technical Services",
		"500": "Other Purchased Services",
		"600": "Supplies",
		"700": "Property",
		"800": "Debt Service and Miscellaneous",
	}
	programNames = map[string]string{
		"100": "Regular Education",
		"410": "Title I",
	}
	projectNames = map[string]string{"010": "Facilities Bond"}
	sourceNames  = map[string]string{"1000": "Revenue From Local Sources"}
	balanceNames = map[string]string{"101": "Cash in Bank"}
	schoolNames  = []string{
		"Cedar Elementary",
		"Harbor Elementary",
		"Maple Elementary",
		"North Middle",
		"South Middle",
		"East Middle",
		"West High",
		"Lincoln High",
		"Riverside High",
		"Central High",
	}
)

// newWorld is the closed finance vocabulary. The keep list is the
// chart catalog. Schools are not on it: the shell keeps a whole table
// or none of it, and a school has to flush with its own cast.
func newWorld() *story.World {
	w := story.NewWorld("finance", []string{
		"local_education_agency",
		"fund_dimension",
		"function_dimension",
		"object_dimension",
		"program_dimension",
		"project_dimension",
		"source_dimension",
		"balance_sheet_dimension",
		"chart_of_accounts",
		"school",
		"operational_unit_dimension",
		"local_account",
		"local_budget",
		"local_actual",
		"local_encumbrance",
		"local_payroll",
		"local_contracted_staff",
	}, []string{
		"local_education_agency",
		"fund_dimension",
		"function_dimension",
		"object_dimension",
		"program_dimension",
		"project_dimension",
		"source_dimension",
		"balance_sheet_dimension",
		"chart_of_accounts",
	})
	w.Verb(story.Verb{
		Name: "district",
		Params: []story.Param{
			{Name: "bind", Kind: story.KindBind, Required: true},
			{Name: "year", Kind: story.KindInt, Required: true},
			// encumber is the percent of the unspent budget that is
			// already committed. It lives on the district because every
			// school in the catalog uses the same rate.
			{Name: "encumber", Kind: story.KindInt, Required: true},
		},
		Call: openDistrict,
	})
	w.Verb(story.Verb{
		Name: "school",
		Params: []story.Param{
			{Name: "district", Kind: story.KindHandle, Required: true},
			// scale is a percent of the chart's base amounts, drawn by
			// the plot so a small school and a large one do not share
			// a budget the world invented.
			{Name: "scale", Kind: story.KindInt, Required: true},
			{Name: "bind", Kind: story.KindBind, Required: true},
		},
		Call: openSchool,
	})
	w.Verb(story.Verb{
		Name: "overrun",
		Params: []story.Param{
			{Name: "school", Kind: story.KindHandle, Required: true},
			// by is the percent of budget added on top of the budget,
			// not on top of the actual. Adding it to a low actual can
			// still land under the budget, which would make the chance
			// look like it did nothing.
			{Name: "by", Kind: story.KindInt, Required: true},
		},
		Call: overrun,
	})
	return w
}

// checkChart panics because a bad chart is a programmer error. A plot
// cannot repair a code the world forgot to name.
func checkChart() {
	if len(chart) < 10 {
		panic("finance: chart needs at least 10 accounts")
	}
	seen := map[string]bool{}
	for _, a := range chart {
		if a.ident == "" || seen[a.ident] || a.base < 1 {
			panic("finance: bad account " + a.ident)
		}
		seen[a.ident] = true
		need(fundNames, a.fund, a.ident)
		need(functionNames, a.function, a.ident)
		need(objectNames, a.object, a.ident)
		need(programNames, a.program, a.ident)
		need(projectNames, a.project, a.ident)
		need(sourceNames, a.source, a.ident)
		need(balanceNames, a.balance, a.ident)
	}
}

// need allows an empty code. A non-empty code with no title would be
// written as a blank dimension name.
func need(names map[string]string, code, ident string) {
	if code == "" {
		return
	}
	if names[code] == "" {
		panic("finance: " + ident + " uses unnamed code " + code)
	}
}

// openDistrict writes the catalog once. A second call would append
// another chart and every school would post twice.
func openDistrict(c *story.Cast, a story.Args) error {
	if len(c.Rows("local_education_agency")) > 0 {
		return fmt.Errorf("%w: district already exists", story.ErrInvariant)
	}
	year := a.Int("year")
	enc := a.Int("encumber")
	if year < 1 || enc < 0 || enc > 100 {
		return fmt.Errorf("%w: year or encumber", story.ErrBadValue)
	}
	id := newID(c)
	d := &district{id: id, year: year, encumber: enc}
	if err := c.Bind(a.Name("bind"), d); err != nil {
		return err
	}
	if err := c.Append("local_education_agency", map[string]story.Cell{
		"education_organization_id":                  story.Text(id),
		"name_of_institution":                        story.Text("Example District"),
		"education_organization_category_descriptor": story.Text(descriptorNS + "LocalEducationAgency"),
	}); err != nil {
		return err
	}
	if err := writeDimensions(c, d); err != nil {
		return err
	}
	for _, acct := range chart {
		if err := c.Append("chart_of_accounts", chartCells(d, acct)); err != nil {
			return err
		}
	}
	return nil
}

// writeDimensions emits each code the chart uses, in chart order, once.
// Map order would make two runs of the same seed disagree.
func writeDimensions(c *story.Cast, d *district) error {
	var funds, functions, objects, programs, projects, sources, balances []dim
	seen := map[string]bool{}
	for _, a := range chart {
		funds = addDim(funds, seen, "fund:"+a.fund, a.fund, fundNames)
		functions = addDim(functions, seen, "function:"+a.function, a.function, functionNames)
		objects = addDim(objects, seen, "object:"+a.object, a.object, objectNames)
		programs = addDim(programs, seen, "program:"+a.program, a.program, programNames)
		projects = addDim(projects, seen, "project:"+a.project, a.project, projectNames)
		sources = addDim(sources, seen, "source:"+a.source, a.source, sourceNames)
		balances = addDim(balances, seen, "balance:"+a.balance, a.balance, balanceNames)
	}
	if err := writeDims(c, "fund_dimension", d, funds); err != nil {
		return err
	}
	if err := writeDims(c, "function_dimension", d, functions); err != nil {
		return err
	}
	if err := writeDims(c, "object_dimension", d, objects); err != nil {
		return err
	}
	if err := writeDims(c, "program_dimension", d, programs); err != nil {
		return err
	}
	if err := writeDims(c, "project_dimension", d, projects); err != nil {
		return err
	}
	if err := writeDims(c, "source_dimension", d, sources); err != nil {
		return err
	}
	return writeDims(c, "balance_sheet_dimension", d, balances)
}

type dim struct{ code, name string }

// addDim records code the first time it is seen. The key is prefixed
// so fund 100 and program 100 would not collapse into one row.
func addDim(list []dim, seen map[string]bool, key, code string, names map[string]string) []dim {
	if code == "" || seen[key] {
		return list
	}
	seen[key] = true
	return append(list, dim{code, names[code]})
}

func writeDims(c *story.Cast, table string, d *district, list []dim) error {
	for _, item := range list {
		if err := c.Append(table, map[string]story.Cell{
			"code":                      story.Text(item.code),
			"fiscal_year":               story.Text(strconv.Itoa(d.year)),
			"code_name":                 story.Text(item.name),
			"education_organization_id": story.Text(d.id),
		}); err != nil {
			return err
		}
	}
	return nil
}

func chartCells(d *district, a acct) map[string]story.Cell {
	return map[string]story.Cell{
		"id":                        story.Text(newChartRowID(d, a.ident)),
		"account_identifier":        story.Text(a.ident),
		"fiscal_year":               story.Text(strconv.Itoa(d.year)),
		"education_organization_id": story.Text(d.id),
		"account_name":              story.Text(a.name),
		"account_type_descriptor":   story.Text(descriptorNS + a.kind),
		"fund_code":                 codeCell(a.fund),
		"function_code":             codeCell(a.function),
		"object_code":               codeCell(a.object),
		"program_code":              codeCell(a.program),
		"project_code":              codeCell(a.project),
		"source_code":               codeCell(a.source),
		"balance_sheet_code":        codeCell(a.balance),
		"reporting_tag_descriptor":  story.Text(descriptorNS + "ESSA"),
	}
}

// newChartRowID is derived from the account identifier, not the RNG.
// A random id would change if a later dimension draw were inserted
// above the chart loop. The account identifier is already unique.
func newChartRowID(d *district, ident string) string {
	return d.id + ":" + ident
}

// codeCell writes NULL for a dimension the account does not use.
func codeCell(code string) story.Cell {
	if code == "" {
		return story.Null()
	}
	return story.Text(code)
}

// openSchool posts one school against the shared chart. Actuals start
// under the budget. overrun is the only path that crosses it, and only
// for the accounts flagged for it.
func openSchool(c *story.Cast, a story.Args) error {
	d, ok := a.Ref("district").(*district)
	if !ok {
		return story.Fail(a.Name("district"), fmt.Errorf("%w: district", story.ErrInvariant))
	}
	scale := a.Int("scale")
	if scale < 1 {
		return fmt.Errorf("%w: scale", story.ErrBadValue)
	}
	d.n++
	sid := newID(c)
	name := schoolName(d.n)
	unit := fmt.Sprintf("%02d", d.n)
	if err := c.Append("school", map[string]story.Cell{
		"education_organization_id":                  story.Text(sid),
		"name_of_institution":                        story.Text(name),
		"education_organization_category_descriptor": story.Text(descriptorNS + "School"),
		"local_education_agency_id":                  story.Text(d.id),
	}); err != nil {
		return err
	}
	if err := c.Append("operational_unit_dimension", map[string]story.Cell{
		"code":                      story.Text(unit),
		"fiscal_year":               story.Text(strconv.Itoa(d.year)),
		"code_name":                 story.Text(name),
		"education_organization_id": story.Text(d.id),
	}); err != nil {
		return err
	}
	camp := &campus{id: sid, lines: map[string]*line{}}
	for _, acct := range chart {
		if err := postAccount(c, d, camp, unit, scale, acct); err != nil {
			return err
		}
	}
	return c.Bind(a.Name("bind"), camp)
}

// schoolName uses the ten names for the population this world ships.
// A larger count still gets a distinct name, so the verb does not
// fail just because the mix asked for an eleventh school.
func schoolName(n int) string {
	if n >= 1 && n <= len(schoolNames) {
		return schoolNames[n-1]
	}
	return fmt.Sprintf("School %d", n)
}

// postAccount writes the local account and the amount rows that belong
// to it. take is 70 to 98 so the actual starts strictly under the
// budget even after integer division.
func postAccount(c *story.Cast, d *district, camp *campus, unit string, scale int, acct acct) error {
	budget := acct.base * scale / 100
	if budget < 1 {
		budget = 1
	}
	take := 70 + int(c.Uint64()%29)
	actual := budget * take / 100
	if actual < 1 {
		actual = 1
	}
	if actual >= budget {
		actual = budget - 1
	}
	enc := 0
	if acct.encumber {
		rem := budget - actual
		enc = rem * d.encumber / 100
		if enc < 1 {
			enc = 1
		}
		if actual+enc > budget {
			enc = budget - actual
		}
	}
	localID := camp.id + "-" + acct.ident
	if err := c.Append("local_account", map[string]story.Cell{
		"id":                              story.Text(newID(c)),
		"account_identifier":              story.Text(localID),
		"fiscal_year":                     story.Text(strconv.Itoa(d.year)),
		"education_organization_id":       story.Text(camp.id),
		"chart_account_identifier":        story.Text(acct.ident),
		"chart_education_organization_id": story.Text(d.id),
		"chart_fiscal_year":               story.Text(strconv.Itoa(d.year)),
		"account_name":                    story.Text(acct.name),
		"operational_unit_code":           story.Text(unit),
		"reporting_tag_descriptor":        story.Text(descriptorNS + "ESSA"),
	}); err != nil {
		return err
	}
	ln := &line{
		budget: budget, actual: actual, overspend: acct.overspend,
		encRow: -1, payRow: -1, conRow: -1,
	}
	// The budget row is not rewritten. Its index is discarded so the
	// actual's index is the only one overrun can Set.
	var skip int
	if err := appendAmount(c, "local_budget", d, camp.id, localID, budget, fyStart(d.year), &skip); err != nil {
		return err
	}
	if err := appendAmount(c, "local_actual", d, camp.id, localID, actual, fyEnd(d.year), &ln.actualRow); err != nil {
		return err
	}
	if acct.encumber {
		if err := appendAmount(c, "local_encumbrance", d, camp.id, localID, enc, fyEnd(d.year), &ln.encRow); err != nil {
			return err
		}
	}
	if acct.payroll {
		if err := appendAmount(c, "local_payroll", d, camp.id, localID, actual, fyEnd(d.year), &ln.payRow); err != nil {
			return err
		}
	}
	if acct.contracted {
		if err := appendAmount(c, "local_contracted_staff", d, camp.id, localID, actual, fyEnd(d.year), &ln.conRow); err != nil {
			return err
		}
	}
	camp.lines[acct.ident] = ln
	return nil
}

// appendAmount records the row index it just wrote. overrun needs the
// index because Set addresses a row, not an account identifier.
func appendAmount(c *story.Cast, table string, d *district, schoolID, localID string, amount int, asOf time.Time, idx *int) error {
	*idx = len(c.Rows(table))
	return c.Append(table, map[string]story.Cell{
		"id":                              story.Text(newID(c)),
		"local_account_identifier":        story.Text(localID),
		"education_organization_id":       story.Text(schoolID),
		"fiscal_year":                     story.Text(strconv.Itoa(d.year)),
		"amount":                          story.Text(strconv.Itoa(amount)),
		"as_of_date":                      story.Date(asOf),
		"financial_collection_descriptor": story.Text(descriptorNS + "Annual"),
	})
}

// fyEnd is June 30 of the named fiscal year. NCES school-year finances
// close on that day, so a population that changes the year moves both
// the number and the as-of date together.
func fyEnd(year int) time.Time {
	return time.Date(year, time.June, 30, 0, 0, 0, 0, time.UTC)
}

// fyStart is the day the budget was adopted, July 1 of the previous
// calendar year.
func fyStart(year int) time.Time {
	return time.Date(year-1, time.July, 1, 0, 0, 0, 0, time.UTC)
}

// overrun pushes the flagged accounts to budget plus by percent.
// Salaries, revenue, and cash are not flagged, so a chance cannot
// put a payroll line over its budget. Encumbrance drops to zero
// because the unspent remainder it was reserving is gone.
func overrun(c *story.Cast, a story.Args) error {
	camp, ok := a.Ref("school").(*campus)
	if !ok {
		return story.Fail(a.Name("school"), fmt.Errorf("%w: school", story.ErrInvariant))
	}
	by := a.Int("by")
	if by < 1 {
		return fmt.Errorf("%w: by", story.ErrBadValue)
	}
	for _, ln := range camp.lines {
		if !ln.overspend {
			continue
		}
		extra := ln.budget * by / 100
		if extra < 1 {
			extra = 1
		}
		ln.actual = ln.budget + extra
		amt := story.Text(strconv.Itoa(ln.actual))
		if err := c.Set("local_actual", ln.actualRow, "amount", amt); err != nil {
			return err
		}
		if ln.encRow >= 0 {
			if err := c.Set("local_encumbrance", ln.encRow, "amount", story.Text("0")); err != nil {
				return err
			}
		}
		if ln.conRow >= 0 {
			if err := c.Set("local_contracted_staff", ln.conRow, "amount", amt); err != nil {
				return err
			}
		}
		if ln.payRow >= 0 {
			if err := c.Set("local_payroll", ln.payRow, "amount", amt); err != nil {
				return err
			}
		}
	}
	return nil
}

// newID is a decimal so it can sit in an educationOrganizationId
// column. The top bit is cleared so the value fits a signed integer.
func newID(c *story.Cast) string {
	return strconv.FormatUint(c.Uint64()&0x7fffffffffffffff, 10)
}
