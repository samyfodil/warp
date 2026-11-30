package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Validates the dense->dict sparse-array transition end to end.
func TestSparseArrayDictTransition(t *testing.T) {
	src := `
var STAGE='start';
try {
var a = [1,2,3];
a[5000] = 'x';
function eq(got, want, msg){ if(got!==want){ STAGE='FAIL_'+msg+'_got_'+got; throw 0; } }
STAGE='length'; eq(a.length, 5001, 'length');
STAGE='reads'; eq(a[0], 1, 'a0'); eq(a[2], 3, 'a2'); eq(a[5000], 'x', 'a5000'); eq(a[100], undefined, 'hole');
STAGE='in'; eq(4 in a, false, 'in-hole'); eq(5000 in a, true, 'in-present'); eq(0 in a, true, 'in-0');
STAGE='keys'; eq(Object.keys(a).join(','), '0,1,2,5000', 'keys');
STAGE='gopn'; eq(Object.getOwnPropertyNames(a).join(','), '0,1,2,5000,length', 'gopn');
STAGE='hasOwn'; eq(a.hasOwnProperty('5000'), true, 'hasOwn5000'); eq(a.hasOwnProperty('100'), false, 'hasOwn100');
STAGE='desc'; var d = Object.getOwnPropertyDescriptor(a, '5000'); eq(d.value, 'x', 'desc.value'); eq(d.writable, true, 'desc.w'); eq(d.enumerable, true, 'desc.e'); eq(d.configurable, true, 'desc.c');
STAGE='lendesc'; eq(Object.getOwnPropertyDescriptor(a,'length').value, 5001, 'lendesc');
STAGE='defd'; Object.defineProperty(a, '6000', {value:42, enumerable:false, writable:false, configurable:false}); eq(a[6000], 42, 'defd'); eq(a.length, 6001, 'len2');
STAGE='nonenum'; eq(a.propertyIsEnumerable('6000'), false, 'nonenum'); eq(Object.keys(a).indexOf('6000'), -1, 'nonenum-keys');
STAGE='accessor'; Object.defineProperty(a, '7000', {get:function(){return 99;}, configurable:true}); eq(a[7000], 99, 'accessor-get');
STAGE='del'; eq(delete a[5000], true, 'del'); eq(5000 in a, false, 'del-gone'); eq(a.length, 7001, 'len-after-del');
STAGE='del-nonconfig'; eq(delete a[6000], false, 'del-nonconfig');
STAGE='forEach'; var seen=[]; a.forEach(function(v,i){seen.push(i);}); eq(seen.join(','), '0,1,2,6000,7000', 'forEach');
STAGE='map'; var m=[10,20]; m[3000]=30; var mm=m.map(function(x){return x*2;}); eq(mm.length,3001,'maplen'); eq(2 in mm,false,'maphole'); eq(mm[3000],60,'mapval');
STAGE='concat'; var arr2=[7,8]; arr2[9000]='z'; eq(Array.isArray(arr2),true,'isarr'); var spread=[].concat(arr2); eq(spread.length,9001,'spread-len'); eq(spread[9000],'z','spread-val'); eq(spread[0],7,'spread0');
STAGE='json'; var j=[1]; j[5]=2; eq(JSON.stringify(j), '[1,null,null,null,null,2]', 'json-sparse-small');
STAGE='freeze'; var fz=[1]; fz[3000]=2; Object.freeze(fz); eq(Object.isFrozen(fz), true, 'frozen'); fz[3000]=9; eq(fz[3000],2,'frozen-noset');
STAGE='sort'; var s=[3,1]; s[4000]=2; s.sort(); eq(s[0],1,'sort0'); eq(s[1],2,'sort1'); eq(s[2],3,'sort2');
STAGE='forof'; var fo=[1,2]; fo[2500]=3; var got=[],cnt=0; for(var vv of fo){cnt++; if(vv!==undefined)got.push(vv);} eq(got.join(','),'1,2,3','forof-vals'); eq(cnt,2501,'forof-cnt');
STAGE='spread2'; var sp2=[...fo]; eq(sp2.length,2501,'spread2-len'); eq(sp2[2500],3,'spread2-val');
STAGE='indexOf'; eq(fo.indexOf(3),2500,'indexOf'); eq(fo.includes(3),true,'includes');
STAGE='filter'; var fl=fo.filter(function(x){return x>1;}); eq(fl.join(','),'2,3','filter');
STAGE='reduce'; eq(fo.reduce(function(a,b){return a+b;},0),6,'reduce');
STAGE='ALL-OK';
} catch(e) {}
STAGE;
`
	m := mem.New(4<<20, 1<<16)
	v := loadVM(t, m, src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !got.IsString() || m.ReadString(got.Ref()) != "ALL-OK" {
		t.Fatalf("result = %q, want ALL-OK", m.ReadString(got.Ref()))
	}
}
