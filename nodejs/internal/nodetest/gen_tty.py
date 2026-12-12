# python3 gen_tty.py <node> <case.js>...: records cases for CheckChildTTY. Each runs under node with
# print() = console.log and TMP a fresh directory, as gen.js --process runs it, its stdin, stdout and
# stderr one pseudo-terminal of 80 columns and 24 rows (its controlling terminal) carrying
# <case>.stdin typed before node starts, with TERM=xterm-256color. <case>.node.tty.txt gets "exit
# <code>" and then what the terminal showed. (node has no pseudo-terminals of its own.)
import fcntl, json, os, shutil, struct, subprocess, sys, tempfile, termios

node = sys.argv[1]
for arg in sys.argv[2:]:
    file = os.path.abspath(arg)
    tmp = os.path.realpath(tempfile.mkdtemp(prefix='nodetest-'))
    prelude = os.path.join(tmp, 'prelude.js')
    os.mkdir(os.path.join(tmp, 'tmp'))
    with open(prelude, 'w') as f:
        f.write("globalThis.print = (...a) => console.log(a.map(String).join(' '));\n")
        f.write('globalThis.TMP = %s;\n' % json.dumps(os.path.join(tmp, 'tmp')))
    master, slave = os.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 80, 0, 0))
    stdin = file[:-3] + '.stdin'
    if os.path.exists(stdin):
        with open(stdin, 'rb') as f:
            os.write(master, f.read())
    env = dict(os.environ, TERM='xterm-256color')

    def ctty():
        os.setsid()
        fcntl.ioctl(0, termios.TIOCSCTTY, 0)

    p = subprocess.Popen([node, '-r', prelude, file], cwd=os.path.dirname(file), env=env,
                         stdin=slave, stdout=slave, stderr=slave, preexec_fn=ctty)
    os.close(slave)
    out = b''
    while True:
        try:
            d = os.read(master, 65536)
        except OSError:
            break
        if not d:
            break
        out += d
    code = p.wait()
    os.close(master)
    shutil.rmtree(tmp)
    with open(file[:-3] + '.node.tty.txt', 'wb') as f:
        f.write(b'exit %d\n' % code + out)
