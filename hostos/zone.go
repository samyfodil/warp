package hostos

import (
	"encoding/binary"
	"io"
	"strconv"
	"strings"
	"time"
)

// Zoner is a host whose system knows zones beyond the TZif files on its file system: the local
// zone where no /etc/localtime names it, and zones by name (Windows, through Go's zone data).
type Zoner interface {
	LocalZone() (*time.Location, error)
	LoadZone(name string) (*time.Location, error)
}

// tzVar is TZ in h's environment, false when unset.
func (h *Host) tzVar() (string, bool) {
	tz, set := "", false
	for _, kv := range h.Env.Environ() {
		if v, ok := strings.CutPrefix(kv, "TZ="); ok {
			tz, set = v, true
		}
	}
	return tz, set
}

// LocalZoneID is the IANA identifier of h's local zone where one is known: TZ's own name, or the
// zone /etc/localtime links to in a zoneinfo tree ("…/zoneinfo/America/Chicago" is
// "America/Chicago"); "" when neither names one (a copied /etc/localtime carries none).
func (h *Host) LocalZoneID() string {
	if tz, set := h.tzVar(); set {
		return strings.TrimPrefix(tz, ":")
	}
	sl, ok := h.FS.(Symlinker)
	if !ok {
		return ""
	}
	target, err := sl.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	if i := strings.Index(target, "zoneinfo/"); i >= 0 {
		return target[i+len("zoneinfo/"):]
	}
	return ""
}

// LocalZone is the local zone of a program on h: the one TZ names in h's environment, read as
// glibc's tzset does (TZ="" is UTC, a leading ':' is dropped, a zone file, absolute or under the
// zoneinfo directories, wins over a POSIX rule string); without TZ, /etc/localtime on h's file
// system, else the zone h's system names (Zoner), else UTC. Both engines take their local time
// from it (docs/57).
func (h *Host) LocalZone() *time.Location {
	tz, set := h.tzVar()
	if !set {
		if loc, ok := h.zoneFile("Local", "/etc/localtime"); ok {
			return loc
		}
		if z, ok := h.Proc.(Zoner); ok {
			if loc, err := z.LocalZone(); err == nil {
				return loc
			}
		}
		return time.UTC
	}
	tz = strings.TrimPrefix(tz, ":")
	if tz == "" {
		return time.FixedZone("Universal", 0)
	}
	if strings.HasPrefix(tz, "/") {
		if loc, ok := h.zoneFile(tz, tz); ok {
			return loc
		}
	} else if !strings.Contains(tz, "..") {
		for _, dir := range []string{"/usr/share/zoneinfo/", "/usr/lib/zoneinfo/", "/usr/share/lib/zoneinfo/"} {
			if loc, ok := h.zoneFile(tz, dir+tz); ok {
				return loc
			}
		}
		if z, ok := h.Proc.(Zoner); ok {
			if loc, err := z.LoadZone(tz); err == nil {
				return loc
			}
		}
	}
	return posixZone(tz)
}

// zoneFile is the TZif file at path, read through the host's file system.
func (h *Host) zoneFile(name, path string) (*time.Location, bool) {
	f, err := h.FS.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil || !strings.HasPrefix(string(data), "TZif") {
		return nil, false
	}
	loc, err := time.LoadLocationFromTZData(name, data)
	return loc, err == nil
}

// posixZone is the zone a POSIX TZ rule string describes ("EST+05EDT,M3.2.0,M11.1.0"): a TZif
// with no transitions whose footer is the rule, which Go applies at every instant. Its first zone
// is the rule's standard time; a rule without an offset is UTC under its name, as glibc reads one.
func posixZone(s string) *time.Location {
	name, rest := tzName(s)
	off, _, ok := tzOffset(rest)
	rule := s
	if name == "" || !ok {
		if name == "" {
			name = "UTC"
		}
		off, rule = 0, "<"+name+">0"
	}
	chars := name + "\x00"
	var block []byte
	block = append(block, "TZif2"...)
	block = append(block, make([]byte, 15)...)
	for _, n := range []uint32{0, 0, 0, 0, 1, uint32(len(chars))} {
		block = binary.BigEndian.AppendUint32(block, n)
	}
	block = binary.BigEndian.AppendUint32(block, uint32(int32(-off)))
	block = append(block, 0, 0)
	block = append(block, chars...)
	// The version 1 and version 2 data are the same: no transitions, one zone.
	data := append(append(append([]byte(nil), block...), block...), '\n')
	data = append(data, rule...)
	data = append(data, '\n')
	loc, err := time.LoadLocationFromTZData(s, data)
	if err != nil {
		return time.FixedZone(name, -off)
	}
	return loc
}

// tzName is a POSIX TZ zone name: three or more letters, or any characters in <>.
func tzName(s string) (string, string) {
	if strings.HasPrefix(s, "<") {
		if i := strings.IndexByte(s, '>'); i > 0 {
			return s[1:i], s[i+1:]
		}
		return "", s
	}
	i := 0
	for i < len(s) && (s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z') {
		i++
	}
	if i < 3 {
		return "", s
	}
	return s[:i], s[i:]
}

// tzOffset is a POSIX TZ offset ([+-]hh[:mm[:ss]]), in seconds west of UTC.
func tzOffset(s string) (int, string, bool) {
	sign := 1
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	total, parts := 0, 0
	for parts < 3 {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == 0 {
			break
		}
		n, _ := strconv.Atoi(s[:i])
		total += n * [3]int{3600, 60, 1}[parts]
		parts++
		s = s[i:]
		if parts < 3 && strings.HasPrefix(s, ":") && len(s) > 1 && s[1] >= '0' && s[1] <= '9' {
			s = s[1:]
			continue
		}
		break
	}
	return sign * total, s, parts > 0
}
