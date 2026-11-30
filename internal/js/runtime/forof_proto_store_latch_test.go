package runtime

import "testing"

// A Number stored over %ArrayIteratorPrototype%.next is a write the for-of fast path's protector must
// see: the protocol then calls a non-callable next and throws. The lowered in-place store must not
// put a Number into a possibly-tenured receiver without the write barrier and without
// setEntryValue (the only place the forOfProtoPatched latch is set); value.ObjWatched sends such a
// store to the service. The warm row runs the loop first so the site is hot when the store lands.
// Expected values are node's.
func TestForOfProtoStoreLatches(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"next=5 cold", `(function(){
  var AIP = Object.getPrototypeOf([][Symbol.iterator]());
  var saved = AIP.next; var r;
  try { AIP.next = 5; var s = 0; for (var x of [1,2,3]) s += x; r = "no-throw:" + s; } catch (e) { r = e.name; }
  AIP.next = saved; return r;
})()`, "TypeError"},
		{"next=5 warm", `(function(){
  var AIP = Object.getPrototypeOf([][Symbol.iterator]());
  var saved = AIP.next; var r; var s = 0;
  for (var k = 0; k < 50; k++) { for (var x of [1,2,3]) s += x; }
  try { AIP.next = 5; for (var x of [1,2,3]) s += x; r = "no-throw:" + s; } catch (e) { r = e.name + ":" + s; }
  AIP.next = saved; return r;
})()`, "TypeError:300"},
	})
}
