'use strict';

// warp: process.stdin, process.stdout and process.stderr, as node's
// lib/internal/bootstrap/switches/is_main_thread.js builds them: each by what its fd is. An output
// fd is a tty.WriteStream on a terminal, an FdWriteStream (node's SyncWriteStream) on a file, and
// a net.Socket over a pipe_wrap Pipe handle on a pipe or socket, as node's. stdin is a
// tty.ReadStream on a terminal, an fs.ReadStream on a file, and a net.Socket on a pipe or socket.

const { guessHandleType } = require('internal/util');
const { FdWriteStream } = require('internal/stream_handle');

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

// node's stdout / stderr on a terminal is a net.Socket whose end() shuts the handle down with a
// libuv request, on a handle that does not keep the process alive: 'finish' comes on a later turn
// of the loop, and only if something else keeps the loop running. This _final completes the same
// way (the stdio binding's shutdown).
function socketFinal(cb) {
  internalBinding('stdio').shutdown(this.fd, () => cb());
}

// An output the embedder redirected is no descriptor of the process's: it is written like a file.
function guessOutputType(fd) {
  return internalBinding('stdio').redirected(fd) ? 'FILE' : guessHandleType(fd);
}

function createWritableStdioStream(fd) {
  let stream;
  // Note stream._type is used for test-module-load-list.js
  switch (guessOutputType(fd)) {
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
      const net = require('net');

      if (process.channel && process.channel.fd === fd) {
        const { kChannelHandle } = require('internal/child_process');
        stream = new net.Socket({
          handle: process[kChannelHandle],
          readable: false,
          writable: true,
        });
      } else {
        stream = new net.Socket({
          fd,
          readable: false,
          writable: true,
        });
      }

      stream._type = 'pipe';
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
      const net = require('net');

      if (process.channel && process.channel.fd === fd) {
        stdin = new net.Socket({
          handle: process.channel,
          readable: true,
          writable: false,
          manualStart: true,
        });
      } else {
        stdin = new net.Socket({
          fd,
          readable: true,
          writable: false,
          manualStart: true,
        });
      }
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
