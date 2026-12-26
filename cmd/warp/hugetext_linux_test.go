package main

import (
	"bufio"
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"
)

// fileText is how many bytes of r-xp mappings in maps, /proc/PID/maps text, map file exe.
func fileText(t *testing.T, maps, exe string) uint64 {
	t.Helper()
	var n uint64
	for line := range strings.Lines(maps) {
		fields := strings.Fields(line)
		if len(fields) < 6 || fields[1] != "r-xp" || fields[5] != exe {
			continue
		}
		lo, hi, _ := strings.Cut(fields[0], "-")
		s, err1 := strconv.ParseUint(lo, 16, 64)
		e, err2 := strconv.ParseUint(hi, 16, 64)
		if err1 != nil || err2 != nil {
			t.Fatalf("maps line %q", line)
		}
		n += e - s
	}
	return n
}

// TestLargePagesFlag runs programs that outlive the delay and read their own maps: by default (a built
// archive too) and with -largepages (JavaScript, Node, a Python file) or -X largepages, less of the text
// is still the file's after; with -largepages=false or -X largepages=0, all of it.
//
// Ablate: give the -largepages flag a false default; the default runs keep all their text.
func TestLargePagesFlag(t *testing.T) {
	if thp, err := os.ReadFile("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil || bytes.Contains(thp, []byte("[never]")) {
		t.Skip("transparent huge pages are off")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	py := "import time\ntime.sleep(2.5)\nprint(open('/proc/self/maps').read(), end='')\n"
	js := "const t = Date.now(); while (Date.now() - t < 2500) {}\nconsole.log(require('fs').readFileSync('/proc/self/maps', 'utf8'))\n"
	if err := os.WriteFile(dir+"/maps.py", []byte(py), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/maps.js", []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) uint64 {
		out, stderr, code := warpIn(t, dir, "", nil, args...)
		if code != 0 {
			t.Fatalf("%v: status %d, stderr %s", args, code, stderr)
		}
		return fileText(t, out, exe)
	}
	if _, stderr, code := warpIn(t, dir, "", nil, "build", "-o", "maps.warp", "maps.js"); code != 0 {
		t.Fatalf("warp build: status %d, stderr %s", code, stderr)
	}
	all := run("py", "-X", "largepages=0", "maps.py")
	if all == 0 {
		t.Fatal("no file text in the program's maps")
	}
	for _, args := range [][]string{{"py", "maps.py"}, {"py", "-X", "largepages", "maps.py"}, {"-largepages", "maps.py"},
		{"-node", "maps.js"}, {"-largepages", "-node", "maps.js"}, {"maps.warp"}} {
		if got := run(args...); got >= all {
			t.Errorf("%v: %d bytes of text still the file's, %d without", args, got, all)
		}
	}
	for _, args := range [][]string{{"-largepages=false", "-node", "maps.js"}, {"-largepages=false", "maps.py"}} {
		if got := run(args...); got != all {
			t.Errorf("%v: %d bytes of file text, want %d", args, got, all)
		}
	}
}

// TestPerfMapNamesMovedText runs Node with -perf-map, and with node's --perf-basic-prof, past the
// move: its perf map, which names the machine code (" js:" lines, or V8's " JS:" and the like),
// then also names Go functions, perf no longer finding them in the file.
//
// Ablate: drop nameText's call in hugeTextLater; the map names only machine code.
func TestPerfMapNamesMovedText(t *testing.T) {
	if thp, err := os.ReadFile("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil || bytes.Contains(thp, []byte("[never]")) {
		t.Skip("transparent huge pages are off")
	}
	dir := t.TempDir()
	js := "const fs = require('fs'), f = `/tmp/perf-${process.pid}.map`, t = Date.now();\n" +
		"let named = false;\n" +
		"while (!named && Date.now() - t < 15000) named = fs.readFileSync(f, 'utf8').split('\\n').some(l => l && !/ (js|JS|Script|Eval):/.test(l));\n" +
		"console.log(process.pid, named);\n"
	if err := os.WriteFile(dir+"/named.js", []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"-perf-map", "--perf-basic-prof"} {
		out, stderr, code := warpIn(t, dir, "", nil, "-node", flag, "named.js")
		pid, named, _ := strings.Cut(strings.TrimSpace(out), " ")
		if _, err := strconv.Atoi(pid); err == nil {
			for _, ext := range []string{"map", "ops", "pcs", "tier2"} {
				os.Remove("/tmp/perf-" + pid + "." + ext)
			}
		}
		if code != 0 || named != "true" {
			t.Fatalf("%s: status %d, printed %q, stderr %s; want the map to name Go functions", flag, code, out, stderr)
		}
	}
}

// TestHugeText moves the test binary's own text onto huge pages and wants the 2 MiB-aligned part
// of it to be anonymous executable memory after, the process still running the same code.
func TestHugeText(t *testing.T) {
	if thp, err := os.ReadFile("/sys/kernel/mm/transparent_hugepage/enabled"); err != nil || bytes.Contains(thp, []byte("[never]")) {
		t.Skip("transparent huge pages are off")
	}
	_, start, end, _, ok := textRange()
	if !ok {
		t.Fatal("no text mapping in /proc/self/maps")
	}
	const huge = 2 << 20
	at := (start + huge - 1) &^ (huge - 1)
	if end&^(huge-1) <= at {
		t.Skip("text spans no whole huge page")
	}
	if lo, hi := hugeText(); lo != at || hi != end&^(huge-1) {
		t.Fatalf("moved [%#x, %#x), want [%#x, %#x)", lo, hi, at, end&^(huge-1))
	}
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		lo, hi, _ := strings.Cut(fields[0], "-")
		s, _ := strconv.ParseUint(lo, 16, 64)
		e, _ := strconv.ParseUint(hi, 16, 64)
		if uintptr(s) > at || at >= uintptr(e) {
			continue
		}
		if fields[1] != "r-xp" || len(fields) > 5 {
			t.Fatalf("text at %#x is %q after, want anonymous r-xp", at, sc.Text())
		}
		if got := strings.Repeat("x", 3); got != "xxx" {
			t.Fatalf("code after the move: %q", got)
		}
		return
	}
	t.Fatalf("nothing maps %#x after", at)
}
