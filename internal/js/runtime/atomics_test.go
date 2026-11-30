package runtime

// Atomics conformance: the read-modify-write ops over integer typed arrays (int + bigint kinds),
// the return-old-value contract, isLockFree, the wait/notify degenerate single-agent behavior, and
// validation errors. runClass drives parse→compile→run with builtins installed.

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestAtomics(t *testing.T) {
	cases := []struct{ name, src string }{
		{"load/store", `var a=new Int32Array(new SharedArrayBuffer(8)); Atomics.store(a,1,7); Atomics.load(a,1)===7`},
		{"store returns converted not wrapped", `var a=new Int8Array(1); Atomics.store(a,0,256)===256 && a[0]===0`},
		{"add returns old", `var a=new Int32Array(2); a[0]=5; Atomics.add(a,0,3)===5 && a[0]===8`},
		{"sub returns old", `var a=new Int32Array(1); a[0]=10; Atomics.sub(a,0,4)===10 && a[0]===6`},
		{"and", `var a=new Uint8Array(1); a[0]=0xF0; Atomics.and(a,0,0x3C)===0xF0 && a[0]===0x30`},
		{"or", `var a=new Uint8Array(1); a[0]=0xF0; Atomics.or(a,0,0x0F)===0xF0 && a[0]===0xFF`},
		{"xor", `var a=new Uint8Array(1); a[0]=0xFF; Atomics.xor(a,0,0x0F)===0xFF && a[0]===0xF0`},
		{"exchange", `var a=new Int16Array(1); a[0]=42; Atomics.exchange(a,0,99)===42 && a[0]===99`},
		{"compareExchange match", `var a=new Int32Array(1); a[0]=5; Atomics.compareExchange(a,0,5,9)===5 && a[0]===9`},
		{"compareExchange no match", `var a=new Int32Array(1); a[0]=5; Atomics.compareExchange(a,0,4,9)===5 && a[0]===5`},

		{"add wraps uint8", `var a=new Uint8Array(1); a[0]=255; Atomics.add(a,0,1)===255 && a[0]===0`},
		{"add signed wrap", `var a=new Int8Array(1); a[0]=127; Atomics.add(a,0,1)===127 && a[0]===-128`},
		{"store huge wraps", `var a=new Uint32Array(1); Atomics.store(a,0,0x100000000); a[0]===0`},

		{"bigint add", `var a=new BigInt64Array(1); a[0]=5n; Atomics.add(a,0,3n)===5n && a[0]===8n`},
		{"bigint compareExchange", `var a=new BigUint64Array(1); a[0]=7n; Atomics.compareExchange(a,0,7n,9n)===7n && a[0]===9n`},
		{"bigint and", `var a=new BigInt64Array(1); a[0]=-1n; Atomics.and(a,0,0xFFn)===-1n && a[0]===255n`},
		{"bigint rejects number", `var a=new BigInt64Array(1); var t=false; try{Atomics.add(a,0,1)}catch(e){t=e instanceof TypeError} t`},

		{"isLockFree", `Atomics.isLockFree(1)===true && Atomics.isLockFree(4)===true && Atomics.isLockFree(8)===true && Atomics.isLockFree(3)===false`},

		{"non-integer array throws", `var t=false; try{Atomics.add(new Float64Array(1),0,1)}catch(e){t=e instanceof TypeError} t`},
		{"clamped array throws", `var t=false; try{Atomics.add(new Uint8ClampedArray(1),0,1)}catch(e){t=e instanceof TypeError} t`},
		{"non-typedarray throws", `var t=false; try{Atomics.load([],0)}catch(e){t=e instanceof TypeError} t`},
		{"index out of range throws", `var t=false; try{Atomics.load(new Int32Array(2),5)}catch(e){t=e instanceof RangeError} t`},
		{"works on non-shared buffer", `var a=new Int32Array(new ArrayBuffer(8)); Atomics.add(a,0,1)===0 && a[0]===1`},

		// wait / notify with no other agent: the sole agent still joins the WaiterList and still runs a
		// real suspend, so the only outcomes it can reach on its own are "not-equal" and "timed-out".
		{"wait not-equal", `var a=new Int32Array(new SharedArrayBuffer(4)); Atomics.wait(a,0,9)==="not-equal"`},
		{"wait timed-out", `var a=new Int32Array(new SharedArrayBuffer(4)); Atomics.wait(a,0,0,0)==="timed-out"`},
		{"wait non-shared throws", `var t=false; try{Atomics.wait(new Int32Array(4),0,0)}catch(e){t=e instanceof TypeError} t`},
		{"wait non-int32 throws", `var t=false; try{Atomics.wait(new Int8Array(new SharedArrayBuffer(4)),0,0)}catch(e){t=e instanceof TypeError} t`},
		{"notify with no waiters returns 0", `Atomics.notify(new Int32Array(new SharedArrayBuffer(4)),0,1)===0`},
		{"notify non-shared returns 0", `Atomics.notify(new Int32Array(4),0)===0`},

		// waitAsync: the would-block case is settled by this agent's own notify (NotifyWaiter resolves its own waiter synchronously), else Run would wait forever.
		{"waitAsync not-equal", `var r=Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)),0,9); r.async===false && r.value==="not-equal"`},
		{"waitAsync timed-out", `var r=Atomics.waitAsync(new Int32Array(new SharedArrayBuffer(4)),0,0,0); r.async===false && r.value==="timed-out"`},
		{"waitAsync would-block promise", `var a=new Int32Array(new SharedArrayBuffer(4)); var r=Atomics.waitAsync(a,0,0); var n=Atomics.notify(a,0); r.async===true && r.value instanceof Promise && n===1`},

		{"toStringTag", `Object.prototype.toString.call(Atomics)==='[object Atomics]'`},
		{"method lengths", `Atomics.add.length===3 && Atomics.load.length===2 && Atomics.compareExchange.length===4`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runClass(t, c.src); got != value.True {
				t.Errorf("%s: %q => %v, want true", c.name, c.src, got)
			}
		})
	}
}
