package runtime

import "testing"

// TestUpdateDiscardInPlace pins the cases where compileExprDiscard rewrites `i++` into a single
// in-place OpInc, and the cases where it must not.
func TestUpdateDiscardInPlace(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      float64
	}{
		{"for_update_postfix", `(function(){var s=0;for(var i=0;i<5;i++){s=s+i;}return s})()`, 10},
		{"for_update_prefix", `(function(){var s=0;for(var i=0;i<5;++i){s=s+i;}return s})()`, 10},
		{"for_update_dec", `(function(){var s=0;for(var i=5;i>0;i--){s=s+i;}return s})()`, 15},
		{"stmt_postfix", `(function(){var i=0;i++;i++;return i})()`, 2},
		{"result_read", `(function(){var i=1;var j=i++;return j*10+i})()`, 12},
		{"result_read_in_update", `(function(){var s=0;for(var i=0;i<5;s=s+i++){}return s})()`, 10},
		{"boxed", `(function(){var i=0;var f=function(){return i};for(;i<5;i++){}return i*10+f()})()`, 55},
		{"let_periter", `(function(){var fs=[];for(let i=0;i<3;i++){fs[i]=function(){return i}}
			return fs[0]()*100+fs[1]()*10+fs[2]()})()`, 12},
		{"let_head", `(function(){var s=0;for(let i=0;i<5;i++){s=s+i}return s})()`, 10},
		{"string_operand", `(function(){var i="3";i++;return i})()`, 4},
		{"bool_operand", `(function(){var b=true;b++;return b})()`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runSrc(t, tc.src), tc.want)
		})
	}

	// A const binding must still throw on the write, after the read has been coerced.
	// (runSrc has no builtins installed, so the catch just counts the throw.)
	t.Run("const_throws", func(t *testing.T) {
		src := `(function(){try{const c=1;for(;;c++){}}catch(e){return 1}return 0})()`
		wantNumber(t, src, runSrc(t, src), 1)
	})

	// The proof only covers the head's OWN bindings: an update touching an enclosing-block lexical
	// that is still in its dead zone must keep throwing.
	t.Run("outer_lexical_tdz", func(t *testing.T) {
		src := `(function(){try{for(var j=0;j<1;x++){}}catch(e){return 1}let x=1;return 0})()`
		wantNumber(t, src, runSrc(t, src), 1)
	})

	// A bare `i++` statement IS the completion value of a script, so that site keeps the old value.
	t.Run("completion_value", func(t *testing.T) {
		wantNumber(t, "var i=7; i++;", runSrc(t, "var i=7; i++;"), 7)
	})
}
