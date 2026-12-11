package stories

import (
	"slices"
	"testing"

	"github.com/catdevman/mockagen/pkg/story"
	_ "github.com/catdevman/mockagen/stories/commerce"
	_ "github.com/catdevman/mockagen/stories/education"
	_ "github.com/catdevman/mockagen/stories/finance"
	_ "github.com/catdevman/mockagen/stories/ledger"
)

func TestVocabularies(t *testing.T) {
	// The blank imports above are what register the worlds. The
	// lists below are the closed verb sets a plot is allowed to call.
	cases := []struct {
		name  string
		verbs []string
		flush []string
		keep  []string
	}{
		{
			name:  "education",
			verbs: []string{"child", "enroll", "household", "schools", "withdraw"},
			flush: []string{"organization", "person", "guardian_relationship", "enrollment", "attendance"},
			keep:  []string{"organization"},
		},
		{
			name:  "commerce",
			verbs: []string{"customer", "line", "order", "products", "refund"},
			flush: []string{"product", "customer", "order", "line", "refund"},
			keep:  []string{"product"},
		},
		{
			name:  "ledger",
			verbs: []string{"account", "customer", "deposit", "transfer"},
			flush: []string{"customer", "account", "entry"},
		},
		{
			name:  "finance",
			verbs: []string{"district", "overrun", "school"},
			flush: []string{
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
			},
			keep: []string{
				"local_education_agency",
				"fund_dimension",
				"function_dimension",
				"object_dimension",
				"program_dimension",
				"project_dimension",
				"source_dimension",
				"balance_sheet_dimension",
				"chart_of_accounts",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, ok := story.Lookup(tc.name)
			if !ok {
				t.Fatalf("world %s is not registered", tc.name)
			}
			got := w.Verbs()
			slices.Sort(got)
			if !slices.Equal(got, tc.verbs) {
				t.Fatalf("verbs %v, want %v", got, tc.verbs)
			}
			if !slices.Equal(w.Flush(), tc.flush) {
				t.Fatalf("flush %v, want %v", w.Flush(), tc.flush)
			}
			if !slices.Equal(w.Keep(), tc.keep) {
				t.Fatalf("keep %v, want %v", w.Keep(), tc.keep)
			}
		})
	}
}

func TestPopulationsCompile(t *testing.T) {
	root := "../test_data/story/"
	files := []string{
		root + "education/district.population.yaml",
		root + "education/risk.population.yaml",
		root + "commerce/shop.population.yaml",
		root + "commerce/tiers.population.yaml",
		root + "ledger/bank.population.yaml",
		root + "finance/district.population.yaml",
	}
	for _, path := range files {
		t.Run(path, func(t *testing.T) {
			if _, err := story.LoadPopulation(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPinnedCastsComeFirstAndAreDropped(t *testing.T) {
	pop, err := story.LoadPopulation("../test_data/story/education/district.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mix := pop.Mix()
	if len(mix) != 2 || mix[0].Plot != "ordinary" || mix[0].Weight != 10000 || mix[1].Count != 25 {
		t.Fatalf("mix %+v", mix)
	}
	draws := 4
	sink := &groups{}
	stats, err := story.Run(pop, story.Options{WeightedDraws: &draws, Sink: sink})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Retained != 2 || stats.MaxRetained != 2 {
		t.Fatalf("retained %d max %d, catalog is 2 schools", stats.Retained, stats.MaxRetained)
	}
	if stats.MaxCastRows < 20 || stats.MaxCastRows > 400 {
		t.Fatalf("largest cast is %d rows", stats.MaxCastRows)
	}
	// 25 pinned mid-year households of 3 people, then 4 ordinary of 2.
	if stats.Written["person"] != 25*3+4*2 {
		t.Fatalf("person rows %d", stats.Written["person"])
	}
	if stats.Written["organization"] != 2 {
		t.Fatalf("schools %d", stats.Written["organization"])
	}
	if len(sink.closed) != 25+draws {
		t.Fatalf("casts %d", len(sink.closed))
	}
	for i, closed := range sink.closed {
		pinned := i < 25
		if closed != pinned {
			t.Fatalf("cast %d closed=%v, pinned casts are the first 25", i, closed)
		}
	}
}

// groups records whether each cast flushed a closed enrollment.
// Catalog rows are organizations, so they never look like a withdrawal.
type groups struct {
	cur    bool
	closed []bool
}

func (g *groups) Write(table string, row story.Row) error {
	if table != "enrollment" {
		return nil
	}
	cell, ok := row.Cell("end_date")
	if ok && !cell.Null && cell.Text != "" {
		g.cur = true
	}
	return nil
}

func (g *groups) CastDone() {
	g.closed = append(g.closed, g.cur)
	g.cur = false
}
