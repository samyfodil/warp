package webstreams_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// A stream, its reader, writer and controllers keep their state in private slots: none of them
// carries Go data, so a stream costs no Go allocation and no host data table entry.
func TestStreamsCarryNoHostData(t *testing.T) {
	setup := func(r *js.Runtime) error {
		f, err := r.NewFunction("hasHostData", func(call js.FunctionCall) (js.Value, error) {
			_, ok := r.HostData(call.Argument(0))
			return r.ToValue(ok)
		})
		if err != nil {
			return err
		}
		return r.Set("hasHostData", f)
	}
	const want = "rs false\nreader false\nbs false\nbc false\nbreader false\nrc false\nws false\nwriter false\nwc false\nts false\ntc false\nreadable false\nwritable false\na\n1 true\n1,2 3 0\n"
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := nodetest.Run(t, "testdata/slots.js", setup, tier.Opts...); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// Releasing a reader whose closed promise nothing has asked for makes no error: it is made when the
// promise is first asked for, or at once when something already holds it.
func TestReleaseMakesNoErrorUntilAsked(t *testing.T) {
	setup := func(r *js.Runtime) error {
		f, err := r.NewFunction("errorsMade", func(js.FunctionCall) (js.Value, error) {
			n, err := webstreams.ErrorsMade(r)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(n)
		})
		if err != nil {
			return err
		}
		return r.Set("errorsMade", f)
	}
	const want = "released 0\nasked 1\nreaction attached 2\nwriter released 2\nready asked 3\nclosed asked 3 true\n"
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			if got := nodetest.Run(t, "testdata/lazyrelease.js", setup, tier.Opts...); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// Pending pipes are collected once nothing references them: 40000 made with the microtask queue
// drained between them would need some 700 MiB kept, and 3000 made in one synchronous loop, all held
// by their start reactions until it ends, need about 50; the run fits 96 MiB.
func TestPendingPipesCollect(t *testing.T) {
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			opts := append([]js.Option{js.WithMemoryLimit(96 << 20)}, tier.Opts...)
			if got := nodetest.Run(t, "testdata/pending_pipes.js", nil, opts...); got != "sync 3000\ndrained 40000\n" {
				t.Fatalf("got %q", got)
			}
		})
	}
}
