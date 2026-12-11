//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
)

// TestPerfMap: a VM WithPerfMap names each function's baseline code in /tmp/perf-PID.map, its
// address and size those of the installed code, its line that of its first source position (its
// entry, V8's start_position: the '(' of its parameters), writes its op
// mix to /tmp/perf-PID.ops and its instructions' code offsets, and their cold parts', to
// /tmp/perf-PID.pcs.
func TestPerfMap(t *testing.T) {
	skipWithoutTmp(t)
	src := "function hotPerfMapFn(n) {\n  return n + 1;\n}\nasync function hotPerfMapAsync() { return 1 }\nhotPerfMapAsync(); hotPerfMapFn(41)"
	if got := evalStrTier(t, src, WithNative(), WithPerfMap(hostos.Real())); got != "42" {
		t.Fatalf("got %s", got)
	}
	m, err := os.ReadFile(fmt.Sprintf("/tmp/perf-%d.map", os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for l := range strings.SplitSeq(string(m), "\n") {
		if strings.Contains(l, "js:b:hotPerfMapFn test.js:1 #") {
			line = l
		}
	}
	f := strings.Fields(line)
	if len(f) < 4 {
		t.Fatalf("no line for hotPerfMapFn in the map:\n%s", m)
	}
	if addr, err := strconv.ParseUint(f[0], 16, 64); err != nil || addr == 0 {
		t.Fatalf("address %q: %v", f[0], err)
	}
	if size, err := strconv.ParseUint(f[1], 16, 64); err != nil || size == 0 {
		t.Fatalf("size %q: %v", f[1], err)
	}
	ops, err := os.ReadFile(fmt.Sprintf("/tmp/perf-%d.ops", os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	if want := f[len(f)-1] + " b "; !strings.Contains(string(ops), want) || !strings.Contains(string(ops), "ADD:1") {
		t.Fatalf("no op mix %q in:\n%s", want, ops)
	}
	checkPerfMapPCs(t, f[0], f[1], f[len(f)-1], "-", "ADD", "ADD")
	for l := range strings.SplitSeq(string(m), "\n") {
		if strings.Contains(l, "js:b:hotPerfMapAsync test.js:4 #") {
			f = strings.Fields(l)
			checkPerfMapPCs(t, f[0], f[1], f[len(f)-1], "async", "RETURN", "")
			return
		}
	}
	t.Fatalf("no line for hotPerfMapAsync in the map:\n%s", m)
}

// skipWithoutTmp skips what reads the perf map's files on a host with no /tmp, where perf reads them
// from: the map is off there (perfMapNote).
func skipWithoutTmp(t *testing.T) {
	t.Helper()
	if _, err := hostos.Real().FS.Stat("/tmp"); err != nil {
		t.Skipf("the perf map is off on a host with no /tmp: %v", err)
	}
}

// checkPerfMapPCs checks /tmp/perf-PID.pcs has the line of the code at addr of size bytes, function
// #idx's, with kinds: its ranges ascending within the code, op among them, and the baseline code's end;
// then, after "cold", its instructions' cold parts ascending within the code, each named by its
// instruction and op, with one of op cold (none: "").
func checkPerfMapPCs(t *testing.T, addr, size, idx, kinds, op, cold string) {
	t.Helper()
	pcs, err := os.ReadFile(fmt.Sprintf("/tmp/perf-%d.pcs", os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	var f []string
	for l := range strings.SplitSeq(string(pcs), "\n") {
		if strings.HasPrefix(l, addr+" "+size+" "+idx+" b ") {
			f = strings.Fields(l)
		}
	}
	if len(f) < 6 || f[4] != kinds {
		t.Fatalf("no line %s %s %s b %s in:\n%s", addr, size, idx, kinds, pcs)
	}
	n, _ := strconv.ParseUint(size, 16, 64)
	instrs, parts := f[5:], []string(nil)
	if i := slices.Index(instrs, "cold"); i >= 0 {
		instrs, parts = instrs[:i], instrs[i+1:]
	}
	last, sawOp, sawEnd := int64(-1), false, false
	for i, r := range instrs {
		p := strings.Split(r, ":")
		off, err := strconv.ParseInt(p[0], 16, 64)
		if len(p) != 3 || err != nil || off < last || off > int64(n) {
			t.Fatalf("range %q after offset %d in %v", r, last, f)
		}
		last = off
		sawOp = sawOp || p[2] == op
		if p[1] == "-1" {
			sawEnd = p[2] == "END" && i == len(instrs)-1
		} else if p[1] != strconv.Itoa(i) {
			t.Fatalf("range %q is not instruction %d's", r, i)
		}
	}
	if !sawOp || !sawEnd {
		t.Fatalf("no %s or no end in %v", op, f)
	}
	last, sawCold := -1, cold == ""
	for _, r := range parts {
		p := strings.Split(r, ":")
		off, err := strconv.ParseInt(p[0], 16, 64)
		pc, perr := strconv.Atoi(p[1])
		if len(p) != 3 || err != nil || perr != nil || off <= last || off >= int64(n) || pc < 0 || pc >= len(instrs)-1 ||
			!strings.HasSuffix(instrs[pc], ":"+p[2]) {
			t.Fatalf("cold part %q after offset %d in %v", r, last, f)
		}
		last = off
		sawCold = sawCold || p[2] == cold
	}
	if !sawCold {
		t.Fatalf("no cold part of %s in %v", cold, f)
	}
}
