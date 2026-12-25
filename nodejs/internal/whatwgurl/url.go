// Package whatwgurl is the URL Standard's URL parser and serializer (url.spec.whatwg.org), what node
// uses ada for: Parse is the basic URL parser, the setters are its state-override entry points, and
// Components lays out a serialized URL as ada's url_aggregator does, for node's url binding.
package whatwgurl

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// URL is a URL record.
type URL struct {
	Scheme   string
	Username string
	Password string
	// Host is the serialized host (an IPv6 address in brackets); HasHost false is the null host.
	Host    string
	HasHost bool
	// Port is the port, -1 for null.
	Port int
	// Path is a list path's segments, or with Opaque set, the opaque path in Path[0].
	Path   []string
	Opaque bool
	// Query and Fragment are nil for null.
	Query    *string
	Fragment *string
}

var specialPorts = map[string]int{"ftp": 21, "file": -1, "http": 80, "https": 443, "ws": 80, "wss": 443}

// IsSpecial reports whether u's scheme is a special scheme.
func (u *URL) IsSpecial() bool { return isSpecial(u.Scheme) }

func isSpecial(scheme string) bool {
	_, ok := specialPorts[scheme]
	return ok
}

func defaultPort(scheme string) int {
	if p, ok := specialPorts[scheme]; ok {
		return p
	}
	return -1
}

type state int

const (
	noOverride state = iota
	schemeStart
	schemeState
	noScheme
	specialRelativeOrAuthority
	pathOrAuthority
	relative
	relativeSlash
	specialAuthoritySlashes
	specialAuthorityIgnoreSlashes
	authority
	hostState
	hostname
	portState
	file
	fileSlash
	fileHost
	pathStart
	pathState
	opaquePath
	query
	fragment
)

const eof = -1

// Parse is the basic URL parser: input against base (nil for none). ok is false for failure.
func Parse(input string, base *URL) (*URL, bool) {
	u := &URL{Port: -1}
	if !u.parse(input, base, noOverride) {
		return nil, false
	}
	return u, true
}

func isC0OrSpace(r rune) bool { return r <= 0x20 }

func isASCIIAlpha(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }
func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }
func isASCIIHex(r rune) bool {
	return isASCIIDigit(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}
func isASCIIAlnum(r rune) bool { return isASCIIAlpha(r) || isASCIIDigit(r) }

func toLowerASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// parse runs the basic URL parser on u from state override (noOverride for a full parse).
func (u *URL) parse(input string, base *URL, override state) bool {
	if override == noOverride {
		input = strings.TrimFunc(input, isC0OrSpace)
	}
	if strings.ContainsAny(input, "\t\n\r") {
		input = strings.Map(func(r rune) rune {
			if r == '\t' || r == '\n' || r == '\r' {
				return -1
			}
			return r
		}, input)
	}
	in := []rune(strings.ToValidUTF8(input, "�"))
	st := override
	if st == noOverride {
		st = schemeStart
	}
	var buf strings.Builder
	atSignSeen, insideBrackets, passwordTokenSeen := false, false, false
	at := func(i int) rune {
		if i < len(in) {
			return in[i]
		}
		return eof
	}
	for p := 0; ; p++ {
		c := at(p)
		switch st {
		case schemeStart:
			if isASCIIAlpha(c) {
				buf.WriteRune(c | 0x20)
				st = schemeState
			} else if override == noOverride {
				st = noScheme
				p--
			} else {
				return false
			}
		case schemeState:
			if isASCIIAlnum(c) || c == '+' || c == '-' || c == '.' {
				if c >= 'A' && c <= 'Z' {
					c |= 0x20
				}
				buf.WriteRune(c)
			} else if c == ':' {
				b := buf.String()
				if override != noOverride {
					if isSpecial(u.Scheme) != isSpecial(b) {
						return true
					}
					if (u.Username != "" || u.Password != "" || u.Port != -1) && b == "file" {
						return true
					}
					if u.Scheme == "file" && u.HasHost && u.Host == "" {
						return true
					}
				}
				u.Scheme = b
				if override != noOverride {
					if u.Port == defaultPort(u.Scheme) {
						u.Port = -1
					}
					return true
				}
				buf.Reset()
				switch {
				case u.Scheme == "file":
					st = file
				case isSpecial(u.Scheme) && base != nil && base.Scheme == u.Scheme:
					st = specialRelativeOrAuthority
				case isSpecial(u.Scheme):
					st = specialAuthoritySlashes
				case at(p+1) == '/':
					st = pathOrAuthority
					p++
				default:
					u.Path = []string{""}
					u.Opaque = true
					st = opaquePath
				}
			} else if override == noOverride {
				buf.Reset()
				st = noScheme
				p = -1
			} else {
				return false
			}
		case noScheme:
			if base == nil || base.Opaque && c != '#' {
				return false
			}
			if base.Opaque && c == '#' {
				u.Scheme = base.Scheme
				u.Path = append([]string(nil), base.Path...)
				u.Opaque = true
				u.Query = copyStr(base.Query)
				f := ""
				u.Fragment = &f
				st = fragment
			} else if base.Scheme != "file" {
				st = relative
				p--
			} else {
				st = file
				p--
			}
		case specialRelativeOrAuthority:
			if c == '/' && at(p+1) == '/' {
				st = specialAuthorityIgnoreSlashes
				p++
			} else {
				st = relative
				p--
			}
		case pathOrAuthority:
			if c == '/' {
				st = authority
			} else {
				st = pathState
				p--
			}
		case relative:
			u.Scheme = base.Scheme
			if c == '/' {
				st = relativeSlash
			} else if u.IsSpecial() && c == '\\' {
				st = relativeSlash
			} else {
				u.Username, u.Password = base.Username, base.Password
				u.Host, u.HasHost, u.Port = base.Host, base.HasHost, base.Port
				u.Path = append([]string(nil), base.Path...)
				u.Query = copyStr(base.Query)
				if c == '?' {
					q := ""
					u.Query = &q
					st = query
				} else if c == '#' {
					f := ""
					u.Fragment = &f
					st = fragment
				} else if c != eof {
					u.Query = nil
					u.shortenPath()
					st = pathState
					p--
				}
			}
		case relativeSlash:
			if u.IsSpecial() && (c == '/' || c == '\\') {
				st = specialAuthorityIgnoreSlashes
			} else if c == '/' {
				st = authority
			} else {
				u.Username, u.Password = base.Username, base.Password
				u.Host, u.HasHost, u.Port = base.Host, base.HasHost, base.Port
				st = pathState
				p--
			}
		case specialAuthoritySlashes:
			if c == '/' && at(p+1) == '/' {
				st = specialAuthorityIgnoreSlashes
				p++
			} else {
				st = specialAuthorityIgnoreSlashes
				p--
			}
		case specialAuthorityIgnoreSlashes:
			if c != '/' && c != '\\' {
				st = authority
				p--
			}
		case authority:
			if c == '@' {
				if atSignSeen {
					b := buf.String()
					buf.Reset()
					buf.WriteString("%40")
					buf.WriteString(b)
				}
				atSignSeen = true
				for _, r := range buf.String() {
					if r == ':' && !passwordTokenSeen {
						passwordTokenSeen = true
						continue
					}
					enc := percentEncodeRune(r, userinfoSet)
					if passwordTokenSeen {
						u.Password += enc
					} else {
						u.Username += enc
					}
				}
				buf.Reset()
			} else if c == eof || c == '/' || c == '?' || c == '#' || u.IsSpecial() && c == '\\' {
				if atSignSeen && buf.Len() == 0 {
					return false
				}
				p -= utf8.RuneCountInString(buf.String()) + 1
				buf.Reset()
				st = hostState
			} else {
				buf.WriteRune(c)
			}
		case hostState, hostname:
			if override != noOverride && u.Scheme == "file" {
				p--
				st = fileHost
			} else if c == ':' && !insideBrackets {
				if buf.Len() == 0 {
					return false
				}
				if override == hostname {
					return false
				}
				h, ok := parseHost(buf.String(), !u.IsSpecial())
				if !ok {
					return false
				}
				u.Host, u.HasHost = h, true
				buf.Reset()
				st = portState
			} else if c == eof || c == '/' || c == '?' || c == '#' || u.IsSpecial() && c == '\\' {
				p--
				if u.IsSpecial() && buf.Len() == 0 {
					return false
				} else if override != noOverride && buf.Len() == 0 && (u.Username != "" || u.Password != "" || u.Port != -1) {
					return false
				}
				h, ok := parseHost(buf.String(), !u.IsSpecial())
				if !ok {
					return false
				}
				u.Host, u.HasHost = h, true
				buf.Reset()
				st = pathStart
				if override != noOverride {
					return true
				}
			} else {
				if c == '[' {
					insideBrackets = true
				} else if c == ']' {
					insideBrackets = false
				}
				buf.WriteRune(c)
			}
		case portState:
			if isASCIIDigit(c) {
				buf.WriteRune(c)
			} else if c == eof || c == '/' || c == '?' || c == '#' || u.IsSpecial() && c == '\\' || override != noOverride {
				if buf.Len() != 0 {
					port := 0
					for _, d := range buf.String() {
						port = port*10 + int(d-'0')
						if port > 65535 {
							return false
						}
					}
					if port == defaultPort(u.Scheme) {
						u.Port = -1
					} else {
						u.Port = port
					}
					buf.Reset()
					if override != noOverride {
						return true
					}
				}
				if override != noOverride {
					return false
				}
				st = pathStart
				p--
			} else {
				return false
			}
		case file:
			u.Scheme = "file"
			u.Host, u.HasHost = "", true
			if c == '/' || c == '\\' {
				st = fileSlash
			} else if base != nil && base.Scheme == "file" {
				u.Host, u.HasHost = base.Host, base.HasHost
				u.Path = append([]string(nil), base.Path...)
				u.Query = copyStr(base.Query)
				if c == '?' {
					q := ""
					u.Query = &q
					st = query
				} else if c == '#' {
					f := ""
					u.Fragment = &f
					st = fragment
				} else if c != eof {
					u.Query = nil
					if !startsWithWindowsDriveLetter(in[p:]) {
						u.shortenPath()
					} else {
						u.Path = nil
					}
					st = pathState
					p--
				}
			} else {
				st = pathState
				p--
			}
		case fileSlash:
			if c == '/' || c == '\\' {
				st = fileHost
			} else {
				if base != nil && base.Scheme == "file" {
					u.Host, u.HasHost = base.Host, base.HasHost
					if !startsWithWindowsDriveLetter(in[p:]) && len(base.Path) > 0 && isNormalizedWindowsDriveLetter(base.Path[0]) {
						u.Path = append(u.Path, base.Path[0])
					}
				}
				st = pathState
				p--
			}
		case fileHost:
			if c == eof || c == '/' || c == '\\' || c == '?' || c == '#' {
				p--
				if override == noOverride && isWindowsDriveLetter(buf.String()) {
					st = pathState
				} else if buf.Len() == 0 {
					u.Host, u.HasHost = "", true
					if override != noOverride {
						return true
					}
					st = pathStart
				} else {
					h, ok := parseHost(buf.String(), !u.IsSpecial())
					if !ok {
						return false
					}
					if h == "localhost" {
						h = ""
					}
					u.Host, u.HasHost = h, true
					if override != noOverride {
						return true
					}
					buf.Reset()
					st = pathStart
				}
			} else {
				buf.WriteRune(c)
			}
		case pathStart:
			if u.IsSpecial() {
				st = pathState
				if c != '/' && c != '\\' {
					p--
				}
			} else if override == noOverride && c == '?' {
				q := ""
				u.Query = &q
				st = query
			} else if override == noOverride && c == '#' {
				f := ""
				u.Fragment = &f
				st = fragment
			} else if c != eof {
				st = pathState
				if c != '/' {
					p--
				}
			} else if override != noOverride && !u.HasHost {
				u.Path = append(u.Path, "")
			}
		case pathState:
			if c == eof || c == '/' || u.IsSpecial() && c == '\\' || override == noOverride && (c == '?' || c == '#') {
				b := buf.String()
				slash := c == '/' || u.IsSpecial() && c == '\\'
				switch {
				case isDoubleDotSegment(b):
					u.shortenPath()
					if !slash {
						u.Path = append(u.Path, "")
					}
				case isSingleDotSegment(b) && !slash:
					u.Path = append(u.Path, "")
				case !isSingleDotSegment(b):
					if u.Scheme == "file" && len(u.Path) == 0 && isWindowsDriveLetter(b) {
						b = b[:1] + ":"
					}
					u.Path = append(u.Path, b)
				}
				buf.Reset()
				if c == '?' {
					q := ""
					u.Query = &q
					st = query
				}
				if c == '#' {
					f := ""
					u.Fragment = &f
					st = fragment
				}
			} else {
				buf.WriteString(percentEncodeRune(c, pathSet))
			}
		case opaquePath:
			if c == '?' {
				u.Path[0] += buf.String()
				buf.Reset()
				q := ""
				u.Query = &q
				st = query
			} else if c == '#' {
				u.Path[0] += buf.String()
				buf.Reset()
				f := ""
				u.Fragment = &f
				st = fragment
			} else if c != eof {
				buf.WriteString(percentEncodeRune(c, c0ControlSet))
			} else {
				u.Path[0] += buf.String()
				buf.Reset()
			}
		case query:
			if override == noOverride && c == '#' || c == eof {
				set := querySet
				if u.IsSpecial() {
					set = specialQuerySet
				}
				q := ""
				if u.Query != nil {
					q = *u.Query
				}
				q += percentEncodeString(buf.String(), set)
				u.Query = &q
				buf.Reset()
				if c == '#' {
					f := ""
					u.Fragment = &f
					st = fragment
				}
			} else if c != eof {
				buf.WriteRune(c)
			}
		case fragment:
			if c != eof {
				f := *u.Fragment + percentEncodeRune(c, fragmentSet)
				u.Fragment = &f
			}
		}
		if p >= len(in) {
			break
		}
	}
	return true
}

func copyStr(s *string) *string {
	if s == nil {
		return nil
	}
	c := *s
	return &c
}

// shortenPath is the URL Standard's shorten a URL's path.
func (u *URL) shortenPath() {
	if u.Scheme == "file" && len(u.Path) == 1 && isNormalizedWindowsDriveLetter(u.Path[0]) {
		return
	}
	if len(u.Path) > 0 {
		u.Path = u.Path[:len(u.Path)-1]
	}
}

func isWindowsDriveLetter(s string) bool {
	return len(s) == 2 && isASCIIAlpha(rune(s[0])) && (s[1] == ':' || s[1] == '|')
}

func isNormalizedWindowsDriveLetter(s string) bool {
	return len(s) == 2 && isASCIIAlpha(rune(s[0])) && s[1] == ':'
}

func startsWithWindowsDriveLetter(rs []rune) bool {
	if len(rs) < 2 || !isASCIIAlpha(rs[0]) || rs[1] != ':' && rs[1] != '|' {
		return false
	}
	if len(rs) == 2 {
		return true
	}
	switch rs[2] {
	case '/', '\\', '?', '#':
		return true
	}
	return false
}

func isSingleDotSegment(s string) bool {
	return s == "." || strings.EqualFold(s, "%2e")
}

func isDoubleDotSegment(s string) bool {
	switch strings.ToLower(s) {
	case "..", ".%2e", "%2e.", "%2e%2e":
		return true
	}
	return false
}

// Href is the URL serializer.
func (u *URL) Href() string { return u.serialize(false) }

func (u *URL) serialize(excludeFragment bool) string {
	var b strings.Builder
	b.WriteString(u.Scheme)
	b.WriteByte(':')
	if u.HasHost {
		b.WriteString("//")
		if u.Username != "" || u.Password != "" {
			b.WriteString(u.Username)
			if u.Password != "" {
				b.WriteByte(':')
				b.WriteString(u.Password)
			}
			b.WriteByte('@')
		}
		b.WriteString(u.Host)
		if u.Port != -1 {
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(u.Port))
		}
	}
	if !u.HasHost && !u.Opaque && len(u.Path) > 1 && u.Path[0] == "" {
		b.WriteString("/.")
	}
	b.WriteString(u.Pathname())
	if u.Query != nil {
		b.WriteByte('?')
		b.WriteString(*u.Query)
	}
	if !excludeFragment && u.Fragment != nil {
		b.WriteByte('#')
		b.WriteString(*u.Fragment)
	}
	return b.String()
}

// Pathname is the URL path serializer.
func (u *URL) Pathname() string {
	if u.Opaque {
		return u.Path[0]
	}
	var b strings.Builder
	for _, s := range u.Path {
		b.WriteByte('/')
		b.WriteString(s)
	}
	return b.String()
}

// Origin is the serialization of u's origin.
func (u *URL) Origin() string {
	switch u.Scheme {
	case "blob":
		if u.Opaque || len(u.Path) > 0 {
			if inner, ok := Parse(u.Pathname(), nil); ok && (inner.Scheme == "http" || inner.Scheme == "https") {
				return inner.Origin()
			}
		}
		return "null"
	case "ftp", "http", "https", "ws", "wss":
		s := u.Scheme + "://" + u.Host
		if u.Port != -1 {
			s += ":" + strconv.Itoa(u.Port)
		}
		return s
	}
	return "null"
}

// SchemeType is ada's scheme::type: HTTP 0, NOT_SPECIAL 1, HTTPS 2, WS 3, FTP 4, WSS 5, FILE 6.
func (u *URL) SchemeType() uint32 {
	switch u.Scheme {
	case "http":
		return 0
	case "https":
		return 2
	case "ws":
		return 3
	case "ftp":
		return 4
	case "wss":
		return 5
	case "file":
		return 6
	}
	return 1
}

// Omitted is ada's url_components::omitted.
const Omitted = ^uint32(0)

// Components are the offsets of u's parts in its Href, as ada's url_components: protocol_end,
// username_end, host_start, host_end, port (Omitted for null), pathname_start, search_start,
// hash_start (Omitted when absent).
type Components struct {
	ProtocolEnd, UsernameEnd, HostStart, HostEnd, Port, PathnameStart, SearchStart, HashStart uint32
}

// Components lays out u's serialization (Href).
func (u *URL) Components() Components {
	var c Components
	n := uint32(len(u.Scheme) + 1)
	c.ProtocolEnd = n
	c.Port = Omitted
	if u.HasHost {
		n += 2
		c.UsernameEnd = n + uint32(len(u.Username))
		c.HostStart = c.UsernameEnd
		if u.Username != "" || u.Password != "" {
			if u.Password != "" {
				c.HostStart += 1 + uint32(len(u.Password))
			}
			n = c.HostStart + 1
		}
		c.HostEnd = n + uint32(len(u.Host))
		n = c.HostEnd
		if u.Port != -1 {
			c.Port = uint32(u.Port)
			n += 1 + uint32(len(strconv.Itoa(u.Port)))
		}
	} else {
		c.UsernameEnd, c.HostStart, c.HostEnd = n, n, n
		if !u.Opaque && len(u.Path) > 1 && u.Path[0] == "" {
			n += 2
		}
	}
	c.PathnameStart = n
	n += uint32(len(u.Pathname()))
	c.SearchStart, c.HashStart = Omitted, Omitted
	if u.Query != nil {
		c.SearchStart = n
		n += 1 + uint32(len(*u.Query))
	}
	if u.Fragment != nil {
		c.HashStart = n
	}
	return c
}

// Clone is a copy of u.
func (u *URL) Clone() *URL {
	c := *u
	c.Path = append([]string(nil), u.Path...)
	c.Query, c.Fragment = copyStr(u.Query), copyStr(u.Fragment)
	return &c
}

func (u *URL) cannotHaveCredentialsOrPort() bool {
	return !u.HasHost || u.Host == "" || u.Scheme == "file"
}

// SetHref is the href setter: false when value does not parse (u is unchanged).
func (u *URL) SetHref(value string) bool {
	n, ok := Parse(value, nil)
	if !ok {
		return false
	}
	*u = *n
	return true
}

// SetProtocol is the protocol setter.
func (u *URL) SetProtocol(value string) bool {
	return u.parse(value+":", nil, schemeStart)
}

// SetUsername is the username setter.
func (u *URL) SetUsername(value string) bool {
	if u.cannotHaveCredentialsOrPort() {
		return false
	}
	u.Username = percentEncodeString(value, userinfoSet)
	return true
}

// SetPassword is the password setter.
func (u *URL) SetPassword(value string) bool {
	if u.cannotHaveCredentialsOrPort() {
		return false
	}
	u.Password = percentEncodeString(value, userinfoSet)
	return true
}

// SetHost is the host setter. Like every state-override setter it keeps what it parsed before a
// failure: a host set before an invalid port stays.
func (u *URL) SetHost(value string) bool {
	if u.Opaque {
		return false
	}
	return u.parse(value, nil, hostState)
}

// SetHostname is the hostname setter.
func (u *URL) SetHostname(value string) bool {
	if u.Opaque {
		return false
	}
	return u.parse(value, nil, hostname)
}

// SetPort is the port setter.
func (u *URL) SetPort(value string) bool {
	if u.cannotHaveCredentialsOrPort() {
		return false
	}
	if value == "" {
		u.Port = -1
		return true
	}
	return u.parse(value, nil, portState)
}

// SetPathname is the pathname setter.
func (u *URL) SetPathname(value string) bool {
	if u.Opaque {
		return false
	}
	u.Path = nil
	return u.parse(value, nil, pathStart)
}

// SetSearch is the search setter.
func (u *URL) SetSearch(value string) {
	if value == "" {
		u.Query = nil
		u.stripTrailingSpacesFromOpaquePath()
		return
	}
	q := ""
	u.Query = &q
	u.parse(strings.TrimPrefix(value, "?"), nil, query)
}

// SetHash is the hash setter.
func (u *URL) SetHash(value string) {
	if value == "" {
		u.Fragment = nil
		u.stripTrailingSpacesFromOpaquePath()
		return
	}
	f := ""
	u.Fragment = &f
	u.parse(strings.TrimPrefix(value, "#"), nil, fragment)
}

func (u *URL) stripTrailingSpacesFromOpaquePath() {
	if !u.Opaque || u.Fragment != nil || u.Query != nil {
		return
	}
	u.Path[0] = strings.TrimRight(u.Path[0], " ")
}

// FromFilePath is node's url::FromFilePath: the file: URL of path, its '%'s escaped and the rest
// parsed as a file URL's path is (ada's href_from_file: tabs and newlines dropped, backslashes
// separators, dot segments resolved, percent-encoded as the path state encodes).
func FromFilePath(path string) string {
	u, _ := Parse("file:///", nil)
	u.SetPathname(strings.ReplaceAll(path, "%", "%25"))
	return u.Href()
}

// FileURLToPath is node's url::FileURLToPath: the path a file: URL names, its percent-encoding
// decoded. ok is false (with node's reason) for a URL that is not file:, that has a host where the
// platform takes none, or whose path holds an encoded '/' (or on Windows '\\').
func FileURLToPath(u *URL, windows bool) (path string, reason string, ok bool) {
	if u.Scheme != "file" {
		return "", "The URL must be of scheme file", false
	}
	pathname := u.Pathname()
	for i := 0; i+2 < len(pathname); i++ {
		if pathname[i] != '%' {
			continue
		}
		c := pathname[i+2] | 0x20
		if pathname[i+1] == '2' && c == 'f' || windows && pathname[i+1] == '5' && c == 'c' {
			if windows {
				return "", "File URL path must not include encoded \\ or / characters", false
			}
			return "", "File URL path must not include encoded / characters", false
		}
	}
	decoded := string(percentDecode(pathname))
	if !windows {
		if u.Host != "" {
			return "", `File URL host must be "localhost" or empty on ` + "linux", false
		}
		return decoded, "", true
	}
	decoded = strings.ReplaceAll(decoded, "/", "\\")
	if u.Host != "" {
		return "\\\\" + DomainToUnicode(u.Host) + decoded, "", true
	}
	if len(decoded) < 3 || !isASCIIAlpha(rune(decoded[1])) || decoded[2] != ':' {
		return "", "File URL path must be absolute", false
	}
	return decoded[1:], "", true
}
