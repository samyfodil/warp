exports.early = 'r-early';
try {
  exports.seen = require('./m.mjs').seen;
} catch (e) {
  exports.seen = e.code + ' ' + e.message.split(process.cwd()).join('$DIR');
}
