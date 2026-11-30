package url

import (
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// record is a parsed URL as node keeps it: its href and the offsets of its parts in it (ada's
// url_aggregator), from which every getter slices. An href is ASCII (the serializer percent-encodes
// everything else), so a byte offset is also a UTF-16 one.
type record struct {
	href   string
	c      whatwgurl.Components
	scheme uint32 // ada's scheme::type: 0 http, 1 not special, 2 https, 3 ws, 4 ftp, 5 wss, 6 file
}

func recordOf(u *whatwgurl.URL) record {
	return record{href: u.Href(), c: u.Components(), scheme: u.SchemeType()}
}

// parseRecord parses input against base, when there is one.
func parseRecord(input string, base *string) (record, bool) {
	var b *whatwgurl.URL
	if base != nil {
		var ok bool
		if b, ok = whatwgurl.Parse(*base, nil); !ok {
			return record{}, false
		}
	}
	u, ok := whatwgurl.Parse(input, b)
	if !ok {
		return record{}, false
	}
	return recordOf(u), true
}

// parseCacheMax bounds the URL class's cache of parsed records; a full cache starts over.
const parseCacheMax = 256

// parseKey is a parse's input and base.
type parseKey struct {
	input, base string
	hasBase     bool
}

// parseCached is parseRecord through the records the URL class parsed, which a server's requests
// repeat: a record is a value (an href and its parts' offsets), so a hit is the record the parse
// makes. A failed parse is not kept.
func (m *mod) parseCached(input string, base *string) (record, bool) {
	k := parseKey{input: input}
	if base != nil {
		k.base, k.hasBase = *base, true
	}
	if rec, ok := m.parsed[k]; ok {
		return rec, true
	}
	rec, ok := parseRecord(input, base)
	if !ok {
		return rec, false
	}
	if len(m.parsed) >= parseCacheMax {
		clear(m.parsed)
	}
	m.parsed[k] = rec
	return rec, true
}

// updateRecord is node's binding update(href, action, value): the URL with one part set, or false
// when the href setter refuses value (every other setter leaves the URL as it was instead).
func updateRecord(href string, action int, value string) (record, bool) {
	u, ok := whatwgurl.Parse(href, nil)
	if !ok {
		return record{}, false
	}
	result := true
	switch action {
	case kPathname:
		result = u.SetPathname(value)
	case kHash:
		u.SetHash(value)
	case kHost:
		result = u.SetHost(value)
	case kHostname:
		result = u.SetHostname(value)
	case kHref:
		result = u.SetHref(value)
	case kPassword:
		result = u.SetPassword(value)
	case kPort:
		result = u.SetPort(value)
	case kProtocol:
		result = u.SetProtocol(value)
	case kSearch:
		u.SetSearch(value)
	case kUsername:
		result = u.SetUsername(value)
	}
	if !result && action == kHref {
		return record{}, false
	}
	return recordOf(u), true
}

// fileRecord is node's binding pathToFileURL(path, windows, hostname): file:// and the path with
// the characters a path may hold but a URL may not percent-encoded, and on Windows a UNC host.
func fileRecord(path string, windows bool, hostname *string) (record, bool) {
	u, ok := whatwgurl.Parse(encodePathChars(path, windows), nil)
	if !ok {
		return record{}, false
	}
	if windows && hostname != nil {
		u.SetHostname(*hostname)
	}
	return recordOf(u), true
}

func (r record) hasPort() bool   { return r.c.Port != whatwgurl.Omitted }
func (r record) hasSearch() bool { return r.c.SearchStart != whatwgurl.Omitted }
func (r record) hasHash() bool   { return r.c.HashStart != whatwgurl.Omitted }

func (r record) protocol() string { return r.href[:r.c.ProtocolEnd] }

func (r record) username() string {
	if r.c.ProtocolEnd+2 < r.c.UsernameEnd {
		return r.href[r.c.ProtocolEnd+2 : r.c.UsernameEnd]
	}
	return ""
}

func (r record) password() string {
	if r.c.HostStart > r.c.UsernameEnd {
		return r.href[r.c.UsernameEnd+1 : r.c.HostStart]
	}
	return ""
}

func (r record) hostStart() uint32 {
	start := r.c.HostStart
	if int(start) < len(r.href) && r.href[start] == '@' {
		start++
	}
	return start
}

func (r record) host() string {
	start := r.hostStart()
	if start == r.c.HostEnd {
		return ""
	}
	return r.href[start:r.c.PathnameStart]
}

func (r record) hostname() string { return r.href[r.hostStart():r.c.HostEnd] }

func (r record) pathname() string {
	end := uint32(len(r.href))
	if r.hasSearch() {
		end = r.c.SearchStart
	} else if r.hasHash() {
		end = r.c.HashStart
	}
	return r.href[r.c.PathnameStart:end]
}

// search is the query, "?" included, or "" for none or an empty one.
func (r record) search() string {
	if !r.hasSearch() {
		return ""
	}
	end := uint32(len(r.href))
	if r.hasHash() {
		end = r.c.HashStart
	}
	if end-r.c.SearchStart <= 1 {
		return ""
	}
	return r.href[r.c.SearchStart:end]
}

func (r record) hash() string {
	if !r.hasHash() || uint32(len(r.href))-r.c.HashStart <= 1 {
		return ""
	}
	return r.href[r.c.HashStart:]
}
