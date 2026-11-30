package runtime

import "testing"

// zz repro for the Lever B corpus divergence: for-of over an iterator whose
// value getter throws must propagate the throw, run the body 0 times, and NOT
// close the iterator (returnCount stays 0). Encodes result as
// threw*100 + iterationCount*10 + returnCount -> want 100 on both tiers.
func TestForOfValueGetterThrowNoClose(t *testing.T) {
	src := `(function(){
  var iterable = {};
  var iterationCount = 0;
  var returnCount = 0;
  iterable[Symbol.iterator] = function() {
    return {
      next: function() { return { done:false, get value(){ throw new Error("x"); } }; },
      return: function() { returnCount += 1; return {}; }
    };
  };
  var threw = 0;
  try { for (var x of iterable) { iterationCount += 1; } } catch(e) { threw = 1; }
  return threw*100 + iterationCount*10 + returnCount;
})()`
	got := runBothTiers(t, src)
	t.Logf("bytecode=%v native=%v (want 100 both)", got[0], got[1])
	if !got[0].IsNumber() || got[0].Number() != 100 {
		t.Errorf("bytecode got %v want 100", got[0])
	}
	if !got[1].IsNumber() || got[1].Number() != 100 {
		t.Errorf("native got %v want 100 -- MISCOMPILE", got[1])
	}
}

// The same getter throw with the for-of alone in its own function (no try of its own, only the
// for-of's iterator-close handler) and the catch in its caller, test262's assert.throws shape
// (for-of/iterator-next-result-value-attr-error.js). A promoted loaded value (enableLoadValNeutral)
// in that handler function must not go stale across the throwing exit and close the iterator.
func TestForOfValueGetterThrowNoCloseInCallee(t *testing.T) {
	// Script-level globals, as test262 runs it: the loop function reads them through global loads.
	src := `var iterable = {};
var iterationCount = 0;
var returnCount = 0;
iterable[Symbol.iterator] = function() {
  return {
    next: function() { return { done:false, get value(){ throw new Error("x"); } }; },
    return: function() { returnCount += 1; return {}; }
  };
};
var assert = { throws: function(f) { try { f(); } catch (e) { return 1; } return 0; } };
var threw = assert.throws(function() { for (var x of iterable) { iterationCount += 1; } });
threw*100 + iterationCount*10 + returnCount`
	got := runBothTiers(t, src)
	t.Logf("bytecode=%v native=%v (want 100 both)", got[0], got[1])
	if !got[0].IsNumber() || got[0].Number() != 100 {
		t.Errorf("bytecode got %v want 100", got[0])
	}
	if !got[1].IsNumber() || got[1].Number() != 100 {
		t.Errorf("native got %v want 100 -- MISCOMPILE", got[1])
	}
}
