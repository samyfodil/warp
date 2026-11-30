
(async () => {
  const reader = new ReadableStream().getReader();
  reader.releaseLock();
  print('released', errorsMade());
  await reader.closed.catch(() => print('asked', errorsMade()));
  const used = new ReadableStream().getReader();
  const seen = used.closed.catch(() => {});
  used.releaseLock();
  print('reaction attached', errorsMade());
  await seen;
  const writer = new WritableStream().getWriter();
  writer.releaseLock();
  print('writer released', errorsMade());
  const ready = await writer.ready.catch((e) => e);
  print('ready asked', errorsMade());
  const closed = await writer.closed.catch((e) => e);
  print('closed asked', errorsMade(), ready === closed);
})();
