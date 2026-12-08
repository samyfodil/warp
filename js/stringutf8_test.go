package js

import "testing"

// StringFromUTF8 makes a string of a buffer's bytes as they are: ASCII, two-, three- and four-byte
// sequences (the string's length and code units are UTF-16's), an empty buffer, an ill-formed
// sequence read as U+FFFD for each maximal subpart, and a part of a buffer. The string keeps its
// content when the buffer changes after.
func TestRawStringFromUTF8(t *testing.T) {
	r := newRT(t)
	utf8 := must(t)(r.NewRawFunction("utf8", func(c RawCall) (Raw, error) {
		b, ok := c.Bytes(c.Arg(0))
		if !ok {
			return Raw{}, r.ThrowTypeError("not a buffer")
		}
		return c.StringFromUTF8(b)
	}))
	if err := r.Set("utf8", utf8); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`const out = [];
		const u = a => utf8(new Uint8Array(a));
		out.push(u([104, 105]) === "hi");
		const s = u([104, 0xc3, 0xa9, 0xe2, 0x82, 0xac, 0xf0, 0x9f, 0x98, 0x80]);
		out.push(s === "hé€\u{1F600}", s.length, s.charCodeAt(1), s.charCodeAt(3), s.slice(1, 2));
		out.push(u([]) === "", u([0x61, 0xff, 0x62]) === "a�b", u([0xf0, 0x9f, 0x98]) === "�");
		out.push(u([0xed, 0xa0, 0x80]) === "���");
		const buf = new Uint8Array([120, 97, 98, 99, 121]);
		const part = utf8(buf.subarray(1, 4)); buf[2] = 122;
		out.push(part, part.length);
		out.join("|")`)).String()
	if want := "true|true|5|233|55357|é|true|true|true|true|abc|3"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// UTF8Length, NewUint8Array and WriteUTF8 make a string's UTF-8 in a new Uint8Array as node's
// TextEncoder does: ASCII, multi-byte sequences, a surrogate pair, lone surrogates as U+FFFD (as long
// as their WTF-8), a rope, an empty string, a value that is no string (nothing), and a destination
// that cuts a sequence, which takes only whole ones.
func TestRawWriteUTF8(t *testing.T) {
	r := newRT(t)
	enc := must(t)(r.NewRawFunction("enc", func(c RawCall) (Raw, error) {
		if dst, ok := c.Bytes(c.Arg(1)); ok {
			w, err := c.WriteUTF8(dst, c.Arg(0))
			return NumberRaw(float64(w)), err
		}
		n, err := c.UTF8Length(c.Arg(0))
		if err != nil {
			return Raw{}, err
		}
		u8, err := c.NewUint8Array(n)
		if err != nil {
			return Raw{}, err
		}
		b, _ := c.Bytes(u8)
		if _, err := c.WriteUTF8(b, c.Arg(0)); err != nil {
			return Raw{}, err
		}
		return u8, nil
	}))
	if err := r.Set("enc", enc); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`const out = [], show = u => Array.prototype.join.call(u, ",");
		out.push(show(enc("ab")), show(enc("é€\u{1F600}")), show(enc("x\ud800y\udfff")), show(enc("")), show(enc(5)));
		let rope = "中"; for (let i = 0; i < 3; i++) rope += "a" + i; out.push(show(enc(rope)));
		const into = (s, n) => { const d = new Uint8Array(n); return enc(s, d) + ":" + show(d); };
		out.push(into("a€b", 3), into("a\u{1F600}", 4), into("\ud800\ud800", 4), Object.getPrototypeOf(enc("x")) === Uint8Array.prototype);
		out.join("|")`)).String()
	want := "97,98|195,169,226,130,172,240,159,152,128|120,239,191,189,121,239,191,189|||" +
		"228,184,173,97,48,97,49,97,50|1:97,0,0|1:97,0,0,0|3:239,191,189,0|true"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
