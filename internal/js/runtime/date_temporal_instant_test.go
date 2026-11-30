package runtime

import "testing"

// TestDateToTemporalInstant covers Date.prototype.toTemporalInstant. [[DateValue]] counts MILLIseconds, so
// the conversion is ×10^6, and step 4's NumberToBigInt is where an Invalid Date fails: NaN is not an
// integral Number, making it a RangeError rather than an Instant holding NaN.
func TestDateToTemporalInstant(t *testing.T) {
	t.Run("epoch nanoseconds", func(t *testing.T) {
		got := runWithBuiltins(t, `var out = [
				new Date(0).toTemporalInstant().epochNanoseconds,
				new Date(123456789).toTemporalInstant().epochNanoseconds,
				new Date(-123456789).toTemporalInstant().epochNanoseconds,
				new Date(-8.64e15).toTemporalInstant().epochNanoseconds,
				new Date(8.64e15).toTemporalInstant().epochNanoseconds,
			].join("|");`, "out")
		want := "0|123456789000000|-123456789000000|-8640000000000000000000|8640000000000000000000"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("descriptor", func(t *testing.T) {
		got := runWithBuiltins(t, `var d = Object.getOwnPropertyDescriptor(Date.prototype, "toTemporalInstant");
			var f = Date.prototype.toTemporalInstant;
			var ctor = "no"; try { new f(); ctor = "yes"; } catch (e) { ctor = e.constructor.name; }`,
			`[typeof f, f.name, f.length, d.writable, d.enumerable, d.configurable, ctor].join("|")`)
		if want := "function|toTemporalInstant|0|true|false|true|TypeError"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("invalid date is a RangeError, a non-Date a TypeError", func(t *testing.T) {
		got := runWithBuiltins(t, `var f = Date.prototype.toTemporalInstant;
			function name(recv) { try { f.call(recv); return "none"; } catch (e) { return e.constructor.name; } }
			var out = [name(new Date(NaN)), name({}), name([]), name(function(){}), name(Date.prototype), name(0)].join("|");`,
			"out")
		if want := "RangeError|TypeError|TypeError|TypeError|TypeError|TypeError"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}
