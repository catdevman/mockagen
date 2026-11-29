package main

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	mrand "math/rand/v2"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/catdevman/mockagen/pkg/mockagen"
)

// genRecord is one generated row. The null mask sits beside the struct
// because every field is a string, and a string cannot say NULL. SQL and
// CSV consult the mask; the other writers still see the struct faker
// filled, with a null column cleared to empty.
type genRecord struct {
	rec  any
	null []bool
}

// decorator rewrites one column after faker.FakeData. A nil decorator
// means the column is whatever faker wrote. The nil check per record is
// the cost of columns that need no parameters.
//
// faker's provider function cannot see min, max, or a value list, so
// Number, Row Number, and Custom List are filled here instead of by a tag.
type decorator func(field reflect.Value, nulls []bool, i int, rng *mrand.Rand)

// defaultNumberMin and defaultNumberMax bound a Number whose config
// names neither end. A schema-inferred column fills the real precision;
// these are only the hand-written type with no range, and they still fit
// a typical integer column.
const (
	defaultNumberMin = "0"
	defaultNumberMax = "1000"
)

// maxNumberScale is the largest decimals an int64 scaled value can hold.
// 10^18 fits in int64; a wider scale takes the big.Int path, which is
// exact but allocates. Postgres numeric stops at 1000, and past that the
// string is not a scale anyone declared.
const maxNumberScale = 1000

// decoratorFills reports the types faker must not fill. Their tags
// would be oneof, which splits on a comma, or a name faker does not
// know, which it replaces with a random string.
func decoratorFills(typ string) bool {
	switch typ {
	case "Custom List", "Number", "Row Number":
		return true
	default:
		return false
	}
}

// sqlRawColumns marks Number and Row Number. Their decorator already
// produced the literal the importer's SQL sink would emit, and quoting
// it would make a generated file and an imported file disagree.
func sqlRawColumns(cols []mockagen.MockagenColumn) []bool {
	raw := make([]bool, len(cols))
	for i, col := range cols {
		if col.Type == "Number" || col.Type == "Row Number" {
			raw[i] = true
		}
	}
	return raw
}

// buildDecorators prepares one decorator per column. The row counter is
// created here so each generateFakes call numbers from 1; a process-wide
// counter would make a test depend on whichever test ran first.
func buildDecorators(cols []mockagen.MockagenColumn) ([]decorator, bool, error) {
	out := make([]decorator, len(cols))
	seq := new(atomic.Uint64)
	hasNull := false
	for i, col := range cols {
		if col.NullPercentage < 0 || col.NullPercentage > 100 {
			return nil, false, fmt.Errorf(
				"column %q: null_percentage %d is outside 0 to 100",
				col.Name, col.NullPercentage)
		}
		if col.NullPercentage > 0 {
			hasNull = true
		}
		var inner decorator
		switch col.Type {
		case "Custom List":
			d, err := customListDecorator(col)
			if err != nil {
				return nil, false, err
			}
			inner = d
		case "Number":
			d, err := numberDecorator(col)
			if err != nil {
				return nil, false, err
			}
			inner = d
		case "Row Number":
			inner = rowNumberDecorator(seq)
		}
		if col.NullPercentage > 0 {
			inner = withNull(col.NullPercentage, inner)
		}
		out[i] = inner
	}
	return out, hasNull, nil
}

// withNull rolls null_percentage before the column's own decorator.
// A null column is cleared so a writer that ignores the mask still
// emits an empty value rather than a value the mask says is absent.
func withNull(pct int64, inner decorator) decorator {
	return func(field reflect.Value, nulls []bool, i int, rng *mrand.Rand) {
		if int64(rng.IntN(100)) < pct {
			if nulls != nil {
				nulls[i] = true
			}
			field.SetString("")
			return
		}
		if inner != nil {
			inner(field, nulls, i, rng)
		}
	}
}

func customListDecorator(col mockagen.MockagenColumn) (decorator, error) {
	if len(col.Values) == 0 {
		return nil, fmt.Errorf("column %q: Custom List has no values", col.Name)
	}
	// Copy the headers, not the backing array: the config slice can be
	// reused by the caller, and a value containing a comma has to stay
	// one choice. faker's oneof tag splits on comma and rejects a colon.
	values := append([]string(nil), col.Values...)
	return func(field reflect.Value, _ []bool, _ int, rng *mrand.Rand) {
		field.SetString(values[rng.IntN(len(values))])
	}, nil
}

func rowNumberDecorator(seq *atomic.Uint64) decorator {
	return func(field reflect.Value, _ []bool, _ int, _ *mrand.Rand) {
		// Add starts at 1. Workers share the counter, so the numbers are
		// unique and not in arrival order. A monotone sequence would
		// require a single worker; a surrogate key only needs uniqueness.
		field.SetString(strconv.FormatUint(seq.Add(1), 10))
	}
}

type numRange struct {
	scale        int
	maxIntDigits int
	min          int64
	max          int64
	big          bool
	bmin         *big.Int
	bmax         *big.Int
}

func numberDecorator(col mockagen.MockagenColumn) (decorator, error) {
	if col.Decimals < 0 || col.Decimals > maxNumberScale {
		return nil, fmt.Errorf(
			"column %q: decimals %d is outside 0 to %d",
			col.Name, col.Decimals, maxNumberScale)
	}
	scale := int(col.Decimals)
	minS := col.Min
	maxS := col.Max
	switch {
	case minS == "" && maxS == "":
		minS = defaultNumberMin
		maxS = defaultNumberMax
	case minS == "" || maxS == "":
		return nil, fmt.Errorf(
			"column %q: min and max must both be set, or both be empty",
			col.Name)
	}
	lo, loBig, err := parseScaled(minS, scale)
	if err != nil {
		return nil, fmt.Errorf("column %q: min %q: %w", col.Name, col.Min, err)
	}
	hi, hiBig, err := parseScaled(maxS, scale)
	if err != nil {
		return nil, fmt.Errorf("column %q: max %q: %w", col.Name, col.Max, err)
	}
	intDigits := decimalInt(maxS)
	if n := decimalInt(minS); n > intDigits {
		intDigits = n
	}
	nr := numRange{scale: scale, maxIntDigits: intDigits}
	if loBig != nil || hiBig != nil {
		if loBig == nil {
			loBig = big.NewInt(lo)
		}
		if hiBig == nil {
			hiBig = big.NewInt(hi)
		}
		if loBig.Cmp(hiBig) > 0 {
			return nil, fmt.Errorf(
				"column %q: min %s is greater than max %s",
				col.Name, minS, maxS)
		}
		nr.big = true
		nr.bmin = loBig
		nr.bmax = hiBig
	} else {
		if lo > hi {
			return nil, fmt.Errorf(
				"column %q: min %s is greater than max %s",
				col.Name, minS, maxS)
		}
		// Int64N needs a positive count that fits in int64. A range
		// from 0 to MaxInt64 has one too many values, and collapsing
		// it to min would make every row the same number.
		if !spanFits(lo, hi) {
			nr.big = true
			nr.bmin = big.NewInt(lo)
			nr.bmax = big.NewInt(hi)
		} else {
			nr.min = lo
			nr.max = hi
		}
	}
	return func(field reflect.Value, _ []bool, _ int, rng *mrand.Rand) {
		field.SetString(nr.pick(rng))
	}, nil
}

func (nr numRange) pick(rng *mrand.Rand) string {
	if nr.big {
		n := randBig(rng, nr.bmin, nr.bmax)
		return formatExact(n, nr.scale)
	}
	if nr.scale == 0 || nr.min == nr.max {
		return formatScaled64(nr.rand64(rng), nr.scale)
	}
	// A fractional Number is stored as the spelling AppendFloat 'g'
	// would emit, and only when that spelling still fits the scale.
	// Otherwise the importer recounts the float's digits and rejects
	// a value the column can hold.
	for try := 0; try < 64; try++ {
		s, ok := canonicalScaled(nr.rand64(rng), nr.scale, nr.maxIntDigits)
		if ok {
			return s
		}
	}
	if s, ok := canonicalScaled(nr.min, nr.scale, nr.maxIntDigits); ok {
		return s
	}
	return formatScaled64(nr.min, nr.scale)
}

func (nr numRange) rand64(rng *mrand.Rand) int64 {
	if nr.min == nr.max {
		return nr.min
	}
	return nr.min + rng.Int64N(nr.max-nr.min+1)
}

// spanFits reports whether max-min+1 is a positive int64. That is the
// count math/rand.Int64N accepts; a wider range takes the big.Int path.
func spanFits(min, max int64) bool {
	if max < min {
		return false
	}
	if min >= 0 {
		return !(min == 0 && max == math.MaxInt64)
	}
	if max > math.MaxInt64+min {
		return false
	}
	return max-min < math.MaxInt64
}

func randBig(rng *mrand.Rand, min, max *big.Int) *big.Int {
	span := new(big.Int).Sub(max, min)
	span.Add(span, big.NewInt(1))
	if span.Sign() <= 0 {
		return new(big.Int).Set(min)
	}
	buf := make([]byte, (span.BitLen()+7)/8)
	n := new(big.Int)
	for {
		for i := range buf {
			buf[i] = byte(rng.Uint64())
		}
		// A short buffer whose top bit is clear is still uniform if we
		// reject anything outside the span.
		n.SetBytes(buf)
		if n.Cmp(span) < 0 {
			n.Add(n, min)
			return n
		}
	}
}

// parseScaled reads s as an integer count of 10^-scale units.
// "1.5" at scale 2 is 150. A value that does not fit in int64 comes
// back as big, with the int64 result unused.
func parseScaled(s string, scale int) (int64, *big.Int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil, fmt.Errorf("empty number")
	}
	sign := int64(1)
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		sign = -1
		s = s[1:]
	}
	if s == "" || strings.Count(s, ".") > 1 {
		return 0, nil, fmt.Errorf("invalid number")
	}
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" {
		intPart = "0"
	}
	if intPart[0] < '0' || intPart[0] > '9' {
		return 0, nil, fmt.Errorf("invalid number")
	}
	if len(frac) > scale {
		return 0, nil, fmt.Errorf("more than %d decimal places", scale)
	}
	if scale > 0 {
		frac += strings.Repeat("0", scale-len(frac))
	}
	digits := strings.TrimLeft(intPart+frac, "0")
	if digits == "" {
		return 0, nil, nil
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, nil, fmt.Errorf("invalid number")
		}
	}
	if len(digits) > 18 || scale > 18 {
		n := new(big.Int)
		if _, ok := n.SetString(digits, 10); !ok {
			return 0, nil, fmt.Errorf("invalid number")
		}
		if sign < 0 {
			n.Neg(n)
		}
		return 0, n, nil
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		// A digit string this wide is still an exact integer. The
		// len > 18 branch above is the usual way onto big.Int;
		// ParseInt rejects the rest rather than wrapping.
		wide := new(big.Int)
		if _, ok := wide.SetString(digits, 10); !ok {
			return 0, nil, fmt.Errorf("invalid number")
		}
		if sign < 0 {
			wide.Neg(wide)
		}
		return 0, wide, nil
	}
	return sign * n, nil, nil
}

func formatScaled64(scaled int64, scale int) string {
	if scaled == 0 {
		return "0"
	}
	// Negating MinInt64 overflows int64. big.Int can hold it.
	if scaled == math.MinInt64 {
		return formatExact(big.NewInt(scaled), scale)
	}
	sign := ""
	if scaled < 0 {
		sign = "-"
		scaled = -scaled
	}
	if scale <= 0 {
		return sign + strconv.FormatInt(scaled, 10)
	}
	pow := pow10(scale)
	ip := scaled / pow
	fp := scaled % pow
	if fp == 0 {
		return sign + strconv.FormatInt(ip, 10)
	}
	frac := strconv.FormatInt(fp, 10)
	if len(frac) < scale {
		frac = strings.Repeat("0", scale-len(frac)) + frac
	}
	frac = strings.TrimRight(frac, "0")
	return sign + strconv.FormatInt(ip, 10) + "." + frac
}

func formatExact(n *big.Int, scale int) string {
	sign := ""
	if n.Sign() < 0 {
		sign = "-"
		n = new(big.Int).Neg(n)
	}
	if scale <= 0 {
		return sign + n.String()
	}
	s := n.String()
	if len(s) <= scale {
		s = strings.Repeat("0", scale-len(s)+1) + s
	}
	cut := len(s) - scale
	frac := strings.TrimRight(s[cut:], "0")
	if frac == "" {
		return sign + strings.TrimLeft(s[:cut], "0")
	}
	ip := strings.TrimLeft(s[:cut], "0")
	if ip == "" {
		ip = "0"
	}
	return sign + ip + "." + frac
}

// canonicalScaled is the spelling a float sink writes back. 'g' is what
// the SQL sink emits; 'f' is what the scale check counts. A value whose
// float spelling grows an extra digit is skipped, because it would fail
// to load into the column the range was taken from.
func canonicalScaled(scaled int64, scale, maxIntDigits int) (string, bool) {
	s := formatScaled64(scaled, scale)
	if scale <= 0 {
		return s, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return "", false
	}
	g := strconv.FormatFloat(f, 'g', -1, 64)
	ff := strconv.FormatFloat(f, 'f', -1, 64)
	// 'g' switches to an exponent below 1e-4 and past a few digits.
	// decimalParts does not understand that spelling, and neither
	// does a numeric literal in every dialect.
	if strings.ContainsAny(g, "eE") || strings.ContainsAny(ff, "eE") {
		return "", false
	}
	if decimalFrac(g) > scale || decimalFrac(ff) > scale {
		return "", false
	}
	if maxIntDigits > 0 && (decimalInt(g) > maxIntDigits || decimalInt(ff) > maxIntDigits) {
		return "", false
	}
	return g, true
}

func decimalInt(s string) int {
	n, _ := decimalParts(s)
	return n
}

func decimalFrac(s string) int {
	_, n := decimalParts(s)
	return n
}

func decimalParts(s string) (intDigits, fracDigits int) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "+")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, _ := strings.Cut(s, ".")
	intPart = strings.TrimLeft(intPart, "0")
	frac = strings.TrimRight(frac, "0")
	return len(intPart), len(frac)
}

func pow10(scale int) int64 {
	p := int64(1)
	for i := 0; i < scale; i++ {
		p *= 10
	}
	return p
}

func workerRNG(i int) *mrand.Rand {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		binary.LittleEndian.PutUint64(b[:8], uint64(time.Now().UnixNano()))
		binary.LittleEndian.PutUint64(b[8:], uint64(i)+1)
	}
	return mrand.New(mrand.NewPCG(
		binary.LittleEndian.Uint64(b[:8]),
		binary.LittleEndian.Uint64(b[8:]),
	))
}
