// Writes libsrc.gz: the source of each of node's lib scripts that warp's Go names ("node:<id>" in a
// Go file of the nodejs module, tests aside), as node v23.11.1 holds it, after the ids of all of
// node's scripts. Run it with node v23.11.1 from this directory:
//
//	node --expose-internals libsrc.gen.js
//
// The archive is records of a key, a NUL, a value and a NUL: first "" and the ids, one per line,
// then each script's id and source, in the order of the ids.
"use strict";
const fs = require("fs");
const path = require("path");
const zlib = require("zlib");
const { internalBinding } = require("internal/test/binding");

const natives = internalBinding("builtins").natives;
const named = new Set();
(function walk(dir) {
	for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
		const p = path.join(dir, e.name);
		if (e.isDirectory()) {
			walk(p);
		} else if (e.name.endsWith(".go") && !e.name.endsWith("_test.go")) {
			for (const m of fs.readFileSync(p, "utf8").matchAll(/"node:([A-Za-z0-9_./-]+)"/g)) {
				named.add(m[1]);
			}
		}
	}
})(path.join(__dirname, "..", ".."));

// amaro's bundle holds its wasm in base64 on one line, which no error is thrown at; the module is
// nodejs/internal/amaro's amaro.wasm.gz, so the line keeps an empty string in its place.
function source(id) {
	if (id !== "internal/deps/amaro/dist/index") {
		return natives[id];
	}
	return natives[id].replace(/(var bytes = Buffer2\.from\(")[A-Za-z0-9+/=]*(", "base64"\);)/, "$1$2");
}

const ids = Object.keys(natives).sort();
let out = "\0" + ids.join("\n") + "\0";
for (const id of ids) {
	if (named.has(id)) {
		out += id + "\0" + source(id) + "\0";
	}
}
fs.writeFileSync(path.join(__dirname, "libsrc.gz"), zlib.gzipSync(out, { level: 9 }));
