# json dumps and loads (pyperformance's json_dumps / json_loads workloads): nested dicts, lists,
# strings with escapes, ints and floats, through the json module (the _json accelerator when on).
import json
import sys
import time

EMPTY = ({}, 2000)
SIMPLE = ({"key1": 0, "key2": True, "key3": "value", "key4": "foo", "key5": "string"}, 1000)
NESTED = ({"key1": 0, "key2": SIMPLE[0], "key3": "value", "key4": [1, 2.5, "3", None, False],
           "key5": "string é\n\"quoted\"", "key6": {"a": [{"b": i, "c": -i * 1.25} for i in range(8)]}}, 1000)
HUGE = ([NESTED[0]] * 100, 10)


def bench(n):
    total = 0
    for _ in range(n):
        for obj, reps in (EMPTY, SIMPLE, NESTED, HUGE):
            for _ in range(reps):
                s = json.dumps(obj)
                total += len(s)
                back = json.loads(s)
                total += len(back)
        total += len(json.dumps(NESTED[0], indent=2, sort_keys=True))
    return total


if __name__ == "__main__":
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 20
    t = time.perf_counter()
    r = bench(n)
    print("json_bench", round(time.perf_counter() - t, 4), r)
