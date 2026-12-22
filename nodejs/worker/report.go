package worker

import (
	"slices"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/process"
)

// The workers' part of a diagnostic report (node's GetNodeReport over ForEachWorker): each running
// worker writes its sub-report on its own thread, interrupting its JS if it runs any.

func init() { process.WorkerReports = workerReports }

type subWorkersKey struct{}

// subWorkers are the workers a thread started and has not joined (node's sub_worker_contexts_), in
// start order. Only the thread's loop goroutine touches them.
type subWorkers struct{ threads []*thread }

func subWorkersOf(r *js.Runtime) *subWorkers {
	if s, ok := r.Data(subWorkersKey{}).(*subWorkers); ok {
		return s
	}
	s := &subWorkers{}
	r.SetData(subWorkersKey{}, s)
	return s
}

func (s *subWorkers) remove(t *thread) {
	if i := slices.Index(s.threads, t); i >= 0 {
		s.threads = slices.Delete(s.threads, i, i+1)
	}
}

// workerReports are the sub-reports of r's running workers, for the report trigger r writes, in the
// order they are done: each worker whose environment runs makes its own (Worker::RequestInterrupt), and
// r waits for them; one that ends first gives none.
func workerReports(r *js.Runtime, trigger string) []string {
	s, ok := r.Data(subWorkersKey{}).(*subWorkers)
	if !ok || len(s.threads) == 0 {
		return nil
	}
	type result struct {
		report string
		ok     bool
	}
	results := make(chan result, len(s.threads))
	finished := make(chan struct{})
	defer close(finished)
	n := 0
	for _, t := range s.threads {
		var once sync.Once
		deliver := func(report string, ok bool) { once.Do(func() { results <- result{report, ok} }) }
		t.mu.Lock()
		requested := t.child != nil && t.child.RequestInterrupt(func(w *js.Runtime) { deliver(process.SubReport(w, trigger), true) })
		t.mu.Unlock()
		if !requested {
			continue
		}
		n++
		go func(done <-chan struct{}) {
			select {
			case <-done:
				deliver("", false)
			case <-finished:
			}
		}(t.done)
	}
	var reports []string
	for ; n > 0; n-- {
		if res := <-results; res.ok {
			reports = append(reports, res.report)
		}
	}
	return reports
}
