package ledger

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/catdevman/mockagen/pkg/story"
)

func TestMoveToSavings(t *testing.T) {
	pop, err := story.LoadPopulation("../../test_data/story/ledger/bank.population.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sink := &bag{}
	if _, err := story.Run(pop, story.Options{Sink: sink}); err != nil {
		t.Fatal(err)
	}
	if len(sink.rows["customer"]) != 1 || len(sink.rows["account"]) != 2 {
		t.Fatalf("people %#v", lens(sink.rows))
	}
	ids := map[string]string{}
	for _, row := range sink.rows["account"] {
		if _, ok := row.Cell("balance"); ok {
			t.Fatal("account row has a balance column")
		}
		ids[row.Text("kind")] = row.Text("id")
		if row.Text("customer_id") != sink.rows["customer"][0].Text("id") {
			t.Fatal("account is not the customer's")
		}
	}
	var gotChecking, gotSavings int
	var transfer string
	legs := 0
	for _, row := range sink.rows["entry"] {
		amount, err := strconv.Atoi(row.Text("amount"))
		if err != nil {
			t.Fatal(err)
		}
		switch row.Text("account_id") {
		case ids["checking"]:
			gotChecking += amount
		case ids["savings"]:
			gotSavings += amount
		default:
			t.Fatalf("entry on unknown account %s", row.Text("account_id"))
		}
		switch row.Text("memo") {
		case "opening":
			if amount != 500 || !null(row, "occurred_on") || !null(row, "transfer_id") {
				t.Fatalf("opening %+v", row.Cells)
			}
		case "deposit":
			if amount != 200 || row.Text("occurred_on") != "2026-03-01" {
				t.Fatalf("deposit %+v", row.Cells)
			}
		case "transfer":
			legs++
			if transfer == "" {
				transfer = row.Text("transfer_id")
			} else if row.Text("transfer_id") != transfer {
				t.Fatal("transfer legs do not share an id")
			}
			if row.Text("occurred_on") != "2026-03-04" {
				t.Fatalf("transfer day %s", row.Text("occurred_on"))
			}
		default:
			t.Fatalf("memo %q", row.Text("memo"))
		}
	}
	if legs != 2 || transfer == "" {
		t.Fatalf("legs %d transfer %q", legs, transfer)
	}
	if gotChecking != 550 || gotSavings != 150 {
		t.Fatalf("balances checking %d savings %d", gotChecking, gotSavings)
	}
}

func TestTransferRefusesOverdraft(t *testing.T) {
	w, ok := story.Lookup("ledger")
	if !ok {
		t.Fatal("ledger world is not registered")
	}
	prog, err := story.Compile(w, "overdraft", []story.Step{
		{Verb: "customer", Args: map[string]any{"bind": "chen"}},
		{Verb: "account", Args: map[string]any{"who": "chen", "kind": "checking", "bind": "checking", "opening": 500}},
		{Verb: "account", Args: map[string]any{"who": "chen", "kind": "savings", "bind": "savings"}},
		{Verb: "deposit", Args: map[string]any{"account": "checking", "amount": 200, "on": day(2026, 3, 1)}},
		{Verb: "transfer", Args: map[string]any{"from": "checking", "to": "savings", "amount": 900, "on": day(2026, 3, 4)}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sink := &bag{}
	s := story.NewSession(w, story.Options{StorySeed: 20260304, Sink: sink})
	_, err = s.Play(prog)
	if !errors.Is(err, story.ErrInvariant) {
		t.Fatalf("got %v, want invariant", err)
	}
	if got := err.Error(); !has(got, "overdraft") || !has(got, "step 4") || !has(got, "checking") {
		t.Fatalf("error %q", got)
	}
	if sink.n != 0 {
		t.Fatalf("failed cast wrote %d rows", sink.n)
	}
}

func null(row story.Row, col string) bool {
	cell, ok := row.Cell(col)
	return ok && cell.Null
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
	return len(s) >= len(part) && indexOf(s, part) >= 0
}

func indexOf(s, part string) int {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return i
		}
	}
	return -1
}
