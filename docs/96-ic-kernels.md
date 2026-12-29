# 96. Property sites past way 0: the IC kernels

A property site's inline cache entry holds four ways (docs/91). The baseline template probes way 0
inline and, for a read, the direct entry at the cached index. Every other way was reachable only
through the full kernel (handGetProp, handSetProp), which also rewrites the ways, so a prototype method
read or a site with two shapes entered it on every execution.

## The kernels

`jitcore.HandGetIC` and `jitcore.HandSetIC` probe all four ways. The template enters them by a jump
with no operands:

| | amd64 | arm64 |
| --- | --- | --- |
| receiver ref | R12 | R12 |
| site's entry | R8 | R15 |
| key ref (read), value's slot offset (write) | BX | R13 |
| miss returns to | R11 | R17 |

A hit returns `ICReturn` bytes past the miss address, a read's value in X0 (arm64 R14 and R15). A miss
falls into the full kernel.

A read takes a field way, a prototype way, a deep way and an absent way. A write takes a writable
field way, and misses when the store needs mem.Barrier (a reference into an old receiver not yet
remembered).

## Validity

Nothing new. A way is keyed by the receiver's shape, which fixes its keys, attributes and prototype.
A prototype or deep way checks the holder's entry, its name and flags, on every hit. A deep and an
absent way hold while the chain epoch is the entry's guard. The collector empties ways that name a
dead shape (registerICShapes).

## Derived classes

A derived class's instances are born with a direct block for what its class chain's constructors store,
from 8 to value.PlainExactMax entries, kept in new.target's capacity byte. Past the block, a field has
no field way and every access went to the full kernel.

## Not done

A store that adds a property (a shape transition) is still the full kernel's.
