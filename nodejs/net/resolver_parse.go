package net

import (
	"encoding/binary"
	"net/netip"
	"strings"

	"github.com/samyfodil/warp/js"
	"golang.org/x/net/dns/dnsmessage"
)

// The answers of ChannelWrap's queries as node's cares_wrap.cc shapes them from c-ares' parsers:
// a name loses its final dot, and a string from the wire is its bytes as Latin-1 (OneByteString).

const (
	typeNAPTR dnsmessage.Type = 35
	typeTLSA  dnsmessage.Type = 52
	typeCAA   dnsmessage.Type = 257
)

var queryTypes = []queryType{
	{"queryAny", dnsmessage.TypeALL, parseAny},
	{"queryA", dnsmessage.TypeA, parseAddrs(dnsmessage.TypeA)},
	{"queryAaaa", dnsmessage.TypeAAAA, parseAddrs(dnsmessage.TypeAAAA)},
	{"queryCaa", typeCAA, listParser(caaRecords)},
	{"queryCname", dnsmessage.TypeCNAME, parseCname},
	{"queryMx", dnsmessage.TypeMX, listParser(mxRecords)},
	{"queryNs", dnsmessage.TypeNS, parseNames(dnsmessage.TypeNS)},
	{"queryTlsa", typeTLSA, listParser(tlsaRecords)},
	{"queryTxt", dnsmessage.TypeTXT, listParser(txtRecords)},
	{"querySrv", dnsmessage.TypeSRV, listParser(srvRecords)},
	{"queryPtr", dnsmessage.TypePTR, parseNames(dnsmessage.TypePTR)},
	{"queryNaptr", typeNAPTR, listParser(naptrRecords)},
	{"querySoa", dnsmessage.TypeSOA, parseSoa},
}

func latin1(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteRune(rune(s[i]))
	}
	return b.String()
}

func nameString(n dnsmessage.Name) string {
	return latin1(strings.TrimSuffix(n.String(), "."))
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

func questionName(a answer) string {
	if len(a.msg.Questions) == 0 {
		return ""
	}
	return a.msg.Questions[0].Name.String()
}

// hostent is what ares_parse_a_reply and its kin make of an answer: the name after following the
// CNAME chain from the question, the aliases met on the way, and the records of the type wanted
// under that name, each with its TTL capped by the chain's.
type hostent struct {
	name    string
	aliases []string
	addrs   []string
	ttls    []uint32
	names   []string // NS or PTR targets
}

func follow(a answer, want dnsmessage.Type) hostent {
	name := questionName(a)
	cnameTTL := ^uint32(0)
	var h hostent
	for _, rr := range a.msg.Answers {
		if rr.Header.Class != dnsmessage.ClassINET {
			continue
		}
		if c, ok := rr.Body.(*dnsmessage.CNAMEResource); ok && sameName(rr.Header.Name.String(), name) {
			h.aliases = append(h.aliases, nameString(rr.Header.Name))
			name = c.CNAME.String()
			cnameTTL = min(cnameTTL, rr.Header.TTL)
			continue
		}
		if rr.Header.Type != want || !sameName(rr.Header.Name.String(), name) {
			continue
		}
		ttl := min(rr.Header.TTL, cnameTTL)
		switch b := rr.Body.(type) {
		case *dnsmessage.AResource:
			h.addrs = append(h.addrs, netip.AddrFrom4(b.A).String())
			h.ttls = append(h.ttls, ttl)
		case *dnsmessage.AAAAResource:
			h.addrs = append(h.addrs, netip.AddrFrom16(b.AAAA).String())
			h.ttls = append(h.ttls, ttl)
		case *dnsmessage.NSResource:
			h.names = append(h.names, nameString(b.NS))
		case *dnsmessage.PTRResource:
			h.names = append(h.names, nameString(b.PTR))
		}
	}
	h.name = latin1(strings.TrimSuffix(name, "."))
	return h
}

func parseAddrs(t dnsmessage.Type) func(*js.Runtime, answer, string, bool) (js.Value, js.Value, int, error) {
	return func(r *js.Runtime, a answer, _ string, _ bool) (js.Value, js.Value, int, error) {
		h := follow(a, t)
		if len(h.addrs) == 0 {
			return js.Value{}, js.Value{}, aresENODATA, nil
		}
		res, err := r.ToValue(anySlice(h.addrs))
		if err != nil {
			return js.Value{}, js.Value{}, 0, err
		}
		ttls := make([]any, len(h.ttls))
		for i, t := range h.ttls {
			ttls[i] = t
		}
		tv, err := r.ToValue(ttls)
		return res, tv, aresSuccess, err
	}
}

func parseCname(r *js.Runtime, a answer, _ string, _ bool) (js.Value, js.Value, int, error) {
	h := follow(a, dnsmessage.TypeCNAME)
	if len(h.aliases) == 0 {
		return js.Value{}, js.Value{}, aresENODATA, nil
	}
	res, err := r.ToValue([]any{h.name})
	return res, js.Value{}, aresSuccess, err
}

func parseNames(t dnsmessage.Type) func(*js.Runtime, answer, string, bool) (js.Value, js.Value, int, error) {
	return func(r *js.Runtime, a answer, _ string, _ bool) (js.Value, js.Value, int, error) {
		h := follow(a, t)
		if len(h.names) == 0 {
			return js.Value{}, js.Value{}, aresENODATA, nil
		}
		res, err := r.ToValue(anySlice(h.names))
		return res, js.Value{}, aresSuccess, err
	}
}

func anySlice(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// records is a list parser's records of one type: plain objects, the type named on each when
// typed (an ANY answer's).
type records func(a answer, typed bool) []map[string]any

func listParser(recs records) func(*js.Runtime, answer, string, bool) (js.Value, js.Value, int, error) {
	return func(r *js.Runtime, a answer, _ string, _ bool) (js.Value, js.Value, int, error) {
		list := recs(a, false)
		if len(list) == 0 {
			return js.Value{}, js.Value{}, aresENODATA, nil
		}
		v, err := toObjects(r, list)
		return v, js.Value{}, aresSuccess, err
	}
}

// toObjects builds the array of records, each object's keys in the order node sets them.
func toObjects(r *js.Runtime, list []map[string]any) (js.Value, error) {
	arr, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for i, rec := range list {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if raw, ok := rec["__array"]; ok {
			if err := arr.Set(itoa(i), raw); err != nil {
				return js.Value{}, err
			}
			continue
		}
		for _, k := range rec["__order"].([]string) {
			v := rec[k]
			if d, ok := v.(tlsaData); ok {
				if v, err = r.NewArrayBuffer(d); err != nil {
					return js.Value{}, err
				}
			}
			if err := o.Set(k, v); err != nil {
				return js.Value{}, err
			}
		}
		if err := arr.Set(itoa(i), o); err != nil {
			return js.Value{}, err
		}
	}
	return arr, nil
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}

func rec(kv ...any) map[string]any {
	m := map[string]any{}
	var order []string
	for i := 0; i+1 < len(kv); i += 2 {
		k := kv[i].(string)
		order = append(order, k)
		m[k] = kv[i+1]
	}
	m["__order"] = order
	return m
}

func answersOf(a answer, t dnsmessage.Type) []dnsmessage.Resource {
	var out []dnsmessage.Resource
	for _, rr := range a.msg.Answers {
		if rr.Header.Type == t && rr.Header.Class == dnsmessage.ClassINET {
			out = append(out, rr)
		}
	}
	return out
}

func typed(r map[string]any, typed bool, name string) map[string]any {
	if typed {
		r["type"] = name
		r["__order"] = append(r["__order"].([]string), "type")
	}
	return r
}

func mxRecords(a answer, t bool) []map[string]any {
	var out []map[string]any
	for _, rr := range answersOf(a, dnsmessage.TypeMX) {
		if b, ok := rr.Body.(*dnsmessage.MXResource); ok {
			out = append(out, typed(rec("exchange", nameString(b.MX), "priority", int(b.Pref)), t, "MX"))
		}
	}
	return out
}

func srvRecords(a answer, t bool) []map[string]any {
	var out []map[string]any
	for _, rr := range answersOf(a, dnsmessage.TypeSRV) {
		if b, ok := rr.Body.(*dnsmessage.SRVResource); ok {
			out = append(out, typed(rec("name", nameString(b.Target), "port", int(b.Port), "priority", int(b.Priority),
				"weight", int(b.Weight)), t, "SRV"))
		}
	}
	return out
}

// txtRecords are the TXT records, each the array of its character strings (an ANY answer's
// {entries, type}).
func txtRecords(a answer, t bool) []map[string]any {
	var out []map[string]any
	for _, rr := range answersOf(a, dnsmessage.TypeTXT) {
		b, ok := rr.Body.(*dnsmessage.TXTResource)
		if !ok {
			continue
		}
		chunks := make([]any, len(b.TXT))
		for i, s := range b.TXT {
			chunks[i] = latin1(s)
		}
		if t {
			out = append(out, rec("entries", chunks, "type", "TXT"))
		} else {
			out = append(out, map[string]any{"__array": chunks})
		}
	}
	return out
}

func rdata(rr dnsmessage.Resource) []byte {
	if u, ok := rr.Body.(*dnsmessage.UnknownResource); ok {
		return u.Data
	}
	return nil
}

// charString reads an RFC 1035 <character-string>.
func charString(b []byte) (string, []byte, bool) {
	if len(b) < 1 || len(b) < 1+int(b[0]) {
		return "", nil, false
	}
	return string(b[1 : 1+int(b[0])]), b[1+int(b[0]):], true
}

// wireName reads an uncompressed domain name (NAPTR's replacement may not be compressed).
func wireName(b []byte) (string, bool) {
	var labels []string
	for len(b) > 0 {
		n := int(b[0])
		if n == 0 {
			return strings.Join(labels, "."), true
		}
		if n&0xC0 != 0 || len(b) < 1+n {
			return "", false
		}
		labels = append(labels, string(b[1:1+n]))
		b = b[1+n:]
	}
	return "", false
}

func naptrRecords(a answer, t bool) []map[string]any {
	var out []map[string]any
	for _, rr := range answersOf(a, typeNAPTR) {
		b := rdata(rr)
		if len(b) < 4 {
			continue
		}
		order, pref := binary.BigEndian.Uint16(b), binary.BigEndian.Uint16(b[2:])
		rest := b[4:]
		flags, rest, ok1 := charString(rest)
		service, rest, ok2 := charString(rest)
		regexp, rest, ok3 := charString(rest)
		repl, ok4 := wireName(rest)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			continue
		}
		out = append(out, typed(rec("flags", latin1(flags), "service", latin1(service), "regexp", latin1(regexp),
			"replacement", latin1(repl), "order", int(order), "preference", int(pref)), t, "NAPTR"))
	}
	return out
}

func caaRecords(a answer, t bool) []map[string]any {
	var out []map[string]any
	for _, rr := range answersOf(a, typeCAA) {
		b := rdata(rr)
		if len(b) < 2 || len(b) < 2+int(b[1]) {
			continue
		}
		tag := string(b[2 : 2+int(b[1])])
		value := string(b[2+int(b[1]):])
		out = append(out, typed(rec("critical", int(b[0]), latin1(tag), latin1(value)), t, "CAA"))
	}
	return out
}

func tlsaRecords(a answer, _ bool) []map[string]any {
	var out []map[string]any
	for _, rr := range answersOf(a, typeTLSA) {
		b := rdata(rr)
		if len(b) < 4 {
			continue
		}
		out = append(out, rec("certUsage", int(b[0]), "selector", int(b[1]), "match", int(b[2]), "data", tlsaData(b[3:])))
	}
	return out
}

// tlsaData marks bytes to become an ArrayBuffer.
type tlsaData []byte

func soaOf(a answer) (map[string]any, bool) {
	for _, rr := range answersOf(a, dnsmessage.TypeSOA) {
		if b, ok := rr.Body.(*dnsmessage.SOAResource); ok {
			return rec("nsname", nameString(b.NS), "hostmaster", nameString(b.MBox), "serial", b.Serial,
				"refresh", int(int32(b.Refresh)), "retry", int(int32(b.Retry)), "expire", int(int32(b.Expire)),
				"minttl", b.MinTTL), true
		}
	}
	return nil, false
}

func parseSoa(r *js.Runtime, a answer, _ string, _ bool) (js.Value, js.Value, int, error) {
	soa, ok := soaOf(a)
	if !ok {
		return js.Value{}, js.Value{}, aresEBADRESP, nil
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, js.Value{}, 0, err
	}
	for _, k := range soa["__order"].([]string) {
		if err := o.Set(k, soa[k]); err != nil {
			return js.Value{}, js.Value{}, 0, err
		}
	}
	return o, js.Value{}, aresSuccess, nil
}

// parseAny is AnyTraits::Parse: the A records (or the CNAME), AAAA, MX, NS, TXT, SRV, PTR, NAPTR,
// SOA, TLSA and CAA records, each object naming its type.
func parseAny(r *js.Runtime, a answer, _ string, _ bool) (js.Value, js.Value, int, error) {
	var list []map[string]any
	h := follow(a, dnsmessage.TypeA)
	if len(h.aliases) > 0 {
		list = append(list, rec("value", h.name, "type", "CNAME"))
	} else {
		for i, addr := range h.addrs {
			list = append(list, rec("address", addr, "ttl", h.ttls[i], "type", "A"))
		}
	}
	h6 := follow(a, dnsmessage.TypeAAAA)
	for i, addr := range h6.addrs {
		list = append(list, rec("address", addr, "ttl", h6.ttls[i], "type", "AAAA"))
	}
	list = append(list, mxRecords(a, true)...)
	for _, n := range follow(a, dnsmessage.TypeNS).names {
		list = append(list, rec("value", n, "type", "NS"))
	}
	list = append(list, txtRecords(a, true)...)
	list = append(list, srvRecords(a, true)...)
	for _, n := range follow(a, dnsmessage.TypePTR).names {
		list = append(list, rec("value", n, "type", "PTR"))
	}
	list = append(list, naptrRecords(a, true)...)
	if soa, ok := soaOf(a); ok {
		list = append(list, typed(soa, true, "SOA"))
	}
	list = append(list, tlsaRecords(a, true)...)
	list = append(list, caaRecords(a, true)...)
	v, err := toObjects(r, list)
	return v, js.Value{}, aresSuccess, err
}
