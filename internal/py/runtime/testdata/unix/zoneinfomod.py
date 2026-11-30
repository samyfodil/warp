from zoneinfo import ZoneInfo, available_timezones
from datetime import datetime, timezone, timedelta
z = ZoneInfo("America/Chicago")
d = datetime(2026, 10, 31, 12, 0, tzinfo=z)
print(d, d.utcoffset(), d.tzname(), d.dst())
w = datetime(2026, 1, 15, 12, tzinfo=z)
print(w.utcoffset(), w.tzname())
print(datetime(2026, 3, 8, 2, 30, tzinfo=z).utcoffset(), datetime(2026, 11, 1, 1, 30, fold=1, tzinfo=z).tzname())
print(datetime.fromtimestamp(0, ZoneInfo("Asia/Tokyo")))
print(d.astimezone(ZoneInfo("Europe/Paris")))
print(ZoneInfo("UTC").utcoffset(None), repr(ZoneInfo("Europe/London")), "America/Chicago" in available_timezones())
try:
    ZoneInfo("No/Such_Zone")
except Exception as e:
    print(type(e).__name__)
import pickle
print(pickle.loads(pickle.dumps(z)) is z)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
