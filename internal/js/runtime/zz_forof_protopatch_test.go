//go:build amd64 || arm64

package runtime

// Tri-diff correctness for value.ObjForOfProtoPatched, the sticky latch that lets
// forOfArrayFastEligible and the lowered entry guard skip re-verifying %Array.prototype%[@@iterator]
// and %ArrayIteratorPrototype%.next. A false "still eligible" is a silent spec violation, so every
// route to invalidation gets a case: direct reassignment (setEntryValue), delete-then-recreate,
// accessor conversion (defineAccessor), and an unrelated delete on the same object (which can move the
// watched entry's storage; deleteProp is hooked per-object for this reason).
import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestForOfProtoPatchTriDiff(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{
			"baseline: untouched intrinsic still fires the fast path",
			`(function(){ var a=[1,2,3,4,5]; var s=0; for (var x of a) { s+=x; } return s; })()`,
			value.Number(15),
		},
		{
			"direct reassignment of @@iterator is observed",
			`(function(){
			   var calls=0;
			   Array.prototype[Symbol.iterator] = function(){
			     calls+=1;
			     var i=0, self=this;
			     return { next(){ return i<self.length ? {value:self[i++]*10,done:false} : {value:undefined,done:true}; } };
			   };
			   var a=[1,2,3]; var s=0; for (var x of a) { s+=x; } return s*1000+calls;
			 })()`,
			value.Number(60001), // (10+20+30)*1000 + 1 call
		},
		{
			"opSetProp IC-hit path (repeated same-name assignment) still catches a later patch",
			`(function(){
			   var o={}; for (var i=0;i<50;i++){ o.iter = i; } // warm the per-name IC on an unrelated object
			   Array.prototype[Symbol.iterator] = function(){
			     var i=0, self=this;
			     return { next(){ return i<self.length ? {value:self[i++]+100,done:false} : {value:undefined,done:true}; } };
			   };
			   var a=[1,2]; var s=0; for (var x of a) { s+=x; } return s;
			 })()`,
			value.Number(203), // (1+100)+(2+100)
		},
		{
			"delete then recreate @@iterator is observed (the append path, not the overwrite path)",
			`(function(){
			   delete Array.prototype[Symbol.iterator];
			   Array.prototype[Symbol.iterator] = function(){
			     var i=0, self=this;
			     return { next(){ return i<self.length ? {value:self[i++]+1000,done:false} : {value:undefined,done:true}; } };
			   };
			   var a=[1,2]; var s=0; for (var x of a) { s+=x; } return s;
			 })()`,
			value.Number(2003), // (1+1000)+(2+1000)
		},
		{
			"accessor conversion of @@iterator is observed",
			`(function(){
			   var hits=0;
			   Object.defineProperty(Array.prototype, Symbol.iterator, { configurable:true, get(){
			     hits+=1;
			     var arr=this, i=0;
			     return function(){ return { next(){ return i<arr.length ? {value:arr[i++]*2,done:false} : {value:undefined,done:true}; } }; };
			   }});
			   var a=[1,2,3]; var s=0; for (var x of a) { s+=x; } return s*1000+hits;
			 })()`,
			value.Number(12001), // (2+4+6)*1000 + 1 access
		},
		{
			"direct reassignment of ArrayIteratorPrototype.next is observed",
			`(function(){
			   var a=[1,2,3];
			   var proto = Object.getPrototypeOf(a[Symbol.iterator]());
			   var orig = proto.next;
			   var calls=0;
			   proto.next = function(){ calls+=1; return orig.call(this); };
			   var s=0; for (var x of a) { s+=x; } return s*1000+calls;
			 })()`,
			value.Number(6004), // sum=6, calls=4 (3 hits + 1 exhaustion check)
		},
		{
			"unrelated delete on Array.prototype disables the fast path but stays correct",
			`(function(){
			   delete Array.prototype.flatMap; // untouches @@iterator itself, but mutates the SAME object
			   Array.prototype[Symbol.iterator] = function(){
			     var i=0, self=this;
			     return { next(){ return i<self.length ? {value:self[i++]+1,done:false} : {value:undefined,done:true}; } };
			   };
			   var a=[10,20]; var s=0; for (var x of a) { s+=x; } return s;
			 })()`,
			value.Number(32), // (10+1)+(20+1)
		},
		{
			"many unrelated deletes on Array.prototype (plausibly forcing compaction) then a genuine patch",
			`(function(){
			   var victims=["flat","flatMap","copyWithin","fill","includes","find","findIndex","findLast",
			     "findLastIndex","entries","keys","toReversed","toSorted","toSpliced","with","at","group"];
			   for (var i=0;i<victims.length;i++){ delete Array.prototype[victims[i]]; }
			   Array.prototype[Symbol.iterator] = function(){
			     var i=0, self=this;
			     return { next(){ return i<self.length ? {value:self[i++]*100,done:false} : {value:undefined,done:true}; } };
			   };
			   var a=[1,2]; var s=0; for (var x of a) { s+=x; } return s;
			 })()`,
			value.Number(300), // (1*100)+(2*100)
		},
	}
	for _, tc := range cases {
		t.Run(strings.ReplaceAll(tc.name, " ", "_"), func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc := run()
			nat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}
