package ossl

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// libUser is ERR_LIB_USER, which the probe raises the errors queued before a call with.
const libUser Lib = 128

// TestQueueReadPrivateKey checks the errors PEM_read_bio_PrivateKey leaves on a queue that held
// errors before it, with marks set on them, against node's OpenSSL: testdata/pemqueues.txt is
// testdata/errprobe's pemqueues.js run on testdata/keys.
func TestQueueReadPrivateKey(t *testing.T) {
	f, err := os.Open("testdata/pemqueues.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Split(s.Text(), "\t")
		spec, passArg, result, want := fields[0], fields[1], fields[4], fields[5:]
		pre, _ := strconv.Atoi(fields[2])
		marks, _ := strconv.Atoi(fields[3])
		data, err := pemInput(spec)
		if err != nil {
			t.Fatal(err)
		}
		var pass []byte
		if passArg != "-" {
			pass = []byte(passArg)
		}
		q := queued(pre, marks)
		_, ok := q.ReadPrivateKey(data, pass)
		if got := rendered(q); ok != (result == "ok") || !slices.Equal(got, want) {
			t.Errorf("%s pass %s, %d queued, %d marks: ok %v %q, want %s %q", spec, passArg, pre, marks, ok, got, result, want)
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
}

// TestQueueDERReaders checks the errors the DER readers of node's key parsing leave on a queue
// that held errors before them, with marks set on them, against node's OpenSSL:
// testdata/derqueues.txt is testdata/errprobe's derqueues.js run on testdata/keys.
func TestQueueDERReaders(t *testing.T) {
	public := func(typ string) func(*Queue, []byte, []byte) bool {
		return func(q *Queue, data, _ []byte) bool {
			_, err := ParsePublicKey(data, typ)
			q.raise(err)
			return err == nil
		}
	}
	readers := map[string]func(q *Queue, data, pass []byte) bool{
		"privbio": func(q *Queue, data, _ []byte) bool {
			_, ok := q.ParsePrivateKey(data, "pkcs1", nil)
			return ok
		},
		"p8bio": func(q *Queue, data, _ []byte) bool {
			_, ok := q.readPKCS8(data)
			return ok
		},
		"p8encbio": func(q *Queue, data, pass []byte) bool {
			_, ok := q.readEncryptedPKCS8(data, pass)
			return ok
		},
		"pubkey": public("spki"),
		"rsapub": public("pkcs1"),
	}
	f, err := os.Open("testdata/derqueues.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Split(s.Text(), "\t")
		op, spec, passArg, result, want := fields[0], fields[1], fields[2], fields[5], fields[6:]
		pre, _ := strconv.Atoi(fields[3])
		marks, _ := strconv.Atoi(fields[4])
		data, err := derInput(spec)
		if err != nil {
			t.Fatal(err)
		}
		var pass []byte
		if passArg != "-" {
			pass = []byte(passArg)
		}
		q := queued(pre, marks)
		ok := readers[op](q, data, pass)
		if got := rendered(q); ok != (result == "ok") || !slices.Equal(got, want) {
			t.Errorf("%s %s pass %s, %d queued, %d marks: ok %v %q, want %s %q", op, spec, passArg, pre, marks, ok, got, result, want)
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
}

// queued is a queue holding pre errors the probe raises, with marks set on the newest.
func queued(pre, marks int) *Queue {
	var q Queue
	for i := range pre {
		q.Raise(Raised{libUser, fmt.Sprint("pre", i)})
	}
	for range marks {
		q.SetMark()
	}
	return &q
}

// rendered is what q holds as the probe prints it.
func rendered(q *Queue) []string {
	var s []string
	for _, r := range q.Errors() {
		if r.Lib == libUser {
			s = append(s, r.Reason)
		} else {
			s = append(s, r.Lib.Name()+"::"+r.Reason)
		}
	}
	return s
}

// derInput is the DER derqueues.js reads for spec: hex, or a file in testdata/keys, its first PEM
// block's DER for a PEM file.
func derInput(spec string) ([]byte, error) {
	file, ok := strings.CutPrefix(spec, "@")
	if !ok {
		return hex.DecodeString(spec)
	}
	data, err := os.ReadFile("testdata/keys/" + file)
	if err != nil {
		return nil, err
	}
	if b, _ := pem.Decode(data); b != nil {
		return b.Bytes, nil
	}
	return data, nil
}

// pemInput is the PEM pemqueues.js reads for spec: blocks of a label and hex DER, or the contents
// of a file in testdata/keys, separated by semicolons.
func pemInput(spec string) ([]byte, error) {
	var out []byte
	for part := range strings.SplitSeq(spec, ";") {
		if file, ok := strings.CutPrefix(part, "@"); ok {
			b, err := os.ReadFile("testdata/keys/" + file)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
			continue
		}
		label, h, _ := strings.Cut(part, "=")
		der, err := hex.DecodeString(h)
		if err != nil {
			return nil, err
		}
		out = fmt.Appendf(out, "-----BEGIN %s-----\n", label)
		for b64 := base64.StdEncoding.EncodeToString(der); b64 != ""; {
			n := min(len(b64), 64)
			out = append(append(out, b64[:n]...), '\n')
			b64 = b64[n:]
		}
		out = fmt.Appendf(out, "-----END %s-----\n", label)
	}
	return out, nil
}

// TestQueueKeyTypes checks the DSA, DH, X9.42 DH and RSA-PSS keys the key readers take, and the
// errors they leave for those they do not, against node's OpenSSL: testdata/keytypequeues.txt is
// testdata/errprobe's keytypequeues.js run on crypto's testdata/keys, a PrivateKeyInfo read as a
// PRIVATE KEY PEM block (pempriv) and as DER (p8bio), a SubjectPublicKeyInfo by d2i_PUBKEY.
//
// Ablate: give the public key of a DH key its private number's sign, and "dh negative key" fails
// its BN_mod_exp; leave out MGF1's digest lookup, and "pss mgf1 unknown hash" reads.
func TestQueueKeyTypes(t *testing.T) {
	readers := map[string]func(q *Queue, der []byte) (any, bool){
		"pempriv": func(q *Queue, der []byte) (any, bool) {
			return q.ReadPrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil)
		},
		"p8bio": func(q *Queue, der []byte) (any, bool) { return q.readPKCS8(der) },
		"pubkey": func(q *Queue, der []byte) (any, bool) {
			k, err := ParsePublicKey(der, "spki")
			q.raise(err)
			return k, err == nil
		},
	}
	f, err := os.Open("testdata/keytypequeues.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	n := 0
	for s.Scan() {
		fields := strings.Split(s.Text(), "\t")
		op, name, result, want := fields[0], fields[2], fields[5], fields[6:]
		pre, _ := strconv.Atoi(fields[3])
		marks, _ := strconv.Atoi(fields[4])
		der, err := hex.DecodeString(fields[1])
		if err != nil {
			t.Fatal(err)
		}
		q := queued(pre, marks)
		k, ok := readers[op](q, der)
		if got := rendered(q); ok != (result == "ok") || !slices.Equal(got, want) {
			t.Errorf("%s %s, %d queued, %d marks: ok %v %q, want %s %q", op, name, pre, marks, ok, got, result, want)
		}
		if ok && k == nil {
			t.Errorf("%s %s: read, but no key", op, name)
		}
		n++
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if n != 180 {
		t.Errorf("%d cases, want 180", n)
	}
}
