package runtime

// Tier battery for the Map for-of fast path (compiler/mapforof.go picks it; OpForOfMapGuard,
// OpMapIterNext and OpMapEntryKV run it; vm/forof_map.go is the oracle, compile/lower_mapforof.go the
// lowering). Every row runs on all three tiers -- bytecode, emulator and native -- inside an IIFE, so
// the native tier compiles the loop, and every want is what node v23.11.1 prints for the same source,
// each row in a fresh context.
//
// Coverage, by what it pins: the entry array (a fresh Array per entry, distinct, escaping, the last
// one still bound after the loop); an empty Map; mutation mid-loop exactly as the spec's live
// iteration sees it -- a set of a new key (visited), of an existing key (not revisited, new value
// seen), a delete of an unvisited, visited or current key, a delete-then-re-add (moved to the end),
// clear() (then a later add is visited), growth past the initial capacity with and without
// tombstones, and a reassigned source variable (the loop keeps its own); keys()/values()/entries()
// (the protocol, correct); every refusal of the guard -- a patched, accessor, deleted or non-callable
// Map.prototype[@@iterator] (before, and mid-loop: the running loop keeps the intrinsic, the next
// loop sees the patch), a patched, deleted, accessor or non-callable %MapIteratorPrototype%.next
// (likewise), an own @@iterator or other own property, a subclass, a reparented Map, a source the
// compiler predicted to be a Map that is an Array, a Set or a Number; `entries` patched alone (not
// consulted by for-of); break/continue/return/throw and labeled exits, with a `return` method defined
// before the loop (the guard refuses) or MID-loop on %MapIteratorPrototype%, %Iterator.prototype% or
// %Object.prototype% (the fast path closes a materialized MapIterator at the right index: its
// return() calls this.next() and must see the entry after the current one), a throwing and a
// non-object return(); every key and value kind; and loops that allocate enough to collect.

import "testing"

// TestForOfMapTiers pins the Map for-of rows.
func TestForOfMapTiers(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"basic", `(function(){ var m=new Map([[1,'a'],[2,'b'],[3,'c']]); var r=[]; for (var e of m) r.push(e[0]+'='+e[1]); return r.join() })()`, "1=a,2=b,3=c"},
		{"empty", `(function(){ var m=new Map(); var n=0; for (var e of m) n++; return n+':'+(typeof e) })()`, "0:undefined"},
		{"gap_shape", `(function(){ var m=new Map(); for(var i=0;i<8;i=i+1){ m.set(i,i+1); } var s=0; for(var k=0;k<32;k=k+1){ for(var e of m){ s=s+e[1]; } } return s; })()`, "1152"},
		{"direct_new_map", `(function(){ var r=[]; for (var e of new Map([['x',1],['y',2]])) r.push(e.join(':')); return r.join() })()`, "x:1,y:2"},
		{"destructure", `(function(){ var m=new Map([['a',1],['b',2]]); var r=[]; for (const [k,v] of m) r.push(k+v); return r.join() })()`, "a1,b2"},
		{"destructure_var", `(function(){ var m=new Map([['a',1],['b',2]]); var s=''; for (var [k,v] of m) s+=k+v; return s+'|'+k+v })()`, "a1b2|b2"},
		{"let_capture", `(function(){ var m=new Map([[1,10],[2,20]]); var fs=[]; for (let e of m) fs.push(function(){ return e[0]+e[1] }); return fs.map(function(f){ return f() }).join() })()`, "11,22"},
		{"entry_shape", `(function(){ var m=new Map([[1,2]]); var out; for (var e of m) out=Array.isArray(e)+':'+e.length+':'+(Object.getPrototypeOf(e)===Array.prototype)+':'+Object.keys(e).join(); return out })()`, "true:2:true:0,1"},
		{"last_e_after_loop", `(function(){ var m=new Map([[1,'a'],[2,'b']]); for (var e of m) {} return e.join() })()`, "2,b"},
		{"set_new_during", `(function(){ var m=new Map([[1,0]]); var r=[]; for (var e of m){ r.push(e[0]); if (e[0]<6) m.set(e[0]+1,0) } return r.join()+'|'+m.size })()`, "1,2,3,4,5,6|6"},
		{"set_existing_during", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; for (var e of m){ r.push(e[1]); m.set(2,20) } return r.join() })()`, "1,20"},
		{"delete_unvisited", `(function(){ var m=new Map([['a',1],['b',2],['c',3]]); var r=[]; for (var e of m){ r.push(e[0]); if (e[0]==='a') m.delete('c') } return r.join()+'|'+m.size })()`, "a,b|2"},
		{"delete_current", `(function(){ var m=new Map([['a',1],['b',2],['c',3]]); var r=[]; for (var e of m){ r.push(e[0]); m.delete(e[0]) } return r.join()+'|'+m.size })()`, "a,b,c|0"},
		{"delete_visited", `(function(){ var m=new Map([['a',1],['b',2],['c',3]]); var r=[]; for (var e of m){ r.push(e[0]); if (e[0]==='b') m.delete('a') } return r.join()+'|'+m.size })()`, "a,b,c|2"},
		{"delete_then_readd", `(function(){ var m=new Map([['a',1],['b',2]]); var r=[]; var once=false; for (var e of m){ r.push(e[0]+e[1]); if (e[0]==='a' && !once){ once=true; m.delete('a'); m.set('a',9) } } return r.join() })()`, "a1,b2,a9"},
		{"delete_readd_unvisited", `(function(){ var m=new Map([['a',1],['b',2],['c',3]]); var r=[]; var once=false; for (var e of m){ r.push(e[0]+e[1]); if (!once){ once=true; m.delete('b'); m.set('b',7) } } return r.join() })()`, "a1,c3,b7"},
		{"clear_mid", `(function(){ var m=new Map([['a',1],['b',2],['c',3]]); var r=[]; for (var e of m){ r.push(e[0]); if (e[0]==='a'){ m.clear(); m.set('z',1) } } return r.join()+'|'+m.size })()`, "a,z|1"},
		{"clear_mid_empty", `(function(){ var m=new Map([['a',1],['b',2]]); var r=[]; for (var e of m){ r.push(e[0]); m.clear() } return r.join()+'|'+m.size })()`, "a|0"},
		{"grow_mid", `(function(){ var m=new Map([[0,0]]); var s=0, n=0; for (var e of m){ n++; s+=e[0]; if (e[0]<40) m.set(e[0]+1, 0) } return n+':'+s })()`, "41:820"},
		{"grow_mid_with_deletes", `(function(){ var m=new Map([[0,0],[1,1],[2,2],[3,3]]); var r=[]; for (var e of m){ r.push(e[0]); if (e[0]===1){ m.delete(0); m.delete(2); for (var i=10;i<20;i++) m.set(i,i) } } return r.join() })()`, "0,1,3,10,11,12,13,14,15,16,17,18,19"},
		{"grow_before_loop", `(function(){ var m=new Map(); for (var i=0;i<100;i++) m.set('k'+i,i); for (var i=0;i<100;i+=2) m.delete('k'+i); var s=0,n=0; for (var e of m){ s+=e[1]; n++ } return n+':'+s })()`, "50:2500"},
		{"keys", `(function(){ var m=new Map([['a',1],['b',2]]); var r=[]; for (var k of m.keys()) r.push(k); return r.join() })()`, "a,b"},
		{"values", `(function(){ var m=new Map([['a',1],['b',2]]); var r=[]; for (var v of m.values()) r.push(v); return r.join() })()`, "1,2"},
		{"entries", `(function(){ var m=new Map([['a',1],['b',2]]); var r=[]; for (var e of m.entries()) r.push(e.join('')); return r.join() })()`, "a1,b2"},
		{"values_set_mid", `(function(){ var m=new Map([[1,1]]); var r=[]; for (var v of m.values()){ r.push(v); if (v<4) m.set(v+1,v+1) } return r.join() })()`, "1,2,3,4"},
		{"patched_iterator", `(function(){ Map.prototype[Symbol.iterator]=function*(){ yield ['p',0] }; var m=new Map([[1,2]]); var r=[]; for (var e of m) r.push(e.join('')); return r.join() })()`, "p0"},
		{"patched_iterator_mid", `(function(){ var m=new Map([[1,2],[3,4]]); var r=[]; for (var k=0;k<2;k++){ for (var e of m){ r.push(e.join('')); Map.prototype[Symbol.iterator]=function*(){ yield ['p',0] } } } return r.join() })()`, "12,34,p0"},
		{"patched_iterator_accessor", `(function(){ var n=0; Object.defineProperty(Map.prototype, Symbol.iterator, {get:function(){ n++; return function*(){ yield ['g',1] } }, configurable:true}); var m=new Map([[1,2]]); var r=[]; for (var e of m) r.push(e.join('')); return r.join()+'|'+n })()`, "g1|1"},
		{"deleted_iterator", `(function(){ delete Map.prototype[Symbol.iterator]; var m=new Map([[1,2]]); try { for (var e of m); return 'no' } catch(x) { return x.constructor.name } })()`, "TypeError"},
		{"iterator_number", `(function(){ var m=new Map([[1,2]]); Map.prototype[Symbol.iterator]=5; try { for (var e of m); return 'no' } catch(x) { return x.constructor.name } })()`, "TypeError"},
		{"patched_entries_only", `(function(){ Map.prototype.entries=function(){ throw 'no' }; var m=new Map([[1,2]]); var r=[]; for (var e of m) r.push(e.join('')); return r.join() })()`, "12"},
		{"patched_next", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var n=0; mip.next=function(){ return n++<2 ? {value:'x'+n, done:false} : {done:true} }; var m=new Map([[1,2]]); var r=[]; for (var e of m) r.push(e); return r.join() })()`, "x1,x2"},
		{"patched_next_mid", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var m=new Map([[1,2],[3,4]]); var r=[]; for (var k=0;k<2;k++){ for (var e of m){ r.push(String(e)); mip.next=function(){ return {done:true} } } } return r.join('/') })()`, "1,2/3,4"},
		{"next_number", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); mip.next=5; var m=new Map([[1,2]]); try { for (var e of m); return 'no' } catch(x) { return x.constructor.name } })()`, "TypeError"},
		{"next_deleted", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); delete mip.next; var m=new Map([[1,2]]); try { for (var e of m); return 'no' } catch(x) { return x.constructor.name } })()`, "TypeError"},
		{"next_accessor", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var real=mip.next; var n=0; Object.defineProperty(mip,'next',{get:function(){ n++; return real }, configurable:true}); var m=new Map([[1,2],[3,4]]); var r=[]; for (var e of m) r.push(e.join('')); return r.join()+'|'+n })()`, "12,34|1"},
		{"own_iterator", `(function(){ var m=new Map([[1,2]]); m[Symbol.iterator]=function*(){ yield ['own',1] }; var r=[]; for (var e of m) r.push(e.join('')); return r.join() })()`, "own1"},
		{"own_other_prop", `(function(){ var m=new Map([[1,2]]); m.x=1; var r=[]; for (var e of m) r.push(e.join('')); return r.join() })()`, "12"},
		{"subclass", `(function(){ class M extends Map {} var m=new M([[1,2],[3,4]]); var r=[]; for (var e of m) r.push(e.join('')); return r.join() })()`, "12,34"},
		{"subclass_override", `(function(){ var m=new Map([[1,2]]); var P=Object.create(Map.prototype); P[Symbol.iterator]=function*(){ yield ["sub",1] }; Object.setPrototypeOf(m, P); var r=[]; for (var e of m) r.push(e.join("")); return r.join() })()`, "sub1"},
		{"subclass_reflect", `(function(){ function Sub(){} Sub.prototype=Object.create(Map.prototype); var m=new Map(); function z(){ m=Reflect.construct(Map, [[[1,2],[3,4]]], Sub) } z(); var r=[]; for (var e of m) r.push(e.join("")); return r.join()+"|"+(Object.getPrototypeOf(m)===Sub.prototype) })()`, "12,34|true"},
		{"reparented_proto", `(function(){ var m=new Map([[1,2]]); Object.setPrototypeOf(m, {[Symbol.iterator]: function*(){ yield 'plain' }}); var r=[]; for (var e of m) r.push(e); return r.join() })()`, "plain"},
		{"hint_but_array", `(function(){ var m=new Map(); function z(){ m=[7,8] } z(); var r=[]; for (var x of m) r.push(x); return r.join() })()`, "7,8"},
		{"hint_but_number", `(function(){ var m=new Map(); function z(){ m=5 } z(); try { for (var x of m); return 'no' } catch(e) { return e.constructor.name } })()`, "TypeError"},
		{"hint_but_set", `(function(){ var m=new Map(); function z(){ m=new Set([1,2]) } z(); var r=[]; for (var x of m) r.push(x); return r.join() })()`, "1,2"},
		{"break", `(function(){ var m=new Map([[1,1],[2,2],[3,3]]); var r=[]; for (var e of m){ if (e[0]===2) break; r.push(e[0]) } return r.join() })()`, "1"},
		{"continue", `(function(){ var m=new Map([[1,1],[2,2],[3,3]]); var r=[]; for (var e of m){ if (e[0]===2) continue; r.push(e[0]) } return r.join() })()`, "1,3"},
		{"return_inside", `(function(){ var m=new Map([[1,'a'],[2,'b']]); function f(){ for (var e of m){ if (e[0]===2) return e[1] } return 'none' } return f() })()`, "b"},
		{"throw_inside", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; try { for (var e of m){ r.push(e[0]); if (e[0]===2) throw 'T' } } catch(x) { r.push(x) } return r.join() })()`, "1,2,T"},
		{"labeled_continue", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; outer: for (var k=0;k<2;k++){ for (var e of m){ r.push(k+''+e[0]); continue outer } } return r.join() })()`, "01,11"},
		{"return_defined_before", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var log=[]; mip.return=function(){ log.push('ret'); return {} }; var m=new Map([[1,1],[2,2]]); for (var e of m){ if (e[0]===1) break } return log.join() })()`, "ret"},
		{"return_defined_mid_break", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var log=[]; var m=new Map([[1,1],[2,2],[3,3]]); for (var e of m){ if (e[0]===1){ mip.return=function(){ var n=this.next(); log.push('ret:'+(n.done?'done':n.value.join(''))); return {} } } if (e[0]===2) break } return log.join() })()`, "ret:33"},
		{"return_defined_mid_return", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var log=[]; var m=new Map([[1,1],[2,2],[3,3]]); function f(){ var mm=new Map([[1,1],[2,2],[3,3]]); for (var e of mm){ mip.return=function(){ log.push("ret:"+this.next().value[0]); return {} }; return e[0] } } var v=f(); return v+'|'+log.join() })()`, "1|ret:2"},
		{"return_defined_mid_throw", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var log=[]; var m=new Map([[1,1],[2,2],[3,3]]); try { for (var e of m){ mip.return=function(){ log.push('ret:'+this.next().value[0]); return {} }; throw 'T'+e[0] } } catch(x) { log.push(x) } return log.join() })()`, "ret:2,T1"},
		{"return_on_iterproto_mid", `(function(){ var log=[]; var m=new Map([[1,1],[2,2]]); for (var e of m){ Iterator.prototype.return=function(){ log.push('iret'); return {} }; break } return log.join() })()`, "iret"},
		{"return_on_objectproto_mid", `(function(){ var log=[]; var m=new Map([[1,1],[2,2]]); for (var e of m){ Object.prototype.return=function(){ log.push('oret'); return {} }; break } delete Object.prototype.return; return log.join() })()`, "oret"},
		{"return_mid_labeled", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var log=[]; var m=new Map([[1,1],[2,2]]); outer: for (var k=0;k<2;k++){ for (var e of m){ mip.return=function(){ log.push('r'+k); return {} }; continue outer } } return log.join() })()`, "r0,r1"},
		{"return_throws", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var m=new Map([[1,1],[2,2]]); try { for (var e of m){ mip.return=function(){ throw 'fromret' }; break } return 'no' } catch(x) { return x } })()`, "fromret"},
		{"return_nonobject", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var m=new Map([[1,1],[2,2]]); try { for (var e of m){ mip.return=function(){ return 5 }; break } return 'no' } catch(x) { return x.constructor.name } })()`, "TypeError"},
		{"reparent_mip_before", `(function(){ var mip=Object.getPrototypeOf(new Map().entries()); var log=[]; Object.setPrototypeOf(mip, {return: function(){ log.push('rp'); return {} }, [Symbol.iterator]: function(){ return this }}); var m=new Map([[1,1],[2,2]]); for (var e of m){ break } return log.join() })()`, "rp"},
		{"escape_distinct", `(function(){ var m=new Map([[1,'a'],[2,'b']]); var arr=[]; for (var e of m) arr.push(e); arr[0][0]=99; return (arr[0]!==arr[1])+':'+arr[0].join()+':'+arr[1].join()+':'+m.get(1)+':'+m.has(99) })()`, "true:99,a:2,b:a:false"},
		{"escape_repeat_loops", `(function(){ var m=new Map([[1,'a']]); var a, b; for (var e of m) a=e; for (var e of m) b=e; return (a!==b)+':'+a.join()+':'+b.join() })()`, "true:1,a:1,a"},
		{"mixed_keys", `(function(){ var o={}; var s=Symbol('s'); var m=new Map([[1,'n'],['1','s'],[o,'o'],[NaN,'nan'],[-0,'z'],[s,'sym'],[undefined,'u'],[null,'nl'],[true,'t'],[10n,'b']]); var r=[]; for (var e of m){ var k=e[0]; r.push((typeof k)+(k===o?'O':'')+(Object.is(k,-0)?'-0':'')+(k!==k?'NaN':'')+'='+e[1]) } return r.join() })()`, "number=n,string=s,objectO=o,numberNaN=nan,number=z,symbol=sym,undefined=u,object=nl,boolean=t,bigint=b"},
		{"mixed_values", `(function(){ var f=function(){ return 3 }; var m=new Map([['a',f],['b',{x:1}],['c',[1,2]],['d','str'],['e',undefined],['f',1.5]]); var r=[]; for (var e of m){ var v=e[1]; r.push(typeof v==='function'?v():(v&&v.x)||(Array.isArray(v)?v.length:v)) } return r.join() })()`, "3,1,2,str,,1.5"},
		{"gc_loop", `(function(){ var m=new Map(); for (var i=0;i<64;i++) m.set(i,'v'+i); var total=0; for (var k=0;k<400;k++){ for (var e of m){ var s=e[1]+':'+k; total+=s.length } } return total })()`, "168160"},
		{"gc_loop_escape", `(function(){ var m=new Map(); for (var i=0;i<32;i++) m.set(i,{i:i}); var keep=[]; var t=0; for (var k=0;k<300;k++){ for (var e of m){ if ((k+e[1].i)%97===0) keep.push(e); t+=e[1].i } } var ok=true; for (var j=0;j<keep.length;j++){ if (keep[j][1].i!==keep[j][0]) ok=false } return t+":"+keep.length+":"+ok })()`, "148800:97:true"},
		{"gc_loop_strings", `(function(){ var m=new Map(); for (var i=0;i<32;i++) m.set("k"+i,"v"+i); var keep=[]; var t=0; for (var k=0;k<300;k++){ for (var e of m){ var s=e[0]+e[1]; if (k%50===0) keep.push(e); t+=s.length } } return t+":"+keep.length+":"+keep[0][0]+keep[keep.length-1][1] })()`, "51600:192:k0v31"},
		{"nested_same_map", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; for (var a of m){ for (var b of m){ r.push(a[0]+''+b[0]) } } return r.join() })()`, "11,12,21,22"},
		{"reassign_source_mid", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; for (var e of m){ r.push(e[0]); m=new Map([[9,9]]) } return r.join() })()`, "1,2"},
		{"frozen_proto", `(function(){ Object.freeze(Map.prototype); var m=new Map([[1,2]]); var r=[]; for (var e of m) r.push(e.join('')); return r.join() })()`, "12"},
		{"generator_body", `(function(){ var m=new Map([[1,1],[2,2]]); function* g(){ for (var e of m) yield e[0] } var r=[]; for (var x of g()) r.push(x); return r.join() })()`, "1,2"},
		{"map_size_during", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; for (var e of m) r.push(m.size); return r.join() })()`, "2,2"},
		{"delete_all_then_add", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; var once=false; for (var e of m){ r.push(e[0]); if (!once){ once=true; m.delete(1); m.delete(2); m.set(3,3) } } return r.join() })()`, "1,3"},
		{"let_const_body", `(function(){ var m=new Map([[1,1],[2,2]]); var r=[]; for (const e of m){ const x=e[0]*2; let y=x+1; r.push(y) } return r.join() })()`, "3,5"},
		{"string_keys_sum", `(function(){ var m=new Map(); for (var i=0;i<10;i++) m.set('k'+i,i); var s=0; for (var k=0;k<50;k++){ for (const [key,v] of m) s+=v+key.length } return s })()`, "3250"},
	})
}
