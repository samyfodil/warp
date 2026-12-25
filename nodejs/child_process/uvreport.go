package child_process

import "github.com/samyfodil/warp/nodejs/internal/jsonw"

// processHandle is a child's uv_process_t as a diagnostic report shows it: its pid, active until
// the child exits.
type processHandle struct {
	pid    int
	exited *bool
}

func (h processHandle) UVType() string { return "process" }

func (h processHandle) UVActive() bool { return !*h.exited }

func (h processHandle) UVReport(w *jsonw.Writer, _ bool) { w.Int("pid", int64(h.pid)) }
