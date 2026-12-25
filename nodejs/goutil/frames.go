package goutil

import "github.com/samyfodil/warp/js"

// Frames are the frames of the functions of one of node's lib files, which a port of the file runs
// its Go in so that errors and stacks show node's.
type Frames struct {
	r      *js.Runtime
	script string
	sites  map[uint32]js.FrameSite
	slots  [512]siteSlot
}

// A siteSlot is a slot of the cache in front of sites, by the site's key (k+1, 0 when empty).
type siteSlot struct {
	k    uint32
	site js.FrameSite
}

// cached is the site of key k when it has been made, its slot filled.
func (f *Frames) cached(k uint32) (js.FrameSite, bool) {
	slot := &f.slots[(k*2654435761)>>23]
	if slot.k == k+1 {
		return slot.site, true
	}
	s, ok := f.sites[k]
	if ok {
		*slot = siteSlot{k: k + 1, site: s}
	}
	return s, ok
}

// NewFrames returns the frames of the lib file script ("node:tls").
func NewFrames(r *js.Runtime, script string) *Frames {
	return &Frames{r: r, script: script, sites: map[uint32]js.FrameSite{}}
}

// Site is the frame of the function name at line:col.
func (f *Frames) Site(name string, line, col int) js.FrameSite {
	k := uint32(line)<<12 | uint32(col)
	s, ok := f.cached(k)
	if !ok {
		s = f.r.FrameSite(name, f.script, line, col)
		f.sites[k] = s
	}
	return s
}

// In runs fn in the frame of the function name, which a plain call made, at line:col.
func (f *Frames) In(name string, line, col int, fn func() error) error {
	return f.r.InFrame(f.Site(name, line, col), js.Value{}, fn)
}

// Method runs fn in the frame of callee, the function name called on this, at line:col.
func (f *Frames) Method(name string, line, col int, this, callee js.Value, fn func() error) error {
	return f.r.InFrameOf(f.Site(name, line, col), this, callee, fn)
}

// At moves the running frame, name's, to line:col.
func (f *Frames) At(name string, line, col int) { f.r.MoveFrame(f.Site(name, line, col)) }

// ConstructSite is the frame of the class name's constructor, which new called, at line:col.
func (f *Frames) ConstructSite(name string, line, col int) js.FrameSite {
	k := 1<<31 | uint32(line)<<12 | uint32(col)
	s, ok := f.cached(k)
	if !ok {
		s = f.r.ConstructFrameSite(name, f.script, line, col)
		f.sites[k] = s
	}
	return s
}

// Construct runs fn in the frame of the class name's constructor making this, at line:col.
func (f *Frames) Construct(name string, line, col int, this js.Value, fn func() error) error {
	return f.r.InFrame(f.ConstructSite(name, line, col), this, fn)
}

// ConstructAt moves the running constructor's frame, name's, to line:col.
func (f *Frames) ConstructAt(name string, line, col int) {
	f.r.MoveFrame(f.ConstructSite(name, line, col))
}
