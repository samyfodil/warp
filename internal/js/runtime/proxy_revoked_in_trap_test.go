package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// A proxy trap may revoke its own proxy. [[Get]] does not notice: 10.5.8 reads handler and target
// at steps 1 and 4, before calling the trap, so a self-revoking get trap returns its value normally.
//
// The revocation is observable at the caller's next step. `new p()`: Get(p,"prototype") returns
// undefined, so GetPrototypeFromConstructor (10.1.14) step 3.a asks for GetFunctionRealm(p), and
// GetFunctionRealm (10.2.5) step 3.a throws a TypeError if obj.[[ProxyHandler]] is null.
func TestProxyRevokedByItsOwnTrap(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// `new p()` reads p.prototype through the get trap, which revokes; the non-object result then
		// sends GetPrototypeFromConstructor into GetFunctionRealm(p).
		{"construct through a self-revoking get trap throws", `(function(){
			var h = Proxy.revocable(function(){}, { get: function(){ h.revoke() } });
			try { new h.proxy() } catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// A plain read does not throw: [[Get]] captured the target before the trap ran.
		// (Object.prototype.toString on such a proxy depends on this:
		// built-ins/Object/prototype/toString/proxy-revoked-during-get-call.js.)
		{"a plain read through a self-revoking trap still returns the trap result", `(function(){
			var h = Proxy.revocable({ x: 1 }, { get: function(){ h.revoke(); return 42 } });
			return h.proxy.x })()`, value.Number(42)},
		{"toString on a self-revoking array proxy is still [object Array]", `(function(){
			var h = Proxy.revocable([], { get: function(){ h.revoke() } });
			return Object.prototype.toString.call(h.proxy) === "[object Array]" ? 1 : -1 })()`, value.Number(1)},

		// controls: this must not become "proxies throw more often".
		{"an ordinary proxy read still works", `(function(){
			return new Proxy({ x: 7 }, {}).x })()`, value.Number(7)},
		{"a get trap that does not revoke still works", `(function(){
			return new Proxy({ x: 1 }, { get: function(){ return 9 } }).x })()`, value.Number(9)},
		{"a read BEFORE revocation still works", `(function(){
			var h = Proxy.revocable({ y: 2 }, {});
			var v = h.proxy.y; h.revoke(); return v })()`, value.Number(2)},
		{"a read AFTER revocation still throws", `(function(){
			var h = Proxy.revocable({ y: 2 }, {}); h.revoke();
			try { h.proxy.y } catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"the non-configurable invariant still fires", `(function(){
			var t = {}; Object.defineProperty(t, "k", { value: 1, writable: false, configurable: false });
			try { new Proxy(t, { get: function(){ return 2 } }).k } catch (e) { return e instanceof TypeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
	}
	runTierCases(t, cases)
}
