package runtime

// allocCensusShapes are small allocation-heavy loops, one allocation kind each. Every allocation
// escapes (into `keep`), so scalar replacement cannot delete it. `keep` is read after the loop: a
// local nothing reads is write-only, its store is dead and no escape (compiler.sraSinkSet).
var allocCensusShapes = []struct{ name, src string }{
	{"obj_literal", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var o={x:i, y:i+1}; keep=o; s=s+o.x+o.y; } return keep ? s : -1; })()`},
	{"obj_literal_empty", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var o={}; o.x=i; keep=o; s=s+o.x; } return keep ? s : -1; })()`},
	{"arr_literal", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var a=[i, i+1, i+2]; keep=a; s=s+a[0]+a[2]; } return keep ? s : -1; })()`},
	{"arr_literal_empty", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var a=[]; keep=a; s=s+a.length; } return keep ? s : -1; })()`},
	{"new_array_n", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var a=new Array(8); a[0]=i; keep=a; s=s+a.length+a[0]; } return keep ? s : -1; })()`},
	{"new_array_0", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var a=new Array(); keep=a; s=s+a.length; } return keep ? s : -1; })()`},
	{"array_call_n", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var a=Array(8); keep=a; s=s+a.length; } return keep ? s : -1; })()`},
	{"new_object", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var o=new Object(); o.x=i; keep=o; s=s+o.x; } return keep ? s : -1; })()`},
	{"new_array8_fill", `(function(){ var s=0; for(var k=0;k<32;k=k+1){ var a=new Array(8); for(var i=0;i<8;i=i+1){ a[i]=i+1; } s=s+a[7]; } return s; })()`},
	{"new_user_ctor", `(function(){ function P(x){ this.x=x; this.y=x+1; } var keep; var s=0; for(var i=0;i<64;i=i+1){ var o=new P(i); keep=o; s=s+o.x+o.y; } return keep ? s : -1; })()`},
	{"new_class", `(function(){ class P { constructor(x){ this.x=x; } } var keep; var s=0; for(var i=0;i<64;i=i+1){ var o=new P(i); keep=o; s=s+o.x; } return keep ? s : -1; })()`},
	{"closure", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var f=function(){ return 1; }; keep=f; s=s+f(); } return keep ? s : -1; })()`},
	{"closure_capture", `(function(){ var keep; var s=0; for(let i=0;i<64;i=i+1){ var f=function(){ return i; }; keep=f; s=s+f(); } return keep ? s : -1; })()`},
	{"arrow_capture", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ let j=i; var f=()=>j; keep=f; s=s+f(); } return keep ? s : -1; })()`},
	{"arguments", `(function(){ function g(){ return arguments.length+arguments[0]; } var s=0; for(var i=0;i<64;i=i+1){ s=s+g(i,2); } return s; })()`},
	{"rest_param", `(function(){ function g(...r){ return r.length+r[0]; } var s=0; for(var i=0;i<64;i=i+1){ s=s+g(i,2); } return s; })()`},
	{"str_concat", `(function(){ var keep; var s=0; var t="ab"; for(var i=0;i<64;i=i+1){ var u=t+"cd"+t; keep=u; s=s+u.length; } return keep ? s : -1; })()`},
	{"str_concat_num", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var u="k"+i; keep=u; s=s+u.length; } return keep ? s : -1; })()`},
	{"obj_spread", `(function(){ var keep; var s=0; var b={p:1}; for(var i=0;i<64;i=i+1){ var o={...b, x:i}; keep=o; s=s+o.x; } return keep ? s : -1; })()`},
	{"obj_accessor", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var o={get x(){ return 1; }}; keep=o; s=s+o.x; } return keep ? s : -1; })()`},
	{"obj_computed", `(function(){ var keep; var s=0; var k="x"; for(var i=0;i<64;i=i+1){ var o={[k]:i}; keep=o; s=s+o.x; } return keep ? s : -1; })()`},
	{"obj_proto", `(function(){ var keep; var s=0; var p={q:1}; for(var i=0;i<64;i=i+1){ var o={__proto__:p, x:i}; keep=o; s=s+o.x+o.q; } return keep ? s : -1; })()`},
	{"obj_create", `(function(){ var keep; var s=0; var p={q:1}; for(var i=0;i<64;i=i+1){ var o=Object.create(p); keep=o; s=s+o.q; } return keep ? s : -1; })()`},
	{"obj_nested", `(function(){ var keep; var s=0; for(var i=0;i<64;i=i+1){ var o={a:{x:i}, b:[i]}; keep=o; s=s+o.a.x+o.b[0]; } return keep ? s : -1; })()`},
}
