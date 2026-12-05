package fetch

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// request is a Request's Go data: undici's request record. Its Headers object, signal and body
// stream are private values of the Request.
type request struct {
	method                         string
	urlList                        []string
	headers                        *headerList
	referrer                       string // "client", "no-referrer", or a URL
	referrerPolicy, mode           string
	credentials, cache, redirect   string
	integrity                      string
	keepalive                      bool
	reloadNavigation, historyNavig bool
	window                         string
	aborted                        bool
	body                           body
}

func (q *request) url() string { return q.urlList[len(q.urlList)-1] }

var (
	requestHeaders = js.NewPrivate("fetch.requestHeaders")
	requestSignal  = js.NewPrivate("fetch.requestSignal")
)

var (
	referrerPolicies = []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin",
		"origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"}
	requestModes       = []string{"navigate", "same-origin", "no-cors", "cors"}
	requestCredentials = []string{"omit", "same-origin", "include"}
	requestCaches      = []string{"default", "no-store", "reload", "no-cache", "force-cache", "only-if-cached"}
	requestRedirects   = []string{"follow", "manual", "error"}
	requestDuplexes    = []string{"half"}
	normalizedMethods  = map[string]string{"delete": "DELETE", "DELETE": "DELETE", "get": "GET", "GET": "GET",
		"head": "HEAD", "HEAD": "HEAD", "options": "OPTIONS", "OPTIONS": "OPTIONS", "post": "POST", "POST": "POST",
		"put": "PUT", "PUT": "PUT", "patch": "patch", "PATCH": "PATCH"}
)

// requestInit is a RequestInit, converted in undici's member order.
type requestInit struct {
	present                                         bool // any own key at all
	method, referrer, referrerPolicy, mode          *string
	credentials, cache, redirect, integrity, duplex *string
	keepalive                                       *bool
	headers, body, signal                           js.Value
	hasHeaders, hasBody, hasSignal, hasWindow       bool
	window                                          js.Value
}

func (s *state) enumMember(v js.Value, prefix string, allowed []string) (*string, error) {
	str, err := v.ToString()
	if err != nil {
		return nil, err
	}
	for _, a := range allowed {
		if a == str {
			return &str, nil
		}
	}
	return nil, typeError(s.r, prefix, str+" is not an accepted type. Expected one of "+strings.Join(allowed, ", ")+".")
}

func (s *state) convertRequestInit(init js.Value, prefix string) (requestInit, error) {
	r := s.r
	var ri requestInit
	if init.IsNullish() {
		return ri, nil
	}
	if !init.IsObject() {
		return ri, typeError(r, prefix, "Expected "+init.String()+" to be one of: Null, Undefined, Object.")
	}
	keys, err := init.Keys()
	if err != nil {
		return ri, err
	}
	ri.present = len(keys) != 0
	get := func(k string) (js.Value, error) { return init.Get(k) }
	if v, err := get("method"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		m, err := s.byteString(v, prefix, "init.method")
		if err != nil {
			return ri, err
		}
		ri.method = &m
	}
	if v, err := get("headers"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		ri.headers, ri.hasHeaders = v, true
	}
	if v, err := get("body"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		ri.body, ri.hasBody = v, true
	}
	if v, err := get("referrer"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		str, err := webidl.USVString(v)
		if err != nil {
			return ri, err
		}
		ri.referrer = &str
	}
	enums := []struct {
		key     string
		dst     **string
		allowed []string
	}{
		{"referrerPolicy", &ri.referrerPolicy, referrerPolicies}, {"mode", &ri.mode, requestModes},
		{"credentials", &ri.credentials, requestCredentials}, {"cache", &ri.cache, requestCaches},
		{"redirect", &ri.redirect, requestRedirects},
	}
	for _, e := range enums {
		v, err := get(e.key)
		if err != nil {
			return ri, err
		}
		if !v.IsUndefined() {
			if *e.dst, err = s.enumMember(v, prefix, e.allowed); err != nil {
				return ri, err
			}
		}
	}
	if v, err := get("integrity"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		str, err := v.ToString()
		if err != nil {
			return ri, err
		}
		ri.integrity = &str
	}
	if v, err := get("keepalive"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		b := v.ToBoolean()
		ri.keepalive = &b
	}
	if v, err := get("signal"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		ri.signal, ri.hasSignal = v, true
	}
	if v, err := get("window"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		ri.window, ri.hasWindow = v, true
	}
	if v, err := get("duplex"); err != nil {
		return ri, err
	} else if !v.IsUndefined() {
		if ri.duplex, err = s.enumMember(v, prefix, requestDuplexes); err != nil {
			return ri, err
		}
	}
	return ri, nil
}

// constructRequest is new Request(input, init).
func (s *state) constructRequest(call js.FunctionCall) (any, error) {
	r := s.r
	const prefix = "Request constructor"
	if err := argCount(r, call, 1, prefix); err != nil {
		return nil, err
	}
	input := call.Argument(0)
	inputReq, inputIsRequest := webidl.Data[*request](r, input)
	var inputURL string
	if !inputIsRequest {
		str, err := webidl.USVString(input)
		if err != nil {
			return nil, err
		}
		inputURL = str
	}
	init, err := s.convertRequestInit(call.Argument(1), prefix)
	if err != nil {
		return nil, err
	}
	var q request
	fallbackMode := ""
	var signal js.Value
	if !inputIsRequest {
		u, ok := whatwgurl.Parse(inputURL, nil)
		if !ok {
			cause, err := s.urlError(inputURL)
			if err != nil {
				return nil, err
			}
			return nil, s.throwWithCause("Failed to parse URL from "+inputURL, cause)
		}
		if u.Username != "" || u.Password != "" {
			return nil, webidl.Throw(r, "TypeError", "Request cannot be constructed from a URL that includes credentials: "+inputURL)
		}
		q = request{method: "GET", urlList: []string{u.Href()}, headers: &headerList{}, referrer: "client",
			mode: "no-cors", credentials: "same-origin", cache: "default", redirect: "follow"}
		fallbackMode = "cors"
	} else {
		q = *inputReq
		q.headers = inputReq.headers
		q.urlList = append([]string(nil), inputReq.urlList...)
		q.body = body{}
		if signal, err = input.GetPrivate(requestSignal); err != nil {
			return nil, err
		}
	}
	window := "client"
	if init.hasWindow && !init.window.IsNull() {
		return nil, webidl.Throw(r, "TypeError", "'window' option '"+window+"' must be null")
	}
	if init.hasWindow {
		window = "no-window"
	}
	q.window = window
	q.headers = q.headers.clone()
	if init.present {
		if q.mode == "navigate" {
			q.mode = "same-origin"
		}
		q.reloadNavigation, q.historyNavig = false, false
		q.referrer, q.referrerPolicy = "client", ""
		q.urlList = []string{q.url()}
	}
	if init.referrer != nil {
		if *init.referrer == "" {
			q.referrer = "no-referrer"
		} else {
			u, ok := whatwgurl.Parse(*init.referrer, nil)
			if !ok {
				cause, err := s.urlError(*init.referrer)
				if err != nil {
					return nil, err
				}
				return nil, s.throwWithCause("Referrer \""+*init.referrer+"\" is not a valid URL.", cause)
			}
			if u.Scheme == "about" && u.Host == "client" || u.Href() == "about:client" {
				q.referrer = "client"
			} else {
				q.referrer = u.Href()
			}
		}
	}
	if init.referrerPolicy != nil {
		q.referrerPolicy = *init.referrerPolicy
	}
	mode := fallbackMode
	if init.mode != nil {
		mode = *init.mode
	}
	if mode == "navigate" {
		return nil, typeError(r, "Request constructor", "invalid request mode navigate.")
	}
	if mode != "" {
		q.mode = mode
	}
	if init.credentials != nil {
		q.credentials = *init.credentials
	}
	if init.cache != nil {
		q.cache = *init.cache
	}
	if q.cache == "only-if-cached" && q.mode != "same-origin" {
		return nil, webidl.Throw(r, "TypeError", "'only-if-cached' can be set only with 'same-origin' mode")
	}
	if init.redirect != nil {
		q.redirect = *init.redirect
	}
	if init.integrity != nil {
		q.integrity = *init.integrity
	}
	if init.keepalive != nil {
		q.keepalive = *init.keepalive
	}
	if init.method != nil {
		m := *init.method
		if n, ok := normalizedMethods[m]; ok {
			q.method = n
		} else {
			if !isValidHeaderName(m) {
				return nil, webidl.Throw(r, "TypeError", "'"+webidl.Latin1ToString(m)+"' is not a valid HTTP method.")
			}
			up := strings.ToUpper(m)
			if up == "CONNECT" || up == "TRACE" || up == "TRACK" {
				return nil, webidl.Throw(r, "TypeError", "'"+webidl.Latin1ToString(m)+"' HTTP method is unsupported.")
			}
			if n, ok := normalizedMethods[up]; ok && up != "PATCH" {
				m = n
			}
			q.method = m
		}
	}
	if init.hasSignal {
		signal = init.signal
	}
	this := call.This
	if err := r.SetHostData(this, &q); err != nil {
		return nil, err
	}
	reqp, _ := webidl.Data[*request](r, this)
	ac, err := s.newAbortController()
	if err != nil {
		return nil, err
	}
	ownSignal, err := ac.Get("signal")
	if err != nil {
		return nil, err
	}
	if err := this.SetPrivate(requestSignal, ownSignal); err != nil {
		return nil, err
	}
	if !signal.IsNullish() {
		if err := s.followSignal(signal, ac, "Failed to construct 'Request': member signal is not of type AbortSignal."); err != nil {
			return nil, err
		}
	}
	guard := guardRequest
	if mode == "no-cors" {
		if reqp.method != "GET" && reqp.method != "HEAD" && reqp.method != "POST" {
			return nil, webidl.Throw(r, "TypeError", "'"+reqp.method+" is unsupported in no-cors mode.")
		}
		guard = guardRequestNoCORS
	}
	h, err := s.newHeaders(reqp.headers, guard)
	if err != nil {
		return nil, err
	}
	if err := this.SetPrivate(requestHeaders, h); err != nil {
		return nil, err
	}
	hd, _ := webidl.Data[*headers](r, h)
	if init.present {
		old := reqp.headers.clone()
		reqp.headers.entries, reqp.headers.cookies = nil, nil
		if init.hasHeaders {
			if err := s.fill(hd, init.headers, "Request constructor"); err != nil {
				return nil, err
			}
		} else {
			reqp.headers.entries, reqp.headers.cookies = old.entries, old.cookies
		}
	}
	hasInputBody := inputIsRequest && inputReq.body.has
	initBody := init.hasBody && !init.body.IsNull()
	if (initBody || hasInputBody) && (reqp.method == "GET" || reqp.method == "HEAD") {
		return nil, webidl.Throw(r, "TypeError", "Request with GET/HEAD method cannot have body.")
	}
	var ex extracted
	if initBody {
		if ex, err = s.extractBody(init.body, reqp.keepalive); err != nil {
			return nil, err
		}
		if ex.typ != "" && !reqp.headers.contains("content-type") {
			reqp.headers.append("content-type", ex.typ)
		}
	}
	finalKind := srcNone
	switch {
	case initBody:
		finalKind = ex.b.kind
	case hasInputBody:
		finalKind = inputReq.body.kind
	}
	if (initBody || hasInputBody) && finalKind == srcStream {
		if initBody && init.duplex == nil {
			return nil, webidl.Throw(r, "TypeError", "RequestInit: duplex option is required when sending a body.")
		}
		if reqp.mode != "same-origin" && reqp.mode != "cors" {
			return nil, webidl.Throw(r, "TypeError", "If request is made from ReadableStream, mode should be \"same-origin\" or \"cors\"")
		}
	}
	if initBody {
		return nil, s.setBody(this, &reqp.body, ex)
	}
	if hasInputBody {
		if s.unusable(input, &inputReq.body) {
			return nil, webidl.Throw(r, "TypeError", "Cannot construct a Request with a Request object that has already been used.")
		}
		ts, err := r.New(s.transformStream)
		if err != nil {
			return nil, err
		}
		if _, err := s.callMethod(streamOf(input), "pipeThrough", ts); err != nil {
			return nil, err
		}
		readable, err := ts.Get("readable")
		if err != nil {
			return nil, err
		}
		src, err := input.GetPrivate(bodySource)
		if err != nil {
			return nil, err
		}
		return nil, s.setBody(this, &reqp.body, extracted{b: inputReq.body, stream: readable, source: src})
	}
	return nil, nil
}

// fromInnerRequest makes a Request over q (a fresh copy's), with a signal and a headers guard.
func (s *state) fromInnerRequest(q *request, ex extracted, signal js.Value, guard int) (js.Value, error) {
	o, err := s.requestClass.New(q)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrivate(requestSignal, signal); err != nil {
		return js.Value{}, err
	}
	h, err := s.newHeaders(q.headers, guard)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrivate(requestHeaders, h); err != nil {
		return js.Value{}, err
	}
	if ex.b.has {
		return o, s.setBody(o, &q.body, ex)
	}
	return o, nil
}

func (s *state) defineRequest() error {
	r := s.r
	var err error
	if s.requestClass, err = webidl.NewScopedClassAs(r, "_Request", "Request", 1, s.constructRequest); err != nil {
		return err
	}
	c := s.requestClass
	this := func(call js.FunctionCall) (*request, error) {
		q, ok := webidl.Data[*request](r, call.This)
		if !ok {
			return nil, illegalInvocation(r)
		}
		return q, nil
	}
	str := func(name string, f func(q *request) string) error {
		return c.Attribute(name, func(call js.FunctionCall) (js.Value, error) {
			q, err := this(call)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(f(q))
		}, nil)
	}
	attrs := []struct {
		name string
		f    func(q *request) string
	}{
		{"method", func(q *request) string { return webidl.Latin1ToString(q.method) }},
		{"url", func(q *request) string { return q.url() }},
		{"destination", func(*request) string { return "" }},
		{"referrer", func(q *request) string {
			switch q.referrer {
			case "no-referrer":
				return ""
			case "client":
				return "about:client"
			}
			return q.referrer
		}},
		{"referrerPolicy", func(q *request) string { return q.referrerPolicy }},
		{"mode", func(q *request) string { return q.mode }},
		{"credentials", func(q *request) string { return q.credentials }},
		{"cache", func(q *request) string { return q.cache }},
		{"redirect", func(q *request) string { return q.redirect }},
		{"integrity", func(q *request) string { return q.integrity }},
	}
	for _, a := range attrs {
		if err := str(a.name, a.f); err != nil {
			return err
		}
	}
	if err := c.Attribute("headers", func(call js.FunctionCall) (js.Value, error) {
		if _, err := this(call); err != nil {
			return js.Value{}, err
		}
		return call.This.GetPrivate(requestHeaders)
	}, nil); err != nil {
		return err
	}
	bools := []struct {
		name string
		f    func(q *request) bool
	}{
		{"keepalive", func(q *request) bool { return q.keepalive }},
		{"isReloadNavigation", func(q *request) bool { return q.reloadNavigation }},
		{"isHistoryNavigation", func(q *request) bool { return q.historyNavig }},
	}
	for _, b := range bools {
		if err := c.Attribute(b.name, func(call js.FunctionCall) (js.Value, error) {
			q, err := this(call)
			if err != nil {
				return js.Value{}, err
			}
			return r.ToValue(b.f(q))
		}, nil); err != nil {
			return err
		}
	}
	if err := c.Attribute("signal", func(call js.FunctionCall) (js.Value, error) {
		if _, err := this(call); err != nil {
			return js.Value{}, err
		}
		return call.This.GetPrivate(requestSignal)
	}, nil); err != nil {
		return err
	}
	if err := s.defineBody(c); err != nil {
		return err
	}
	if err := c.Attribute("duplex", func(call js.FunctionCall) (js.Value, error) {
		if _, err := this(call); err != nil {
			return js.Value{}, err
		}
		return r.ToValue("half")
	}, nil); err != nil {
		return err
	}
	// undici's Request.prototype has an "attribute" member, undefined, enumerable and fixed.
	if err := c.Proto.DefineDataProperty("attribute", js.Value{}, false, true, false); err != nil {
		return err
	}
	if err := c.Method("clone", 0, func(call js.FunctionCall) (js.Value, error) {
		q, err := this(call)
		if err != nil {
			return js.Value{}, err
		}
		if s.unusable(call.This, &q.body) {
			return js.Value{}, webidl.Throw(r, "TypeError", "unusable")
		}
		cq := *q
		cq.headers = q.headers.clone()
		cq.urlList = append([]string(nil), q.urlList...)
		ex, err := s.cloneBody(call.This, &q.body)
		if err != nil {
			return js.Value{}, err
		}
		ac, err := s.newAbortController()
		if err != nil {
			return js.Value{}, err
		}
		sig, err := call.This.GetPrivate(requestSignal)
		if err != nil {
			return js.Value{}, err
		}
		if err := s.followSignal(sig, ac, ""); err != nil {
			return js.Value{}, err
		}
		cs, err := ac.Get("signal")
		if err != nil {
			return js.Value{}, err
		}
		h, err := call.This.GetPrivate(requestHeaders)
		if err != nil {
			return js.Value{}, err
		}
		hd, _ := webidl.Data[*headers](r, h)
		cq.body = body{}
		return s.fromInnerRequest(&cq, ex, cs, hd.guard)
	}); err != nil {
		return err
	}
	return webidl.DefineInspect(r, c.Proto, webidl.InspectDepth2, func(this js.Value) (string, js.Value, error) {
		if _, ok := webidl.Data[*request](r, this); !ok {
			return "", js.Value{}, nil
		}
		o, err := r.NewObject()
		if err != nil {
			return "", js.Value{}, err
		}
		for _, k := range []string{"method", "url", "headers", "destination", "referrer", "referrerPolicy", "mode",
			"credentials", "cache", "redirect", "integrity", "keepalive", "isReloadNavigation", "isHistoryNavigation", "signal"} {
			v, err := this.Get(k)
			if err != nil {
				return "", js.Value{}, err
			}
			if err := o.Set(k, v); err != nil {
				return "", js.Value{}, err
			}
		}
		return "Request", o, nil
	})
}

// followSignal makes ac abort when signal does (with its reason), now if it already has.
func (s *state) followSignal(signal, ac js.Value, badMsg string) error {
	r := s.r
	aborted, err := signal.Get("aborted")
	if err != nil {
		return err
	}
	add, err := signal.Get("addEventListener")
	if err != nil {
		return err
	}
	if !aborted.IsBool() || !add.IsFunction() {
		if badMsg == "" {
			return nil
		}
		return webidl.Throw(r, "TypeError", badMsg)
	}
	if aborted.ToBoolean() {
		reason, err := signal.Get("reason")
		if err != nil {
			return err
		}
		_, err = s.callMethod(ac, "abort", reason)
		return err
	}
	ref, err := r.New(s.weakRef, ac)
	if err != nil {
		return err
	}
	listener, err := r.Bind(s.fns["abortFollower"], 0, ref)
	if err != nil {
		return err
	}
	opts, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := opts.Set("once", true); err != nil {
		return err
	}
	_, err = add.Call(signal, s.val("abort"), listener, opts)
	return err
}

// abortFollower(acRef) aborts the controller, if it is still alive, with this signal's reason.
func (s *state) abortFollower(call js.FunctionCall) (js.Value, error) {
	ac, err := s.callMethod(call.Argument(0), "deref")
	if err != nil || ac.IsUndefined() {
		return js.Value{}, err
	}
	reason, err := call.This.Get("reason")
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.callMethod(ac, "abort", reason)
	return js.Value{}, err
}
