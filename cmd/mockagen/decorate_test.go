package main

import (
	"math/big"
	"strconv"
	"strings"
	"testing"

	"github.com/catdevman/mockagen/pkg/mockagen"
)

func generated(t *testing.T, cols []mockagen.MockagenColumn, n int) []genRecord {
	t.Helper()
	ch, _, err := generateFakes(mockagen.MockagenConfig{
		NumberOfRecords: n,
		Columns:         cols,
	})
	if err != nil {
		t.Fatalf("generateFakes: %v", err)
	}
	out := make([]genRecord, 0, n)
	for rec := range ch {
		g, ok := rec.(genRecord)
		if !ok {
			t.Fatalf("record type %T, want genRecord", rec)
		}
		out = append(out, g)
	}
	if len(out) != n {
		t.Fatalf("got %d records, want %d", len(out), n)
	}
	return out
}

func colText(t *testing.T, g genRecord, i int) (string, bool) {
	t.Helper()
	v, nulls := recordValue(g)
	if !v.IsValid() || v.Kind().String() != "struct" {
		t.Fatalf("record is %s", v.Kind())
	}
	return v.Field(i).String(), i < len(nulls) && nulls[i]
}

// TestCustomListKeepsSeparators guards the values faker's oneof tag
// splits or rejects: a colon, a comma, and an empty label.
func TestCustomListKeepsSeparators(t *testing.T) {
	t.Run("empty label is a value", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "label", Type: "Custom List", Values: []string{""},
		}}, 4)
		for _, g := range rows {
			got, null := colText(t, g, 0)
			if null || got != "" {
				t.Fatalf("text %q null %v, want an empty value", got, null)
			}
		}
	})

	for _, v := range []string{"a:b", "x,y", "it's"} {
		t.Run(v, func(t *testing.T) {
			rows := generated(t, []mockagen.MockagenColumn{{
				Name: "label", Type: "Custom List", Values: []string{v},
			}}, 3)
			for _, g := range rows {
				got, null := colText(t, g, 0)
				if null || got != v {
					t.Fatalf("text %q null %v, want %q", got, null, v)
				}
			}
		})
	}
}

// TestRowNumberIsOneThroughN checks the set, not the order. Workers
// share the counter, so arrival order is not 1, 2, 3.
func TestRowNumberIsOneThroughN(t *testing.T) {
	const n = 32
	rows := generated(t, []mockagen.MockagenColumn{{
		Name: "id", Type: "Row Number",
	}}, n)
	seen := make([]bool, n+1)
	for _, g := range rows {
		got, null := colText(t, g, 0)
		if null {
			t.Fatalf("null id %q", got)
		}
		v, err := strconv.Atoi(got)
		if err != nil {
			t.Fatalf("id %q: %v", got, err)
		}
		if v < 1 || v > n || seen[v] {
			t.Fatalf("id %d", v)
		}
		seen[v] = true
	}
}

func TestNumberBounds(t *testing.T) {
	t.Run("min equals max", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "n", Type: "Number", Min: "7", Max: "7",
		}}, 5)
		for _, g := range rows {
			got, null := colText(t, g, 0)
			if null || got != "7" {
				t.Fatalf("got %q null %v, want 7", got, null)
			}
		}
	})
	t.Run("negative point", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "n", Type: "Number", Min: "-2.5", Max: "-2.5", Decimals: 1,
		}}, 3)
		for _, g := range rows {
			got, _ := colText(t, g, 0)
			if got != "-2.5" {
				t.Fatalf("got %q, want -2.5", got)
			}
		}
	})
	t.Run("defaults are 0 to 1000", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "n", Type: "Number",
		}}, 30)
		for _, g := range rows {
			got, null := colText(t, g, 0)
			if null {
				t.Fatalf("null %q", got)
			}
			v, err := strconv.Atoi(got)
			if err != nil {
				t.Fatalf("value %q: %v", got, err)
			}
			if v < 0 || v > 1000 {
				t.Fatalf("value %d outside 0 to 1000", v)
			}
		}
	})
	t.Run("fractional spelling round-trips", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "price", Type: "Number", Min: "0", Max: "10", Decimals: 2,
		}}, 40)
		for _, g := range rows {
			got, _ := colText(t, g, 0)
			f, err := strconv.ParseFloat(got, 64)
			if err != nil {
				t.Fatalf("value %q: %v", got, err)
			}
			if f < 0 || f > 10 {
				t.Fatalf("value %s outside 0 to 10", got)
			}
			gform := strconv.FormatFloat(f, 'g', -1, 64)
			if gform != got {
				t.Fatalf("value %q formats as %q", got, gform)
			}
			if decimalFrac(got) > 2 {
				t.Fatalf("value %q has more than 2 fractional digits", got)
			}
		}
	})
	t.Run("wide integer uses big.Int", func(t *testing.T) {
		max := "99999999999999999999"
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "n", Type: "Number", Min: "0", Max: max,
		}}, 1)
		got, _ := colText(t, rows[0], 0)
		n := new(big.Int)
		if _, ok := n.SetString(got, 10); !ok {
			t.Fatalf("value %q", got)
		}
		hi, _ := new(big.Int).SetString(max, 10)
		if n.Sign() < 0 || n.Cmp(hi) > 0 {
			t.Fatalf("value %s outside 0 to %s", got, max)
		}
	})
}

func TestNullPercentage(t *testing.T) {
	t.Run("zero allocates no mask", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "word", Type: "Word",
		}}, 3)
		for _, g := range rows {
			if g.null != nil {
				t.Fatal("mask allocated for null_percentage 0")
			}
			got, _ := colText(t, g, 0)
			if got == "" {
				t.Fatal("empty word")
			}
		}
	})
	t.Run("one hundred is always null", func(t *testing.T) {
		rows := generated(t, []mockagen.MockagenColumn{{
			Name: "word", Type: "Word", NullPercentage: 100,
		}}, 8)
		for _, g := range rows {
			got, null := colText(t, g, 0)
			if !null || got != "" {
				t.Fatalf("text %q null %v", got, null)
			}
		}
	})
}

func TestDecoratorConfigErrors(t *testing.T) {
	cases := []struct {
		name string
		col  mockagen.MockagenColumn
	}{
		{"null percentage high", mockagen.MockagenColumn{Name: "n", Type: "Word", NullPercentage: 101}},
		{"null percentage low", mockagen.MockagenColumn{Name: "n", Type: "Word", NullPercentage: -1}},
		{"negative decimals", mockagen.MockagenColumn{Name: "n", Type: "Number", Decimals: -1}},
		{"decimals above 1000", mockagen.MockagenColumn{Name: "n", Type: "Number", Decimals: 1001}},
		{"only min", mockagen.MockagenColumn{Name: "n", Type: "Number", Min: "1"}},
		{"min above max", mockagen.MockagenColumn{Name: "n", Type: "Number", Min: "5", Max: "1"}},
		{"not a number", mockagen.MockagenColumn{Name: "n", Type: "Number", Min: "x", Max: "1"}},
		{"too many decimal places", mockagen.MockagenColumn{Name: "n", Type: "Number", Decimals: 1, Min: "1.25", Max: "2"}},
		{"custom list with no values", mockagen.MockagenColumn{Name: "n", Type: "Custom List"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A huge count would leak a worker pool if validation
			// happened after the workers started.
			_, _, err := generateFakes(mockagen.MockagenConfig{
				NumberOfRecords: 1_000_000,
				Columns:         []mockagen.MockagenColumn{tc.col},
			})
			if err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	t.Run("zero records still validates", func(t *testing.T) {
		_, _, err := generateFakes(mockagen.MockagenConfig{
			Columns: []mockagen.MockagenColumn{{
				Name: "n", Type: "Number", Min: "5", Max: "1",
			}},
		})
		if err == nil {
			t.Fatal("expected an error")
		}
	})
	t.Run("zero records of a valid config", func(t *testing.T) {
		ch, fields, err := generateFakes(mockagen.MockagenConfig{
			Columns: []mockagen.MockagenColumn{{Name: "id", Type: "Row Number"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(fields) != 1 {
			t.Fatalf("fields = %d, want 1", len(fields))
		}
		n := 0
		for range ch {
			n++
		}
		if n != 0 {
			t.Fatalf("got %d records", n)
		}
	})
}

func TestParseScaled(t *testing.T) {
	cases := []struct {
		in    string
		scale int
		want  string
	}{
		{"1.5", 2, "150"},
		{"1", 2, "100"},
		{".5", 2, "50"},
		{"0", 0, "0"},
		{"-2.5", 1, "-25"},
	}
	for _, tc := range cases {
		n, bigN, err := parseScaled(tc.in, tc.scale)
		if err != nil {
			t.Fatalf("parseScaled(%q, %d): %v", tc.in, tc.scale, err)
		}
		got := strconv.FormatInt(n, 10)
		if bigN != nil {
			got = bigN.String()
		}
		if got != tc.want {
			t.Errorf("parseScaled(%q, %d) = %s, want %s", tc.in, tc.scale, got, tc.want)
		}
	}
	if _, _, err := parseScaled("1.5", 0); err == nil {
		t.Fatal("scale 0 accepted a fractional value")
	}
	if _, _, err := parseScaled("", 0); err == nil {
		t.Fatal("empty accepted")
	}
	// 10^18 is 19 digits, one past what the int64 path accepts.
	wide := "1000000000000000000"
	_, bigN, err := parseScaled(wide, 0)
	if err != nil || bigN == nil || bigN.String() != wide {
		t.Fatalf("parseScaled(%s) = %v, %v", wide, bigN, err)
	}
	if strings.Contains(formatScaled64(150, 2), "e") {
		t.Fatal("format used an exponent")
	}
	if got := formatScaled64(150, 2); got != "1.5" {
		t.Errorf("formatScaled64(150, 2) = %q, want 1.5", got)
	}
}
