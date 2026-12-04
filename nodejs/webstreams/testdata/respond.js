// ReadableStreamBYOBRequest.respond checks bytesWritten as node's controller does, unconverted:
// ERR_INVALID_ARG_VALUE for a falsy one, its RangeError past the view, and only 0 once closed.
function errStr(e) {
  return `${e.name} ${e.code} ${e.message}`;
}

async function attempt(label, answer, close) {
  let controller;
  const rs = new ReadableStream({ type: 'bytes', start(c) { controller = c; } });
  const reader = rs.getReader({ mode: 'byob' });
  const read = reader.read(new Uint8Array(8)).then((r) => `${r.done} ${r.value && r.value.byteLength}`, errStr);
  if (close) controller.close();
  try {
    controller.byobRequest.respond(answer);
    print(label, 'ok', await read);
  } catch (e) {
    print(label, errStr(e));
  }
}

(async () => {
  for (const [label, answer] of [['undefined', undefined], ['zero', 0], ['NaN', NaN], ['empty', ''], ['null', null],
    ['three', 3], ['nine', 9], ['infinity', Infinity], ['string', '4'], ['object', { valueOf() { return 2; } }]]) {
    await attempt(label, answer, false);
  }
  for (const [label, answer] of [['closed zero', 0], ['closed one', 1], ['closed string', '0'], ['closed -0', -0]]) {
    await attempt(label, answer, true);
  }
})();
