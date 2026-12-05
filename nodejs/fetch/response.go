package fetch

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// response is a Response's Go data: undici's response record. Its Headers object and body stream
// are private values of the Response.
type response struct {
	typ        string // "default", "basic", "cors", "error", "opaque", "opaqueredirect"
	status     int
	statusText string
	urlList    []string
	headers    *headerList
	body       body
}

var responseHeaders = js.NewPrivate("fetch.responseHeaders")

var nullBodyStatus = map[int]bool{101: true, 204: true, 205: true, 304: true}
var redirectStatus = map[int]bool{301: true, 302: true, 303: true, 307: true, 308: true}

// fromInnerResponse makes a Response over p, with a headers guard and body.
func (s *state) fromInnerResponse(p *response, ex extracted, guard int) (js.Value, error) {
	o, err := s.responseClass.New(p)
	if err != nil {
		return js.Value{}, err
	}
	h, err := s.newHeaders(p.headers, guard)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrivate(responseHeaders, h); err != nil {
		return js.Value{}, err
	}
	if ex.b.has {
		return o, s.setBody(o, &p.body, ex)
	}
	return o, nil
}

// responseInit is a ResponseInit.
type responseInit struct {
	status     int
	statusText string
	headers    js.Value
	hasHeaders bool
}

func (s *state) convertResponseInit(init js.Value, prefix string) (responseInit, error) {
	r := s.r
	ri := responseInit{status: 200}
	if init.IsNullish() {
		return ri, nil
	}
	if !init.IsObject() {
		return ri, typeError(r, prefix, "Expected "+init.String()+" to be one of: Null, Undefined, Object.")
	}
	st, err := init.Get("status")
	if err != nil {
		return ri, err
	}
	if !st.IsUndefined() {
		n, err := st.ToNumber()
		if err != nil {
			return ri, err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			n = 0
		}
		ri.status = int(uint16(int64(math.Trunc(n))))
	}
	text, err := init.Get("statusText")
	if err != nil {
		return ri, err
	}
	if !text.IsUndefined() {
		if ri.statusText, err = s.byteString(text, prefix, "init.statusText"); err != nil {
			return ri, err
		}
	}
	h, err := init.Get("headers")
	if err != nil {
		return ri, err
	}
	if !h.IsUndefined() {
		ri.headers, ri.hasHeaders = h, true
	}
	return ri, nil
}

// isValidReasonPhrase is HTAB, SP, VCHAR or obs-text throughout.
func isValidReasonPhrase(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '\t' || c >= 0x20 && c <= 0x7E || c >= 0x80) {
			return false
		}
	}
	return true
}

// initializeResponse applies init and a body with its type to a Response.
func (s *state) initializeResponse(o js.Value, p *response, init responseInit, ex *extracted) error {
	r := s.r
	if init.status < 200 || init.status > 599 {
		return webidl.Throw(r, "RangeError", "init[\"status\"] must be in the range of 200 to 599, inclusive.")
	}
	if init.statusText != "" && !isValidReasonPhrase(init.statusText) {
		return webidl.Throw(r, "TypeError", "Invalid statusText")
	}
	p.status, p.statusText = init.status, init.statusText
	if init.hasHeaders && !init.headers.IsNull() {
		h, err := o.GetPrivate(responseHeaders)
		if err != nil {
			return err
		}
		hd, _ := webidl.Data[*headers](r, h)
		if err := s.fill(hd, init.headers, "Response constructor"); err != nil {
			return err
		}
	}
	if ex != nil {
		if nullBodyStatus[p.status] {
			return typeError(r, "Response constructor", "Invalid response status code "+strconv.Itoa(p.status))
		}
		if err := s.setBody(o, &p.body, *ex); err != nil {
			return err
		}
		if ex.typ != "" && !p.headers.contains("content-type") {
			p.headers.append("content-type", ex.typ)
		}
	}
	return nil
}

func (s *state) defineResponse() error {
	r := s.r
	var err error
	if s.responseClass, err = webidl.NewScopedClassAs(r, "_Response", "Response", 0, func(call js.FunctionCall) (any, error) {
		bodyInit := call.Argument(0)
		init, err := s.convertResponseInit(call.Argument(1), "Response constructor")
		if err != nil {
			return nil, err
		}
		p := &response{typ: "default", status: 200, headers: &headerList{}}
		this := call.This
		if err := r.SetHostData(this, p); err != nil {
			return nil, err
		}
		h, err := s.newHeaders(p.headers, guardResponse)
		if err != nil {
			return nil, err
		}
		if err := this.SetPrivate(responseHeaders, h); err != nil {
			return nil, err
		}
		var ex *extracted
		if !bodyInit.IsNullish() {
			e, err := s.extractBody(bodyInit, false)
			if err != nil {
				return nil, err
			}
			ex = &e
		}
		return nil, s.initializeResponse(this, p, init, ex)
	}); err != nil {
		return err
	}
	c := s.responseClass
	this := func(call js.FunctionCall) (*response, error) {
		p, ok := webidl.Data[*response](r, call.This)
		if !ok {
			return nil, illegalInvocation(r)
		}
		return p, nil
	}
	if err := c.Static("error", 0, func(call js.FunctionCall) (js.Value, error) {
		return s.fromInnerResponse(&response{typ: "error", headers: &headerList{}}, extracted{}, guardImmutable)
	}); err != nil {
		return err
	}
	if err := c.Static("json", 1, func(call js.FunctionCall) (js.Value, error) {
		if err := argCount(r, call, 1, "Response.json"); err != nil {
			return js.Value{}, err
		}
		init, err := s.convertResponseInit(call.Argument(1), "Response.json")
		if err != nil {
			return js.Value{}, err
		}
		str, err := s.jsonStringify.Call(js.Value{}, call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		if str.IsUndefined() {
			return js.Value{}, webidl.Throw(r, "TypeError", "Value is not JSON serializable")
		}
		ex, err := s.extractBody(str, false)
		if err != nil {
			return js.Value{}, err
		}
		ex.typ = "application/json"
		p := &response{typ: "default", status: 200, headers: &headerList{}}
		o, err := s.fromInnerResponse(p, extracted{}, guardResponse)
		if err != nil {
			return js.Value{}, err
		}
		return o, s.initializeResponse(o, p, init, &ex)
	}); err != nil {
		return err
	}
	if err := c.Static("redirect", 1, func(call js.FunctionCall) (js.Value, error) {
		if err := argCount(r, call, 1, "Response.redirect"); err != nil {
			return js.Value{}, err
		}
		raw, err := webidl.USVString(call.Argument(0))
		if err != nil {
			return js.Value{}, err
		}
		status := 302
		if st := call.Argument(1); !st.IsUndefined() {
			n, err := st.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			if math.IsNaN(n) || math.IsInf(n, 0) {
				n = 0
			}
			status = int(uint16(int64(math.Trunc(n))))
		}
		u, ok := whatwgurl.Parse(raw, nil)
		if !ok {
			cause, err := s.urlError(raw)
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, s.throwWithCause("Failed to parse URL from "+raw, cause)
		}
		if !redirectStatus[status] {
			return js.Value{}, webidl.Throw(r, "RangeError", "Invalid status code "+strconv.Itoa(status))
		}
		p := &response{typ: "default", status: status, headers: &headerList{}}
		p.headers.append("location", latin1(u.Href()))
		return s.fromInnerResponse(p, extracted{}, guardImmutable)
	}); err != nil {
		return err
	}
	strAttr := func(name string, f func(p *response) string) error {
		return c.Attribute(name, func(call js.FunctionCall) (js.Value, error) {
			p, err := this(call)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(f(p))
		}, nil)
	}
	if err := strAttr("type", func(p *response) string { return p.typ }); err != nil {
		return err
	}
	if err := strAttr("url", func(p *response) string {
		if len(p.urlList) == 0 {
			return ""
		}
		u := p.urlList[len(p.urlList)-1]
		if pu, ok := whatwgurl.Parse(u, nil); ok {
			pu.Fragment = nil
			return pu.Href()
		}
		return u
	}); err != nil {
		return err
	}
	if err := c.Attribute("redirected", func(call js.FunctionCall) (js.Value, error) {
		p, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(len(p.urlList) > 1)
	}, nil); err != nil {
		return err
	}
	if err := c.Attribute("status", func(call js.FunctionCall) (js.Value, error) {
		p, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(p.status)
	}, nil); err != nil {
		return err
	}
	if err := c.Attribute("ok", func(call js.FunctionCall) (js.Value, error) {
		p, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		return r.ToValue(p.status >= 200 && p.status <= 299)
	}, nil); err != nil {
		return err
	}
	if err := strAttr("statusText", func(p *response) string { return webidl.Latin1ToString(p.statusText) }); err != nil {
		return err
	}
	if err := c.Attribute("headers", func(call js.FunctionCall) (js.Value, error) {
		if _, err := this(call); err != nil {
			return js.Value{}, err
		}
		return call.This.GetPrivate(responseHeaders)
	}, nil); err != nil {
		return err
	}
	if err := s.defineBody(c); err != nil {
		return err
	}
	if err := c.Method("clone", 0, func(call js.FunctionCall) (js.Value, error) {
		p, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		if s.unusable(call.This, &p.body) {
			return js.Value{}, typeError(r, "Response.clone", "Body has already been consumed.")
		}
		cp := *p
		cp.headers = p.headers.clone()
		cp.urlList = append([]string(nil), p.urlList...)
		ex, err := s.cloneBody(call.This, &p.body)
		if err != nil {
			return js.Value{}, err
		}
		cp.body = body{}
		h, err := call.This.GetPrivate(responseHeaders)
		if err != nil {
			return js.Value{}, err
		}
		hd, _ := webidl.Data[*headers](r, h)
		return s.fromInnerResponse(&cp, ex, hd.guard)
	}); err != nil {
		return err
	}
	return webidl.DefineInspect(r, c.Proto, webidl.InspectDepth2, func(this js.Value) (string, js.Value, error) {
		if _, ok := webidl.Data[*response](r, this); !ok {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		for _, k := range []string{"status", "statusText", "headers", "body", "bodyUsed", "ok", "redirected", "type", "url"} {
			v, err := this.Get(k)
			if err != nil {
				return "", js.Value{}, err
			}
			if err := o.Set(k, v); err != nil {
				return "", js.Value{}, err
			}
		}
		return "Response", o, nil
	})
}
