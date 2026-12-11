package commerce

import (
	"errors"
	"testing"
	"time"

	"github.com/catdevman/mockagen/pkg/story"
)

func TestPartialReturn(t *testing.T) {
	pop, err := story.LoadPopulation("../../test_data/story/commerce/shop.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sink := &bag{}
	if _, err := story.Run(pop, story.Options{Sink: sink}); err != nil {
		t.Fatal(err)
	}
	if len(sink.rows["customer"]) != 1 || len(sink.rows["order"]) != 1 ||
		len(sink.rows["line"]) != 2 || len(sink.rows["refund"]) != 1 ||
		len(sink.rows["product"]) != 2 {
		t.Fatalf("rows %#v", lens(sink.rows))
	}
	order := sink.rows["order"][0]
	if order.Text("customer_id") != sink.rows["customer"][0].Text("id") {
		t.Fatal("order does not name the customer")
	}
	if order.Text("ordered_on") != "2026-04-02" {
		t.Fatalf("ordered_on %q", order.Text("ordered_on"))
	}
	var mug story.Row
	for _, row := range sink.rows["line"] {
		if row.Text("order_id") != order.Text("id") {
			t.Fatal("line is on a different order")
		}
		if row.Text("qty") == "3" {
			mug = row
		}
	}
	if mug.Text("id") == "" {
		t.Fatal("no line of quantity 3")
	}
	refund := sink.rows["refund"][0]
	if refund.Text("line_id") != mug.Text("id") || refund.Text("qty") != "1" || refund.Text("refunded_on") != "2026-04-11" {
		t.Fatalf("refund %+v", refund.Cells)
	}
}

func TestRefundStopsAtTheLine(t *testing.T) {
	pop, err := story.LoadPopulation("../../test_data/story/commerce/shop.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := story.Compile(pop.World(), "too-much", []story.Step{
		{Verb: "customer", Args: map[string]any{"bind": "ada"}},
		{Verb: "order", Args: map[string]any{"who": "ada", "bind": "ord", "on": day(2026, 4, 2)}},
		{Verb: "line", Args: map[string]any{"order": "ord", "sku": "mug", "qty": 3, "bind": "mug_line"}},
		{Verb: "refund", Args: map[string]any{"line": "mug_line", "qty": 4, "on": day(2026, 4, 11)}},
	}, []string{"mug", "book"})
	if err != nil {
		t.Fatal(err)
	}
	sink := &bag{}
	s := story.NewSession(pop.World(), story.Options{StorySeed: pop.Seed(), Sink: sink})
	if err := s.Catalog(pop.Catalog()); err != nil {
		t.Fatal(err)
	}
	before := sink.n
	_, err = s.Play(prog)
	if !errors.Is(err, story.ErrInvariant) {
		t.Fatalf("got %v, want invariant", err)
	}
	if got := err.Error(); !has(got, "too-much") || !has(got, "step 3") || !has(got, "mug_line") {
		t.Fatalf("error %q", got)
	}
	if sink.n != before {
		t.Fatalf("failed cast wrote %d rows", sink.n-before)
	}
}

func TestTierReturnFollowsTheRate(t *testing.T) {
	// Medium's rate is 100 and the other two are 0, so every medium
	// order has a refund and no other order does. The qty bands do
	// not overlap, which is how the test knows the tier without the
	// world storing one.
	pop, err := story.LoadPopulation("../../test_data/story/commerce/tiers.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sink := &bag{}
	if _, err := story.Run(pop, story.Options{Sink: sink}); err != nil {
		t.Fatal(err)
	}
	if len(sink.rows["customer"]) != 30 || len(sink.rows["line"]) != 30 {
		t.Fatalf("customers %d lines %d", len(sink.rows["customer"]), len(sink.rows["line"]))
	}
	orderOn := map[string]string{}
	for _, row := range sink.rows["order"] {
		if row.Text("ordered_on") != "2026-04-02" {
			t.Fatalf("ordered %s", row.Text("ordered_on"))
		}
		orderOn[row.Text("id")] = row.Text("ordered_on")
	}
	refundByLine := map[string]story.Row{}
	for _, row := range sink.rows["refund"] {
		id := row.Text("line_id")
		if _, ok := refundByLine[id]; ok {
			t.Fatalf("line %s refunded twice", id)
		}
		refundByLine[id] = row
	}
	bands := map[string]int{}
	for _, line := range sink.rows["line"] {
		qty, err := atoi(line.Text("qty"))
		if err != nil {
			t.Fatal(err)
		}
		band := bandOf(qty)
		if band == "" {
			t.Fatalf("qty %d is outside every tier", qty)
		}
		bands[band]++
		refund, returned := refundByLine[line.Text("id")]
		if band == "medium" {
			if !returned || refund.Text("qty") != "1" {
				t.Fatalf("medium line %s refunded=%v", line.Text("id"), returned)
			}
			on, err := story.ParseDate(refund.Text("refunded_on"))
			if err != nil {
				t.Fatal(err)
			}
			from := day(2026, 4, 7)
			to := day(2026, 4, 22)
			if on.Before(from) || on.After(to) {
				t.Fatalf("refunded %s", refund.Text("refunded_on"))
			}
		} else if returned {
			t.Fatalf("%s line was refunded", band)
		}
		if orderOn[line.Text("order_id")] == "" {
			t.Fatalf("line %s has no order", line.Text("id"))
		}
	}
	for _, band := range []string{"low", "medium", "high"} {
		if bands[band] == 0 {
			t.Fatalf("no %s customer", band)
		}
	}
}

func bandOf(qty int) string {
	switch {
	case qty >= 1 && qty <= 3:
		return "low"
	case qty >= 10 && qty <= 20:
		return "medium"
	case qty >= 50 && qty <= 80:
		return "high"
	default:
		return ""
	}
}

func atoi(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New(s)
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

type bag struct {
	rows map[string][]story.Row
	n    int
}

func (b *bag) Write(table string, row story.Row) error {
	if b.rows == nil {
		b.rows = map[string][]story.Row{}
	}
	b.rows[table] = append(b.rows[table], row)
	b.n++
	return nil
}

func lens(rows map[string][]story.Row) map[string]int {
	out := make(map[string]int, len(rows))
	for k, v := range rows {
		out[k] = len(v)
	}
	return out
}

func has(s, part string) bool {
	return len(s) >= len(part) && (s == part || indexOf(s, part) >= 0)
}

func indexOf(s, part string) int {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return i
		}
	}
	return -1
}
