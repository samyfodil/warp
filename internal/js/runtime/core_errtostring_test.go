//go:build amd64 || arm64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
)

// TestCoreErrorToString: Error.prototype.toString answers in machine code for an own or inherited
// string name and message, each missing or empty; a name or message that is no string, an accessor,
// a Proxy and a function receiver are Go's and answer as it does.
func TestCoreErrorToString(t *testing.T) {
	w := uint64(coreout.WholeErrorPrototypeToString)
	runCoreCases(t, []coreCase{
		{`var t = Error.prototype.toString;
			[String(new Error('boom')), String(new TypeError('bad')), String(new Error()), String(new RangeError('')), t.call({}), t.call({name: 'N'}), t.call({message: 'M'}),
			t.call({name: '', message: 'M'}), t.call({name: 'N', message: ''}), t.call({name: 'é', message: '☃'}), t.call({name: 'é', message: '☃'}).length,
			t.call(Object.create({name: 'Up', message: 'down'})), t.call({name: undefined, message: undefined}), t.call({name: '', message: ''}).length,
			(function () { try { t.call(5) } catch (e) { return e instanceof TypeError } })()].join('|')`,
			"Error: boom|TypeError: bad|Error|RangeError|Error|N|Error: M|M|N|é: ☃|4|Up: down|Error|0|true", w, false},
		{`var t = Error.prototype.toString;
			[t.call({name: 5, message: 'm'}), t.call({get name() { return 'G' }}), t.call(new Proxy({}, {})), t.call(Object.assign(function f() {}, {message: 'fm'}))].join('|')`,
			"5: m|G|Error|f: fm", w, true},
	})
}
