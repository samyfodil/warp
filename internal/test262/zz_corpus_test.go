package test262

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// TestZZCorpus walks the whole test262 corpus (language + built-ins + intl402 + annexB by default; override
// with ZZ_TREES="a,b") and writes one line per test to $ZZ_CORPUS_OUT:  <bucket>\t<relpath>.
// bucket "" (didn't parse/compile) is recorded as "compile_skip". Run with a generous timeout:
// scripts/cap -- go test ./internal/test262/ -run TestZZCorpus -timeout 60m
func TestZZCorpus(t *testing.T) {
	out := os.Getenv("ZZ_CORPUS_OUT")
	if out == "" {
		t.Skip("set ZZ_CORPUS_OUT")
	}
	requireMemoryCap(t)
	// ZZ_ARGPOISON=1 poisons released argument-stack slots (vm/argstack.go), so a built-in that keeps
	// its args past the call shows up as a verdict change against an unpoisoned leg.
	if os.Getenv("ZZ_ARGPOISON") != "" {
		defer jsruntime.SetArgPoisonForTest(true)()
	}
	// ZZ_HANDOFF_CENSUS=1 counts the instructions baseline code hands to the bytecode tier, by op, and
	// prints the most frequent: what to give a kernel next.
	if os.Getenv("ZZ_HANDOFF_CENSUS") != "" {
		var counts [bytecode.NumOps]atomic.Int64
		jsruntime.ZZBaselineStepHook = func(op bytecode.Op) { counts[op].Add(1) }
		defer func() {
			jsruntime.ZZBaselineStepHook = nil
			var ops []bytecode.Op
			for op := range counts {
				if counts[op].Load() > 0 {
					ops = append(ops, bytecode.Op(op))
				}
			}
			sort.Slice(ops, func(i, j int) bool { return counts[ops[i]].Load() > counts[ops[j]].Load() })
			for _, op := range ops[:min(len(ops), 40)] {
				t.Logf("  handoff %-22s %d", op, counts[op].Load())
			}
		}()
	}
	// The whole-corpus run is one long-lived process churning a fresh VM heap per test. Go returns freed
	// pages to the OS lazily, so under scripts/cap's hard MemoryMax the unreturned RSS can cross the cap and
	// SIGKILL the run. A soft memory limit well under the cap makes the GC pace and scavenge to stay
	// there. Derived from the cap (WARP_CAP_MEM, e.g. "12G") minus headroom, default 8 GiB.
	debug.SetMemoryLimit(corpusMemLimitBytes())
	root := corpusRoot(t)
	trees := []string{"language", "built-ins", "intl402", "annexB"}
	if v := os.Getenv("ZZ_TREES"); v != "" {
		trees = strings.Split(v, ",")
	}
	f, ferr := os.Create(out)
	if ferr != nil {
		t.Fatalf("create: %v", ferr)
	}
	defer f.Close()

	// Each file is independent (a fresh mem.New/jsruntime.New per runOne; the shared caches are read-only or
	// mutex-guarded), so the walk fans out into a bounded worker pool. Bounded because the
	// intl402/Temporal and \p{...} tail balloons per-test RSS. Override with ZZ_CORPUS_PAR; default
	// min(8, NumCPU-2).
	par := corpusParallelism()
	// The per-file deadline (perFileDeadline) is a wall-clock proxy for a CPU-work bound; `par` concurrent
	// files dilute each file's core share, so scale the deadline by par. A no-op at par=1.
	atomic.StoreInt64(&corpusDeadlineScale, int64(par))

	type job struct{ path string }
	type result struct {
		bucket string
		rel    string
	}
	jobs := make(chan job, par*4)
	results := make(chan result, par*4)

	var wg sync.WaitGroup
	var done int64 // atomic: total files completed, across all workers
	for i := 0; i < par; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				rel, _ := filepath.Rel(root, j.path)
				data, rerr := os.ReadFile(j.path)
				if rerr != nil {
					// A silent skip would shrink the sweep while still printing PASS.
					t.Logf("read %s: %v", rel, rerr)
					results <- result{"read_error", rel}
					continue
				}
				src := string(data)
				meta := ParseMeta(src)
				b := runOne(root, j.path, meta, src)
				if b == "" {
					b = "compile_skip"
				}
				results <- result{b, rel}
				if atomic.AddInt64(&done, 1)%4000 == 0 {
					debug.FreeOSMemory() // belt-and-suspenders: force-return freed heap so RSS can't creep up
				}
			}
		}()
	}

	// Single writer goroutine: order doesn't matter (the diff sorts by relpath), so results are
	// appended as they arrive rather than round-tripped back into walk order.
	counts := map[string]int{}
	total := 0
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for r := range results {
			fmt.Fprintf(f, "%s\t%s\n", r.bucket, r.rel) // incremental: a crash preserves progress + shows where
			counts[r.bucket]++
			total++
		}
	}()

	for _, tree := range trees {
		dir := filepath.Join(root, "test", tree)
		if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, werr error) error {
			if werr != nil || d.IsDir() || !strings.HasSuffix(path, ".js") || strings.HasSuffix(path, "_FIXTURE.js") {
				return werr
			}
			jobs <- job{path}
			return nil
		}); err != nil {
			t.Errorf("walk %s: %v", tree, err)
		}
	}
	close(jobs)
	wg.Wait()
	close(results)
	<-writerDone

	t.Logf("==== %d tests over %v (par=%d) ====", total, trees, par)
	type kv struct {
		k string
		n int
	}
	var ks []kv
	for k, n := range counts {
		ks = append(ks, kv{k, n})
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i].n > ks[j].n })
	for _, e := range ks {
		t.Logf("  %7d  %s", e.n, e.k)
	}
}

// corpusParallelism is the worker-pool size for TestZZCorpus's file sweep. Override with
// ZZ_CORPUS_PAR; default min(8, NumCPU-2) — bounded well under all-cores (not "use every core")
// because the intl402/Temporal + \p{...} property-escape tail can spike per-test RSS, and letting
// every core run a heavy test at once would multiply that spike into the SIGKILL-truncation
// failure mode debug.SetMemoryLimit already guards against.
func corpusParallelism() int {
	if s := os.Getenv("ZZ_CORPUS_PAR"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			return n
		}
	}
	n := runtime.NumCPU() - 2
	if n > 8 {
		n = 8
	}
	// When a cap is set, don't run more heavy workers than its budget supports (~1.5 GiB/worker for
	// the intl402/Temporal/\p{} tail's per-test RSS spike), so WARP_CAP_MEM=2–4G works out of the box
	// without also tuning ZZ_CORPUS_PAR. Cap unset → unchanged (min(8, NumCPU-2)). Explicit
	// ZZ_CORPUS_PAR overrides both.
	if parseCapBytes(os.Getenv("WARP_CAP_MEM")) > 0 {
		if byMem := int(corpusMemLimitBytes() / (3 << 29)); byMem < n { // 3<<29 = 1.5 GiB
			n = byMem
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

// corpusMemLimitBytes is the Go soft memory limit for the corpus run: 75% of the cgroup cap
// (WARP_CAP_MEM, e.g. "4G"/"512M"), leaving 25% for non-Go RSS and GC overshoot so the hard cap cannot
// SIGKILL. The headroom is proportional so small caps work. Clamped to 32 GiB.
//
// An unset WARP_CAP_MEM does not mean "no cap": scripts/cap applies its own 4G default, so the unset
// branch mirrors it. A limit above the real cap lets RSS pass the cgroup limit before the GC feels
// pressure, and the run dies by SIGKILL with a truncated output file.
func corpusMemLimitBytes() int64 {
	cap := parseCapBytes(os.Getenv("WARP_CAP_MEM"))
	if cap == 0 {
		cap = capScriptDefaultBytes // scripts/cap's own default — keep the two in step
	}
	limit := cap - cap/4 // 75% of the cap
	if limit > 32<<30 {
		limit = 32 << 30
	}
	return limit
}

// requireMemoryCap refuses to run the corpus without a real cgroup memory ceiling.
//
// debug.SetMemoryLimit (corpusMemLimitBytes) is a soft GC target: it paces the collector but cannot
// refuse an allocation, and it derives from WARP_CAP_MEM, an environment variable. A direct
// `go test ./internal/test262 -run TestZZCorpus` therefore has no hard ceiling, and a single case that
// wants 25 GB gets it, taking the host down. So verify a real cgroup v2 memory.max and fail fast
// otherwise. WARP_CORPUS_UNCAPPED=1 overrides.
func requireMemoryCap(t *testing.T) {
	t.Helper()
	if os.Getenv("WARP_CORPUS_UNCAPPED") != "" {
		t.Logf("WARNING: running the corpus with NO memory cap by explicit override; this binary has OOM-killed this machine before")
		return
	}
	// cgroups are a Linux concept: on any other OS there is no memory.max to read, so the check could only refuse.
	if runtime.GOOS != "linux" {
		return
	}
	if max, ok := cgroupMemoryMax(); ok && max > 0 {
		return
	}
	t.Fatalf("REFUSING to run the whole corpus with no cgroup memory limit. " +
		"This binary has twice consumed 25-28 GB and taken the whole machine down (global OOM). " +
		"debug.SetMemoryLimit is a SOFT target and cannot stop it; only a cgroup hard cap can. " +
		"Run it as: WARP_CAP_MEM=4G scripts/cap 4G -- go test ./internal/test262 -run TestZZCorpus -timeout 60m, " +
		"or set WARP_CORPUS_UNCAPPED=1 if you have genuinely thought about it.")
}

// cgroupMemoryMax reports this process's cgroup v2 memory.max in bytes. ok=false when the file is
// absent, unreadable, or says "max" (no limit) -- all of which mean NOT capped.
func cgroupMemoryMax() (int64, bool) {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0, false
	}
	// cgroup v2 has a single "0::<path>" line.
	var rel string
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(ln, "0::") {
			rel = strings.TrimPrefix(ln, "0::")
			break
		}
	}
	if rel == "" {
		return 0, false
	}
	v, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", rel, "memory.max"))
	if err != nil {
		return 0, false
	}
	txt := strings.TrimSpace(string(v))
	if txt == "" || txt == "max" {
		return 0, false
	}
	n, err := strconv.ParseInt(txt, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// capScriptDefaultBytes mirrors scripts/cap's `mem="${WARP_CAP_MEM:-4G}"`. If that default changes,
// change this with it — the whole point is that the Go soft limit tracks the cgroup hard cap.
const capScriptDefaultBytes = 4 << 30

// parseCapBytes parses a systemd-style size ("12G", "512M", "1048576K", or a bare byte count). Returns
// 0 when empty or unparsable.
func parseCapBytes(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'G', 'g':
		mult, s = 1<<30, s[:len(s)-1]
	case 'M', 'm':
		mult, s = 1<<20, s[:len(s)-1]
	case 'K', 'k':
		mult, s = 1<<10, s[:len(s)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n * mult
}
