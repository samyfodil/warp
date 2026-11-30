package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestZZIntlFormatRangeToPartsRegress(t *testing.T) {
	// Every option set the failing test262 case exercises, both the same-date and the
	// 1ms-apart forms, since the divergence was `type_error` and the first block passes.
	const src = `(function(){
		var d1 = new Date(2019, 7, 10, 1, 2, 3, 234);
		var d2 = new Date(2019, 7, 10, 1, 2, 3, 235);
		var opts = [
			{ year: "numeric", month: "short", day: "numeric" },
			{ minute: "numeric", second: "numeric" },
			{ month: "short", day: "numeric", minute: "numeric" },
			{ dateStyle: "long", timeStyle: "short" }
		];
		var out = "";
		for (var k = 0; k < opts.length; k++) {
			var dtf = new Intl.DateTimeFormat("en", opts[k]);
			var pairs = [[d1, d1], [d1, d2]];
			for (var j = 0; j < pairs.length; j++) {
				var a = dtf.formatRangeToParts(pairs[j][0], pairs[j][1]);
				var b = dtf.formatToParts(d1);
				if (a.length !== b.length) return "len@" + k + "," + j + ": " + a.length + " vs " + b.length;
				for (var i = 0; i < a.length; i++) {
					if (a[i].type !== b[i].type) return "type@" + k + "," + j + "," + i;
					if (a[i].value !== b[i].value) return "value@" + k + "," + j + "," + i;
					if (a[i].source !== "shared") return "source@" + k + "," + j + "," + i + ":" + a[i].source;
				}
				out += a.length + ",";
			}
		}
		return "ok:" + out;
	})()`
	prog := compileProgram(t, src)
	v := New(mem.New(1<<24, 1<<16))
	if err := v.LoadProgram(prog); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !got.IsString() {
		t.Fatalf("kind=%d payload=%#x — expected a string", got.Kind, got.Payload)
	}
	t.Logf("-> %q", v.mem.ReadString(got.Ref()))
}
