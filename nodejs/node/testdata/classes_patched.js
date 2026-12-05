// The classes' constructors call what node's do: with Function.prototype.apply and call wrapped, and
// then throwing, each builds its instance from its arguments, and only EventEmitter's init.call (in
// EventEmitterAsyncResource's super()) meets the patch.
'use strict';
const fs = require('fs');
const events = require('events');
const crypto = require('crypto');
const dc = require('diagnostics_channel');

let channels = 0;
const tries = {
  URL: () => new URL('http://a/').href,
  URLSearchParams: () => new URLSearchParams('a=1').get('a'),
  Blob: () => new Blob(['xy']).size,
  TextEncoder: () => new TextEncoder().encoding,
  TextDecoder: () => new TextDecoder('latin1').encoding,
  Headers: () => new Headers({ a: '1' }).get('a'),
  Response: () => new Response('x').status,
  MessageEvent: () => new MessageEvent('m', { data: 5 }).data,
  ReadableStream: () => typeof new ReadableStream().getReader,
  AbortController: () => new AbortController().signal.aborted,
  Dirent: () => typeof fs.readdirSync(__dirname, { withFileTypes: true })[0].isFile(),
  KeyObject: () => crypto.createSecretKey(Buffer.alloc(4)).symmetricKeySize,
  Channel: () => dc.channel('patched' + channels++).name.startsWith('patched'),
  EventEmitterAsyncResource: () => new events.EventEmitterAsyncResource({ name: 'x' }).asyncResource.constructor.name,
};

const names = Object.keys(tries);
const lines = [];
function run(label) {
  for (let i = 0; i < names.length; i++) {
    let r;
    try {
      r = tries[names[i]]();
    } catch (e) {
      r = 'threw ' + e.message;
    }
    lines[lines.length] = label + ' ' + names[i] + ' ' + r;
  }
}

run('plain');
const { apply, call } = Function.prototype;
let seen = [];
let leaked;
Function.prototype.apply = function(t, a) {
  seen.push(this.name);
  leaked ??= this;
  return Reflect.apply(this, t, a);
};
Function.prototype.call = function(t, ...a) {
  seen.push(this.name);
  leaked ??= this;
  return Reflect.apply(this, t, a);
};
run('wrapped');
Function.prototype.apply = apply;
Function.prototype.call = call;
lines[lines.length] = 'apply and call seen ' + seen.join() + ' ' + typeof leaked;

Function.prototype.apply = function() { throw new Error('apply patched'); };
Function.prototype.call = function() { throw new Error('call patched'); };
run('throwing');
Function.prototype.apply = apply;
Function.prototype.call = call;
for (const l of lines) print(l);
