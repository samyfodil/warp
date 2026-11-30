// warpbench times a fixed set of JS shapes on warp's bytecode and native tiers, plus goja
// (github.com/dop251/goja) as a second reference alongside V8, with the node timing script's
// methodology (same shapes, N=1000 inner loop, warmup and rep counts). Not part of the engine.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"

	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// Same shapes and N as the node timing script, in var-only ES5: one IIFE run per jsruntime.Run() / rt.RunProgram().
var shapes = []struct{ name, src string }{
	{"closure_create", "(function(){ var f = null; for (var i = 0; i < 1000; i = i + 1) { f = function(){ return i; }; } return f(); })()"},
	{"closure_read", "(function(){ var x = 42; var f = function(){ return x; }; var s = 0; for (var i = 0; i < 1000; i = i + 1) s = s + f(); return s; })()"},
	{"str_concat", `(function(){ var s = ""; for (var i = 0; i < 1000; i = i + 1) { s = s + "x"; } return s.length; })()`},
	{"str_concat_num", `(function(){ var s = ""; for (var i = 0; i < 1000; i = i + 1) { s = s + i; } return s.length; })()`},
	{"num_to_str", "(function(){ var n = 0; for (var i = 0; i < 1000; i = i + 1) { n = n + String(i).length; } return n; })()"},
	{"template_lit", "(function(){ var n = 0; for (var i = 0; i < 1000; i = i + 1) { n = n + `v=${i}`.length; } return n; })()"},
}

const innerN = 1000
const warmupReps = 20000
const timedReps = 100000

// xbenchShapes are the array/property hot-loop shapes, as opposed to the closures/strings shapes
// above. Each IIFE performs exactly 1000 inner ops per call.
func bigArrLit(n int) string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i := 0; i < n; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.Itoa(i % 8))
	}
	sb.WriteByte(']')
	return sb.String()
}

var xbenchShapes = []struct{ name, src string }{
	{"alen_sum", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`},
	{"reg_bound", `(function(){ var a=[1,2,3,4,5,6,7,8]; var n=a.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+a[i]; } } return s; })()`},
	{"dense_read", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]; } } return s; })()`},
	{"array_index_read", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+(a[i&7]-0); } return s; })()`},
	{"obj_receiver", `(function(){ var o={x:1}; var s=0; for(var i=0;i<1000;i=i+1){ s=s+(o.x-0); } return s; })()`},
	{"static_seed", `(function(){ var o={x:1}; var s=0; for(var i=0;i<1000;i=i+1){ s=s+o.x; } return s; })()`},
	{"obj_len", `(function(){ var o={length:8}; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<o.length;i=i+1){ s=s+1; } } return s; })()`},
	{"obj_len_hoist", `(function(){ var o={length:8}; var n=o.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+1; } } return s; })()`},
	{"forof_sum", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var k=0;k<125;k++){for(const x of a){s+=x;}}return s;})()`},
	{"indexed_sum", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var k=0;k<125;k++){for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`},
	{"forof_sum_flat", `(function(){var a=` + bigArrLit(1000) + `;var s=0;for(const x of a){s+=x;}return s;})()`},
	{"indexed_sum_flat", `(function(){var a=` + bigArrLit(1000) + `;var s=0;for(var i=0;i<a.length;i++){s+=a[i];}return s;})()`},
}

// min-of-9-blocks x 3000-runs, matching internal/js/runtime's xbenchR/blk convention.
const xbenchR = 3000

func main() {
	fmt.Printf("%-16s %12s %12s %12s\n", "shape", "bytecode", "native", "goja")
	for _, sh := range shapes {
		bc, bcErr := benchWarp(sh.src, false)
		nat, natErr := benchWarp(sh.src, true)
		gj, gjErr := benchGoja(sh.src)
		if bcErr != nil || natErr != nil || gjErr != nil {
			fmt.Fprintf(os.Stderr, "%-16s bytecode err=%v native err=%v goja err=%v\n", sh.name, bcErr, natErr, gjErr)
			continue
		}
		fmt.Printf("%-16s %9.2f ns %9.2f ns %9.2f ns\n", sh.name, bc.ns, nat.ns, gj)
		if bc.tier != "bytecode" {
			fmt.Fprintf(os.Stderr, "  WARNING %s: bytecode run reports tier=%s\n", sh.name, bc.tier)
		}
		if nat.tier != "native" {
			fmt.Fprintf(os.Stderr, "  WARNING %s: native run reports tier=%s\n", sh.name, nat.tier)
		}
	}

	fmt.Printf("\n%-18s %12s %12s %12s\n", "xbench shape", "bytecode", "native", "goja")
	fmt.Println("(ns per full-program Run, min of 9 blocks x 3000 runs)")
	for _, sh := range xbenchShapes {
		bc, bcErr := benchWarpBlocks(sh.src, false)
		nat, natErr := benchWarpBlocks(sh.src, true)
		gj, gjErr := benchGojaBlocks(sh.src)
		if bcErr != nil || natErr != nil || gjErr != nil {
			fmt.Fprintf(os.Stderr, "%-18s bytecode err=%v native err=%v goja err=%v\n", sh.name, bcErr, natErr, gjErr)
			continue
		}
		fmt.Printf("%-18s %10.0f   %10.0f   %10.0f\n", sh.name, bc, nat, gj)
	}
}

type warpResult struct {
	ns   float64
	tier string
}

func benchWarp(src string, native bool) (warpResult, error) {
	prog, perr := parser.Parse("bench.js", src)
	if perr != nil {
		return warpResult{}, fmt.Errorf("parse: %w", perr)
	}
	art, cerr := compiler.Compile(prog)
	if cerr != nil {
		return warpResult{}, fmt.Errorf("compile: %w", cerr)
	}
	m := mem.New(1<<28, 1<<20)
	var opts []jsruntime.Option
	if native {
		opts = append(opts, jsruntime.WithNative())
	}
	v := jsruntime.New(m, opts...)
	if lerr := v.LoadProgram(art); lerr != nil {
		return warpResult{}, fmt.Errorf("load: %w", lerr)
	}
	if berr := v.InstallBuiltins(); berr != nil {
		return warpResult{}, fmt.Errorf("install builtins: %w", berr)
	}

	var nativeEntries, byteEntries int
	jsruntime.FuncEntryHook = func(mid, idx uint32, isNative bool) {
		if isNative {
			nativeEntries++
		} else {
			byteEntries++
		}
	}
	defer func() { jsruntime.FuncEntryHook = nil }()

	// Warm up (let the engine tier up), mirroring the node script's warmup count.
	for w := 0; w < warmupReps; w++ {
		if _, rerr := v.Run(); rerr != nil {
			return warpResult{}, fmt.Errorf("warmup run: %w", rerr)
		}
	}
	// Reset hook counters so the reported tier reflects the TIMED phase, not warmup.
	nativeEntries, byteEntries = 0, 0

	t0 := time.Now()
	for r := 0; r < timedReps; r++ {
		if _, rerr := v.Run(); rerr != nil {
			return warpResult{}, fmt.Errorf("run: %w", rerr)
		}
	}
	elapsed := time.Since(t0)
	ns := float64(elapsed.Nanoseconds()) / float64(timedReps*innerN)

	tier := "bytecode"
	if nativeEntries > 0 && byteEntries == 0 {
		tier = "native"
	} else if nativeEntries > 0 && byteEntries > 0 {
		tier = "mixed"
	}
	return warpResult{ns: ns, tier: tier}, nil
}

// benchWarpBlocks/benchGojaBlocks warm up, then take min-of-9 blocks of xbenchR full-program runs
// each (benchWarp/benchGoja above report ns/inner-op off a single long timed phase).
func benchWarpBlocks(src string, native bool) (float64, error) {
	prog, perr := parser.Parse("bench.js", src)
	if perr != nil {
		return 0, fmt.Errorf("parse: %w", perr)
	}
	art, cerr := compiler.Compile(prog)
	if cerr != nil {
		return 0, fmt.Errorf("compile: %w", cerr)
	}
	m := mem.New(1<<30, 1<<22)
	var opts []jsruntime.Option
	if native {
		opts = append(opts, jsruntime.WithNative())
	}
	v := jsruntime.New(m, opts...)
	if lerr := v.LoadProgram(art); lerr != nil {
		return 0, fmt.Errorf("load: %w", lerr)
	}
	if berr := v.InstallBuiltins(); berr != nil {
		return 0, fmt.Errorf("install builtins: %w", berr)
	}
	for w := 0; w < 3; w++ {
		if _, rerr := v.Run(); rerr != nil {
			return 0, fmt.Errorf("warmup run: %w", rerr)
		}
	}
	best := 1e18
	for blk := 0; blk < 9; blk++ {
		t0 := time.Now()
		for i := 0; i < xbenchR; i++ {
			if _, rerr := v.Run(); rerr != nil {
				return 0, fmt.Errorf("run: %w", rerr)
			}
		}
		ns := float64(time.Since(t0).Nanoseconds()) / xbenchR
		if ns < best {
			best = ns
		}
	}
	return best, nil
}

func benchGojaBlocks(src string) (float64, error) {
	prog, err := goja.Compile("bench.js", src, false)
	if err != nil {
		return 0, fmt.Errorf("goja compile: %w", err)
	}
	rt := goja.New()
	for w := 0; w < 200; w++ {
		if _, err := rt.RunProgram(prog); err != nil {
			return 0, fmt.Errorf("goja warmup: %w", err)
		}
	}
	best := 1e18
	for blk := 0; blk < 9; blk++ {
		t0 := time.Now()
		for i := 0; i < xbenchR; i++ {
			if _, err := rt.RunProgram(prog); err != nil {
				return 0, fmt.Errorf("goja run: %w", err)
			}
		}
		ns := float64(time.Since(t0).Nanoseconds()) / xbenchR
		if ns < best {
			best = ns
		}
	}
	return best, nil
}

func benchGoja(src string) (float64, error) {
	prog, err := goja.Compile("bench.js", src, false)
	if err != nil {
		return 0, fmt.Errorf("goja compile: %w", err)
	}
	rt := goja.New()
	for w := 0; w < warmupReps; w++ {
		if _, err := rt.RunProgram(prog); err != nil {
			return 0, fmt.Errorf("goja warmup: %w", err)
		}
	}
	t0 := time.Now()
	for r := 0; r < timedReps; r++ {
		if _, err := rt.RunProgram(prog); err != nil {
			return 0, fmt.Errorf("goja run: %w", err)
		}
	}
	elapsed := time.Since(t0)
	return float64(elapsed.Nanoseconds()) / float64(timedReps*innerN), nil
}
