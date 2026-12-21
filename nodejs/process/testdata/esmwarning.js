// A .js file of ES module syntax required with require(esm) off: node warns through
// internal/process/warning's emitWarningSync (ProcessEmitWarningSync) on every such require, then
// throws the SyntaxError; when a warning listener throws, its error is thrown instead.
process.on('warning', (w) => print('warning', w.name, w.message.replace(__dirname, '$DIR')));
const load = (label) => {
  try {
    require('./esmwarning_esm.js');
    print(label, 'loaded');
  } catch (e) {
    print(label, 'caught', e.name, e.message);
  }
};
load('first');
load('second');
process.on('warning', () => { throw new Error('listener'); });
load('throwing listener');
print('end');
