package runtime

import (
	"io"

	"github.com/samyfodil/warp/hostos"
)

// A Windows program's descriptors are the C runtime's: _wopen's handle (hostos.OpenCRT), and the
// state _read and _write keep with it, which the runtime keeps on pyFD: the translation mode,
// _O_APPEND, a Ctrl+Z read in text mode ending the file until a seek (FEOFLAG), and the byte a
// text-mode read of a pipe looked ahead at.

const crtCtrlZ = 0x1A

// crtOpen is _wopen: oflag the C runtime's flags, the default translation mode its _fmode
// (_O_TEXT), and a text file opened for reading and writing losing a last Ctrl+Z.
func (r *Runtime) crtOpen(name string, oflag, pmode int) (*pyFD, error) {
	f, err := hostos.OpenCRT(r.hostOS().FS, name, oflag, pmode)
	if err != nil {
		return nil, err
	}
	one := 1
	d := &pyFD{f: f, std: -1, refs: &one, inheritable: oflag&hostos.CRTNoinherit == 0, crtAppend: oflag&crtOAppend != 0}
	switch {
	case oflag&crtOBinary != 0:
	case oflag&crtOU8Text != 0:
		d.crtMode = crtOU8Text
	case oflag&crtOU16Text != 0:
		d.crtMode = crtOU16Text
	case oflag&crtOWText != 0:
		d.crtMode = crtOWText
	default:
		d.crtMode = crtOText
	}
	if d.crtMode == crtOText && oflag&3 == hostos.CRTRdwr {
		if err := crtDropCtrlZ(f); err != nil {
			f.Close()
			return nil, err
		}
	}
	return d, nil
}

// crtDropCtrlZ is truncate_ctrl_z_if_present: a file ending in Ctrl+Z loses it, and is read from
// its start.
func crtDropCtrlZ(f hostos.File) error {
	last, err := f.Seek(-1, io.SeekEnd)
	if err != nil {
		// An empty file, or one that cannot seek.
		return nil
	}
	var c [1]byte
	if n, _ := f.Read(c[:]); n == 1 && c[0] == crtCtrlZ {
		if err := f.Truncate(last); err != nil {
			return err
		}
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}

// fdSeek is lseek of d, which clears the Ctrl+Z end of file of a Windows descriptor.
func (r *Runtime) fdSeek(d *pyFD, off int64, whence int) (int64, error) {
	n, err := d.f.Seek(off, whence)
	if err == nil {
		d.crtEOF = false
	}
	return n, err
}

// fdRead is one read(2) of d into buf; on a descriptor with the C runtime's state, _read (crtRead).
func (r *Runtime) fdRead(d *pyFD, src io.Reader, buf []byte) (int, error) {
	read := func(p []byte) (int, error) {
		return r.fdIO(d, false, func(int) (int, error) { return src.Read(p) })
	}
	if d.crtMode == 0 && !d.crtEOF && d.crtLook == 0 {
		return read(buf)
	}
	return r.crtRead(d, src, buf, read)
}

// crtRead is _read: nothing after a Ctrl+Z read in text mode; a pipe's looked-ahead byte first;
// then in text mode CR LF made LF, a Ctrl+Z ending the data (a console's kept), and a CR ending
// what was read decided by the byte after it: LF makes it LF, another is put back (sought back
// to in a file, kept for the next read of a pipe or device).
func (r *Runtime) crtRead(d *pyFD, src io.Reader, buf []byte, read func([]byte) (int, error)) (int, error) {
	if len(buf) == 0 || d.crtEOF {
		return 0, nil
	}
	pos := 0
	if d.crtLook != 0 {
		buf[0] = byte(d.crtLook - 1)
		d.crtLook = 0
		pos = 1
	}
	k, err := read(buf[pos:])
	if err != nil && k == 0 {
		// ReadFile's failure ends _read with nothing, the looked-ahead byte lost: 0 for a broken
		// pipe (the end of its data), else the error.
		if err == io.EOF {
			return 0, nil
		}
		return 0, err
	}
	k += pos
	if d.crtMode != crtOText {
		return k, nil
	}
	b := buf[:k]
	i, j := 0, 0
	for i < k {
		c := b[i]
		if c == crtCtrlZ {
			if r.crtIsDevice(d) {
				b[j] = c
				j++
			} else {
				d.crtEOF = true
			}
			break
		}
		if c != '\r' {
			b[j] = c
			i, j = i+1, j+1
			continue
		}
		if i+1 < k {
			if b[i+1] == '\n' {
				b[j] = '\n'
				i += 2
			} else {
				b[j] = c
				i++
			}
			j++
			continue
		}
		i++
		var peek [1]byte
		if n, _ := src.Read(peek[:]); n == 0 {
			b[j] = '\r'
			j++
			continue
		}
		switch {
		case !d.canSeek():
			if peek[0] == '\n' {
				b[j] = '\n'
			} else {
				b[j] = '\r'
				d.crtLook = int(peek[0]) + 1
			}
			j++
		case j == 0 && peek[0] == '\n':
			b[j] = '\n'
			j++
		default:
			d.f.Seek(-1, io.SeekCurrent)
			if peek[0] != '\n' {
				b[j] = '\r'
				j++
			}
		}
	}
	return j, nil
}

// canSeek is whether d's file can seek: a pipe, a device or a program stream cannot.
func (d *pyFD) canSeek() bool {
	if d.f == nil {
		return false
	}
	_, err := d.f.Seek(0, io.SeekCurrent)
	return err == nil
}

// crtIsDevice is whether d's handle is a character device (FILE_TYPE_CHAR): a console.
func (r *Runtime) crtIsDevice(d *pyFD) bool {
	h, ok := r.fdHandle(d)
	if !ok {
		return false
	}
	wh, ok := hostCap[hostos.WinHandles](r)
	if !ok {
		return false
	}
	t, err := wh.FileType(h)
	return err == nil && t == 2
}

// fdWriteWith is write(2) of data to d by write; on a descriptor with the C runtime's state, _write
// (crtWrite).
func (r *Runtime) fdWriteWith(d *pyFD, data []byte, write func([]byte) (int, error)) (int, error) {
	if d.crtMode == 0 && !d.crtAppend {
		return r.writeAll(d, data, write)
	}
	return r.crtWrite(d, data, write)
}

// crtWrite is _write: at the end of the file for _O_APPEND, each LF as CR LF in text mode, giving
// the count of data's bytes written; nothing written is ENOSPC.
func (r *Runtime) crtWrite(d *pyFD, data []byte, write func([]byte) (int, error)) (int, error) {
	if d.crtAppend && d.f != nil {
		r.fdSeek(d, 0, io.SeekEnd)
	}
	if d.crtMode != crtOText || len(data) == 0 {
		return r.writeAll(d, data, write)
	}
	out := make([]byte, 0, len(data)+len(data)/8)
	for _, c := range data {
		if c == '\n' {
			out = append(out, '\r')
		}
		out = append(out, c)
	}
	k, err := r.writeAll(d, out, write)
	if err != nil {
		return 0, err
	}
	if k == 0 {
		if data[0] == crtCtrlZ && r.crtIsDevice(d) {
			return 0, nil
		}
		return 0, r.crtErrno("ENOSPC")
	}
	n, t := 0, 0
	for n < len(data) {
		w := 1
		if data[n] == '\n' {
			w = 2
		}
		if t+w > k {
			break
		}
		t += w
		n++
	}
	return n, nil
}
