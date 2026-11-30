// CommonJS: require() through package.json "exports" (the "require" condition), "imports" and
// self-reference; require() of ES modules (node 23's require(esm)); import() from CommonJS.
const dir = process.cwd();
const clean = (s) => String(s).split(dir).join('$DIR');
const show = (label, e) => print(label + ':', e.code, e.constructor.name, clean(e.message));

const esmOnly = require('esm-only');
print('facade', Object.prototype.toString.call(esmOnly), Object.keys(esmOnly).join(','), esmOnly.__esModule,
  esmOnly.default, esmOnly.named);
print('facade cached', require('esm-only') === esmOnly);
const mexp = require('mexp');
print('module.exports export', typeof mexp, mexp());
const noDefault = require('./lib/nodefault.mjs');
print('no default', Object.prototype.toString.call(noDefault), Object.keys(noDefault).join(','), noDefault.__esModule);
print('type module', require('./mod-pkg/lib.js').kind, require('./mod-pkg/plain.cjs').kind);

const dual = require('dual');
print('dual', dual.flavor, dual.fn(), require('dual/feature').feature, require('dual/package.json').name);
try { require('dual/nope'); } catch (e) { show('not exported', e); }
try { require('patterns'); } catch (e) { show('no main export', e); }
print('patterns', require('patterns/cjs/a').a);
try { require('patterns/internal/x'); } catch (e) { show('null target', e); }
print('imports', require('#internal/a').name, require('#cfg'), require('#dep').flavor);
try { require('#nope'); } catch (e) { show('import not defined', e); }
try { require('#missing'); } catch (e) { show('import target missing', e); }
print('self', require('esm-fixture/self-sub').sub, require('esm-fixture').self);
print('json', require('json-pkg/data').answer, require('./lib/data.json').json);
print('legacy', require('legacy')(), require('cjs-lib').a);

try { require('tla-pkg'); } catch (e) { show('top-level await', e); }
// The require stack ends in the main module, which is node's gen.js when the case was recorded.
const firstLines = (e) => clean(e.message.split('\n').slice(0, 3).join('\n'));
try { require('./nope'); } catch (e) { print('missing:', e.code, firstLines(e), clean(e.requireStack[0])); }
try { require('no-such-pkg'); } catch (e) { print('missing package:', e.code, firstLines(e)); }
print('cycle', require('./cycle/cj.cjs').seen);
try { require('badpkg'); } catch (e) { show('invalid target', e); }

// One import() at a time: when several are in flight, the order node settles them in is the order
// its file reads complete.
(async () => {
  print('import() from CommonJS', (await import('./lib/rel.mjs')).rel);
  print('import() resolves against its module', await require('./sub/dyn.cjs'));
  print('import() of a package', (await import('dual')).flavor);
  print('import() of CommonJS', Object.keys(await import('./lib/counter.cjs')).join(','));
})();
