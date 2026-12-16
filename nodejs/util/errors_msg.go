package util

import (
	"math"
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// mcall is a call of a built-in code's message function, with this the error being made.
type mcall struct {
	m    *errMod
	self js.Value
	args []js.Value
}

func (c *mcall) a(i int) js.Value { return arg(c.args, i) }

// def is argument i, or the default d its parameter has when it is undefined.
func (c *mcall) def(i int, d js.Value) js.Value {
	if v := c.a(i); !v.IsUndefined() {
		return v
	}
	return d
}

func (c *mcall) at(line, col int)      { c.m.to("", line, col) }
func (c *mcall) t() *tb                { return c.m.tpl("") }
func (c *mcall) str(s string) js.Value { return c.m.str(s) }

// set is this[key] = v, at line:col.
func (c *mcall) set(key string, v js.Value, line, col int) error {
	c.at(line, col)
	return c.m.setV(c.self, key, v)
}

// dst is determineSpecificType(v), called at line:col.
func (c *mcall) dst(t *tb, v js.Value, line, col int) *tb {
	if t.err != nil {
		return t
	}
	c.at(line, col)
	s, err := c.m.determineSpecificType(js.Value{}, v)
	t.err = err
	return t.s(s)
}

// msgFn is a built-in code's message function: where node's starts, and its body.
type msgFn struct {
	line, col int
	run       func(c *mcall) (js.Value, error)
}

// message is the message of the built-in code spec, whose message is a function, called with this
// self on args.
func (m *errMod) message(spec *codeSpec, args []js.Value, self js.Value) (js.Value, error) {
	f := msgFns[spec.code]
	var out js.Value
	err := m.in("", f.line, f.col, self, js.Value{}, func() error {
		var err error
		out, err = f.run(&mcall{m: m, self: self, args: args})
		return err
	})
	return out, err
}

// kTypes are the types ERR_INVALID_ARG_TYPE names in lower case.
var kTypes = [...]string{"string", "function", "number", "object", "Function", "Object", "boolean", "bigint", "symbol"}

// isClassName is /^[A-Z][a-zA-Z0-9]*$/.test(s).
func isClassName(s string) bool {
	if s == "" || s[0] < 'A' || s[0] > 'Z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

const internalAssertionSuffix = "This is caused by either a bug in Node.js or incorrect usage of Node.js internals.\n" +
	"Please open an issue with this stack trace at https://github.com/nodejs/node/issues\n"

var msgFns map[string]msgFn

func init() {
	msgFns = map[string]msgFn{
		"ERR_ACCESS_DENIED": {1116, 10, func(c *mcall) (js.Value, error) {
			if err := c.set("permission", c.def(1, c.str("")), 1116, 10); err != nil {
				return js.Value{}, err
			}
			if err := c.set("resource", c.def(2, c.str("")), 1117, 10); err != nil {
				return js.Value{}, err
			}
			return c.a(0), nil
		}},
		"ERR_BUFFER_OUT_OF_BOUNDS": {1131, 9, func(c *mcall) (js.Value, error) {
			if name := c.a(0); name.ToBoolean() {
				return c.t().s(`"`).v(name, 1132, 18).s(`" is outside of buffer bounds`).value()
			}
			return c.str("Attempt to access memory outside buffer bounds"), nil
		}},
		"ERR_ENCODING_INVALID_ENCODED_DATA": {1194, 8, func(c *mcall) (js.Value, error) {
			if err := c.set("errno", c.a(1), 1194, 8); err != nil {
				return js.Value{}, err
			}
			return c.t().s("The encoded data was not valid for encoding ").v(c.a(0), 1195, 46).value()
		}},
		"ERR_FALSY_VALUE_REJECTION": {1202, 8, func(c *mcall) (js.Value, error) {
			if err := c.set("reason", c.a(0), 1202, 8); err != nil {
				return js.Value{}, err
			}
			return c.str("Promise was rejected with falsy value"), nil
		}},
		"ERR_HTTP2_INVALID_SETTING_VALUE": {1258, 10, func(c *mcall) (js.Value, error) {
			if err := c.set("actual", c.a(1), 1258, 10); err != nil {
				return js.Value{}, err
			}
			if !c.a(2).IsUndefined() {
				if err := c.set("min", c.a(2), 1260, 12); err != nil {
					return js.Value{}, err
				}
				if err := c.set("max", c.a(3), 1261, 12); err != nil {
					return js.Value{}, err
				}
			}
			return c.t().s(`Invalid value for setting "`).v(c.a(0), 1263, 42).s(`": `).v(c.a(1), 1263, 52).value()
		}},
		"ERR_HTTP2_STREAM_CANCEL": {1300, 7, func(c *mcall) (js.Value, error) {
			msg := "The pending stream has been canceled"
			if e := c.a(0); e.ToBoolean() {
				if err := c.set("cause", e, 1301, 10); err != nil {
					return js.Value{}, err
				}
				t := c.t()
				if t.get(e, "message", 1302, 22).IsString() {
					s, err := t.s(msg+" (caused by: ").prop(e, "message", 1303, 36).s(")").string()
					if err != nil {
						return js.Value{}, err
					}
					msg = s
				} else if t.err != nil {
					return js.Value{}, t.err
				}
			}
			return c.str(msg), nil
		}},
		"ERR_INTERNAL_ASSERTION": {1362, 10, func(c *mcall) (js.Value, error) {
			if msg := c.a(0); !msg.IsUndefined() {
				return c.t().v(msg, 1362, 46).s("\n" + internalAssertionSuffix).value()
			}
			return c.str(internalAssertionSuffix), nil
		}},
		"ERR_INVALID_ADDRESS_FAMILY": {1365, 8, func(c *mcall) (js.Value, error) {
			if err := c.set("host", c.a(1), 1365, 8); err != nil {
				return js.Value{}, err
			}
			if err := c.set("port", c.a(2), 1366, 8); err != nil {
				return js.Value{}, err
			}
			return c.t().s("Invalid address family: ").v(c.a(0), 1367, 37).s(" ").v(c.a(1), 1367, 52).s(":").v(c.a(2), 1367, 60).value()
		}},
		"ERR_INVALID_ARG_TYPE":  {1371, 5, invalidArgType},
		"ERR_INVALID_ARG_VALUE": {1441, 45, invalidArgValue},
		"ERR_INVALID_CHAR": {1455, 39, func(c *mcall) (js.Value, error) {
			t := c.t().s("Invalid character in ").v(c.a(0), 1455, 39)
			if field := c.a(1); !field.IsUndefined() {
				t.s(` ["`).v(field, 1457, 20).s(`"]`)
			}
			return t.value()
		}},
		"ERR_INVALID_MIME_SYNTAX": {1473, 15, func(c *mcall) (js.Value, error) {
			idx := c.a(2)
			msg := ""
			if f, _ := idx.ToNumber(); !idx.IsNumber() || f != -1 {
				s, err := c.t().s(" at ").v(idx, 1473, 44).string()
				if err != nil {
					return js.Value{}, err
				}
				msg = s
			}
			return c.t().s("The MIME syntax for a ").v(c.a(0), 1474, 35).s(` in "`).v(c.a(1), 1474, 53).s(`" is invalid` + msg).value()
		}},
		"ERR_INVALID_MODULE_SPECIFIER": {1477, 29, func(c *mcall) (js.Value, error) {
			t := c.t().s(`Invalid module "`).v(c.a(0), 1477, 29).s(`" `).v(c.a(1), 1477, 41)
			if base := c.a(2); base.ToBoolean() {
				t.s(" imported from ").v(base, 1478, 23)
			}
			return t.value()
		}},
		"ERR_INVALID_PACKAGE_CONFIG": {1481, 36, func(c *mcall) (js.Value, error) {
			t := c.t().s("Invalid package config ").v(c.a(0), 1481, 36)
			if base := c.a(1); base.ToBoolean() {
				t.s(" while importing ").v(base, 1481, 70)
			}
			if message := c.a(2); message.ToBoolean() {
				t.s(". ").v(message, 1482, 26)
			}
			return t.value()
		}},
		"ERR_INVALID_PACKAGE_TARGET": {1486, 29, invalidPackageTarget},
		"ERR_INVALID_RETURN_PROPERTY": {1507, 30, func(c *mcall) (js.Value, error) {
			first, err := c.t().s("Expected a valid ").v(c.a(0), 1507, 30).s(` to be returned for the "`).v(c.a(2), 1507, 63).s(`" from the`).string()
			if err != nil {
				return js.Value{}, err
			}
			t := c.t().s(first+` "`).v(c.a(1), 1508, 15).s(`" hook but got `)
			return c.dst(t, c.a(3), 1508, 37).s(".").value()
		}},
		"ERR_INVALID_RETURN_PROPERTY_VALUE": {1511, 22, func(c *mcall) (js.Value, error) {
			first, err := c.t().s("Expected ").v(c.a(0), 1511, 22).s(` to be returned for the "`).v(c.a(2), 1511, 55).s(`" from the`).string()
			if err != nil {
				return js.Value{}, err
			}
			t := c.t().s(first+` "`).v(c.a(1), 1512, 15).s(`" hook but got `)
			return c.dst(t, c.a(3), 1512, 37).s(".").value()
		}},
		"ERR_INVALID_RETURN_VALUE": {1515, 16, func(c *mcall) (js.Value, error) {
			typ, err := c.dst(c.t(), c.a(2), 1515, 16).string()
			if err != nil {
				return js.Value{}, err
			}
			return c.t().s("Expected ").v(c.a(0), 1517, 22).s(` to be returned from the "`).v(c.a(1), 1517, 56).s(`" function but got ` + typ + ".").value()
		}},
		"ERR_INVALID_URL": {1530, 8, func(c *mcall) (js.Value, error) {
			if err := c.set("input", c.a(0), 1530, 8); err != nil {
				return js.Value{}, err
			}
			if base := c.a(1); !base.IsNullish() {
				if err := c.set("base", base, 1533, 10); err != nil {
					return js.Value{}, err
				}
			}
			return c.str("Invalid URL"), nil
		}},
		"ERR_INVALID_URL_SCHEME": {1542, 9, invalidURLScheme},
		"ERR_IP_BLOCKED": {1555, 16, func(c *mcall) (js.Value, error) {
			return c.t().s("IP(").v(c.a(0), 1555, 16).s(") is blocked by net.BlockList").value()
		}},
		"ERR_MISSING_ARGS": {1567, 5, missingArgs},
		"ERR_MODULE_NOT_FOUND": {1582, 7, func(c *mcall) (js.Value, error) {
			exact := c.a(2)
			if exact.ToBoolean() {
				url, err := c.t().v(exact, 1583, 55).value()
				if err != nil {
					return js.Value{}, err
				}
				if err := c.setOwnProperty(url, 1583, 24); err != nil {
					return js.Value{}, err
				}
			}
			what := "package"
			if exact.ToBoolean() {
				what = "module"
			}
			return c.t().s("Cannot find "+what+" '").v(c.a(0), 1586, 41).s("' imported from ").v(c.a(1), 1586, 64).value()
		}},
		"ERR_OUT_OF_RANGE": {1612, 5, outOfRange},
		"ERR_PACKAGE_IMPORT_NOT_DEFINED": {1631, 39, func(c *mcall) (js.Value, error) {
			t := c.t().s(`Package import specifier "`).v(c.a(0), 1631, 39).s(`" is not defined`)
			if pkg := c.a(1); pkg.ToBoolean() {
				t.s(" in package ").v(pkg, 1632, 20).s("package.json")
			}
			return t.s(" imported from ").v(c.a(2), 1632, 68).value()
		}},
		"ERR_PACKAGE_PATH_NOT_EXPORTED": {1635, 7, func(c *mcall) (js.Value, error) {
			pkg, sub, base := c.a(0), c.a(1), c.a(2)
			var t *tb
			if sub.IsString() && sub.String() == "." {
				t = c.t().s(`No "exports" main defined in `).v(pkg, 1636, 44).s("package.json")
				if base.ToBoolean() {
					t.s(" imported from ").v(base, 1637, 25)
				}
				return t.value()
			}
			t = c.t().s("Package subpath '").v(sub, 1638, 30).s(`' is not defined by "exports" in `).v(pkg, 1639, 5).s("package.json")
			if base.ToBoolean() {
				t.s(" imported from ").v(base, 1639, 52)
			}
			return t.value()
		}},
		"ERR_PARSE_ARGS_UNKNOWN_OPTION": {1645, 27, func(c *mcall) (js.Value, error) {
			option := c.a(0)
			suggest := ""
			if c.a(1).ToBoolean() {
				c.at(1647, 24)
				j, err := c.m.u.callPrimordial("JSONStringify", option)
				if err != nil {
					return js.Value{}, err
				}
				s, err := c.t().s(". To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- ").v(j, 1647, 24).string()
				if err != nil {
					return js.Value{}, err
				}
				suggest = s
			}
			return c.t().s("Unknown option '").v(option, 1648, 29).s("'" + suggest).value()
		}},
		"ERR_REQUIRE_ASYNC_MODULE": {1663, 7, func(c *mcall) (js.Value, error) {
			t := c.t().s("require() cannot be used on an ESM graph with top-level await. Use import() instead. To see where the top-level await comes from, use --experimental-print-required-tla.")
			if parent := c.a(1); parent.ToBoolean() {
				t.s("\n  From ").v(parent, 1664, 28).s(" ")
			}
			if file := c.a(0); file.ToBoolean() {
				t.s("\n  Requiring ").v(file, 1667, 33).s(" ")
			}
			return t.value()
		}},
		"ERR_REQUIRE_ESM": {1674, 5, requireESM},
		"ERR_SOCKET_BAD_PORT": {1712, 3, func(c *mcall) (js.Value, error) {
			allowZero := c.def(2, c.m.boolean(true))
			if err := c.m.assert(allowZero.IsBool(), "The 'allowZero' argument must be of type boolean."); err != nil {
				return js.Value{}, err
			}
			op := ">"
			if allowZero.ToBoolean() {
				op = ">="
			}
			t := c.t().v(c.a(0), 1715, 13).s(" should be " + op + " 0 and < 65536. Received ")
			return c.dst(t, c.a(1), 1715, 67).s(".").value()
		}},
		"ERR_TEST_FAILURE": {1752, 3, func(c *mcall) (js.Value, error) {
			e, failureType := c.a(0), c.a(1)
			if err := c.m.hideInternalStackFrames(js.Value{}, c.self); err != nil {
				return js.Value{}, err
			}
			c.at(1753, 3)
			if err := c.m.assert(failureType.IsString() || failureType.IsSymbol(), "The 'failureType' argument must be of type string or symbol."); err != nil {
				return js.Value{}, err
			}
			msg := e
			if !e.IsNullish() {
				c.at(1756, 18)
				var err error
				if msg, err = e.Get("message"); err != nil {
					return js.Value{}, err
				}
			}
			if msg.IsNullish() {
				msg = e
			}
			if !msg.IsString() {
				c.at(1759, 11)
				var err error
				if msg, err = c.m.inspectWithNoCustomRetry(js.Value{}, msg, js.Value{}); err != nil {
					return js.Value{}, err
				}
			}
			if err := c.set("failureType", failureType, 1762, 8); err != nil {
				return js.Value{}, err
			}
			if err := c.set("cause", e, 1763, 8); err != nil {
				return js.Value{}, err
			}
			return msg, nil
		}},
		"ERR_TLS_ALPN_CALLBACK_INVALID_RESULT": {1768, 5, func(c *mcall) (js.Value, error) {
			t := c.t().s("ALPN callback returned a value (").v(c.a(0), 1768, 5).s(") that did not match any of the client's offered protocols (")
			if t.err == nil {
				c.at(1770, 15)
				var joined js.Value
				joined, t.err = c.m.callMethod(c.a(1), "protocols.join", c.str(", "))
				t.v(joined, 1770, 15)
			}
			return t.s(")").value()
		}},
		"ERR_TLS_CERT_ALTNAME_INVALID": {1779, 8, func(c *mcall) (js.Value, error) {
			for i, k := range [...]string{"reason", "host", "cert"} {
				if err := c.set(k, c.a(i), 1779+i, 8); err != nil {
					return js.Value{}, err
				}
			}
			return c.t().s("Hostname/IP does not match certificate's altnames: ").v(c.a(0), 1782, 64).value()
		}},
		"ERR_UNHANDLED_ERROR": {1820, 9, func(c *mcall) (js.Value, error) {
			if e := c.a(0); !e.IsUndefined() {
				return c.t().s("Unhandled error. (").v(e, 1821, 23).s(")").value()
			}
			return c.str("Unhandled error."), nil
		}},
		"ERR_UNSUPPORTED_DIR_IMPORT": {1831, 22, func(c *mcall) (js.Value, error) {
			if err := c.setOwnProperty(c.a(2), 1831, 22); err != nil {
				return js.Value{}, err
			}
			first, err := c.t().s("Directory import '").v(c.a(0), 1832, 31).s("' is not supported ").string()
			if err != nil {
				return js.Value{}, err
			}
			return c.t().s(first+"resolving ES modules imported from ").v(c.a(1), 1833, 43).value()
		}},
		"ERR_UNSUPPORTED_ESM_URL_SCHEME": {1836, 44, func(c *mcall) (js.Value, error) {
			url := c.a(0)
			list, err := c.m.formatList(js.Value{}, c.a(1), js.Value{})
			if err != nil {
				return js.Value{}, err
			}
			t := c.t().s("Only URLs with a scheme in: ").v(list, 1836, 44).s(" are supported by the default ESM loader")
			platform, err := c.m.u.processGet("platform")
			if err != nil {
				return js.Value{}, err
			}
			if platform.String() == "win32" {
				p := t.get(url, "protocol", 1837, 24)
				if n := t.get(p, "length", 1837, 33); t.err == nil {
					if f, _ := n.ToNumber(); n.IsNumber() && f == 2 {
						t.s(". On Windows, absolute paths must be valid file:// URLs")
					}
				}
			}
			return t.s(". Received protocol '").prop(url, "protocol", 1841, 38).s("'").value()
		}},
		"ERR_VM_MODULE_LINK_FAILURE": {1867, 8, func(c *mcall) (js.Value, error) {
			if err := c.set("cause", c.a(1), 1867, 8); err != nil {
				return js.Value{}, err
			}
			return c.a(0), nil
		}},
		"ERR_WORKER_INVALID_EXEC_ARGV": {1877, 28, func(c *mcall) (js.Value, error) {
			t := c.t().s("Initiated Worker with ").v(c.def(1, c.str("invalid execArgv flags")), 1877, 28).s(": ")
			if t.err == nil {
				c.at(1877, 36)
				var joined js.Value
				joined, t.err = c.m.u.callPrimordial("ArrayPrototypeJoin", c.a(0), c.str(", "))
				t.v(joined, 1877, 36)
			}
			return t.value()
		}},
		"ERR_WORKER_PATH": {1889, 4, func(c *mcall) (js.Value, error) {
			file := c.a(0)
			msg := "The worker script or module filename must be an absolute path or a relative path starting with './' or '../'."
			for _, p := range [...]struct {
				prefix, hint string
				line         int
			}{{"file://", " Wrap file:// URLs with `new URL`.", 1889}, {"data:text/javascript", " Wrap data: URLs with `new URL`.", 1892}} {
				c.at(p.line, 4)
				ok, err := c.startsWith(file, p.prefix)
				if err != nil {
					return js.Value{}, err
				}
				if ok {
					msg += p.hint
				}
			}
			return c.t().s(msg+` Received "`).v(file, 1895, 17).s(`"`).value()
		}},
	}
}

// startsWith is StringPrototypeStartsWith(v, prefix).
func (c *mcall) startsWith(v js.Value, prefix string) (bool, error) {
	if v.IsString() {
		return strings.HasPrefix(v.String(), prefix), nil
	}
	ok, err := c.m.u.callPrimordial("StringPrototypeStartsWith", v, c.str(prefix))
	return ok.ToBoolean(), err
}

// endsWith is StringPrototypeEndsWith(v, suffix).
func (c *mcall) endsWith(v js.Value, suffix string) (bool, error) {
	if v.IsString() {
		return strings.HasSuffix(v.String(), suffix), nil
	}
	ok, err := c.m.u.callPrimordial("StringPrototypeEndsWith", v, c.str(suffix))
	return ok.ToBoolean(), err
}

// includes is StringPrototypeIncludes(v, sub).
func (c *mcall) includes(v js.Value, sub string) (bool, error) {
	if v.IsString() {
		return strings.Contains(v.String(), sub), nil
	}
	ok, err := c.m.u.callPrimordial("StringPrototypeIncludes", v, c.str(sub))
	return ok.ToBoolean(), err
}

// setOwnProperty is lazyInternalUtil().setOwnProperty(this, 'url', url), called at line:col.
func (c *mcall) setOwnProperty(url js.Value, line, col int) error {
	iu, err := builtin.Require(c.m.r, "internal/util")
	if err != nil {
		return err
	}
	c.at(line, col)
	_, err = c.m.callMethod(iu, "lazyInternalUtil(...).setOwnProperty", c.self, c.str("url"), url)
	return err
}

// inspect is lazyInternalUtilInspect().inspect(v, opts...), called where the running frame is.
func (m *errMod) inspect(v js.Value, opts ...js.Value) (js.Value, error) {
	mod, err := m.require("internal/util/inspect", &m.inspectMod)
	if err != nil {
		return js.Value{}, err
	}
	return m.callMethod(mod, "lazyInternalUtilInspect(...).inspect", append([]js.Value{v}, opts...)...)
}

func invalidArgType(c *mcall) (js.Value, error) {
	m := c.m
	name, expected := c.a(0), c.a(1)
	if err := m.assert(name.IsString(), "'name' must be a string"); err != nil {
		return js.Value{}, err
	}
	var err error
	if !expected.IsArray() {
		if expected, err = m.r.NewArray(expected); err != nil {
			return js.Value{}, err
		}
	}
	n := name.String()
	var b strings.Builder
	b.WriteString("The ")
	if strings.HasSuffix(n, " argument") {
		b.WriteString(n + " ")
	} else {
		typ := "argument"
		if strings.Contains(n, ".") {
			typ = "property"
		}
		b.WriteString(`"` + n + `" ` + typ + " ")
	}
	b.WriteString("must be ")
	var types, instances, other []string
	c.at(1390, 25)
	err = m.r.ForOf(expected, func(v js.Value) error {
		c.at(1391, 7)
		if err := m.assert(v.IsString(), "All expected entries have to be of type string"); err != nil {
			return err
		}
		s := v.String()
		for _, k := range kTypes {
			if s == k {
				c.at(1394, 35)
				lower, err := m.u.caseMap(v, false)
				types = append(types, lower)
				return err
			}
		}
		if isClassName(s) {
			instances = append(instances, s)
			return nil
		}
		c.at(1398, 9)
		if err := m.assert(s != "object", `The value "object" should be written as "Object"`); err != nil {
			return err
		}
		other = append(other, s)
		c.at(1390, 25)
		return nil
	})
	if err != nil {
		return js.Value{}, err
	}
	if len(instances) > 0 {
		for i, t := range types {
			if t == "object" {
				types = append(types[:i:i], types[i+1:]...)
				instances = append(instances, "Object")
				break
			}
		}
	}
	if len(types) > 0 {
		if len(types) > 1 {
			b.WriteString("one of type ")
		} else {
			b.WriteString("of type ")
		}
		b.WriteString(formatStrings(types, "or"))
		if len(instances) > 0 || len(other) > 0 {
			b.WriteString(" or ")
		}
	}
	if len(instances) > 0 {
		b.WriteString("an instance of " + formatStrings(instances, "or"))
		if len(other) > 0 {
			b.WriteString(" or ")
		}
	}
	if len(other) > 0 {
		if len(other) > 1 {
			b.WriteString("one of " + formatStrings(other, "or"))
		} else {
			c.at(1430, 13)
			lower, err := m.u.caseMap(c.str(other[0]), false)
			if err != nil {
				return js.Value{}, err
			}
			if lower != other[0] {
				b.WriteString("an ")
			}
			b.WriteString(other[0])
		}
	}
	t := c.t().s(b.String() + ". Received ")
	return c.dst(t, c.a(2), 1436, 26).value()
}

func invalidArgValue(c *mcall) (js.Value, error) {
	m := c.m
	name, value, reason := c.a(0), c.a(1), c.def(2, c.str("is invalid"))
	inspected, err := m.inspect(value)
	if err != nil {
		return js.Value{}, err
	}
	is := inspected.String()
	if wtf8.CountUnits(is) > 128 {
		is = sliceUnits(is, 128) + "..."
	}
	c.at(1445, 16)
	dot, err := c.includes(name, ".")
	if err != nil {
		return js.Value{}, err
	}
	typ := "argument"
	if dot {
		typ = "property"
	}
	return c.t().s("The "+typ+" '").v(name, 1446, 26).s("' ").v(reason, 1446, 35).s(". Received " + is).value()
}

func invalidPackageTarget(c *mcall) (js.Value, error) {
	m := c.m
	pkgPath, key, target, isImport, base := c.a(0), c.a(1), c.a(2), c.def(3, m.boolean(false)), c.a(4)
	relError := false
	if target.IsString() && !isImport.ToBoolean() {
		s := target.String()
		relError = s != "" && !strings.HasPrefix(s, "./")
	}
	json := func(line, col int) (js.Value, error) {
		c.at(line, col)
		return m.u.callPrimordial("JSONStringify", target)
	}
	rel := ""
	if relError {
		rel = `; targets must start with "./"`
	}
	if key.IsString() && key.String() == "." {
		c.at(1489, 7)
		if err := m.assert(isImport.IsBool() && !isImport.ToBoolean()); err != nil {
			return js.Value{}, err
		}
		j, err := json(1490, 47)
		if err != nil {
			return js.Value{}, err
		}
		first, err := c.t().s(`Invalid "exports" main target `).v(j, 1490, 47).s(" defined ").string()
		if err != nil {
			return js.Value{}, err
		}
		t := c.t().s(first+"in the package config ").v(pkgPath, 1491, 34).s("package.json")
		if base.ToBoolean() {
			t.s(" imported from ").v(base, 1492, 29)
		}
		return t.s(rel).value()
	}
	which := "exports"
	if isImport.ToBoolean() {
		which = "imports"
	}
	j, err := json(1496, 7)
	if err != nil {
		return js.Value{}, err
	}
	t := c.t().s(`Invalid "`+which+`" target `).v(j, 1496, 7).s(" defined for '").v(key, 1496, 45).s("' in the package config ").v(pkgPath, 1497, 7).s("package.json")
	if base.ToBoolean() {
		t.s(" imported from ").v(base, 1497, 54)
	}
	return t.s(rel).value()
}

func invalidURLScheme(c *mcall) (js.Value, error) {
	m := c.m
	expected := c.a(0)
	var err error
	if expected.IsString() {
		if expected, err = m.r.NewArray(expected); err != nil {
			return js.Value{}, err
		}
	}
	c.at(1544, 21)
	n, err := m.getV(expected, "length")
	if err != nil {
		return js.Value{}, err
	}
	ok, err := m.lessEq(n, m.r.Number(2))
	if err != nil {
		return js.Value{}, err
	}
	c.at(1544, 5)
	if err := m.assert(ok); err != nil {
		return js.Value{}, err
	}
	t := c.t()
	n = t.get(expected, "length", 1545, 26)
	if f, _ := n.ToNumber(); t.err == nil && n.IsNumber() && f == 2 {
		t.s("one of scheme ").prop(expected, "0", 1546, 24).s(" or ").prop(expected, "1", 1546, 42)
	} else {
		t.s("of scheme ").prop(expected, "0", 1547, 20)
	}
	res, err := t.string()
	if err != nil {
		return js.Value{}, err
	}
	return c.str("The URL must be " + res), nil
}

func missingArgs(c *mcall) (js.Value, error) {
	m := c.m
	if err := m.assert(len(c.args) > 0, "At least one arg needs to be specified"); err != nil {
		return js.Value{}, err
	}
	fns, err := m.missingArgsFns()
	if err != nil {
		return js.Value{}, err
	}
	list, err := m.r.NewArray(c.args...)
	if err != nil {
		return js.Value{}, err
	}
	c.at(1571, 12)
	mapped, err := m.u.callPrimordial("ArrayPrototypeMap", list, fns[1])
	if err != nil {
		return js.Value{}, err
	}
	items := make([]string, len(c.args))
	for i := range items {
		v, err := mapped.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		items[i] = v.String()
	}
	s := "The " + formatStrings(items, "and") + " argument"
	if len(c.args) > 1 {
		s += "s"
	}
	return c.str(wtf8.Canonicalize(s + " must be specified")), nil
}

// missingArgsFns are ERR_MISSING_ARGS' wrap, `"${a}"`, and the function it maps the arguments with.
func (m *errMod) missingArgsFns() ([2]js.Value, error) {
	if f, ok := m.fn["ERR_MISSING_ARGS wrap"]; ok {
		return [2]js.Value{f, m.fn["ERR_MISSING_ARGS map"]}, nil
	}
	r := m.r
	wrap, err := r.NewScopedMethod("wrap", 1, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := m.in("wrap", 1570, 29, js.Value{}, js.Value{}, func() error {
			var err error
			out, err = m.tpl("wrap").s(`"`).v(c.Argument(0), 1570, 29).s(`"`).value()
			return err
		})
		return out, err
	})
	if err != nil {
		return [2]js.Value{}, err
	}
	wrap = wrap.Keep()
	each, err := r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
		a := c.Argument(0)
		var out js.Value
		err := m.in("", 1573, 15, js.Value{}, js.Value{}, func() error {
			var err error
			if !a.IsArray() {
				m.to("", 1575, 9)
				out, err = r.Call(wrap, js.Value{}, a)
				return err
			}
			m.to("", 1574, 28)
			inner, err := m.u.callPrimordial("ArrayPrototypeMap", a, wrap)
			if err != nil {
				return err
			}
			m.to("", 1574, 9)
			out, err = m.u.callPrimordial("ArrayPrototypeJoin", inner, m.str(" or "))
			return err
		})
		return out, err
	})
	if err != nil {
		return [2]js.Value{}, err
	}
	m.fn["ERR_MISSING_ARGS wrap"], m.fn["ERR_MISSING_ARGS map"] = wrap, each.Keep()
	return [2]js.Value{wrap, m.fn["ERR_MISSING_ARGS map"]}, nil
}

func outOfRange(c *mcall) (js.Value, error) {
	m := c.m
	str, rng, input, replace := c.a(0), c.a(1), c.a(2), c.def(3, m.boolean(false))
	if err := m.assert(rng.ToBoolean(), `Missing "range" argument`); err != nil {
		return js.Value{}, err
	}
	msg := str
	if !replace.ToBoolean() {
		var err error
		if msg, err = c.t().s(`The value of "`).v(str, 1614, 24).s(`" is out of range.`).value(); err != nil {
			return js.Value{}, err
		}
	}
	var received string
	f, _ := input.ToNumber()
	switch {
	case input.IsNumber() && !math.IsInf(f, 0) && f == math.Trunc(f) && math.Abs(f) > 1<<32:
		s, _ := input.ToString()
		received = addNumericalSeparator(s)
	case input.IsBigInt():
		b := input.ToBigInt()
		received = b.String()
		limit := new(big.Int).Lsh(big.NewInt(1), 32)
		if b.CmpAbs(limit) > 0 {
			received = addNumericalSeparator(received)
		}
		received += "n"
	default:
		c.at(1625, 44)
		v, err := m.inspect(input)
		if err != nil {
			return js.Value{}, err
		}
		received = v.String()
	}
	tail, err := c.t().s(" It must be ").v(rng, 1627, 27).s(". Received " + received).value()
	if err != nil {
		return js.Value{}, err
	}
	if msg.IsString() {
		return c.str(wtf8.Canonicalize(msg.String() + tail.String())), nil
	}
	c.at(1627, 5)
	return m.u.plusAny(msg, tail)
}

func requireESM(c *mcall) (js.Value, error) {
	m := c.m
	filename, hasEsmSyntax, parentPath, packageJSONPath := c.a(0), c.a(1), c.def(2, js.Value{}), c.def(3, js.Value{})
	if err := m.hideInternalStackFrames(js.Value{}, c.self); err != nil {
		return js.Value{}, err
	}
	t := c.t().s("require() of ES Module ").v(filename, 1675, 41)
	if parentPath.ToBoolean() {
		t.s(" from ").v(parentPath, 1676, 7)
	}
	msg, err := t.s(" not supported.").string()
	if err != nil {
		return js.Value{}, err
	}
	if !packageJSONPath.ToBoolean() {
		c.at(1678, 11)
		mjs, err := c.endsWith(filename, ".mjs")
		if err != nil {
			return js.Value{}, err
		}
		if mjs {
			return c.t().s(msg+"\nInstead change the require of ").v(filename, 1679, 51).s(" to a dynamic import() which is available in all CommonJS modules.").value()
		}
		return c.str(msg), nil
	}
	c.at(1683, 18)
	path, err := builtin.Require(m.r, "path")
	if err != nil {
		return js.Value{}, err
	}
	basename := func(v js.Value, line, col int) (js.Value, error) {
		c.at(line, col)
		return m.callMethod(path, "path.basename", v)
	}
	var base js.Value
	same := false
	if parentPath.ToBoolean() {
		a, err := basename(filename, 1684, 41)
		if err != nil {
			return js.Value{}, err
		}
		b, err := basename(parentPath, 1685, 12)
		if err != nil {
			return js.Value{}, err
		}
		same = a.StrictEquals(b)
	}
	if same {
		base = filename
	} else if base, err = basename(filename, 1685, 51); err != nil {
		return js.Value{}, err
	}
	if hasEsmSyntax.ToBoolean() {
		return c.t().s(msg+"\nInstead change the require of ").v(base, 1687, 49).s(" in ").v(parentPath, 1687, 64).s(" to a dynamic import() which is available in all CommonJS modules.").value()
	}
	return c.t().s(msg+"\n").v(base, 1691, 17).
		s(" is treated as an ES module file as it is a .js file whose nearest parent package.json contains \"type\": \"module\" which declares all .js files in that package scope as ES modules.\nInstead either rename ").
		v(base, 1694, 34).
		s(" to end in .cjs, change the requiring code to use dynamic import() which is available in all CommonJS modules, or change \"type\": \"module\" to \"type\": \"commonjs\" in ").
		v(packageJSONPath, 1697, 10).
		s(" to treat all .js files as CommonJS (using .mjs for all ES modules instead).\n").value()
}

// addNumericalSeparator is val with an underscore between each group of three digits.
func addNumericalSeparator(val string) string {
	res := ""
	i := len(val)
	start := 0
	if strings.HasPrefix(val, "-") {
		start = 1
	}
	for ; i >= start+4; i -= 3 {
		res = "_" + val[i-3:i] + res
	}
	return val[:i] + res
}

// sliceUnits is the first n UTF-16 code units of the WTF-8 string s.
func sliceUnits(s string, n int) string {
	u := wtf8.Decode(s)
	if len(u) <= n {
		return s
	}
	return wtf8.Encode(u[:n])
}

// formatStrings is formatList of strings: 'A', 'A and B', 'A, B, and C'.
func formatStrings(items []string, typ string) string {
	switch n := len(items); n {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " " + typ + " " + items[1]
	case 3:
		return items[0] + ", " + items[1] + ", " + typ + " " + items[2]
	default:
		return strings.Join(items[:n-1], ", ") + ", " + typ + " " + items[n-1]
	}
}

// formatList is the exported formatList(array, type = 'and'), on any array-like.
func (m *errMod) formatList(this, array, typ js.Value) (js.Value, error) {
	const name = "formatList"
	if typ.IsUndefined() {
		typ = m.str("and")
	}
	var out js.Value
	err := m.in(name, 1052, 17, this, m.fn[name], func() error {
		n, err := m.getV(array, "length")
		if err != nil {
			return err
		}
		f, _ := n.ToNumber()
		if !n.IsNumber() || f != 0 && f != 1 && f != 2 && f != 3 {
			m.to(name, 1058, 36)
			init, err := m.u.callPrimordial("ArrayPrototypeSlice", array, m.r.Number(0), m.r.Number(-1))
			if err != nil {
				return err
			}
			m.to(name, 1058, 17)
			joined, err := m.u.callPrimordial("ArrayPrototypeJoin", init, m.str(", "))
			if err != nil {
				return err
			}
			t := m.tpl(name).v(joined, 1058, 17).s(", ").v(typ, 1058, 81).s(" ")
			l := t.get(array, "length", 1058, 101)
			if t.err == nil {
				var last js.Value
				if last, t.err = m.r.ToNumeric(l); t.err == nil {
					if last.IsBigInt() {
						t.err = m.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
					} else {
						lf, _ := last.ToNumber()
						t.at(1058, 89)
						var v js.Value
						v, t.err = array.GetKey(m.r.Number(lf - 1))
						t.v(v, 1058, 89)
					}
				}
			}
			out, err = t.value()
			return err
		}
		t := m.tpl(name)
		line := map[float64]int{1: 1054, 2: 1055, 3: 1056}[f]
		switch f {
		case 0:
			out = m.str("")
			return nil
		case 1:
			t.prop(array, "0", line, 23)
		case 2:
			t.prop(array, "0", line, 23).s(" ").v(typ, line, 35).s(" ").prop(array, "1", line, 43)
		case 3:
			t.prop(array, "0", line, 23).s(", ").prop(array, "1", line, 36).s(", ").v(typ, line, 49).s(" ").prop(array, "2", line, 57)
		}
		out, err = t.value()
		return err
	})
	return out, err
}

// determineSpecificType(value): how a type-mismatch error names value's type.
func (m *errMod) determineSpecificType(this, v js.Value) (string, error) {
	const name = "determineSpecificType"
	switch {
	case v.IsNull():
		return "null", nil
	case v.IsUndefined():
		return "undefined", nil
	}
	switch typ := v.TypeOf(); typ {
	case "bigint":
		s, err := v.ToString()
		return "type bigint (" + s + "n)", err
	case "number":
		f, _ := v.ToNumber()
		switch {
		case f == 0 && math.Signbit(f):
			return "type number (-0)", nil
		case f == 0:
			return "type number (0)", nil
		case f != f:
			return "type number (NaN)", nil
		case math.IsInf(f, 1):
			return "type number (Infinity)", nil
		case math.IsInf(f, -1):
			return "type number (-Infinity)", nil
		}
		s, err := v.ToString()
		return "type number (" + s + ")", err
	case "boolean":
		if v.ToBoolean() {
			return "type boolean (true)", nil
		}
		return "type boolean (false)", nil
	case "symbol":
		return "type symbol (" + v.String() + ")", nil
	case "string":
		s := v.String()
		if wtf8.CountUnits(s) > 28 {
			s = sliceUnits(s, 25) + "..."
		}
		if !strings.Contains(s, "'") {
			return "type string ('" + s + "')", nil
		}
		j, err := m.u.callPrimordial("JSONStringify", m.str(s))
		return "type string (" + j.String() + ")", err
	default:
		var out string
		err := m.in(name, 1021, 32, this, m.fn[name], func() error {
			switch typ {
			case "function":
				s, err := m.tpl(name).s("function ").prop(v, "name", 1021, 32).string()
				out = s
				return err
			case "object":
				m.to(name, 1023, 17)
				ctor, err := v.Get("constructor")
				if err != nil {
					return err
				}
				if ctor.ToBoolean() {
					m.to(name, 1023, 48)
					if ctor, err = v.Get("constructor"); err != nil {
						return err
					}
					m.to(name, 1023, 39)
					has, err := ctor.Has("name")
					if err != nil {
						return err
					}
					if has {
						t := m.tpl(name)
						c := t.get(v, "constructor", 1024, 40)
						out, err = t.s("an instance of ").prop(c, "name", 1024, 52).string()
						return err
					}
				}
				m.to(name, 1026, 43)
				opts, err := m.r.NewObject()
				if err != nil {
					return err
				}
				if err := opts.Set("depth", m.r.Number(-1)); err != nil {
					return err
				}
				s, err := m.inspect(v, opts)
				if err != nil {
					return err
				}
				out, err = m.tpl(name).v(s, 1026, 43).string()
				return err
			}
			m.to(name, 1034, 41)
			opts, err := m.r.NewObject()
			if err != nil {
				return err
			}
			if err := opts.Set("colors", m.boolean(false)); err != nil {
				return err
			}
			s, err := m.inspect(v, opts)
			if err != nil {
				return err
			}
			str := s.String()
			if wtf8.CountUnits(str) > 28 {
				str = sliceUnits(str, 25) + "..."
			}
			out = "type " + typ + " (" + str + ")"
			return nil
		})
		return out, err
	}
}
