'use strict';
// V8's magic comments: `//# sourceURL=` names the code in its stack frames (getScriptNameOrSourceURL,
// an eval's origin) and `//# sourceMappingURL=` is a vm.Script's sourceMapURL; the forms V8's scanner
// takes, the ones it ignores, and the ones that clear an earlier comment, for eval, new Function,
// vm.runInThisContext and vm.Script.
const vm = require('vm');
// The file's path, also as JSON escapes it (a Windows path's backslashes doubled), is <file>.
const out = (...a) => print(...a.map((x) => String(x).split(JSON.stringify(__filename).slice(1, -1)).join("<file>")
  .split(__filename).join("<file>")));

const sites = (e) => {
  const prep = Error.prepareStackTrace;
  Error.prepareStackTrace = (err, cs) => cs;
  try {
    return e.stack;
  } finally {
    Error.prepareStackTrace = prep;
  }
};
const j = (v) => JSON.stringify(v, (k, x) => (x === undefined ? "<u>" : x));
const info = (cs) => [cs.getFileName(), cs.getScriptNameOrSourceURL(), cs.getEvalOrigin(), cs.isEval(),
  cs.getLineNumber(), cs.getColumnNumber()];
const line = (e) => e.stack.split('\n')[1].trim();

const forms = {
  eval: (src) => eval(src),
  indirect: (src) => (0, eval)(src),
  Function: (src) => new Function(`${src}return e;\n`)(),
  runInThisContext: (src) => vm.runInThisContext(src, { filename: 'v.js' }),
  Script: (src) => new vm.Script(src).runInThisContext(),
};

const comments = [
  '//# sourceURL=a.js',
  '//@ sourceURL=a.js',
  '/*# sourceURL=a.js */',
  '//#sourceURL=a.js',
  '//# sourceURL = a.js',
  '//#\tsourceURL=a.js',
  '//# sourceURL=  a.js  ',
  '//# sourceURL=a.js junk',
  '//# sourceURL="a.js"',
  "//# sourceURL=a'.js",
  '//# sourceURL=a.js\n//# sourceURL=b.js',
  '//# sourceURL=a.js\n//# sourceURL=',
  '//# sourceURL=a.js\n//# sourceURL="x"',
  '//# sourceURL=a.js\n//# sourceURL=b.js c',
  '//# sourceURL=a.js\n//# sourceURL x',
  '//# sourceURL=a.js\n//# sourceURLx=b.js',
  '"//# sourceURL=s.js"',
  '`\n//# sourceURL=t.js\n`',
  '//# sourceURL=\u00a0a.js',
  '//# sourceURL=a\u00a0b.js',
  '//# sourceURL=a\u2028',
  '//# sourceURL=a.js\r\n',
  '//# sourceURL=file:///x/y.js',
  '//# sourceURL=é.js',
  '//# sourceURL=',
  '(function () {\n//# sourceURL=inner.js\n});',
  '//# sourceMappingURL=m.map',
  '//# sourceMappingURL=m.map\n//# sourceURL=c.js',
];

for (const c of comments) {
  const src = `var e = new Error("e");\n${c}\ne;\n`;
  out('==', JSON.stringify(c));
  for (const [name, run] of Object.entries(forms)) {
    try {
      out(name, line(run(src)), j(info(sites(run(src))[0])));
    } catch (e) {
      out(name, 'threw', e.name, e.message);
    }
  }
  try {
    out("sourceMapURL", j(new vm.Script(src, { filename: "s.js" }).sourceMapURL));
  } catch (e) {
    out("sourceMapURL threw", e.name, e.message);
  }
}

const nested = 'eval("new Error(\\"n\\")\\n//# sourceURL=inner.js")\n//# sourceURL=outer.js';
out('nested', line(eval(nested)), j(info(sites(eval(nested))[0])));
const deep = 'function d() { return new Error("d"); }\nd()\n//# sourceURL=deep.js';
const e = eval(deep);
out('deep', e.stack.split('\n').slice(1, 3).map((l) => l.trim()).join(' | '));
out('deep sites', j(sites(eval(deep)).slice(0, 2).map(info)));
const fn = eval('(function named() { return new Error("f"); })\n//# sourceURL=fn.js');
out('later call', line(fn()), String(fn).length);
const origins = [
  'eval("new Error(\\"n\\")")',
  'eval("eval(\\"new Error(1)\\")")',
  'eval("new Error(\\"n\\")")\n//# sourceURL=outer.js',
  'eval("eval(\\"new Error(1)\\")\\n//# sourceURL=mid.js")',
  '(function f() { return eval("new Error(2)"); })()\n//# sourceURL=fn2.js',
];
for (const src of origins) {
  out('origin', line(eval(src)), j(info(sites(eval(src))[0])));
  out('origin vm', line(vm.runInThisContext(src, { filename: 'v.js' })),
    j(info(sites(vm.runInThisContext(src, { filename: 'v.js' }))[0])));
}
