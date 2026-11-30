'use strict';

// warp: PipeStream is the stream node builds as a net.Socket over a pipe's stream_wrap handle
// (process.stdin on a pipe or a terminal, a child process's stdio): a Duplex whose reads and writes
// go to a Go handle (nodejs/internal/streamwrap). A read side reads while the stream wants data
// and stops when push() says the buffer is full; a write side writes each chunk in order, and its
// end closes the pipe. node's net.Socket is not ported; this is the part of it pipes use (reading,
// writing, end, destroy, ref / unref, and the 'close' event with its hadError argument).

const {
  ObjectDefineProperty,
} = primordials;

const { Duplex, Writable } = require('stream');
const { Buffer } = require('buffer');
const { ErrnoException } = require('internal/errors');

const kReading = Symbol('kReading');

let uv;
function toError(code, syscall) {
  uv ??= internalBinding('uv');
  return new ErrnoException(uv[`UV_${code}`], syscall);
}

class PipeStream extends Duplex {
  constructor({ readHandle = null, writeHandle = null, fd, ...options } = {}) {
    super({
      ...options,
      readable: readHandle !== null,
      writable: writeHandle !== null,
      allowHalfOpen: true,
      emitClose: false,
      autoDestroy: true,
    });
    this._readHandle = readHandle;
    this._writeHandle = writeHandle;
    this[kReading] = false;
    this._handle = readHandle || writeHandle;
    if (fd !== undefined) this.fd = fd;
    if (readHandle !== null) {
      readHandle.onread = (err, chunk) => this._onread(err, chunk);
    } else {
      // A write-only pipe: its readable side has ended, as net.Socket's does with readable: false.
      this.push(null);
      this.read(0);
    }
  }

  _onread(err, chunk) {
    if (chunk !== null) {
      this.bytesRead = (this.bytesRead || 0) + chunk.length;
      if (!this.push(chunk)) {
        this[kReading] = false;
        this._readHandle.readStop();
      }
      return;
    }
    this[kReading] = false;
    if (err !== null) {
      this.destroy(toError(err, 'read'));
      return;
    }
    this.push(null);
  }

  _read(n) {
    if (!this[kReading] && this._readHandle !== null) {
      this[kReading] = true;
      this._readHandle.readStart();
    }
  }

  _write(chunk, encoding, cb) {
    if (typeof chunk === 'string') chunk = Buffer.from(chunk, encoding);
    this._writeHandle.writeBuffer(chunk, (err) => cb(err === null ? null : toError(err, 'write')));
  }

  _final(cb) {
    this._writeHandle.shutdown((err) => cb(err === null ? null : toError(err, 'shutdown')));
  }

  _destroy(err, cb) {
    if (this._readHandle !== null) {
      this._readHandle.readStop();
      this._readHandle.close();
    }
    if (this._writeHandle !== null) this._writeHandle.close();
    cb(err);
    process.nextTick(() => this.emit('close', err != null));
  }

  pause() {
    // A paused stream stops reading at the source, so it does not keep the loop alive, as a
    // net.Socket's readStop does.
    if (this[kReading] && this._readHandle !== null) {
      this[kReading] = false;
      this._readHandle.readStop();
    }
    return super.pause();
  }

  ref() {
    this._readHandle?.ref();
    this._writeHandle?.ref();
    return this;
  }

  unref() {
    this._readHandle?.unref();
    this._writeHandle?.unref();
    return this;
  }

  destroySoon() {
    if (this.writable) this.end();
    if (this.writableFinished) this.destroy();
    else this.once('finish', this.destroy);
  }
}

ObjectDefineProperty(PipeStream.prototype, 'pending', {
  __proto__: null,
  get() { return false; },
  configurable: true,
});

// FdWriteStream writes each chunk to the fd synchronously, before its callback, as node's stdio
// streams do on files, pipes and terminals (SyncWriteStream, and net.Socket / tty.WriteStream on a
// blocking handle). The writes go through the process's stdio binding, so an embedder's
// redirection of stderr (eventloop.WithStderr) applies.
let writeFd;
class FdWriteStream extends Writable {
  constructor(fd, options) {
    super({ ...options, autoDestroy: true });
    writeFd ??= internalBinding('stdio').writeFd;
    this.fd = fd;
  }

  _write(chunk, encoding, cb) {
    try {
      writeFd(this.fd, chunk);
    } catch (err) {
      cb(err);
      return;
    }
    cb();
  }
}

module.exports = {
  PipeStream,
  FdWriteStream,
};
