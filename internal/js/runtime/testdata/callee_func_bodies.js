// How V8's CallPrinter prints a function literal it visits without printing, against node's
// (callee_func_bodies_node.txt): one "(intermediate value)" per statement of the body V8's parser
// makes, with a generator's initial yield, the initialization block of parameters that are not simple,
// and the block the rest becomes when the body declares a name in its var scope (in sloppy code a
// direct eval or a function Annex B hoists out of a block does too).
var out = [];
const t = (tag, f) => { try { f(); out.push(tag + ': none'); } catch (e) { out.push(tag + ': ' + e.message.replace(/\(intermediate value\)/g, 'I')); } };
let a = 1, b = 2;

t('fn0', () => (function () {})()());
t('fn2', () => (function () { a; b; })()());
t('gen0', () => (function* () {})()());
t('gen1', () => (function* () { a; })()());
t('gen2', () => (function* () { a; b; })()());
t('agen0', () => (async function* () {})()());
t('agen1', () => (async function* () { a; })()());
t('agen2', () => (async function* () { a; b; })()());
t('async0', () => (async function () {})()());
t('async2', () => (async function () { a; b; })()());
t('arrow2', () => (() => { a; b; })()());
t('arrowExpr', () => (() => a)()());
t('asyncArrow2', () => (async () => { a; b; })()());
t('asyncArrowExpr', () => (async () => a)()());
t('fnStrictDirective', () => (function () { 'use strict'; a; })()());
t('fnDecl', () => (function () { function q() {} a; })()());
t('fnEmpty', () => (function () { ; a; })()());
t('fnLet', () => (function () { let z = 1; a; })()());
t('fnArgs', () => (function () { arguments; a; })()());
t('fnDeclOnly', () => (function () { function q() {} })()());
t('genDeclOnly', () => (function* () { function q() {} })()());
t('simpleVar', () => (function (x) { var q; a; b; })()());

t('fnDefault', () => (function (x = 1) { a; })()());
t('fnDefault2', () => (function (x = 1) { a; b; })()());
t('fnDefault3', () => (function (x = 1, y) { a; b; b; })()());
t('genDefault', () => (function* (x = 1) { a; })()());
t('genDefaultArgs', () => (function* (x = 1, y = 2) { a; b; })()());
t('asyncDefault', () => (async function (x = 1) { a; b; })()());
t('agenDefault', () => (async function* (x = 1) { a; b; })()());
t('arrowDefault', () => ((x = 1) => { a; b; })()());
t('arrowDefaultExpr', () => ((x = 1) => a)()());
t('fnDestr', () => (function ({ x }) { a; })({})());
t('fnDestrArr', () => (function ([x]) { a; b; })([])());
t('fnRest', () => (function (...r) { a; })()());
t('fnRestPat', () => (function (...[r]) { a; b; })()());

t('varSame', () => (function (x = 1) { var x; a; })()());
t('varOther', () => (function (x = 1) { var q; a; b; })()());
t('letTop', () => (function (x = 1) { let q; a; b; })()());
t('constTop', () => (function (x = 1) { const q = 1; a; b; })()());
t('classTop', () => (function (x = 1) { class Q {} a; b; })()());
t('fnDeclTop', () => (function (x = 1) { function q() {} a; b; })()());
t('varInBlock', () => (function (x = 1) { { var q; } a; b; })()());
t('letInBlock', () => (function (x = 1) { { let q; } a; b; })()());
t('varInNested', () => (function (x = 1) { (function () { var q; }); a; b; })()());
t('varFor', () => (function (x = 1) { for (var i of []) ; a; b; })()());
t('varForIn', () => (function (x = 1) { for (var i in {}) ; a; b; })()());
t('varForHead', () => (function (x = 1) { for (var i = 0; i < 0; i++) ; a; b; })()());
t('varCatch', () => (function (x = 1) { try {} catch (e) { var q; } a; b; })()());
t('usingInBlock', () => (function (x = 1) { { using q = null; } a; b; })()());
t('argsUse', () => (function (x = 1) { arguments; a; b; })()());
t('genVar', () => (function* (x = 1) { var q; a; b; })()());
t('agenVar', () => (async function* (x = 1) { var q; a; b; })()());
t('asyncVar', () => (async function (x = 1) { var q; a; b; })()());

t('sloppyEval', () => (function (x = 1) { eval(''); a; b; })()());
t('sloppyEvalInBlock', () => (function (x = 1) { { eval(''); } a; b; })()());
t('arrowEval', () => ((x = 1) => { eval(''); a; b; })()());
t('nestedEval', () => (function (x = 1) { (() => eval(''))(); a; b; })()());
t('fnDeclBlock', () => (function (x = 1) { { function q() {} } a; b; })()());
t('fnDeclBlockParam', () => (function (q = 1) { { function q() {} } a; b; })()());
t('fnDeclBlockShadowed', () => (function (x = 1) { { let q; { function q() {} } } a; b; })()());
t('evalInClassKey', () => (function (x = 1) { (class { [eval('"k"')]() {} }); a; b; })()());
t('evalInClassMethod', () => (function (x = 1) { (class { m() { eval(''); } }); a; b; })()());

(function () {
  'use strict';
  t('strictEval', () => (function (x = 1) { eval(''); a; b; })()());
  t('strictFnDeclBlock', () => (function (x = 1) { { function q() {} } a; b; })()());
  t('strictVar', () => (function (x = 1) { var q; a; b; })()());
  t('strictLet', () => (function (x = 1) { let q; a; b; })()());
})();
