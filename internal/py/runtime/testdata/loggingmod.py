def mix21(n):
    t = 0
    for i in range(n):
        t += i * 73 % 61
    return t


print(mix21(103))

import logging, sys, io, threading, string

logging.basicConfig(level=logging.DEBUG, format='%(levelname)s:%(name)s:%(message)s', stream=sys.stdout)
log = logging.getLogger('app')
log.debug('debug %d', 1)
log.info('info')
log.warning('warn %s', 'x')
child = logging.getLogger('app.sub')
child.error('err from %s', child.name)
buf = io.StringIO()
h = logging.StreamHandler(buf)
h.setFormatter(logging.Formatter('[%(levelname)s] %(funcName)s %(lineno)d %(module)s %(message)s'))
log.addHandler(h)


def work():
    log.info('in work')


work()
log.removeHandler(h)
print(buf.getvalue(), end='')
print(logging.getLevelName(30), logging.getLevelName('ERROR'), log.isEnabledFor(5), log.getEffectiveLevel())
fmt = logging.Formatter('{levelname}|{message}', style='{')
r = logging.LogRecord('n', logging.INFO, 'p.py', 3, 'hello %s', ('w',), None)
print(fmt.format(r), r.getMessage(), logging.Formatter('$levelname-$message', style='$').format(r))
la = logging.LoggerAdapter(log, {'k': 'v'})
la.info('adapted')
logging.disable(logging.INFO)
log.info('hidden')
logging.disable(logging.NOTSET)
with_filter = logging.getLogger('filtered')
with_filter.addFilter(lambda rec: 'keep' in rec.getMessage())
with_filter.warning('drop this')
with_filter.warning('keep this')

results = []
lock = threading.Lock()


def worker(n):
    with lock:
        results.append(n * n)


ts = [threading.Thread(target=worker, args=(i,)) for i in range(4)]
for t in ts:
    t.start()
for t in ts:
    t.join()
print(sorted(results), threading.current_thread().name, threading.active_count(), lock.locked())
rl = threading.RLock()
with rl:
    with rl:
        print('reentrant ok')
ev = threading.Event()
print(ev.is_set(), ev.wait(0))
ev.set()
print(ev.wait(), lock.acquire(blocking=False), lock.acquire(blocking=False))
loc = threading.local()
loc.x = 5
print(loc.x)

f = string.Formatter()
print(f.format('{0}-{name}-{1:>4}-{obj[k]}-{x.real}', 'a', 7, name='n', obj={'k': 'v'}, x=3))
print(list(f.parse('a{b!r:>3}c{{d}}')), f.format('{}{}', 1, 2), f.format('{:{w}}|', 'x', w=4))
