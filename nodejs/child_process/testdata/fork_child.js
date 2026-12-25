// The child fork.js starts: what it does is process.argv[2].
const net = require('net');

const mode = process.argv[2];
const shape = () => [typeof process.send, typeof process.disconnect, process.connected,
                     typeof process.channel, process.channel?.constructor.name,
                     typeof process.channel?.ref, typeof process.channel?.unref].join(',');

switch (mode) {
  case 'echo':
    // Every message comes back as {echo}, until 'bye', which disconnects. The child then lives until
    // the parent, told of the end, closes its stdin: otherwise a parent that has not yet read every
    // echo reads the channel's end after the exit and the pipes' ends, and node too emits 'close'
    // before 'disconnect'.
    process.on('message', (m) => {
      if (m === 'bye') {
        process.disconnect();
        process.stdin.resume();
        return;
      }
      process.send({ echo: m });
    });
    process.send({ ready: shape(), argv: process.argv.slice(2), env: process.env.FORK_ENV ?? null,
                   cwd: require('path').basename(process.cwd()),
                   channelFd: process.env.NODE_CHANNEL_FD ?? null,
                   serialization: process.env.NODE_CHANNEL_SERIALIZATION_MODE ?? null });
    break;
  case 'types':
    // What arrives, described here, under the channel's serialization.
    process.on('message', (m) => {
      const describe = (v) => {
        if (v === null) return 'null';
        if (typeof v !== 'object') return `${typeof v}:${String(v)}`;
        const tag = Object.prototype.toString.call(v);
        const ctor = v.constructor?.name;
        if (v instanceof Map) return `${ctor}(${[...v].map(([k, x]) => `${describe(k)}=>${describe(x)}`).join(',')})`;
        if (v instanceof Set) return `${ctor}(${[...v].map(describe).join(',')})`;
        if (ArrayBuffer.isView(v)) return `${ctor}[${Array.from(v.buffer ? new Uint8Array(v.buffer, v.byteOffset, v.byteLength) : []).join(',')}]`;
        if (v instanceof Date) return `${ctor}(${v.toISOString()})`;
        if (v instanceof Error) return `${ctor}(${v.message})`;
        if (v instanceof RegExp) return `${ctor}(${v})`;
        if (Array.isArray(v)) return `[${v.map(describe).join(',')}]`;
        return `${tag}{${Object.keys(v).map((k) => `${k}:${describe(v[k])}`).join(',')}}`;
      };
      if (m === 'bye') return process.disconnect();
      process.send(describe(m));
    });
    process.send('ready');
    break;
  case 'flood':
    // n messages back to back, then a large one.
    process.on('message', ({ n, size }) => {
      for (let i = 0; i < n; i++) process.send(i);
      process.send('x'.repeat(size), () => process.disconnect());
    });
    break;
  case 'exit':
    process.exit(Number(process.argv[3]));
    break;
  case 'stdout':
    console.log('child stdout', typeof process.send);
    console.error('child stderr');
    process.send('sent');
    process.disconnect();
    break;
  case 'internal':
    process.on('internalMessage', (m) => process.send({ internal: m }));
    process.on('message', (m) => {
      if (m === 'bye') return process.disconnect();
      process.send({ message: m });
    });
    process.send('ready');
    break;
  case 'disconnect-events':
    process.on('disconnect', () => {
      console.log('child saw disconnect', process.connected, typeof process.channel);
    });
    process.send('ready');
    break;
  case 'send-after-disconnect':
    process.disconnect();
    process.on('error', (e) => console.log('child error', e.code, e.message));
    console.log('child send returns', process.send('late', (e) => console.log('child send cb', e?.code)));
    break;
  case 'unref':
    // An unref'd channel does not keep the child alive.
    process.channel.unref();
    console.log('child unref');
    break;
  case 'server':
    // The handle with 'server' is a net.Server: it answers each connection with its name, then closes.
    process.on('message', (m, h) => {
      if (m === 'server') {
        print(h instanceof net.Server, h.listening);
        h.once('connection', (s) => {
          s.end('child server answered');
          h.close(() => process.send('server closed'));
        });
        process.send('server listening');
      } else if (m === 'socket') {
        const parts = [h instanceof net.Socket, h.readable, h.writable, typeof h.remotePort];
        let got = '';
        h.on('data', (d) => { got += d; });
        h.on('end', () => {
          h.end(`child socket read ${got}`);
          process.send(`socket ${parts.join(',')}`);
        });
        process.send('socket received');
      } else if (m === 'bye') {
        process.disconnect();
      }
    });
    process.on('message', (m, h) => {
      if (typeof m === 'object' && m.cmd === 'dgram') {
        print(h.constructor.name, h.type);
        h.once('message', (msg, rinfo) => {
          h.send(`child dgram got ${msg}`, rinfo.port, rinfo.address, () => {
            h.close(() => process.send('dgram closed'));
          });
        });
        process.send('dgram ready');
      }
    });
    process.send('ready');
    break;
  default:
    throw new Error(`unknown mode ${mode}`);
}

function print(...a) {
  process.send(`print ${a.map(String).join(' ')}`);
}
