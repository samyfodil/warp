package test262

import (
	"os"
	"path/filepath"
	"testing"
)

// TestForAwaitClosesOnlyBodyCompletions: ForIn/OfBodyEvaluation propagates an abrupt completion from
// the awaited next() with `?`, without AsyncIteratorClose. Closing anyway called the sync iterator's
// return() a second time after AsyncFromSyncIteratorContinuation had already done so.
//
// Only the body/break/return completions close. The corpus covers the rejected-promise case; the
// other three are pinned here. Ablate by dropping the prologReg gate in emitAsyncCloseLclose.
func TestForAwaitClosesOnlyBodyCompletions(t *testing.T) {
	const src = `/*---
description: for-await closes for body completions only
includes: [asyncHelpers.js]
flags: [async]
---*/
var log = [];
function it(next) {
  return { [Symbol.iterator]() { return {
    next: next,
    return() { log.push('return'); return {done:true}; } }; } };
}
function count(run) { log = []; return run().then(function(){ return log.length; },
                                                  function(){ return log.length; }); }
asyncTest(async () => {
  var rejected = await count(async function(){
    for await (let _ of it(function(){ return {value: Promise.reject('r'), done:false}; }));
  });
  var nextThrew = await count(async function(){
    for await (let _ of it(function(){ throw new Error('boom'); }));
  });
  var bodyThrew = await count(async function(){
    for await (let _ of it(function(){ return {value:1, done:false}; })) { throw new Error('body'); }
  });
  var broke = await count(async function(){
    for await (let _ of it(function(){ return {value:1, done:false}; })) { break; }
  });
  assert.sameValue(rejected, 1, 'a rejected next() closes exactly once');
  assert.sameValue(nextThrew, 0, 'a throwing next() does not close at all');
  assert.sameValue(bodyThrew, 1, 'a throwing body closes');
  assert.sameValue(broke, 1, 'break closes');
});
`
	root := corpusRoot(t)
	path := filepath.Join(t.TempDir(), "forawait-close.js")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := runOne(root, path, ParseMeta(src), src); got != "pass" {
		t.Fatalf("bucket = %q, want \"pass\"", got)
	}
}
