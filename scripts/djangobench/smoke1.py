# smoke1.py: a wider slice of Django than benchserver.py, in one process: template tags and filters,
# URL reversing, QueryDict, signing (zlib), the JSON encoder, html/text utilities, forms, cached_property
# and lazy objects, responses with cookies. Its output must equal CPython's:
#   diff <(python3.12 -I smoke1.py) <(warp py -I smoke1.py)
import datetime
import decimal
import os
import sys

root = os.path.dirname(os.path.abspath(__file__))
sys.path[:0] = [os.path.join(root, "vendor")]
from django.conf import settings

settings.configure(
    SECRET_KEY="smoke", DEBUG=False, ALLOWED_HOSTS=["*"], ROOT_URLCONF=__name__, INSTALLED_APPS=[],
    DATABASES={}, USE_I18N=False, USE_TZ=False, TIME_ZONE="UTC",
    TEMPLATES=[{"BACKEND": "django.template.backends.django.DjangoTemplates"}],
)
import django

django.setup()
from django import forms
from django.core import signing
from django.core.serializers.json import DjangoJSONEncoder
from django.http import HttpResponse, QueryDict
from django.template import Context, Engine
from django.urls import path, reverse
from django.utils import html, text, timezone, dateformat, numberformat
from django.utils.functional import cached_property, lazy, SimpleLazyObject
import json


def view(request, slug, n):
    return HttpResponse("x")


urlpatterns = [path("a/<slug:slug>/<int:n>/", view, name="v")]

eng = Engine.get_default()
t = eng.from_string(
    "{% load static %}{% autoescape on %}{{ s|upper }} {{ s|length }} {{ s|slugify }} {{ s|truncatewords:2 }}"
    " {{ f|floatformat:2 }} {{ d|date:'Y-m-d H:i' }} {{ l|join:', ' }} {{ l|first }} {{ m.k }} {{ s|default:'z' }}"
    "{% endautoescape %}{% if n > 3 %} big{% elif n %} small{% else %} none{% endif %}"
    "{% for k, v in m.items %} [{{ forloop.counter }}:{{ k }}={{ v }}]{% empty %} empty{% endfor %}"
    "{% with x=n|add:5 %} {{ x }}{% endwith %} {% url 'v' 'abc' 7 %} {{ html|safe }} {{ html }}"
    "{% filter lower %} ABC{% endfilter %} {% cycle 'a' 'b' as c %}{% firstof none n %} {% now 'Y' as yr %}{{ yr|length }}"
    "{% spaceless %} <p> <b>x</b> </p> {% endspaceless %} {% verbatim %}{{ raw }}{% endverbatim %} {% widthratio 175 200 100 %}"
)
ctx = {"s": "Hello <World> & friends of Django", "f": 3.14159, "d": datetime.datetime(2026, 11, 19, 6, 7),
       "l": ["a", "b", "c"], "m": {"k": 1, "j": 2}, "n": 5, "html": "<i>it</i>", "none": None}
print(t.render(Context(ctx)))
print(reverse("v", args=["slug-x", 3]))
q = QueryDict("a=1&a=2&b=%20x&c=")
print(q.getlist("a"), q["b"], q.get("c"), q.urlencode(), dict(q.lists()))
s = signing.dumps({"a": [1, 2, 3], "b": "x" * 50}, compress=True)
print(len(s) > 10, signing.loads(s))
print(json.dumps({"d": decimal.Decimal("1.50"), "t": datetime.date(2020, 1, 2), "dt": datetime.datetime(2020, 1, 2, 3, 4, 5, 6000)}, cls=DjangoJSONEncoder))
print(html.escape("<a href='x'>&</a>"), html.strip_tags("<p>a<b>b</b></p>"), html.urlize("see https://example.com/x?y=1 now"))
print(text.slugify("Ça va très bien!"), text.capfirst("abc"), text.Truncator("one two three four").words(2), text.get_valid_filename("a b/c.txt"))
print(numberformat.format(1234567.891, ".", 2, 3, ",", force_grouping=True), dateformat.format(datetime.datetime(2026, 1, 2, 3, 4), "D, d M Y H:i:s"))


class F(forms.Form):
    name = forms.CharField(max_length=5)
    age = forms.IntegerField(min_value=0)
    email = forms.EmailField(required=False)
    when = forms.DateField()
    choice = forms.ChoiceField(choices=[("a", "A"), ("b", "B")])


f = F({"name": "toolongname", "age": "-1", "email": "bad", "when": "2026-13-01", "choice": "c"})
print(f.is_valid(), sorted(f.errors), [str(e) for e in f.errors["name"]])
g = F({"name": "bob", "age": "3", "email": "a@b.co", "when": "2026-11-19", "choice": "a"})
print(g.is_valid(), g.cleaned_data)
print(str(g["name"]))


class C:
    calls = 0

    @cached_property
    def v(self):
        C.calls += 1
        return 42


c = C()
print(c.v, c.v, C.calls, "v" in c.__dict__)
del c.v
print(c.v, C.calls)
lz = lazy(lambda: "lazy!", str)()
print(lz.upper(), str(lz) + "?", SimpleLazyObject(lambda: [1, 2])[1])
r = HttpResponse("body", content_type="text/plain")
r.set_cookie("k", "v", max_age=10, httponly=True)
r["X-A"] = "1"
print(r.status_code, sorted(r.headers.items()), r.cookies["k"]["httponly"], r.content)
