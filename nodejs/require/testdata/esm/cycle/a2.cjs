let got;
try { require('./a1.mjs'); got = 'no error'; } catch (e) { got = e.code; }
module.exports = got;
