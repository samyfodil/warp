package test262

// End-to-end checks for the $262.agent harness (agent_harness_test.go). The inline tests need no
// corpus checkout — they exercise the full handoff (start → broadcast/adopt → shared atomics →
// wait/notify across goroutines → report) with assertions in the JS itself, so a failure is a
// concrete Test262Error rather than a hang. The corpus-sample test then runs REAL agent files
// through runOne, the exact path TestZZCorpus takes.

import (
	"errors"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// runAgentInline runs src exactly the way runOne runs a corpus file (harness, deadline, teardown,
// Close) minus the include/metadata machinery, and returns the terminal bucket.
func runAgentInline(t *testing.T, src string) string {
	t.Helper()
	prog, err := parser.Parse("inline.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := jsruntime.New(mem.New(arenaMB()<<20, corpusStackBytes), tierOpts()...)
	defer v.Close()
	defer agentTeardown(v)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := installHarness(v); err != nil {
		t.Fatalf("harness: %v", err)
	}
	if d := perFileDeadline(); d > 0 {
		v.SetDeadline(time.Now().Add(d))
	}
	if _, err := v.Run(); err != nil {
		var te *jsruntime.ThrownError
		if errors.As(err, &te) {
			return bucketThrownValue(v, te.Value)
		}
		t.Fatalf("run: %v", err)
	}
	return "pass"
}

// TestAgentWaitNotifyRoundTrip: an agent adopts the broadcast SAB, signals RUNNING through it, and
// blocks in Atomics.wait; the main agent spins on the shared counter (the atomicsHelper waitUntil
// shape — the one a sequential fake provably hangs on), notifies, and reads the "ok" report back.
func TestAgentWaitNotifyRoundTrip(t *testing.T) {
	bucket := runAgentInline(t, `
		$262.agent.start(
			'$262.agent.receiveBroadcast(function(sab) {' +
			'  var i32a = new Int32Array(sab);' +
			'  Atomics.add(i32a, 1, 1);' +
			'  $262.agent.report("A " + Atomics.wait(i32a, 0, 0, 3000));' +
			'  $262.agent.leaving();' +
			'});');
		var i32a = new Int32Array(new SharedArrayBuffer(16));
		$262.agent.broadcast(i32a.buffer);
		while (Atomics.load(i32a, 1) !== 1) {} // terminates ONLY on the agent thread's write
		// The agent has signalled but may not be IN the wait yet; notify until it lands.
		while (Atomics.notify(i32a, 0) !== 1) { $262.agent.sleep(1); }
		var r;
		while ((r = $262.agent.getReport()) === null) { $262.agent.sleep(1); }
		assert.sameValue(r, "A ok");`)
	if bucket != "pass" {
		t.Fatalf("bucket = %q, want pass", bucket)
	}
}

// TestAgentReportsAndClock: reports arrive in order from an agent that never receives a broadcast
// (the wait/good-views.js shape); getReport is null once drained; the shared monotonic clock moves.
func TestAgentReportsAndClock(t *testing.T) {
	bucket := runAgentInline(t, `
		$262.agent.start(
			'$262.agent.report("first");' +
			'$262.agent.report("second");' +
			'$262.agent.leaving();');
		var r;
		while ((r = $262.agent.getReport()) === null) { $262.agent.sleep(1); }
		assert.sameValue(r, "first");
		while ((r = $262.agent.getReport()) === null) { $262.agent.sleep(1); }
		assert.sameValue(r, "second");
		assert.sameValue($262.agent.getReport(), null);
		var t0 = $262.agent.monotonicNow();
		$262.agent.sleep(10);
		assert($262.agent.monotonicNow() >= t0 + 5, "monotonicNow must advance across sleep");`)
	if bucket != "pass" {
		t.Fatalf("bucket = %q, want pass", bucket)
	}
}

// TestAgentWaitTimesOut: the timeout leg — the agent's wait expires on its own and reports so.
func TestAgentWaitTimesOut(t *testing.T) {
	bucket := runAgentInline(t, `
		$262.agent.start(
			'$262.agent.receiveBroadcast(function(sab) {' +
			'  var i32a = new Int32Array(sab);' +
			'  $262.agent.report(Atomics.wait(i32a, 0, 0, 50));' +
			'  $262.agent.leaving();' +
			'});');
		var i32a = new Int32Array(new SharedArrayBuffer(8));
		$262.agent.broadcast(i32a.buffer);
		var r;
		while ((r = $262.agent.getReport()) === null) { $262.agent.sleep(1); }
		assert.sameValue(r, "timed-out");`)
	if bucket != "pass" {
		t.Fatalf("bucket = %q, want pass", bucket)
	}
}

// TestAgentCorpusSamples runs a representative slice of the 112 real agent files through runOne —
// multi-agent notify ordering, a no-broadcast agent, wait woken by notify, and an async waitAsync
// file — asserting each lands in "pass". Skips without a corpus checkout.
func TestAgentCorpusSamples(t *testing.T) {
	root := corpusRoot(t)
	for _, rel := range []string{
		"test/built-ins/Atomics/notify/notify-all-on-loc.js",
		"test/built-ins/Atomics/wait/good-views.js",
		"test/built-ins/Atomics/wait/was-woken-before-timeout.js",
		"test/built-ins/Atomics/wait/waiterlist-order-of-operations-is-fifo.js",
		"test/built-ins/Atomics/waitAsync/waiterlist-block-indexedposition-wake.js",
	} {
		t.Run(filepath.Base(rel), func(t *testing.T) {
			path := filepath.Join(root, rel)
			src := readFileOrSkip(t, path)
			meta := ParseMeta(src)
			if bucket := runOne(root, path, meta, src); bucket != "pass" {
				t.Fatalf("bucket = %q, want pass", bucket)
			}
		})
	}
}

func readFileOrSkip(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("%s not present in this corpus checkout", path)
	}
	return string(data)
}
