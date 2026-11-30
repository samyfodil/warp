"""Helper module."""
import other

counter = 0
__all__ = ["bump", "Greeter", "VALUE"]
VALUE = 42
_private = "hidden"


def bump(n=1):
    global counter
    counter += n
    return counter


class Greeter:
    greeting = "hi"

    def greet(self, who):
        return f"{self.greeting} {who} from {__name__} ({other.tag()})"


def uses_global():
    return VALUE + len(_private)


print("helper loading, __name__ =", __name__)
