import sys

events = []
def tracer(frame, event, arg):
    if frame.f_code.co_name in ("leaf", "mid", "top", "boom", "tracee"):
        events.append((event, frame.f_code.co_name))
    return tracer

def leaf(x):
    return x + 1
def mid(x):
    return leaf(x) + 1
def top(x):
    return mid(x) + 1

for i in range(5):
    top(i)
sys.settrace(tracer)
top(10)
sys.settrace(None)
print(events)
events.clear()
top(1)
print(events)

def turn_on_in_callee():
    sys.settrace(tracer)
    return leaf(0)
def caller_of_on():
    r = turn_on_in_callee()
    return r + leaf(1)
events.clear()
caller_of_on()
sys.settrace(None)
print(events)

def turn_off_in_callee():
    sys.settrace(None)
    return 1
def tracee(n):
    if n == 0:
        return turn_off_in_callee()
    return tracee(n - 1) + leaf(n)
events.clear()
sys.settrace(tracer)
tracee(3)
sys.settrace(None)
print(len(events), events[:3], events[-2:])

prof = []
def profiler(frame, event, arg):
    if frame.f_code.co_name in ("leaf", "mid", "top"):
        prof.append((event, frame.f_code.co_name))
sys.setprofile(profiler)
top(2)
sys.setprofile(None)
print(prof)

lines = []
def line_tracer(frame, event, arg):
    if frame.f_code.co_name == "leaf2":
        lines.append((event, frame.f_lineno - frame.f_code.co_firstlineno))
    return line_tracer
def leaf2(x):
    y = x + 1
    z = y + 1
    return z
def calls_leaf2():
    s = 0
    for i in range(3):
        s += leaf2(i)
    return s
calls_leaf2()
sys.settrace(line_tracer)
calls_leaf2()
sys.settrace(None)
print(lines)

def boom():
    raise ValueError("x")
exc_events = []
def exc_tracer(frame, event, arg):
    if event == "exception" and frame.f_code.co_name in ("boom", "mid_b", "top_b"):
        exc_events.append((frame.f_code.co_name, arg[0].__name__))
    return exc_tracer
def mid_b(): boom()
def top_b():
    try:
        mid_b()
    except ValueError:
        return "ok"
for _ in range(3):
    top_b()
sys.settrace(exc_tracer)
top_b()
sys.settrace(None)
print(exc_events)

def setf_trace():
    sys._getframe().f_trace = tracer
def long_runner(n):
    s = 0
    for i in range(n):
        s += leaf(i)
        if i == 2:
            sys.settrace(tracer)
    return s
events.clear()
long_runner(6)
sys.settrace(None)
print(len([e for e in events if e[1] == "leaf"]))

def recursive_traced(n):
    if n == 0:
        return 0
    return recursive_traced(n - 1) + 1
cnt = [0]
def count_tracer(frame, event, arg):
    if event == "call" and frame.f_code.co_name == "recursive_traced":
        cnt[0] += 1
    return None
for _ in range(3):
    recursive_traced(20)
sys.settrace(count_tracer)
recursive_traced(20)
sys.settrace(None)
print(cnt[0])
