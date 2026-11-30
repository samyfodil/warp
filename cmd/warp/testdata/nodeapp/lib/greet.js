const { EventEmitter } = require('events');
module.exports = class Greeter extends EventEmitter {
  hi(name) { this.emit('hi', name); }
};
