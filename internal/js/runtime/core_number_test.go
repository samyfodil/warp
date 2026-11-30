//go:build (amd64 || arm64) && coreoracle

package runtime

import (
	"math"
	"math/big"
	"math/rand"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// numberCases is a sweep of Numbers the formatting builtins must agree on with their Go bodies:
// random bit patterns (every exponent), short decimals, the neighbours of powers of two and of ten,
// and integers of every width.
func numberCases(n int) []float64 {
	r := rand.New(rand.NewSource(7))
	var xs []float64
	for range n {
		xs = append(xs, math.Float64frombits(r.Uint64()))
		xs = append(xs, float64(r.Intn(2000000))/float64(int64(1)<<r.Intn(30)))
		xs = append(xs, float64(r.Int63())/float64(int64(1)<<r.Intn(62)))
		xs = append(xs, math.Float64frombits(r.Uint64()&(1<<52-1)))
		xs = append(xs, float64(r.Intn(100000))*math.Pow(10, float64(r.Intn(60)-30)))
		xs = append(xs, float64(r.Int63n(1<<53))*math.Pow(2, float64(r.Intn(40)-20)))
	}
	for e := -1074; e <= 1023; e += 7 {
		p := math.Ldexp(1, e)
		xs = append(xs, p, math.Nextafter(p, 0), math.Nextafter(p, math.Inf(1)))
	}
	for e := -30; e <= 30; e++ {
		p := math.Pow(10, float64(e))
		xs = append(xs, p, math.Nextafter(p, 0), math.Nextafter(p, math.Inf(1)), 5*p, 25*p/10)
	}
	return xs
}

func numberSweep(t *testing.T, key [2]string, argsFor func(x float64, i int) []value.Value) {
	fns := jsCoreOracle[key]
	vm := New(mem.New(64<<20, 1<<18))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for i, x := range numberCases(4000) {
		for _, sign := range []float64{1, -1} {
			this := value.Number(sign * x)
			args := argsFor(x, i)
			got, gerr := fns[0](vm, this, args)
			want, werr := fns[1](vm, this, args)
			if (gerr == nil) != (werr == nil) {
				t.Fatalf("%s(%v, %v): machine code error %v, Go error %v", key[1], sign*x, args, gerr, werr)
			}
			if gerr == nil && vm.toString(got) != vm.toString(want) {
				t.Fatalf("%s(%v bits %x, %v): machine code %q, Go %q", key[1], sign*x, math.Float64bits(sign*x), args, vm.toString(got), vm.toString(want))
			}
			if i%40 == 0 {
				vm = New(mem.New(64<<20, 1<<18))
				if err := vm.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestNumberToStringSweep(t *testing.T) {
	numberSweep(t, [2]string{"Number.prototype", "toString"}, func(_ float64, i int) []value.Value {
		radixes := []float64{10, 10, 2, 16, 8, 36, 3, 7, 32, 5, 11, 23}
		return []value.Value{value.Number(radixes[i%len(radixes)])}
	})
}

func TestNumberToFixedSweep(t *testing.T) {
	numberSweep(t, [2]string{"Number.prototype", "toFixed"}, func(x float64, i int) []value.Value {
		digits := []float64{0, 1, 2, 3, 5, 10, 20, 50, 100, 7}
		return []value.Value{value.Number(digits[i%len(digits)])}
	})
}

func TestNumberToExponentialSweep(t *testing.T) {
	numberSweep(t, [2]string{"Number.prototype", "toExponential"}, func(x float64, i int) []value.Value {
		digits := []float64{0, 1, 2, 3, 5, 10, 16, 20, 50, 100, 7}
		if i%11 == 0 {
			return nil
		}
		return []value.Value{value.Number(digits[i%len(digits)])}
	})
}

func TestNumberToPrecisionSweep(t *testing.T) {
	numberSweep(t, [2]string{"Number.prototype", "toPrecision"}, func(x float64, i int) []value.Value {
		digits := []float64{1, 2, 3, 5, 10, 16, 17, 21, 22, 50, 100, 7, 6}
		return []value.Value{value.Number(digits[i%len(digits)])}
	})
}

func TestNumberParseIntSweep(t *testing.T) {
	fns := jsCoreOracle[[2]string{"Number", "parseInt"}]
	r := rand.New(rand.NewSource(11))
	newVM := func() *VM {
		vm := New(mem.New(64<<20, 1<<18))
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		return vm
	}
	vm := newVM()
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	radixes := []int{0, 0, 2, 3, 5, 7, 8, 10, 10, 16, 16, 20, 36}
	for i := range 40000 {
		radix := radixes[r.Intn(len(radixes))]
		base := radix
		if base == 0 {
			base = 10
		}
		n := 1 + r.Intn(30)
		switch r.Intn(8) {
		case 0:
			n = 1 + r.Intn(1200)
		case 1:
			n = 10 + r.Intn(60)
		}
		var sb strings.Builder
		sb.WriteString([]string{"", "", "-", "+", "  ", "\u00a0\ufeff-", "\t+"}[r.Intn(7)])
		if (radix == 0 || radix == 16) && r.Intn(4) == 0 {
			sb.WriteString([]string{"0x", "0X"}[r.Intn(2)])
			base = 16
		}
		for range n {
			c := alphabet[r.Intn(base)]
			if r.Intn(3) == 0 {
				c = "9fz0"[r.Intn(4)]
				if int(strings.IndexByte(alphabet, c)) >= base {
					c = alphabet[base-1]
				}
			}
			sb.WriteByte(c)
		}
		if r.Intn(4) == 0 {
			sb.WriteString([]string{"!", ".5", "é", "zz"}[r.Intn(4)])
		}
		s, err := vm.AllocString(sb.String())
		if err != nil {
			t.Fatal(err)
		}
		args := []value.Value{s, value.Number(float64(radix))}
		if radix == 0 && i%2 == 0 {
			args = args[:1]
		}
		got, gerr := fns[0](vm, value.Undefined, args)
		want, werr := fns[1](vm, value.Undefined, args)
		if gerr != nil || werr != nil {
			t.Fatalf("parseInt(%q, %d): errors %v, %v", sb.String(), radix, gerr, werr)
		}
		if math.Float64bits(got.Number()) != math.Float64bits(want.Number()) && !(math.IsNaN(got.Number()) && math.IsNaN(want.Number())) {
			t.Fatalf("parseInt(%q, %d): machine code %v, Go %v", sb.String(), radix, got.Number(), want.Number())
		}
		if i%100 == 0 {
			vm = newVM()
		}
	}
}

func TestNumberParseFloatSweep(t *testing.T) {
	fns := jsCoreOracle[[2]string{"Number", "parseFloat"}]
	r := rand.New(rand.NewSource(13))
	newVM := func() *VM {
		vm := New(mem.New(64<<20, 1<<18))
		if err := vm.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		return vm
	}
	vm := newVM()
	for i := range 40000 {
		var s string
		switch r.Intn(8) {
		case 0:
			s = strconv.FormatFloat(math.Float64frombits(r.Uint64()), 'g', -1, 64)
		case 1:
			s = strconv.FormatFloat(math.Float64frombits(r.Uint64()), 'e', r.Intn(25), 64)
		case 2:
			s = strconv.FormatFloat(float64(r.Intn(1000000))/float64(int(1)<<r.Intn(20)), 'f', -1, 64)
		case 3:
			f := math.Float64frombits(r.Uint64() & (1<<63 - 1))
			if math.IsInf(f, 0) || math.IsNaN(f) {
				f = 1
			}
			lo := new(big.Float).SetPrec(2000).SetFloat64(f)
			hi := new(big.Float).SetPrec(2000).SetFloat64(math.Nextafter(f, math.Inf(1)))
			mid := new(big.Float).SetPrec(2000).Quo(new(big.Float).SetPrec(2000).Add(lo, hi), big.NewFloat(2))
			s = mid.Text('e', 760+r.Intn(60)-30)
		case 4:
			var sb strings.Builder
			for range 1 + r.Intn(40) {
				sb.WriteByte(byte('0' + r.Intn(10)))
			}
			s = sb.String() + "." + strings.Repeat("0", r.Intn(30)) + strconv.Itoa(r.Intn(1000)) + "e" + strconv.Itoa(r.Intn(700)-350)
		case 6:
			m := int64(1)<<52 + r.Int63n(1<<52)
			s = new(big.Rat).SetFrac64(2*m+1+int64(r.Intn(3))-1, 4).FloatString(2)
		case 7:
			m := int64(1)<<52 + r.Int63n(1<<52)
			s = strconv.FormatInt(2*m+1+int64(r.Intn(3))-1, 10)
		default:
			s = strconv.Itoa(r.Intn(1<<30)) + "." + strconv.Itoa(r.Intn(1<<30))
		}
		s = []string{"", "-", "+", " "}[r.Intn(4)] + s
		v, err := vm.AllocString(s)
		if err != nil {
			t.Fatal(err)
		}
		got, gerr := fns[0](vm, value.Undefined, []value.Value{v})
		want, werr := fns[1](vm, value.Undefined, []value.Value{v})
		if gerr != nil || werr != nil {
			t.Fatalf("parseFloat(%q): errors %v, %v", s, gerr, werr)
		}
		if math.Float64bits(got.Number()) != math.Float64bits(want.Number()) {
			t.Fatalf("parseFloat(%q): machine code %v (%x), Go %v (%x)", s, got.Number(), math.Float64bits(got.Number()), want.Number(), math.Float64bits(want.Number()))
		}
		if i%100 == 0 {
			vm = newVM()
		}
	}
}
