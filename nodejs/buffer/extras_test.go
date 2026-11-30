package buffer

import (
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

// The Buffer API added over goja_nodejs's: the numeric constructor, the statics and prototype
// methods npm code leans on, the latin1/ascii/utf16le encodings and case-insensitive names, and the
// module's atob/btoa/kMaxLength. Expected values are Node's.
func TestBufferExtras(t *testing.T) {
	for _, native := range []bool{false, true} {
		var opts []js.Option
		if !native {
			opts = append(opts, js.WithInterpreterOnly())
		}
		vm, err := js.New(append([]js.Option{js.WithHost(hostos.Real())}, opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(vm.Close)
		if _, err := new(require.Registry).Enable(vm); err != nil {
			t.Fatal(err)
		}
		_, err = vm.RunString(`
		const buffer = require("node:buffer");
		const Buffer = buffer.Buffer;
		function eq(a, b, m) { if (a !== b) throw new Error(m + ": got " + a + ", want " + b); }

		// The deprecated numeric constructor: Buffer.alloc(n), with or without new.
		let b = new Buffer(4);
		eq(b.length, 4, "new Buffer(4).length");
		eq(b.toString("hex"), "00000000", "new Buffer(4) is zero-filled");
		eq(b instanceof Buffer, true, "new Buffer(4) instanceof Buffer");
		eq(Buffer(3).length, 3, "Buffer(3).length");
		eq(new Buffer("hi").toString(), "hi", "new Buffer(string)");

		eq(Buffer.isBuffer(Buffer.alloc(1)), true, "isBuffer(Buffer)");
		eq(Buffer.isBuffer(new Uint8Array(1)), false, "isBuffer(Uint8Array)");
		eq(Buffer.isBuffer("x"), false, "isBuffer(string)");
		eq(Buffer.byteLength("héllo"), 6, "byteLength utf8");
		eq(Buffer.byteLength("aGk=", "base64"), 2, "byteLength base64");
		eq(Buffer.byteLength(new ArrayBuffer(5)), 5, "byteLength ArrayBuffer");
		eq(Buffer.allocUnsafe(5).length, 5, "allocUnsafe");
		eq(Buffer.compare(Buffer.from("a"), Buffer.from("b")), -1, "compare <");
		eq(Buffer.compare(Buffer.from("b"), Buffer.from("a")), 1, "compare >");
		eq(Buffer.compare(Buffer.from("a"), Buffer.from("a")), 0, "compare =");
		eq(Buffer.isEncoding("UTF8"), true, "isEncoding UTF8");
		eq(Buffer.isEncoding("nope"), false, "isEncoding nope");

		// slice shares memory with the original (unlike Uint8Array's).
		const s = Buffer.from("abcdef"), sl = s.slice(1, 3);
		sl[0] = 0x7a;
		eq(s.toString(), "azcdef", "slice aliases");
		eq(sl instanceof Buffer, true, "slice is a Buffer");
		eq(s.slice(-2).toString(), "ef", "slice(-2)");

		const dst = Buffer.alloc(6, ".");
		eq(Buffer.from("xyz").copy(dst, 2), 3, "copy count");
		eq(dst.toString(), "..xyz.", "copy");
		eq(Buffer.from("hello").copy(dst, 0, 1, 3), 2, "copy range count");
		eq(dst.toString(), "elxyz.", "copy range");
		eq(Buffer.from("abc").compare(Buffer.from("abd")), -1, "buf.compare");
		eq(JSON.stringify(Buffer.from([1, 2])), '{"type":"Buffer","data":[1,2]}', "toJSON");
		eq(Buffer.alloc(5).fill("ab").toString(), "ababa", "fill string");
		eq(Buffer.alloc(3).fill(0x61).toString(), "aaa", "fill number");
		eq(Buffer.alloc(4).fill("x", 1, 3).toString("hex"), "00787800", "fill range");

		const h = Buffer.from("hello world");
		eq(h.indexOf("o"), 4, "indexOf");
		eq(h.indexOf("o", 5), 7, "indexOf from");
		eq(h.lastIndexOf("o"), 7, "lastIndexOf");
		eq(h.indexOf(Buffer.from("wor")), 6, "indexOf Buffer");
		eq(h.indexOf(0x77), 6, "indexOf byte");
		eq(h.includes("xyz"), false, "includes");
		eq(Buffer.from([1, 2, 3, 4]).swap16().toString("hex"), "02010403", "swap16");
		eq(Buffer.from([1, 2, 3, 4]).swap32().toString("hex"), "04030201", "swap32");

		eq(Buffer.from("é", "latin1").toString("hex"), "e9", "latin1 decode");
		eq(Buffer.from([0xe9]).toString("latin1"), "é", "latin1 encode");
		eq(Buffer.from([0xe9]).toString("binary"), "é", "binary alias");
		eq(Buffer.from([0xe9]).toString("ascii"), "i", "ascii drops the high bit");
		eq(Buffer.from("hi", "utf16le").toString("hex"), "68006900", "utf16le decode");
		eq(Buffer.from("68006900", "hex").toString("ucs2"), "hi", "ucs2 encode");
		eq(Buffer.from("😀", "utf16le").toString("utf16le"), "😀", "utf16le pair round trip");
		eq(Buffer.from("aGk", "base64url").toString(), "hi", "base64url");
		eq(Buffer.from("hi").toString("HEX"), "6869", "case-insensitive encoding name");

		eq(buffer.atob("aGk="), "hi", "atob");
		eq(buffer.btoa("hi"), "aGk=", "btoa");
		eq(typeof buffer.kMaxLength, "number", "kMaxLength");
		`)
		if err != nil {
			t.Fatalf("native=%v: %v", native, err)
		}
	}
}
