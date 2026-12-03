'use strict';

// warp: process.stdin, process.stdout and process.stderr, as node's
// lib/internal/bootstrap/switches/is_main_thread.js builds them: each by what its fd is. An output
// fd is a tty.WriteStream on a terminal and otherwise a stream that writes synchronously (node's
// SyncWriteStream for a file, net.Socket on a blocking pipe; here FdWriteStream for both). stdin is
// a tty.ReadStream on a terminal, an fs.ReadStream on a file, and a PipeStream on a pipe or socket
// (node's net.Socket), read by Go through the event loop; it starts paused and does not keep the
// process alive until something reads it.

const { guessHandleType } = require('internal/util');
const { FdWriteStream, PipeStream } = require('internal/stream_handle');

function dummyDestroy(err, cb) {
  cb(err);
  this._undestroy();

  // We need to emit 'close' anyway so that the closing
  // of the stream is observable. We just make sure we
  // are not going to do it twice.
  // The 'close' event is needed so that finished and
  // pipeline work correctly.
  if (!this._writableState.emitClose) {
    process.nextTick(() => {
      this.emit('close');
    });
  }
}

// node's stdout / stderr on a pipe or terminal is a net.Socket whose end() shuts the pipe down with
// a libuv request, on a handle that does not keep the process alive: 'finish' comes on a later turn
// of the loop, and only if something else keeps the loop running. This _final completes the same
// way (the stdio binding's shutdown).
function socketFinal(cb) {
  internalBinding('stdio').shutdown(this.fd, () => cb());
}

function createWritableStdioStream(fd) {
  let stream;
  // Note stream._type is used for test-module-load-list.js
  switch (guessHandleType(fd)) {
    case 'TTY': {
      const tty = require('tty');
      stream = new tty.WriteStream(fd);
      stream._type = 'tty';
      stream._final = socketFinal;
      break;
    }

    case 'FILE': {
      stream = new FdWriteStream(fd);
      stream._type = 'fs';
      break;
    }

    case 'PIPE':
    case 'TCP': {
      // net.Socket's options: a destroyed socket emits no 'close' of its own.
      stream = new FdWriteStream(fd, { emitClose: false });
      stream._type = 'pipe';
      stream._final = socketFinal;
      break;
    }

    default: {
      // Provide a dummy black-hole output for e.g. non-console
      // Windows applications.
      const { Writable } = require('stream');
      stream = new Writable({
        write(buf, enc, cb) {
          cb();
        },
      });
    }
  }

  // For supporting legacy API we put the FD here.
  stream.fd = fd;

  stream._isStdio = true;

  stream.destroySoon = stream.destroy;
  stream._destroy = dummyDestroy;
  return stream;
}

let stdin;
let stdout;
let stderr;

function getStdout() {
  stdout ??= createWritableStdioStream(1);
  return stdout;
}

function getStderr() {
  stderr ??= createWritableStdioStream(2);
  return stderr;
}

function getStdin() {
  if (stdin) return stdin;
  const fd = 0;

  switch (guessHandleType(fd)) {
    case 'TTY': {
      const tty = require('tty');
      stdin = new tty.ReadStream(fd);
      break;
    }

    case 'FILE': {
      const fs = require('fs');
      stdin = new fs.ReadStream(null, { fd: fd, autoClose: false });
      break;
    }

    case 'PIPE':
    case 'TCP': {
      const { openReader } = internalBinding('stdio');
      stdin = new PipeStream({ readHandle: openReader(fd), fd });
      // Make sure the stdin can't be `.end()`-ed
      stdin._writableState.ended = true;
      break;
    }

    default: {
      // Provide a dummy contentless input for e.g. non-console
      // Windows applications.
      const { Readable } = require('stream');
      stdin = new Readable({ read() {} });
      stdin.push(null);
    }
  }

  // For supporting legacy API we put the FD here.
  stdin.fd = fd;
  return stdin;
}

module.exports = {
  getStdin,
  getStdout,
  getStderr,
};
