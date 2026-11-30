// path.matchesGlob over minimatch's corners, on both flavors: stars, globstars, classes, extglobs,
// braces, dots, escapes, drives and UNC roots.
const path = require('path');
const files = ['a', 'a.js', '.a', 'a/b', 'a/b/c.js', 'a/.b/c.js', '/a/b', 'b/a.js', 'a/b/c/d.js', 'abc', 'ABC.JS', 'a.b.c',
  'x/y/z', 'x//y', './a', '../a', 'a/../b', 'a/./b', '', '/', 'a b', 'a+b', 'a(b)', '[a]', 'a\\b', 'C:\\a\\b.js', 'c:/a/b.js',
  '\\\\server\\share\\x.js', '//server/share/x.js', '\\\\?\\C:\\a.js', 'é.js', '\u0130.js', '\ud83d\ude00.js', 'ab\ncd'];
const patterns = ['*', '*.js', '**', '**/*.js', 'a/**', 'a/**/c.js', '**/c.js', '?', '???', '??.js', 'a?c', '[abc]', '[a-c]*',
  '[!a]*', '[^a]*', '[[:alpha:]]*', '[[:digit:]]', '[z-a]', '[]', '[a-]', '+(a|b)', '@(a|abc)', '!(a)', '*(a|b).js', '?(a).js',
  'a.{js,b.c}', '{a,b}/**', '{1..3}', 'a/{b,c}/*', '.*', '*.*', '.a', 'a/./b', 'a/../b', 'x/**/z', 'x/*/z', '\\*', 'a\\b', 'a b',
  'a+b', 'a(b)', '\\[a\\]', '#comment', '!a', '!!a', 'C:/**', 'c:/a/*.js', 'C:\\a\\*.js', '//server/share/*.js',
  '//?/C:/*.js', '*.JS', 'É.js', '\u0130.js', '\ud83d\ude00.js', '*\n*', '**/', 'a/', '/a/**', '/**', '+(a|.b)/**',
  '!(x)/*.js', 'a/!(b)/*', '*(.a)', '@()', '!()', 'a{,.js}', '{a,a}', '{a,{b,c}}', 'a{b..d}', '{1..10..3}', '{a..c..2}'];
for (const ns of ['posix', 'win32']) {
  for (const pat of patterns) {
    const hits = [];
    for (const f of files) {
      try {
        if (path[ns].matchesGlob(f, pat)) hits.push(JSON.stringify(f));
      } catch (e) {
        hits.push(`${JSON.stringify(f)}:${e.name}`);
      }
    }
    print(ns, JSON.stringify(pat), hits.join(' '));
  }
}
for (const bad of [[1, '*'], ['a', 1], ['a', 'x'.repeat(65537)]]) {
  try { path.matchesGlob(...bad); } catch (e) { print(e.name, e.code, e.message.slice(0, 80)); }
}
