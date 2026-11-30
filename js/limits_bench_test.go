package js

import (
	"testing"
	"time"
)

// What an outermost call's limits cost: a host Call, RunJobs with nothing queued, RunJobs draining
// one reaction, and Await on a settled promise, each without limits and under WithTimeout.
func BenchmarkLimits(b *testing.B) {
	for _, lim := range []struct {
		name string
		opts []Option
	}{{"none", nil}, {"timeout", []Option{WithTimeout(time.Minute)}}} {
		r, err := New(append(lim.opts, WithManualJobs())...)
		if err != nil {
			b.Fatal(err)
		}
		noop, _ := r.RunString(`(function () {})`)
		queue, _ := r.RunString(`(function () { Promise.resolve().then(() => {}) })`)
		settled, _ := r.RunString(`Promise.resolve(1)`)
		b.Run("Call/"+lim.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.Call(noop, Value{}); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("RunJobsEmpty/"+lim.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := r.RunJobs(); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("RunJobsOne/"+lim.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.Call(queue, Value{}); err != nil {
					b.Fatal(err)
				}
				if err := r.RunJobs(); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("AwaitSettled/"+lim.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := r.Await(settled, time.Time{}); err != nil {
					b.Fatal(err)
				}
			}
		})
		r.Close()
	}
}
