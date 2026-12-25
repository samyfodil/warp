package md

import (
	"crypto/md5"
	"crypto/sha1"
	"hash"
)

// MD5-SHA1 is the MD5 and SHA-1 digests of the message one after the other, as TLS 1.0 and 1.1 sign
// with RSA.
type md5sha1 struct{ md5, sha1 hash.Hash }

// NewMD5SHA1 is MD5-SHA1.
func NewMD5SHA1() hash.Hash { return &md5sha1{md5.New(), sha1.New()} }

func (d *md5sha1) Reset()         { d.md5.Reset(); d.sha1.Reset() }
func (d *md5sha1) Size() int      { return md5.Size + sha1.Size }
func (d *md5sha1) BlockSize() int { return 64 }
func (d *md5sha1) Write(p []byte) (int, error) {
	d.md5.Write(p)
	return d.sha1.Write(p)
}
func (d *md5sha1) Sum(in []byte) []byte { return d.sha1.Sum(d.md5.Sum(in)) }

func (d *md5sha1) Clone() (hash.Cloner, error) {
	m, err := d.md5.(hash.Cloner).Clone()
	if err != nil {
		return nil, err
	}
	s, err := d.sha1.(hash.Cloner).Clone()
	if err != nil {
		return nil, err
	}
	return &md5sha1{m, s}, nil
}
