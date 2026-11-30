// Annex B's RegExp.prototype.compile, as V8 runs it: any RegExp receiver (a subclass's, another
// realm's), a RegExp pattern with no flags, lastIndex reset through a throwing [[Set]].
class R extends RegExp {}; const r = new R("a", "g"); r.lastIndex = 3;
try { print(r.compile("b", "i") === r, r.source, r.flags, r.lastIndex) } catch (e) { print(e.name, e.message) }
const vm = require("vm"); const o = vm.runInNewContext("/x/");
try { print(RegExp.prototype.compile.call(o, "y").source) } catch (e) { print(e.name, e.message) }
const f = /a/; Object.defineProperty(f, "lastIndex", {writable: false});
try { f.compile("c") } catch (e) { print(e.name, e.message, f.source) }
try { RegExp.prototype.compile.call({}, "a") } catch (e) { print(e.name, e.message) }
try { /a/.compile("(") } catch (e) { print(e.name) }
try { /a/.compile("a", "gg") } catch (e) { print(e.name, e.message) }
print(String(/a/.compile()), String(/a/.compile(undefined, "g")), String(/a/.compile(null)), String(/a/.compile({toString(){return "z"}}, "m")));
const s = /s/y; print(String(s.compile(s)));
try { /a/.compile(/b/, "g") } catch (e) { print(e.name, e.message) }
const lit = () => /q/g; const a1 = lit(); a1.compile("w"); print(String(lit()), String(a1), RegExp.prototype.compile.length, RegExp.prototype.compile.name);
const t = /x(\d)/; t.compile("y(\\w)"); print(t.test("yz"), JSON.stringify("ayb".match(t)), "yk".replace(t, "[$1]"));
