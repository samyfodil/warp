# benchserver.py <port> <requests>: a Django 5.2 app (vendor/, from fetch.sh) under one synchronous
# wsgiref server, serving exactly <requests> requests, then exiting. Two routes: /catalog/<slug>/
# renders a template, /api/status/ returns JSON. No database, auth, sessions or admin.
import os
import sys

root = os.path.dirname(os.path.abspath(__file__))
sys.path[:0] = [os.path.join(root, "vendor"), root]

from django.conf import settings

settings.configure(
    SECRET_KEY="benchmark-only",
    DEBUG=False,
    ALLOWED_HOSTS=["127.0.0.1", "localhost"],
    ROOT_URLCONF=__name__,
    INSTALLED_APPS=[],
    DATABASES={},
    USE_I18N=False,
    USE_TZ=False,
    TIME_ZONE="UTC",
    MIDDLEWARE=[
        "django.middleware.security.SecurityMiddleware",
        "django.middleware.common.CommonMiddleware",
    ],
    TEMPLATES=[{"BACKEND": "django.template.backends.django.DjangoTemplates"}],
)

import django

django.setup()

from django.core.wsgi import get_wsgi_application
from django.http import HttpResponse, JsonResponse
from django.template import Context, Engine
from django.urls import path


class Item:
    def __init__(self, n):
        self.name = "Item %d & stock" % n
        self.quantity = n

    def label(self):
        return self.name.upper()


template = Engine.get_default().from_string(
    "<h1>{{ section }}</h1><p>{{ query }}</p><ul>"
    "{% for item in items %}"
    "<li>{{ item.label }}: {{ item.quantity }}</li>"
    "{% endfor %}</ul>"
)


def catalog(request, section):
    context = Context({
        "section": section,
        "query": request.GET.get("q", ""),
        "items": [Item(n) for n in range(12)],
    })
    return HttpResponse(template.render(context))


def status(request):
    return JsonResponse({"ok": True, "query": request.GET.get("q", "")})


urlpatterns = [
    path("catalog/<slug:section>/", catalog),
    path("api/status/", status),
]
application = get_wsgi_application()

from wsgiref.simple_server import WSGIRequestHandler, make_server


class QuietHandler(WSGIRequestHandler):
    def log_message(self, *args):
        pass


server = make_server("127.0.0.1", int(sys.argv[1]), application, handler_class=QuietHandler)
print("READY", flush=True)
for _ in range(int(sys.argv[2])):
    server.handle_request()
server.server_close()
