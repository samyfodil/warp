exports.early = 'cj-early';
try {
  exports.seen = require('./cm.mjs').seen;
} catch (e) {
  exports.seen = e.code + ' ' + e.message.split(process.cwd()).join('$DIR');
}
