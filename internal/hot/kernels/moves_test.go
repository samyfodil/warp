package kernels

import (
	"encoding/binary"
	"fmt"
	"math"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	_ "github.com/samyfodil/warp/internal/kbuild/defs"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// simEncs are the register files the architectures lend kernels (amd64's and arm64's, as
// amd64.go and arm64.go have them), and a smaller one that spills.
func simEncs() map[string]func() *sim {
	return map[string]func() *sim{
		"amd64": func() *sim {
			return &sim{nregs: []int{0, 1, 3, 9, 10, 12}, tmp: []int{10, 12}, more: []int{2, 11, 14, 15}, regSlots: 8}
		},
		"arm64": func() *sim {
			return &sim{nregs: []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13}, tmp: []int{12, 13}, regSlots: 8}
		},
		"four": func() *sim { return &sim{nregs: []int{0, 1, 2, 3}, tmp: []int{2, 3}, regSlots: 2} },
	}
}

// checkSim runs f on the interpreter and, compiled, on each simulated register file, over the same
// memory, and wants the same answer and the same arena after.
func checkSim(t *testing.T, f *tier2.Func, arena []byte, region []value.Value, argc int) {
	t.Helper()
	want := append([]byte(nil), arena...)
	wantAns, wantDecl, wantErr := tier2.RunKernel(f, &tier2.KernelMem{Arena: want, Region: region, Argc: argc})
	for name, mk := range simEncs() {
		s := mk()
		if _, err := compile(f, s, name); err != nil {
			t.Fatalf("%s on %s: %v", f.Kernel, name, err)
		}
		got := append([]byte(nil), arena...)
		ans, decl, err := s.run(&tier2.KernelMem{Arena: got, Region: region, Argc: argc})
		if (err != nil) != (wantErr != nil) || ans != wantAns || decl != wantDecl {
			t.Fatalf("%s on %s: %#x %v %v, interpreter %#x %v %v", f.Kernel, name, ans.Pair(), decl, err, wantAns.Pair(), wantDecl, wantErr)
		}
		if string(got) != string(want) {
			t.Fatalf("%s on %s: arena differs from the interpreter's", f.Kernel, name)
		}
	}
}

func buildKernel(t *testing.T, name string, build func(b *kbuild.B)) *tier2.Func {
	t.Helper()
	f, err := kbuild.Def{Name: name, Build: build}.Func()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestPhiMovesSwap is a loop whose back edge moves one carried value into another while giving that
// one a new value (link = cell; cell = next(cell)): the edge's moves must be made in parallel.
func TestPhiMovesSwap(t *testing.T) {
	f := buildKernel(t, "SwapWalk", func(b *kbuild.B) {
		obj, block := b.Arg(0).Payload, b.Arg(1).Payload
		link, linkOff, cell := b.Var(obj), b.Var(b.Const(8)), b.Var(b.Load32(obj, 8))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Or2(b.Eq(i.Get(), block), b.Zero(cell.Get())), l.Break)
			link.Set(cell.Get())
			linkOff.Set(b.Const(4))
			cell.Set(b.Load32(cell.Get(), 4))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		b.Answer(b.Add(link.Get(), linkOff.Get()), b.Add(b.Shl(cell.Get(), 8), i.Get()))
	})
	arena := make([]byte, 1024)
	for n := 0; n <= 5; n++ {
		at := uint32(64)
		binary.LittleEndian.PutUint32(arena[at+8:], 0)
		prev, off := at, uint32(8)
		for k := range n {
			node := uint32(128 + 32*k)
			binary.LittleEndian.PutUint32(arena[prev+off:], node)
			binary.LittleEndian.PutUint32(arena[node+4:], 0)
			prev, off = node, 4
		}
		for block := range 7 {
			region := []value.Value{{}, {}, {Payload: 64}, {Payload: uint64(block)}}
			checkSim(t, f, arena, region, 2)
		}
	}
}

// TestPhiMovesRotate rotates three carried values each trip (a cycle of edge moves) and carries
// more values than the small register file holds.
func TestPhiMovesRotate(t *testing.T) {
	f := buildKernel(t, "Rotate", func(b *kbuild.B) {
		n := b.Arg(0).Payload
		x, y, z := b.Var(b.Arg(1).Payload), b.Var(b.Arg(2).Payload), b.Var(b.Arg(3).Payload)
		s1, s2 := b.Var(b.Const(0)), b.Var(b.Const(1))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			a, c, d := x.Get(), y.Get(), z.Get()
			x.Set(c)
			y.Set(d)
			z.Set(a)
			s1.Set(b.Add(b.Mul(s1.Get(), b.Const(31)), a))
			s2.Set(b.Xor(s2.Get(), b.Shl(d, 3)))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		b.Answer(b.Add(b.Mul(x.Get(), b.Const(1000003)), b.Add(y.Get(), b.Shl(z.Get(), 20))), b.Add(s1.Get(), s2.Get()))
	})
	for n := range 8 {
		region := []value.Value{{}, {}, {Payload: uint64(n)}, {Payload: 11}, {Payload: 222}, {Payload: 3333}}
		checkSim(t, f, make([]byte, 64), region, 4)
	}
}

// TestKernelsOnSim runs every registered kernel compiled for the simulated register files against
// the interpreter on a zeroed arena and a few argument shapes.
func TestKernelsOnSim(t *testing.T) {
	shapes := [][]value.Value{
		{{}, {}},
		{{}, {}, {Kind: 1, Payload: 64}},
		{{}, {}, {Kind: 2, Payload: 7}, {Kind: 3, Payload: 128}},
		{{}, {}, {Kind: 5, Payload: 0x100}, {Kind: 1, Payload: 9}, {Kind: 4, Payload: 1}},
	}
	for _, d := range kbuild.Defs() {
		f, err := d.Func()
		if err != nil {
			t.Fatalf("%s: %v", d.Name, err)
		}
		for i, region := range shapes {
			t.Run(fmt.Sprintf("%s/%d", d.Name, i), func(t *testing.T) {
				checkSim(t, f, make([]byte, 1<<16), region, len(region)-2)
			})
		}
	}
}

// TestConvKeepsSlots converts while more values are live than registers hold: the conversion's
// floating-point register is a spill slot, one no value has, or one it gives back as it found it
// when every register slot holds a value.
func TestConvKeepsSlots(t *testing.T) {
	for _, n := range []int{8, 30} {
		for _, op := range []string{"I2F", "F2I"} {
			convKeepsSlots(t, op, n)
		}
	}
}

func convKeepsSlots(t *testing.T, op string, n int) {
	f := buildKernel(t, fmt.Sprintf("Conv%s%d", op, n), func(b *kbuild.B) {
		x := b.Arg(0).Payload
		var live []kbuild.V
		for i := range n {
			live = append(live, b.Mul(x, b.Const(uint64(2*i+3))))
		}
		c := b.I2F(x)
		if op == "F2I" {
			c = b.F2I(b.Or(b.Const(0x4059000000000000), b.And(x, b.Const(0xffff))))
		}
		for _, v := range live {
			c = b.Xor(c, v)
		}
		b.AnswerKind(value.KindNumber, c)
	})
	checkSim(t, f, make([]byte, 64), []value.Value{{}, {}, {Kind: value.KindNumber, Payload: 0x1234567}}, 1)
}

// TestThreadNoMoveEdge is an if without an else whose join's phi takes the same register on both
// edges: the empty block of the false edge moves nothing, so the branch goes to the join itself.
func TestThreadNoMoveEdge(t *testing.T) {
	f := buildKernel(t, "Thread", func(b *kbuild.B) {
		x := b.Arg(0).Payload
		v := b.Var(b.Add(x, b.Const(3)))
		b.If(b.Zero(b.And(x, b.Const(1))), func() { v.Set(b.Add(v.Get(), b.Const(1))) })
		b.AnswerKind(value.KindNumber, v.Get())
	})
	s := simEncs()["amd64"]()
	if _, err := compile(f, s, "amd64"); err != nil {
		t.Fatal(err)
	}
	for _, i := range s.prog {
		if i.k == sJump {
			t.Fatalf("a jump left in %+v", s.prog)
		}
	}
	checkSim(t, f, make([]byte, 64), []value.Value{{}, {}, {Kind: value.KindNumber, Payload: 6}}, 1)
}

// TestAndLow32 is x & 0xffffffff made as a 32-bit move.
func TestAndLow32(t *testing.T) {
	f := buildKernel(t, "Low32", func(b *kbuild.B) {
		b.AnswerKind(value.KindNumber, b.And(b.Const(1<<32-1), b.Arg(0).Payload))
	})
	s := simEncs()["amd64"]()
	if _, err := compile(f, s, "amd64"); err != nil {
		t.Fatal(err)
	}
	for _, i := range s.prog {
		if i.k == sAlu {
			t.Fatalf("an and left in %+v", s.prog)
		}
	}
	checkSim(t, f, make([]byte, 64), []value.Value{{}, {}, {Kind: value.KindNumber, Payload: 0x123456789}}, 1)
}

// TestFloatOpsKeepSlots makes float ops and compares while more values are live than registers
// hold: their floating-point registers are slots no value has, or ones they give back as found.
func TestFloatOpsKeepSlots(t *testing.T) {
	ops := []struct {
		name string
		f    func(b *kbuild.B, x, y kbuild.V) kbuild.V
	}{
		{"Add", (*kbuild.B).FAdd}, {"Sub", (*kbuild.B).FSub}, {"Mul", (*kbuild.B).FMul}, {"Div", (*kbuild.B).FDiv},
		{"Sqrt", func(b *kbuild.B, x, _ kbuild.V) kbuild.V { return b.FSqrt(x) }},
		{"FMA", func(b *kbuild.B, x, y kbuild.V) kbuild.V { return b.FMA(x, y, b.Xor(x, b.Const(1<<63))) }},
	}
	cmps := []struct {
		name string
		f    func(b *kbuild.B, x, y kbuild.V) kbuild.C
	}{
		{"Eq", (*kbuild.B).FEq}, {"Lt", (*kbuild.B).FLt}, {"Le", (*kbuild.B).FLe}, {"Gt", (*kbuild.B).FGt}, {"Ge", (*kbuild.B).FGe},
		{"NotLt", func(b *kbuild.B, x, y kbuild.V) kbuild.C { return b.NotC(b.FLt(x, y)) }},
	}
	nums := []float64{1.5, -2.25, 0, math.Inf(1), math.NaN(), 1e308}
	for _, n := range []int{2, 30} {
		for _, op := range ops {
			for _, c := range cmps {
				f := buildKernel(t, fmt.Sprintf("F%s%s%d", op.name, c.name, n), func(b *kbuild.B) {
					x, y := b.Arg(0).Payload, b.Arg(1).Payload
					var live []kbuild.V
					for i := range n {
						live = append(live, b.Mul(x, b.Const(uint64(2*i+3))))
					}
					r := b.Var(op.f(b, x, y))
					b.If(c.f(b, r.Get(), b.Const(math.Float64bits(1.5))), func() { r.Set(b.Xor(r.Get(), b.Const(1))) })
					b.If(c.f(b, x, y), func() { r.Set(b.Xor(r.Get(), b.Const(2))) })
					for _, v := range live {
						r.Set(b.Xor(r.Get(), v))
					}
					b.AnswerKind(value.KindNumber, r.Get())
				})
				for _, a := range nums {
					for _, d := range nums {
						checkSim(t, f, make([]byte, 64), []value.Value{{}, {}, {Kind: value.KindNumber, Payload: math.Float64bits(a)}, {Kind: value.KindNumber, Payload: math.Float64bits(d)}}, 2)
					}
				}
			}
		}
	}
}
