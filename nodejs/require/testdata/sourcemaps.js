// Source maps are off by default: a module's frames are its own positions. Once
// process.setSourceMapsEnabled(true), a module loaded after that maps its frames through its
// sourceMappingURL; one loaded before stays unmapped.
const fs = require('fs');
const path = require('path');
const map = { version: 3, file: 'gen.js', sources: ['orig.ts'], names: [], mappings: ';SAEI;;AAUA' };
const src = 'function f() {\n  throw new Error("boom");\n}\nmodule.exports = function g() { return f(); };\n//# sourceMappingURL=data:application/json;base64,' +
  Buffer.from(JSON.stringify(map)).toString('base64') + '\n';
fs.writeFileSync(path.join(TMP, 'a.js'), src);
fs.writeFileSync(path.join(TMP, 'b.js'), src);
const frames = (fn) => {
  try { fn(); } catch (e) {
    return e.stack.split('\n').slice(1, 3).map((l) => l.replace(/\(?(\/|[A-Za-z]:\\)[^:]*[/\\]/, '(').trim());
  }
};
const a = require(path.join(TMP, 'a.js'));
print(process.sourceMapsEnabled, JSON.stringify(frames(a)));
process.setSourceMapsEnabled(true);
const b = require(path.join(TMP, 'b.js'));
print(process.sourceMapsEnabled, JSON.stringify(frames(b)), JSON.stringify(frames(a)));
process.setSourceMapsEnabled(false);
print(process.sourceMapsEnabled, JSON.stringify(frames(b)));
