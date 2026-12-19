// The order of the keys of the bindings' objects and their classes' prototypes, as node's C++ sets
// them (SetMethod, SetProtoMethod; a class's constructor after its prototype's methods), with what
// each platform adds (Windows's setSimultaneousAccepts and setPendingInstances). These are the
// bindings and classes whose keys are all node's; docs/87 lists what the others lack.
const binding = globalThis.internalBindingForTest ?? require('internal/test/binding').internalBinding;
const keys = (o) => Object.getOwnPropertyNames(o).join();

for (const name of ['async_context_frame', 'block_list', 'cares_wrap', 'encoding_binding', 'errors', 'http_parser',
  'js_stream', 'messaging', 'modules', 'module_wrap', 'options', 'os', 'performance', 'permission', 'pipe_wrap', 'process_wrap',
  'serdes', 'signal_wrap', 'spawn_sync', 'stream_wrap', 'string_decoder', 'symbols', 'tcp_wrap', 'tls_wrap',
  'tty_wrap', 'types', 'udp_wrap', 'url', 'url_pattern', 'uv', 'v8']) {
  print(name, keys(binding(name)));
}
for (const [b, c] of [['block_list', 'BlockList'], ['block_list', 'SocketAddress'], ['cares_wrap', 'ChannelWrap'],
  ['contextify', 'ContextifyScript'], ['http_parser', 'HTTPParser'], ['http_parser', 'ConnectionsList'],
  ['messaging', 'MessagePort'], ['messaging', 'DOMException'], ['module_wrap', 'ModuleWrap'],
  ['performance', 'Histogram'], ['pipe_wrap', 'Pipe'], ['serdes', 'Serializer'], ['serdes', 'Deserializer'],
  ['tcp_wrap', 'TCP'], ['tty_wrap', 'TTY'], ['udp_wrap', 'UDP'], ['url_pattern', 'URLPattern'],
  ['v8', 'GCProfiler']]) {
  print(`${b}.${c}.prototype`, keys(binding(b)[c].prototype));
}
// A binding's class is an API function, as a FunctionTemplate makes it: it owns arguments and caller
// (null) after its name, and any value its template has after its prototype.
for (const [b, cs] of [['block_list', ['BlockList', 'SocketAddress']],
  ['cares_wrap', ['GetAddrInfoReqWrap', 'GetNameInfoReqWrap', 'QueryReqWrap', 'ChannelWrap']],
  ['contextify', ['ContextifyScript']], ['crypto', ['SecureContext']], ['http_parser', ['HTTPParser', 'ConnectionsList']],
  ['js_stream', ['JSStream']], ['messaging', ['MessageChannel', 'MessagePort']], ['module_wrap', ['ModuleWrap']],
  ['performance', ['Histogram']], ['pipe_wrap', ['Pipe', 'PipeConnectWrap']], ['process_wrap', ['Process']],
  ['serdes', ['Serializer', 'Deserializer']], ['signal_wrap', ['Signal']],
  ['stream_wrap', ['ShutdownWrap', 'WriteWrap']], ['tcp_wrap', ['TCP', 'TCPConnectWrap']],
  ['tls_wrap', ['TLSWrap']], ['tty_wrap', ['TTY']], ['udp_wrap', ['UDP', 'SendWrap']], ['url_pattern', ['URLPattern']],
  ['v8', ['GCProfiler']], ['worker', ['Worker']], ['zlib', ['Zlib', 'BrotliEncoder', 'BrotliDecoder']]]) {
  for (const c of cs) {
    const f = binding(b)[c];
    print(`${b}.${c}`, keys(f), JSON.stringify(Object.getOwnPropertyDescriptor(f, 'caller')));
  }
}
const enqueue = binding('task_queue').enqueueMicrotask;
print('task_queue.enqueueMicrotask', keys(enqueue), enqueue.length);
// A binding's SetMethod function is no constructor: it owns only length and name.
const perf = binding('performance');
for (const k of Object.getOwnPropertyNames(perf)) {
  if (typeof perf[k] === 'function' && k !== 'Histogram') print(`performance.${k}`, keys(perf[k]), perf[k].length);
}
