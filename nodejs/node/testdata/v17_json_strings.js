// JSON.stringify and JSON.parse of strings: every escape, lone surrogates, separators, control
// characters, long and non-ASCII strings, keys, replacers, indent, toJSON, and values that come back out.
const out = [];
const strs = ["", "a", 'q"uote', "back\\slash", "new\nline", "tab\t", "\r\n", "\b\f\v\0", "\x1f\x7f\x80\xff", "  ", "é日本語", "😀", "\ud800", "\udc00", "a\ud83d", "\ude00b", "😀", "x".repeat(200), "é".repeat(100), "</script>", "'\"`", "­​﻿", "\\u0041", "\u007f"];
function q(s) { return JSON.stringify(s); }
for (let i = 0; i < 3000; i++) q(strs[i % strs.length]);
out.push(strs.map(q).join("\n"));
out.push(strs.map(s => { const j = q(s); return JSON.parse(j) === s; }).join(""));
const o = {}; strs.forEach((s, i) => { o[s] = i; });
out.push(JSON.stringify(o).length, Object.keys(JSON.parse(JSON.stringify(o))).length);
out.push(JSON.stringify({ a: strs.slice(0, 5), b: { c: " " } }, null, 2));
out.push(JSON.stringify({ a: 1, b: 2, c: { a: 3, d: 4 } }, ["a", "c"]), JSON.stringify({ a: "x", b: 5 }, (k, v) => typeof v == "string" ? v.toUpperCase() : v), JSON.stringify([1, "é"], null, "--"));
out.push(JSON.stringify({ toJSON() { return "to\"json"; } }), JSON.stringify({ a: { toJSON(k) { return "key:" + k; } } }), JSON.stringify(new Date(0)), JSON.stringify(Symbol("s")), JSON.stringify([Symbol("s"), function () { }, undefined, NaN, -0, 1e21, 1n === 1n]));
try { JSON.stringify({ a: 1n }); } catch (e) { out.push(e.name); }
const cyc = {}; cyc.self = cyc;
try { JSON.stringify(cyc); } catch (e) { out.push(e.name + ":" + e.message.split("\n")[0].slice(0, 40)); }
out.push(JSON.stringify("𐀀x"), JSON.stringify({ "\ud800": "\udc00" }), JSON.stringify(["\u{10ffff}", "\u{1f4a9}"]));
out.push(JSON.parse('"\\ud83d\\ude00"') === "😀", JSON.parse('"\\ud800"').length, JSON.parse('"\\u0000"').charCodeAt(0), JSON.parse('{"a":"\\n\\t\\"\\\\\\/"}').a);
const big = []; for (let i = 0; i < 5000; i++) big.push({ id: i, name: "n" + i + "é", tags: ["a", "b\"" + i], nested: { x: i % 7, s: " ".repeat(i % 3) } });
const bj = JSON.stringify(big);
out.push(bj.length, bj.slice(0, 120), JSON.stringify(JSON.parse(bj)) === bj, JSON.stringify(JSON.parse(bj, (k, v) => v)) === bj);
const sp = JSON.stringify({ s: "x".repeat(70000) + "\u0001" });
out.push(sp.length, sp.slice(-12));
console.log(out.join("\n"));
