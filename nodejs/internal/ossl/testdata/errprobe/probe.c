#define OPENSSL_SUPPRESS_DEPRECATED
#include <node_api.h>
#include <openssl/err.h>
#include <openssl/evp.h>
#include <openssl/pem.h>
#include <openssl/x509.h>
#include <openssl/rsa.h>
#include <openssl/bio.h>
#include <string.h>
#include <stdio.h>
#include <stdlib.h>

static char *g_pass;
static int g_passlen;

static int pwcb(char *buf, int size, int rwflag, void *u) {
  if (!g_pass) return -1;
  if (g_passlen > size) return -1;
  memcpy(buf, g_pass, g_passlen);
  return g_passlen;
}

static napi_value str(napi_env env, const char *s) {
  napi_value v;
  napi_create_string_utf8(env, s, NAPI_AUTO_LENGTH, &v);
  return v;
}

// probe is a node addon that runs one OpenSSL reader on a buffer, in node's own OpenSSL, and
// returns what it left on the error queue, oldest first: the oracle for internal/ossl's error
// queues. Build it against node's headers:
//
//	gcc -shared -fPIC -O1 -I <node>/include/node probe.c -o probe.node
//
// run(op, buffer, passphrase|undefined, pemName, preErrors, marks) -> [result, error...]
// raises preErrors errors and sets marks marks before op runs, to see what op pops of a queue it
// does not own.
static napi_value run(napi_env env, napi_callback_info info) {
  size_t argc = 6;
  napi_value argv[6];
  napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
  char op[64];
  size_t oplen;
  napi_get_value_string_utf8(env, argv[0], op, sizeof op, &oplen);
  void *data;
  size_t len;
  napi_get_buffer_info(env, argv[1], &data, &len);
  napi_valuetype t;
  napi_typeof(env, argv[2], &t);
  static char passbuf[4096];
  g_pass = NULL;
  if (t == napi_string) {
    size_t pl;
    napi_get_value_string_utf8(env, argv[2], passbuf, sizeof passbuf, &pl);
    g_pass = passbuf;
    g_passlen = (int)pl;
  }
  char name[128] = "";
  if (argc > 3) {
    size_t nl;
    napi_get_value_string_utf8(env, argv[3], name, sizeof name, &nl);
  }
  ERR_clear_error();
  if (argc > 4) {
    int32_t pre = 0;
    napi_get_value_int32(env, argv[4], &pre);
    for (int32_t k = 0; k < pre; k++)
      ERR_raise_data(ERR_LIB_USER, 100 + k, "pre%d", k);
  }
  if (argc > 5) {
    int32_t marks = 0;
    napi_get_value_int32(env, argv[5], &marks);
    for (int32_t k = 0; k < marks; k++)
      ERR_set_mark();
  }
  const unsigned char *p = data;
  BIO *bio = BIO_new_mem_buf(data, (int)len);
  void *res = NULL;
  char extra[256] = "";
  if (!strcmp(op, "auto")) {
    res = d2i_AutoPrivateKey(NULL, &p, (long)len);
  } else if (!strcmp(op, "privbio")) {
    res = d2i_PrivateKey_bio(bio, NULL);
  } else if (!strcmp(op, "pubkey")) {
    res = d2i_PUBKEY(NULL, &p, (long)len);
  } else if (!strcmp(op, "rsapub")) {
    res = d2i_PublicKey(EVP_PKEY_RSA, NULL, &p, (long)len);
  } else if (!strcmp(op, "p8bio")) {
    PKCS8_PRIV_KEY_INFO *p8 = d2i_PKCS8_PRIV_KEY_INFO_bio(bio, NULL);
    if (p8) {
      strcpy(extra, "p8ok");
      res = EVP_PKCS82PKEY(p8);
    }
  } else if (!strcmp(op, "pempriv")) {
    res = PEM_read_bio_PrivateKey(bio, NULL, pwcb, NULL);
  } else if (!strcmp(op, "p8encbio")) {
    res = d2i_PKCS8PrivateKey_bio(bio, NULL, pwcb, NULL);
  } else if (!strcmp(op, "pembytes")) {
    unsigned char *der;
    long dl;
    if (PEM_bytes_read_bio(&der, &dl, NULL, name, bio, NULL, NULL) == 1) {
      snprintf(extra, sizeof extra, "len=%ld", dl);
      res = der;
    }
  } else if (!strcmp(op, "x509")) {
    res = d2i_X509(NULL, &p, (long)len);
  }
  napi_value arr;
  napi_create_array(env, &arr);
  char head[512];
  snprintf(head, sizeof head, "%s %s consumed=%ld", res ? "ok" : "null", extra, (long)(p - (const unsigned char *)data));
  napi_set_element(env, arr, 0, str(env, head));
  uint32_t i = 1;
  const char *file, *func, *edata;
  int line, flags;
  unsigned long e;
  while ((e = ERR_get_error_all(&file, &line, &func, &edata, &flags))) {
    char buf[1024];
    const char *lib = ERR_lib_error_string(e);
    const char *reason = ERR_reason_error_string(e);
    const char *f = strrchr(file, '/');
    snprintf(buf, sizeof buf, "%s:%s @%s %s:%d [%s]", lib ? lib : "?", reason ? reason : "?", func, f ? f + 1 : file, line,
             (flags & ERR_TXT_STRING) ? edata : "");
    napi_set_element(env, arr, i++, str(env, buf));
  }
  BIO_free(bio);
  return arr;
}

NAPI_MODULE_INIT() {
  napi_value fn;
  napi_create_function(env, "run", NAPI_AUTO_LENGTH, run, NULL, &fn);
  napi_set_named_property(env, exports, "run", fn);
  return exports;
}
