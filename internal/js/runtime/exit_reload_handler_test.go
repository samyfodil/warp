package runtime

import "testing"

// TestHandlerExitReloadsSpilledRegisters: in a function with handlers every exit stores the whole
// promoted register file (spillExitLive's spillAll), so the handler continuation finds canonical
// registers. A register the native code no longer reads (the for-of close flag after IteratorStep)
// must not be re-stored from a machine register the host's Go has clobbered: the continuation
// would close the iterator although IteratorValue threw (test262
// for-of/iterator-next-result-value-attr-error.js). node prints "true:x:0:0".
func TestHandlerExitReloadsSpilledRegisters(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"forof_value_getter_throws", `function T262(m){ this.message = m; }
var iterable = {}; var iterationCount = 0; var returnCount = 0;
iterable[Symbol.iterator] = function() { return { next: function() { return { done: false, get value() { throw new T262("x"); } }; }, return: function() { returnCount += 1; return {}; } }; };
var caught = "";
function run(f){ try { f(); } catch (e) { caught = (e instanceof T262) + ":" + e.message; } }
run(function() { for (var x of iterable) { iterationCount += 1; } });
caught + ":" + iterationCount + ":" + returnCount;`, "true:x:0:0"},
	})
}
