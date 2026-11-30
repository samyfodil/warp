package runtime

import "testing"

// Array.prototype.push of several elements appends them in one go (pushDense) on a dense array with
// the pristine chain; every other receiver takes the [[Set]] loop. Each row is node's value.
func TestPushSeveralMatchesTheSpec(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"P1 grows past capacity", `(function(){ var a=[]; var r=[]; for(var i=0;i<6;i++) r.push(a.push(i,i+0.5,'s',{})); return r.join(',')+':'+a.length+':'+a[20]+','+a[21]+','+a[22]+','+typeof a[23] })()`, "4,8,12,16,20,24:24:5,5.5,s,object"},
		{"P2 doubles then others", `(function(){ var a=[1.5,2.5]; a.push(3.5,4); a.push(null,undefined); return a.join('|')+':'+a.length })()`, "1.5|2.5|3.5|4||:6"},
		{"P3 holey and spread", `(function(){ var a=[,1]; var b=[]; for(var i=0;i<40;i++) b.push(i); a.push(...b); return a.length+','+(0 in a)+','+a[41] })()`, "42,false,39"},
		{"P4 frozen and non-writable length", `(function(){ var r=[]; var f=Object.freeze([1]); try { f.push(2,3); r.push('no') } catch (e) { r.push(e instanceof TypeError) } var a=[1]; Object.defineProperty(a,'length',{writable:false}); try { a.push(2,3); r.push('no') } catch (e) { r.push(e instanceof TypeError, a.length, String(a[1])) } return r.join(',') })()`, "true,true,1,undefined"},
		{"P5 inherited index setter", `(function(){ var log=[]; Object.defineProperty(Array.prototype,'1',{set(v){ log.push(v) },configurable:true}); try { var a=[0]; a.push(7,8); return log.join(',')+':'+a.length+':'+a.hasOwnProperty(1)+','+a[2] } finally { delete Array.prototype[1] } })()`, "7:3:false,8"},
		{"P6 array-likes and subclasses", `(function(){ var o={length:1}; Array.prototype.push.call(o,'a','b'); class A extends Array {} var s=new A(); s.push(1,2,3); var p=Object.setPrototypeOf([],{}); Array.prototype.push.call(p,4,5); return o.length+o[2]+','+s.length+','+p.length+p[1] })()`, "3b,3,25"},
	})
}
