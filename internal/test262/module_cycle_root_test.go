package test262

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAsyncCycleWaitsForWholeCycle: an async module inside a cycle does not finish the cycle when it
// finishes itself. Spec routes a strongly connected component through one [[CycleRoot]], whose
// [[TopLevelCapability]] is what settles, so importing a cycle LEAF must wait for the cycle ROOT too.
// Waiting only on the member actually imported let the importer run between the root's start and its
// end. Ablate by having pendingAsyncDependencies join the dependency alone instead of
// vm.cycleGroup(dep).
func TestAsyncCycleWaitsForWholeCycle(t *testing.T) {
	root := corpusRoot(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}
	write("setup.js", `globalThis.logs = [];`)
	write("leaf.js", `import "./root.js";
globalThis.logs.push("leaf start"); await 1; globalThis.logs.push("leaf end");`)
	write("root.js", `import "./leaf.js";
globalThis.logs.push("root start"); await 1; globalThis.logs.push("root end");`)
	write("importer.js", `import "./leaf.js";
globalThis.logs.push("importer");`)
	const main = `/*---
description: an importer of a cycle member waits for the whole cycle
flags: [module, async]
includes: [compareArray.js]
---*/
import "./setup.js";
import "./root.js";
import "./importer.js";
assert.compareArray(globalThis.logs,
  ["leaf start", "leaf end", "root start", "root end", "importer"]);
$DONE();
`
	path := write("main.js", main)
	if got := runOne(root, path, ParseMeta(main), main); got != "pass" {
		t.Fatalf("bucket = %q, want \"pass\"", got)
	}
}
