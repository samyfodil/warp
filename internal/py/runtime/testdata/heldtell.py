# TextIOWrapper.tell keeps the exception its decoder raised alive while it puts the decoder's state
# back: a Python decoder's setstate runs code whose death points must not take the exception, which
# nothing counts until a handler binds it.
import codecs
import io


def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


class Dec(codecs.IncrementalDecoder):
    fail = False

    def decode(self, input, final=False):
        if Dec.fail:
            raise OSError(5, "decode failed", "dec")
        return bytes(input).decode("latin-1")

    def getstate(self):
        return (b"", 0)

    def setstate(self, state):
        churn(40)


class Enc(codecs.IncrementalEncoder):
    def encode(self, input, final=False):
        return input.encode("latin-1")


def search(name):
    if name == "heldcodec":
        return codecs.CodecInfo(
            name="heldcodec",
            encode=codecs.latin_1_encode,
            decode=codecs.latin_1_decode,
            incrementalencoder=Enc,
            incrementaldecoder=Dec,
        )


codecs.register(search)
for i in range(10):
    Dec.fail = False
    t = io.TextIOWrapper(io.BytesIO(b"abcdefghij"), encoding="heldcodec")
    print(t.read(3))
    Dec.fail = True
    try:
        t.tell()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args)
    churn(40)
