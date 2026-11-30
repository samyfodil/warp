# client.py <port> <route> <count> <ref file>: sends <count> sequential GETs of the route (html or
# json) to benchserver.py, one connection each, reading every body; it waits up to 600 s for the
# server to listen. Every response (status, headers but Date, body) must equal the reference: the
# first response becomes the reference file when it does not exist yet. Exit 1 on a mismatch.
import errno
import http.client
import sys
import time

ROUTES = {
    "html": "/catalog/books-2026/?q=a%3Cb%26c",
    "json": "/api/status/?q=a%3Cb%26c",
}


def get(port, target):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=600)
    try:
        for _ in range(2000):
            try:
                conn.connect()
                break
            except OSError as e:
                # Every request is a connection: on macOS the ones in TIME_WAIT can use up the
                # ephemeral ports for a moment. The server waits in accept meanwhile.
                if e.errno != errno.EADDRNOTAVAIL:
                    raise
                time.sleep(0.05)
        conn.request("GET", target)
        resp = conn.getresponse()
        body = resp.read()
        headers = [f"{k}: {v}" for k, v in resp.getheaders() if k.lower() != "date"]
        return f"{resp.status}\n" + "\n".join(headers) + "\n\n" + body.decode("utf-8", "replace")
    finally:
        conn.close()


def main():
    port, route, count, ref = int(sys.argv[1]), sys.argv[2], int(sys.argv[3]), sys.argv[4]
    target = ROUTES[route]
    deadline = time.monotonic() + 600
    while True:
        try:
            first = get(port, target)
            break
        except OSError:
            if time.monotonic() > deadline:
                sys.exit(f"client: no server on port {port}")
            time.sleep(0.05)
    try:
        with open(ref, encoding="utf-8") as f:
            want = f.read()
    except FileNotFoundError:
        with open(ref, "w", encoding="utf-8") as f:
            f.write(first)
        want = first
    bad = 0
    for i in range(count):
        got = first if i == 0 else get(port, target)
        if got != want:
            bad += 1
            if bad == 1:
                sys.stderr.write(f"client: response {i} differs from {ref}:\n{got}\n")
    if bad:
        sys.exit(f"client: {bad} of {count} responses differ")


main()
