package whatwgurl

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// The web-platform-tests URL suites node's ada passes (test/fixtures/wpt/url/resources).

type parts struct {
	Href, Origin, Protocol, Username, Password, Host, Hostname, Port, Pathname, Search, Hash string
}

func getters(u *URL) parts {
	p := parts{Href: u.Href(), Origin: u.Origin(), Protocol: u.Scheme + ":", Username: u.Username, Password: u.Password, Pathname: u.Pathname()}
	if u.HasHost {
		p.Host, p.Hostname = u.Host, u.Host
		if u.Port != -1 {
			p.Port = strconv.Itoa(u.Port)
			p.Host += ":" + p.Port
		}
	}
	if u.Query != nil && *u.Query != "" {
		p.Search = "?" + *u.Query
	}
	if u.Fragment != nil && *u.Fragment != "" {
		p.Hash = "#" + *u.Fragment
	}
	return p
}

func load(t *testing.T, name string, v any) {
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatal(err)
	}
}

func TestURLTestData(t *testing.T) {
	var cases []json.RawMessage
	load(t, "urltestdata.json", &cases)
	n := 0
	for _, raw := range cases {
		var c struct {
			Input   string  `json:"input"`
			Base    *string `json:"base"`
			Failure bool    `json:"failure"`
			parts
		}
		if json.Unmarshal(raw, &c) != nil {
			continue // a comment
		}
		c.parts = parts{}
		var want map[string]any
		if json.Unmarshal(raw, &want) != nil {
			continue
		}
		n++
		var base *URL
		if c.Base != nil {
			b, ok := Parse(*c.Base, nil)
			if !ok {
				if !c.Failure {
					t.Errorf("base %q of %q does not parse", *c.Base, c.Input)
				}
				continue
			}
			base = b
		}
		u, ok := Parse(c.Input, base)
		if c.Failure {
			if ok {
				t.Errorf("%q (base %v): parsed as %q, want failure", c.Input, c.Base, u.Href())
			}
			continue
		}
		if !ok {
			t.Errorf("%q (base %v): failure, want %v", c.Input, c.Base, want["href"])
			continue
		}
		got := getters(u)
		for k, g := range map[string]string{"href": got.Href, "protocol": got.Protocol, "username": got.Username,
			"password": got.Password, "host": got.Host, "hostname": got.Hostname, "port": got.Port,
			"pathname": got.Pathname, "search": got.Search, "hash": got.Hash, "origin": got.Origin} {
			if w, ok := want[k].(string); ok && w != g {
				t.Errorf("%q (base %v): %s = %q, want %q", c.Input, c.Base, k, g, w)
			}
		}
	}
	t.Logf("%d cases", n)
}

func TestSetters(t *testing.T) {
	var suites map[string]json.RawMessage
	load(t, "setters_tests.json", &suites)
	for setter, raw := range suites {
		if setter == "comment" {
			continue
		}
		var cases []struct {
			Href     string            `json:"href"`
			NewValue string            `json:"new_value"`
			Expected map[string]string `json:"expected"`
		}
		if err := json.Unmarshal(raw, &cases); err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			u, ok := Parse(c.Href, nil)
			if !ok {
				t.Errorf("%s: %q does not parse", setter, c.Href)
				continue
			}
			switch setter {
			case "href":
				u.SetHref(c.NewValue)
			case "protocol":
				u.SetProtocol(c.NewValue)
			case "username":
				u.SetUsername(c.NewValue)
			case "password":
				u.SetPassword(c.NewValue)
			case "host":
				u.SetHost(c.NewValue)
			case "hostname":
				u.SetHostname(c.NewValue)
			case "port":
				u.SetPort(c.NewValue)
			case "pathname":
				u.SetPathname(c.NewValue)
			case "search":
				u.SetSearch(c.NewValue)
			case "hash":
				u.SetHash(c.NewValue)
			}
			got := getters(u)
			for k, w := range c.Expected {
				g := map[string]string{"href": got.Href, "protocol": got.Protocol, "username": got.Username,
					"password": got.Password, "host": got.Host, "hostname": got.Hostname, "port": got.Port,
					"pathname": got.Pathname, "search": got.Search, "hash": got.Hash, "origin": got.Origin}[k]
				if g != w {
					t.Errorf("%s(%q) on %q: %s = %q, want %q", setter, c.NewValue, c.Href, k, g, w)
				}
			}
		}
	}
}

func TestToASCII(t *testing.T) {
	var cases []json.RawMessage
	load(t, "toascii.json", &cases)
	for _, raw := range cases {
		var c struct {
			Input  string  `json:"input"`
			Output *string `json:"output"`
		}
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		u, ok := Parse("https://"+c.Input+"/x", nil)
		switch {
		case c.Output == nil && ok:
			t.Errorf("%q: host %q, want failure", c.Input, u.Host)
		case c.Output != nil && !ok:
			t.Errorf("%q: failure, want %q", c.Input, *c.Output)
		case c.Output != nil && u.Host != *c.Output:
			t.Errorf("%q: host %q, want %q", c.Input, u.Host, *c.Output)
		}
	}
}

// nodeGetters are node's URL getters (lib/internal/url.js) over an href and its Components.
func nodeGetters(href string, c Components) parts {
	p := parts{Href: href, Protocol: href[:c.ProtocolEnd]}
	if c.ProtocolEnd+2 < c.UsernameEnd {
		p.Username = href[c.ProtocolEnd+2 : c.UsernameEnd]
	}
	if c.HostStart > c.UsernameEnd {
		p.Password = href[c.UsernameEnd+1 : c.HostStart]
	}
	start := c.HostStart
	if int(start) < len(href) && href[start] == '@' {
		start++
	}
	if start != c.HostEnd {
		p.Host = href[start:c.PathnameStart]
	}
	p.Hostname = href[start:c.HostEnd]
	if c.Port != Omitted {
		p.Port = strconv.Itoa(int(c.Port))
	}
	end := uint32(len(href))
	if c.SearchStart != Omitted {
		end = c.SearchStart
	} else if c.HashStart != Omitted {
		end = c.HashStart
	}
	p.Pathname = href[c.PathnameStart:end]
	if c.SearchStart != Omitted {
		e := uint32(len(href))
		if c.HashStart != Omitted {
			e = c.HashStart
		}
		if e-c.SearchStart > 1 {
			p.Search = href[c.SearchStart:e]
		}
	}
	if c.HashStart != Omitted && uint32(len(href))-c.HashStart > 1 {
		p.Hash = href[c.HashStart:]
	}
	return p
}

func TestComponents(t *testing.T) {
	var cases []json.RawMessage
	load(t, "urltestdata.json", &cases)
	for _, raw := range cases {
		var c struct {
			Input string  `json:"input"`
			Base  *string `json:"base"`
		}
		if json.Unmarshal(raw, &c) != nil {
			continue
		}
		var base *URL
		if c.Base != nil {
			var ok bool
			if base, ok = Parse(*c.Base, nil); !ok {
				continue
			}
		}
		u, ok := Parse(c.Input, base)
		if !ok {
			continue
		}
		want := getters(u)
		want.Origin = ""
		if got := nodeGetters(u.Href(), u.Components()); got != want {
			t.Errorf("%q: node's getters over the components give\n %+v\nwant\n %+v", c.Input, got, want)
		}
	}
}
