package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/value"
)

// TestCPUProfileStopsAtClose: a VM closed while a profile runs stops the profile's ticker, which
// otherwise wakes every interval for the life of the process to preempt the released memory's runner.
func TestCPUProfileStopsAtClose(t *testing.T) {
	v := drainVM(t, `1 + 1`, false, false)
	v.StartCPUProfile(time.Millisecond)
	p := v.prof
	v.Close()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the profile's ticker still runs after Close")
	}
}

// TestCPUProfileTicksLineOfNoPosition: a sample whose frame maps to no source position ticks its
// function's own line, as V8's do, so a node's position ticks add up to its hit count.
func TestCPUProfileTicksLineOfNoPosition(t *testing.T) {
	v := drainVM(t, "var x = 1;\nfunction spin() { return 1; }", false, false)
	defer v.Close()
	fn := -1
	for i := range v.fnMid {
		if v.codeName(uint32(i)) == "spin" {
			fn = i
		}
	}
	if fn < 0 {
		t.Fatal("no function spin")
	}
	v.StartCPUProfile(time.Hour)
	defer v.StopCPUProfile()
	p := v.prof
	f := traceFrame{fn: uint32(fn), ip: -1}
	k, run, _ := v.profKeyOf(0, f)
	node := p.node(0, k, v.profNodeOf(f, k, run))
	p.record(node, 3, v.profLine([]traceFrame{f}, node))
	if n := p.out.Nodes[node]; n.Line != 2 || n.HitCount != 3 || n.LineTicks[2] != 3 {
		t.Fatalf("line %d hits %d line ticks %v, want line 2's 3 ticks", n.Line, n.HitCount, n.LineTicks)
	}
}

// TestCPUProfileLeavesInterruptArmed: a profile samples the bytecode tier of a VM whose interrupt
// check is not armed, and an EnableInterrupt made while a profile runs still holds after it stops.
func TestCPUProfileLeavesInterruptArmed(t *testing.T) {
	v := drainVM(t, `globalThis.spin = function (n) { var s = 0; for (var i = 0; i < n; i++) s += i; return s; };`, false, false)
	defer v.Close()
	spin, err := v.getMember(v.GlobalThis().Ref(), "spin")
	if err != nil {
		t.Fatal(err)
	}
	v.StartCPUProfile(time.Millisecond)
	for start := time.Now(); time.Since(start) < 100*time.Millisecond; {
		if _, err := v.Call(spin, value.Undefined, []value.Value{value.Number(1e5)}); err != nil {
			t.Fatal(err)
		}
	}
	if p := v.StopCPUProfile(); len(p.Samples) == 0 {
		t.Fatal("no samples from the bytecode tier")
	}
	if v.intrArmed {
		t.Fatal("the profile left the interrupt check armed")
	}
	v.StartCPUProfile(time.Millisecond)
	v.EnableInterrupt()
	v.StopCPUProfile()
	if !v.intrArmed {
		t.Fatal("stopping the profile undid EnableInterrupt")
	}
}
