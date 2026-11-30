#!/bin/sh
# fetch.sh [wheel dir]: makes vendor/ from MANIFEST's wheels: each is taken from the wheel dir when it
# is there (a machine without network gets them copied in), else downloaded from PyPI, checked
# against its sha256, and unpacked. vendor/ and wheels/ are not tracked.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
wheels=${1:-$here/wheels}
mkdir -p "$wheels"
rm -rf "$here/vendor.tmp"
mkdir "$here/vendor.tmp"
sha() { if command -v sha256sum > /dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }
grep -v '^#' "$here/MANIFEST" | while read -r file sum; do
	w=$wheels/$file
	if [ ! -f "$w" ]; then
		name=${file%%-*}
		first=$(printf %.1s "$name")
		curl -fsSL -o "$w.part" "https://files.pythonhosted.org/packages/py3/$first/$name/$file"
		mv "$w.part" "$w"
	fi
	got=$(sha "$w")
	if [ "$got" != "$sum" ]; then
		echo "fetch.sh: $file: sha256 $got, want $sum" >&2
		exit 1
	fi
	unzip -q -o "$w" -d "$here/vendor.tmp"
done
rm -rf "$here/vendor"
mv "$here/vendor.tmp" "$here/vendor"
echo "vendor: $(grep -vc '^#' "$here/MANIFEST") wheels"
