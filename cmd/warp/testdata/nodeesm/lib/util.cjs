const { greet } = require('greeter');
exports.shout = (s) => s.toUpperCase();
exports.viaRequire = greet('require');
