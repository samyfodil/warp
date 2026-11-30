exports.early = 'b-early';
const c = require('./c.cjs');
exports.fromB = 'b sees ' + c.fromC;
