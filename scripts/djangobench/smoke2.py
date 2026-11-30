# smoke2.py: Django with USE_I18N (French and German catalogs), USE_TZ (zoneinfo), contrib.humanize,
# template inheritance and include from the locmem loader, the locmem cache, Paginator and validators.
# Its output must equal CPython's:
#   diff <(python3.12 -I smoke2.py) <(warp py -I smoke2.py)
import datetime
import os
import sys

root = os.path.dirname(os.path.abspath(__file__))
sys.path[:0] = [os.path.join(root, "vendor")]
from django.conf import settings

settings.configure(
    SECRET_KEY="smoke", DEBUG=True, ALLOWED_HOSTS=["*"], ROOT_URLCONF=__name__, INSTALLED_APPS=["django.contrib.humanize"],
    DATABASES={}, USE_I18N=True, LANGUAGE_CODE="fr", USE_TZ=True, TIME_ZONE="America/Chicago",
    CACHES={"default": {"BACKEND": "django.core.cache.backends.locmem.LocMemCache"}},
    TEMPLATES=[{"BACKEND": "django.template.backends.django.DjangoTemplates", "OPTIONS": {"loaders": [
        ("django.template.loaders.locmem.Loader", {
            "base.html": "<title>{% block title %}T{% endblock %}</title>{% block body %}{% endblock %}",
            "child.html": "{% extends 'base.html' %}{% load humanize i18n %}{% block title %}C-{{ block.super }}{% endblock %}"
                          "{% block body %}{% include 'inc.html' with x=3 %} {{ big|intcomma }} {{ n|ordinal }} {{ d|naturalday }}"
                          " {% translate 'Yes' %} {{ when|date:'DATETIME_FORMAT' }}{% endblock %}",
            "inc.html": "[{{ x }}{% for i in r %}{{ i }}{% endfor %}]",
        })]}}],
)
import django

django.setup()
from django.core.cache import cache
from django.core.paginator import Paginator
from django.core import validators
from django.core.exceptions import ValidationError
from django.template.loader import render_to_string
from django.utils import timezone, translation
from django.utils.translation import gettext as _, ngettext

urlpatterns = []
when = datetime.datetime(2026, 7, 4, 15, 30, tzinfo=datetime.timezone.utc)
print(render_to_string("child.html", {"big": 1234567, "n": 22, "d": datetime.date(2001, 1, 1), "when": when, "r": range(3)}))
print(timezone.localtime(when).isoformat(), timezone.get_current_timezone_name())
print(_("Yes"), ngettext("%(n)s day", "%(n)s days", 2) % {"n": 2})
with translation.override("de"):
    print(_("Yes"), translation.get_language())
cache.set("k", {"a": 1}, 30)
print(cache.get("k"), cache.get("missing", "dflt"), cache.incr("n", 1) if cache.add("n", 1) else None)
p = Paginator(list(range(23)), 5)
print(p.num_pages, list(p.page(5)), p.page(2).has_next(), list(p.get_elided_page_range(3)))
for v, x in [(validators.validate_email, "a@b"), (validators.validate_email, "a@b.com"), (validators.URLValidator(), "http://ex.com/a?b"),
             (validators.URLValidator(), "nope"), (validators.validate_ipv46_address, "::1"), (validators.validate_slug, "a b")]:
    try:
        v(x)
        print("ok", x)
    except ValidationError as e:
        print("bad", x, e.messages)
