// Copyright Joyent, Inc. and other Node contributors.
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to permit
// persons to whom the Software is furnished to do so, subject to the
// following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN
// NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM,
// DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR
// OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE
// USE OR OTHER DEALINGS IN THE SOFTWARE.

'use strict';

// warp: Node v23.11.1's lib/tty.js. node builds both streams as a net.Socket over a TTY handle,
// and net is not ported: ReadStream here is a PipeStream reading the fd (internal/stream_handle),
// and WriteStream a Writable that writes the fd synchronously, which is what node's does too (it
// sets its TTY handle blocking). The rest (isRaw / setRawMode, columns / rows, getColorDepth,
// hasColors, the cursor helpers) is node's. The 'resize' event is not emitted: there is no
// SIGWINCH handling.

const {
  NumberIsInteger,
  ObjectSetPrototypeOf,
  ReflectConstruct,
} = primordials;

const { PipeStream, FdWriteStream } = require('internal/stream_handle');
const { isTTY, getWindowSize, setRawMode } = internalBinding('tty_wrap');
const { openReader } = internalBinding('stdio');
const {
  ErrnoException,
  codes: {
    ERR_INVALID_FD,
  },
} = require('internal/errors');
const {
  getColorDepth,
  hasColors,
} = require('internal/tty');

// Lazy loaded for startup performance.
let readline;
let uv;

function errno(code) {
  uv ??= internalBinding('uv');
  return uv[`UV_${code}`];
}

function isatty(fd) {
  return NumberIsInteger(fd) && fd >= 0 && fd <= 2147483647 &&
         isTTY(fd);
}

function ReadStream(fd, options) {
  if (!new.target)
    return new ReadStream(fd, options);
  if (fd >> 0 !== fd || fd < 0)
    throw new ERR_INVALID_FD(fd);

  const self = ReflectConstruct(PipeStream, [{
    readableHighWaterMark: 0,
    readHandle: openReader(fd),
    fd,
    ...options,
  }], new.target);

  self.isRaw = false;
  self.isTTY = true;
  return self;
}

ObjectSetPrototypeOf(ReadStream.prototype, PipeStream.prototype);
ObjectSetPrototypeOf(ReadStream, PipeStream);

ReadStream.prototype.setRawMode = function(flag) {
  flag = !!flag;
  const err = setRawMode(this.fd, flag);
  if (err !== 0) {
    this.emit('error', new ErrnoException(errno(err), 'setRawMode'));
    return this;
  }
  this.isRaw = flag;
  return this;
};

function WriteStream(fd) {
  if (!new.target)
    return new WriteStream(fd);
  if (fd >> 0 !== fd || fd < 0)
    throw new ERR_INVALID_FD(fd);

  // net.Socket's options: a destroyed socket emits no 'close' of its own.
  const self = ReflectConstruct(FdWriteStream, [fd, { emitClose: false }], new.target);

  const winSize = [0, 0];
  const err = getWindowSize(fd, winSize);
  if (err === 0) {
    self.columns = winSize[0];
    self.rows = winSize[1];
  }
  return self;
}

ObjectSetPrototypeOf(WriteStream.prototype, FdWriteStream.prototype);
ObjectSetPrototypeOf(WriteStream, FdWriteStream);

WriteStream.prototype.isTTY = true;

WriteStream.prototype.getColorDepth = getColorDepth;

WriteStream.prototype.hasColors = hasColors;

WriteStream.prototype._refreshSize = function() {
  const oldCols = this.columns;
  const oldRows = this.rows;
  const winSize = [0, 0];
  const err = getWindowSize(this.fd, winSize);
  if (err !== 0) {
    this.emit('error', new ErrnoException(errno(err), 'getWindowSize'));
    return;
  }
  const { 0: newCols, 1: newRows } = winSize;
  if (oldCols !== newCols || oldRows !== newRows) {
    this.columns = newCols;
    this.rows = newRows;
    this.emit('resize');
  }
};

// Backwards-compat
WriteStream.prototype.cursorTo = function(x, y, callback) {
  if (readline === undefined) readline = require('readline');
  return readline.cursorTo(this, x, y, callback);
};
WriteStream.prototype.moveCursor = function(dx, dy, callback) {
  if (readline === undefined) readline = require('readline');
  return readline.moveCursor(this, dx, dy, callback);
};
WriteStream.prototype.clearLine = function(dir, callback) {
  if (readline === undefined) readline = require('readline');
  return readline.clearLine(this, dir, callback);
};
WriteStream.prototype.clearScreenDown = function(callback) {
  if (readline === undefined) readline = require('readline');
  return readline.clearScreenDown(this, callback);
};
WriteStream.prototype.getWindowSize = function() {
  return [this.columns, this.rows];
};

module.exports = { isatty, ReadStream, WriteStream };
