package builtin

import "github.com/samyfodil/warp/js"

// Debug is node's debuglog(set) for Go: the logger of a NODE_DEBUG section. Go decides whether the
// section is on at the first ask, as debuglog's logger does at its first call, and a call site builds
// its arguments only when it is, so a section that is off costs a test.
type Debug struct {
	r      *js.Runtime
	set    string
	logger js.Value
	on     int8 // 0 not decided yet, 1 on, -1 off
}

type debugKey string

// Debuglog is the logger of the section set (named as node's lib names it, "stream"), one per Runtime.
func Debuglog(r *js.Runtime, set string) *Debug {
	if d, ok := r.Data(debugKey(set)).(*Debug); ok {
		return d
	}
	d := &Debug{r: r, set: set}
	r.SetData(debugKey(set), d)
	return d
}

// On reports whether the section is on. Before node reads NODE_DEBUG (pre-execution) nothing is
// decided, and the section counts as off.
func (d *Debug) On() bool {
	if d.on == 0 {
		d.decide()
	}
	return d.on > 0
}

func (d *Debug) decide() {
	m, err := Require(d.r, "internal/util/debuglog")
	if err != nil {
		return
	}
	f, err := m.Get("debuglog")
	if err != nil {
		return
	}
	set, err := d.r.ToValue(d.set)
	if err != nil {
		return
	}
	logger, err := f.Call(js.Value{}, set)
	if err != nil {
		return
	}
	enabled, err := logger.Get("enabled")
	if err != nil {
		return
	}
	if !enabled.ToBoolean() {
		d.on = -1
		return
	}
	d.logger, d.on = logger.Keep(), 1
}

// Log is debug(...args): a line "SET pid: message" on stderr, args formatted as util.format does.
func (d *Debug) Log(args ...js.Value) error {
	if !d.On() {
		return nil
	}
	_, err := d.logger.Call(js.Value{}, args...)
	return err
}
