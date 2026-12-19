'use strict';
// internal/source_map/source_map's SourceMap as module.SourceMap: its shape, the constructor's checks
// and the reads it makes of a payload, the mappings' decoding (VLQ edge cases, sections, names,
// sources), findEntry and findOrigin, payload and lineLengths; with node's frames.
const { SourceMap } = require('module');
const { kMappings } = globalThis.sourceMapInternals ?? require('internal/source_map/source_map');

const frames = (stack) => String(stack).split('\n').slice(1)
  .filter((l) => /node:internal\/source_map\//.test(l))
  .map((l) => l.trim()).join(' | ');
const show = (e) => `${e?.name} ${e?.code} ${e?.message} | ${frames(e?.stack)}`;
const j = (v) => JSON.stringify(v, (k, x) => (x === undefined ? '<u>' : typeof x === 'symbol' ? String(x) : x));
const t = (label, f) => {
  try {
    print(label, 'ok', j(f()));
  } catch (e) {
    print(label, show(e));
  }
};
const spy = (o, name) => new Proxy(o, {
  get(target, k, recv) {
    print('get', name, typeof k === 'symbol' ? `[${k.description}]` : k);
    return Reflect.get(target, k, recv);
  },
  ownKeys(target) {
    print('ownKeys', name);
    return Reflect.ownKeys(target);
  },
  getOwnPropertyDescriptor(target, k) {
    print('gopd', name, typeof k === 'symbol' ? `[${k.description}]` : k);
    return Reflect.getOwnPropertyDescriptor(target, k);
  },
});

print('class', SourceMap.name, SourceMap.length, typeof SourceMap.prototype, String(SourceMap).startsWith('class'));
for (const k of Reflect.ownKeys(SourceMap.prototype)) {
  const d = Object.getOwnPropertyDescriptor(SourceMap.prototype, k);
  const v = d.get ?? d.value;
  print('desc', String(k), d.get ? 'get' : 'value', v.name, v.length, d.enumerable, d.configurable, d.writable);
}

t('call', () => SourceMap({}));
t('no payload', () => new SourceMap());
t('null payload', () => new SourceMap(null));
t('string payload', () => new SourceMap('x'));
t('no sources', () => new SourceMap({}));
t('sources not array', () => new SourceMap({ sources: 5, mappings: '' }).findEntry(0, 0));
t('no mappings', () => new SourceMap({ sources: [] }).findEntry(0, 0));
t('null options', () => new SourceMap({ sources: [], mappings: '' }, null));
t('number options', () => new SourceMap({ sources: [], mappings: '' }, 5).lineLengths);
t('lineLengths', () => {
  const lengths = [3, 4];
  const sm = new SourceMap({ sources: [], mappings: '' }, { lineLengths: lengths });
  const a = sm.lineLengths;
  a.push(9);
  lengths.push(7);
  return [a, sm.lineLengths, a === sm.lineLengths];
});
t('lineLengths empty', () => new SourceMap({ sources: [], mappings: '' }, { lineLengths: [] }).lineLengths);
t('lineLengths not array', () => new SourceMap({ sources: [], mappings: '' }, { lineLengths: { length: 2 } }).lineLengths);

const basic = {
  version: 3,
  file: 'out.js',
  sources: ['a.js', 'b.js'],
  sourcesContent: ['const a = 1;\n', null],
  names: ['foo', 'bar'],
  mappings: 'AAAA,IAAIA;;CACC,GAAGC,KAAK;ACAR',
  extra: [1, [2]],
};
t('payload reads', () => new SourceMap(spy(basic, 'payload')).findEntry(0, 0));
t('payload clone', () => {
  const sm = new SourceMap(basic);
  const p = sm.payload;
  p.sources.push('c.js');
  p.extra[1].push(3);
  const q = sm.payload;
  return [p === q, q.sources, q.extra, q.extra[1] === basic.extra[1], q.sources === basic.sources,
    Object.getPrototypeOf(q) === Object.prototype];
});
const sm = new SourceMap(basic);
for (const [l, c] of [[0, 0], [0, 3], [0, 4], [0, 9], [1, 0], [2, 0], [2, 1], [2, 2], [2, 4], [2, 6], [2, 11],
  [2, 15], [3, 0], [3, 1], [4, 0], [-1, 5], [0, -1], [NaN, 0], ['2', '4'], [2.5, 0], [undefined, undefined]]) {
  t(`findEntry ${l},${c}`, () => sm.findEntry(l, c));
}
for (const [l, c] of [[1, 1], [1, 5], [3, 2], [3, 9], [3, 12], [3, 16], [4, 1], [0, 0], [5, 5], ['3', '3']]) {
  t(`findOrigin ${l},${c}`, () => sm.findOrigin(l, c));
}
t('findEntry this', () => SourceMap.prototype.findEntry.call({}, 0, 0));
t('payload this', () => Object.getOwnPropertyDescriptor(SourceMap.prototype, 'payload').get.call({}));
t('mappings', () => sm[kMappings]);
t('mappings same', () => sm[kMappings] === sm[kMappings]);

const map = (mappings, extra) => new SourceMap({ sources: ['s.js', 't.js'], names: ['n0', 'n1', 'n2'], mappings, ...extra });
for (const m of ['', ';', ';;', ',', ',,', 'A', 'AA', 'AAA', 'AAAAA', 'AAAAAA', 'AAAAAAA', 'A;A', 'D,C', 'C,D',
  'B', 'BAAA', 'AAAB', 'AAAAB', 'AAAAD', 'gB', '/', '+', 'g', '!', 'A!A', 'AC!A', 'gggggggB', 'ggggggggggB',
  '//////D', 'AAAA;CAAC;DAAD', 'EAAA,AAAA', 'AAAA,AAAA', 'IAAA,EAAA,AAAA', 'ACAA,ACAA,ADAA', 'ADAA', 'AEAA',
  'AAAAC,AAAAC,AAAAC', 'zzzzzzz', 'ÿ', 'A\uD800A', 'kB;;;Q']) {
  t(`mappings ${JSON.stringify(m)}`, () => map(m)[kMappings]);
}
t('names reads', () => map('AAAAA,CAAAC,CAAA', { names: spy(['x', 'y'], 'names') })[kMappings]);
t('names holes', () => map('AAAAA,CAAAC,CAAAC', { names: ['x', , 'z'] })[kMappings]);
t('names values', () => map('AAAAA,CAAAC,CAAAC,CAAAC', { names: [1, null, {}, undefined] })[kMappings]);
t('sources values', () => new SourceMap({ sources: [1, null, 'x'], mappings: 'AAAA,ACAA,ACAA,ACAA,AHAA' })[kMappings]);
t('sources reads', () => new SourceMap({ sources: spy(['a', 'b'], 'sources'), sourcesContent: spy(['A', ''], 'content'),
  mappings: 'AAAA,ACAA' }).findEntry(0, 1));
t('no names', () => new SourceMap({ sources: ['a'], mappings: 'AAAAA' })[kMappings]);

const sections = {
  version: 3,
  sections: [
    { offset: { line: 2, column: 5 }, map: { sources: ['x.js'], names: ['nx'], mappings: 'AAAAA,CAAC;AACA' } },
    { offset: { line: 0, column: 0 }, map: { sources: ['y.js'], mappings: 'AAAA,EAAE' } },
  ],
};
t('sections', () => new SourceMap(sections)[kMappings]);
t('sections findEntry', () => new SourceMap(sections).findEntry(2, 6));
t('sections reads', () => new SourceMap({
  sections: spy([spy({ offset: spy({ line: 1, column: 1 }, 'offset'), map: spy({ sources: ['z'], mappings: 'AAAA' }, 'map') }, 'section')], 'sections'),
})[kMappings]);
t('sections string offset', () => new SourceMap({
  sections: [{ offset: { line: '1', column: '2' }, map: { sources: ['z'], mappings: 'AAAA,CAAA;AAAA' } }],
})[kMappings]);
t('sections missing offset', () => new SourceMap({ sections: [{ map: { sources: [], mappings: '' } }] }));
t('sections not array', () => new SourceMap({ sections: { length: 1, 0: { offset: { line: 0, column: 0 }, map: { sources: [], mappings: 'A' } } } })[kMappings]);
t('sort stable', () => new SourceMap({ sources: ['a', 'b'], mappings: 'CAAA,AACA,DAAC,AAAA' })[kMappings]);
t('instance keys', () => Reflect.ownKeys(new SourceMap({ sources: [], mappings: '' })));
class Sub extends SourceMap {}
t('subclass', () => new Sub({ sources: ['q'], mappings: 'AAAA' }).findEntry(0, 0));
