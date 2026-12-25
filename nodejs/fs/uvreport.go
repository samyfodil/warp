package fs

import "github.com/samyfodil/warp/nodejs/internal/jsonw"

// A watcher's libuv handle as a diagnostic report shows it: the path it watches, null when it is
// not watching (uv_fs_event_getpath and uv_fs_poll_getpath fail then).

func (e *fsEvent) UVType() string { return "fs_event" }

func (e *fsEvent) UVActive() bool { return e.state == fsevWatching }

func (e *fsEvent) UVReport(w *jsonw.Writer, _ bool) { reportPath(w, e.UVActive(), e.path) }

func (p *statPoll) UVType() string { return "fs_poll" }

func (p *statPoll) UVActive() bool { return p.active && !p.closed }

func (p *statPoll) UVReport(w *jsonw.Writer, _ bool) { reportPath(w, p.UVActive(), p.path) }

func reportPath(w *jsonw.Writer, active bool, path string) {
	if active && path != "" {
		w.Str("filename", path)
	} else {
		w.Null("filename")
	}
}
