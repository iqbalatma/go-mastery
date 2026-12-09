package readerwriterlab

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// call menjalankan f dan mengubah panic menjadi kegagalan test (supaya test lain tetap jalan).
func call(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	f()
}

// readAllSafe seperti io.ReadAll, tapi menyerah setelah 100 kali (0, nil) berturut-turut
// supaya test tidak berputar selamanya pada implementasi yang belum selesai.
func readAllSafe(r io.Reader) ([]byte, error) {
	var out []byte
	buf := make([]byte, 512)
	empty := 0
	for {
		n, err := r.Read(buf)
		out = append(out, buf[:n]...)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if n == 0 {
			empty++
			if empty >= 100 {
				return out, io.ErrNoProgress
			}
		} else {
			empty = 0
		}
	}
}

// errAfter mengembalikan data lalu error err.
func errAfter(data string, err error) io.Reader {
	return io.MultiReader(strings.NewReader(data), iotest.ErrReader(err))
}

func TestPemanasan01CountBytes(t *testing.T) {
	cases := []struct {
		name string
		r    io.Reader
		want int64
	}{
		{"biasa", strings.NewReader("hello world"), 11},
		{"kosong", strings.NewReader(""), 0},
		{"satu byte per Read", iotest.OneByteReader(strings.NewReader("abcdef")), 6},
		{"data bersama EOF", iotest.DataErrReader(strings.NewReader("abc")), 3},
		{"besar", strings.NewReader(strings.Repeat("x", 100_000)), 100_000},
	}
	for _, c := range cases {
		var got int64
		var err error
		call(t, func() { got, err = CountBytes(c.r) })
		if got != c.want || err != nil {
			t.Errorf("%s: CountBytes = (%d, %v), mau (%d, nil)", c.name, got, err, c.want)
		}
	}

	boom := errors.New("koneksi putus")
	var got int64
	var err error
	call(t, func() { got, err = CountBytes(errAfter("12345", boom)) })
	if got != 5 || !errors.Is(err, boom) {
		t.Errorf("CountBytes(5 byte lalu error) = (%d, %v), mau (5, %v)", got, err, boom)
	}
}

func TestPemanasan02ReadHeader(t *testing.T) {
	var got []byte
	var err error
	call(t, func() { got, err = ReadHeader(iotest.OneByteReader(strings.NewReader("HEAD-isi")), 4) })
	if string(got) != "HEAD" || err != nil {
		t.Errorf("ReadHeader(OneByteReader, 4) = (%q, %v), mau (\"HEAD\", nil)", got, err)
	}

	call(t, func() { got, err = ReadHeader(iotest.HalfReader(strings.NewReader("0123456789")), 10) })
	if string(got) != "0123456789" || err != nil {
		t.Errorf("ReadHeader(HalfReader, 10) = (%q, %v), mau semua 10 byte", got, err)
	}

	call(t, func() { got, err = ReadHeader(strings.NewReader(""), 4) })
	if err != io.EOF || len(got) != 0 {
		t.Errorf("ReadHeader(kosong) = (%q, %v), mau (kosong, io.EOF)", got, err)
	}

	call(t, func() { got, err = ReadHeader(strings.NewReader("ab"), 4) })
	if err != io.ErrUnexpectedEOF || string(got) != "ab" {
		t.Errorf("ReadHeader(\"ab\", 4) = (%q, %v), mau (\"ab\", io.ErrUnexpectedEOF)", got, err)
	}

	// Sisa data tidak boleh ikut terbaca.
	r := strings.NewReader("ABCDrest")
	call(t, func() { got, err = ReadHeader(r, 4) })
	if rest, _ := io.ReadAll(r); string(rest) != "rest" {
		t.Errorf("setelah ReadHeader(r, 4), sisa r = %q, mau \"rest\"", rest)
	}
}

func TestSoal01CountingReader(t *testing.T) {
	cr := &CountingReader{R: strings.NewReader("hello world")}
	var data []byte
	var err error
	call(t, func() { data, err = readAllSafe(cr) })
	if string(data) != "hello world" || err != nil {
		t.Fatalf("membaca CountingReader = (%q, %v), mau (\"hello world\", nil)", data, err)
	}
	if cr.N != 11 {
		t.Errorf("N = %d, mau 11", cr.N)
	}

	// Data bersama EOF: N tetap dihitung, dan EOF diteruskan tanpa dibungkus.
	cr = &CountingReader{R: iotest.DataErrReader(strings.NewReader("abc"))}
	buf := make([]byte, 10)
	var n int
	call(t, func() { n, err = cr.Read(buf) })
	if n != 3 || err != io.EOF || cr.N != 3 {
		t.Errorf("Read pada DataErrReader = (%d, %v), N=%d; mau (3, io.EOF), N=3", n, err, cr.N)
	}

	// Error lain juga diteruskan apa adanya.
	boom := errors.New("boom")
	cr = &CountingReader{R: errAfter("xy", boom)}
	call(t, func() { _, err = readAllSafe(cr) })
	if err != boom || cr.N != 2 {
		t.Errorf("error = %v, N=%d; mau %v, N=2", err, cr.N, boom)
	}

	// Pemeriksaan kontrak lengkap dari stdlib.
	content := []byte(strings.Repeat("kontrak reader ", 50))
	call(t, func() {
		if err := iotest.TestReader(&CountingReader{R: bytes.NewReader(content)}, content); err != nil {
			t.Errorf("iotest.TestReader: %v", err)
		}
	})
}

type fakeWC struct {
	buf      bytes.Buffer
	writeErr error
	closeErr error
	closes   int
}

func (f *fakeWC) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return f.buf.Write(p)
}

func (f *fakeWC) Close() error {
	f.closes++
	return f.closeErr
}

func TestSoal02WriteAndClose(t *testing.T) {
	w := &fakeWC{}
	var err error
	call(t, func() { err = WriteAndClose(w, []byte("data")) })
	if err != nil || w.buf.String() != "data" || w.closes != 1 {
		t.Errorf("sukses: err=%v isi=%q closes=%d; mau nil, \"data\", 1", err, w.buf.String(), w.closes)
	}

	errClose := errors.New("disk penuh saat close")
	w = &fakeWC{closeErr: errClose}
	call(t, func() { err = WriteAndClose(w, []byte("data")) })
	if !errors.Is(err, errClose) || w.closes != 1 {
		t.Errorf("Close gagal: err=%v closes=%d; mau %v dan closes=1", err, w.closes, errClose)
	}

	errWrite := errors.New("write gagal")
	w = &fakeWC{writeErr: errWrite, closeErr: errClose}
	call(t, func() { err = WriteAndClose(w, []byte("data")) })
	if !errors.Is(err, errWrite) || w.closes != 1 {
		t.Errorf("Write gagal: err=%v closes=%d; mau %v dan closes=1 (Close tetap dipanggil)", err, w.closes, errWrite)
	}

	// Writer sungguhan: gzip baru lengkap setelah Close.
	var out bytes.Buffer
	call(t, func() { err = WriteAndClose(gzip.NewWriter(&out), []byte("halo gzip")) })
	zr, zerr := gzip.NewReader(&out)
	if err != nil || zerr != nil {
		t.Fatalf("gzip: err=%v, NewReader=%v", err, zerr)
	}
	if got, rerr := io.ReadAll(zr); rerr != nil || string(got) != "halo gzip" {
		t.Errorf("isi gzip = (%q, %v)", got, rerr)
	}
}

// patternReader menghasilkan size byte pseudo-acak tanpa menampungnya di memori.
type patternReader struct {
	left  int64
	state uint32
}

func (p *patternReader) Read(b []byte) (int, error) {
	if p.left <= 0 {
		return 0, io.EOF
	}
	if int64(len(b)) > p.left {
		b = b[:p.left]
	}
	for i := range b {
		p.state ^= p.state << 13
		p.state ^= p.state >> 17
		p.state ^= p.state << 5
		b[i] = byte(p.state)
	}
	p.left -= int64(len(b))
	return len(b), nil
}

type failAfterWriter struct {
	limit int
	n     int
}

var errDst = errors.New("tujuan menolak")

func (f *failAfterWriter) Write(p []byte) (int, error) {
	if f.n+len(p) > f.limit {
		return 0, errDst
	}
	f.n += len(p)
	return len(p), nil
}

func TestSoal03UploadWithChecksum(t *testing.T) {
	var dst bytes.Buffer
	var n int64
	var sum string
	var err error
	call(t, func() { n, sum, err = UploadWithChecksum(&dst, iotest.OneByteReader(strings.NewReader("isi file"))) })
	want := sha256.Sum256([]byte("isi file"))
	if err != nil || n != 8 || dst.String() != "isi file" || sum != hex.EncodeToString(want[:]) {
		t.Errorf("UploadWithChecksum = (%d, %q, %v), dst=%q; mau (8, %x, nil)", n, sum, err, dst.String(), want)
	}

	dst.Reset()
	call(t, func() { n, sum, err = UploadWithChecksum(&dst, strings.NewReader("")) })
	empty := sha256.Sum256(nil)
	if err != nil || n != 0 || sum != hex.EncodeToString(empty[:]) {
		t.Errorf("sumber kosong = (%d, %q, %v), mau (0, %x, nil)", n, sum, err, empty)
	}

	call(t, func() {
		_, _, err = UploadWithChecksum(&failAfterWriter{limit: 1000}, &patternReader{left: 100_000, state: 1})
	})
	if !errors.Is(err, errDst) {
		t.Errorf("tujuan gagal: err = %v, mau %v", err, errDst)
	}

	boom := errors.New("sumber putus")
	call(t, func() { _, _, err = UploadWithChecksum(io.Discard, errAfter("abc", boom)) })
	if !errors.Is(err, boom) {
		t.Errorf("sumber gagal: err = %v, mau %v", err, boom)
	}

	t.Run("streaming", func(t *testing.T) {
		const size = 32 << 20 // 32 MB
		h := sha256.New()
		io.Copy(h, &patternReader{left: size, state: 7})
		wantSum := hex.EncodeToString(h.Sum(nil))

		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		call(t, func() { n, sum, err = UploadWithChecksum(io.Discard, &patternReader{left: size, state: 7}) })
		runtime.ReadMemStats(&after)
		if err != nil || n != size || sum != wantSum {
			t.Fatalf("32 MB = (%d, %q, %v), mau (%d, %s, nil)", n, sum, err, size, wantSum)
		}
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 4<<20 {
			t.Errorf("mengalokasi %d MB untuk sumber 32 MB; harus streaming, bukan menampung", alloc>>20)
		}
	})
}

func TestSoal04LimitStrict(t *testing.T) {
	read := func(src io.Reader, max int64) ([]byte, error) {
		var r io.Reader
		call(t, func() { r = LimitStrict(src, max) })
		if r == nil {
			t.Fatal("LimitStrict mengembalikan nil")
		}
		var data []byte
		var err error
		call(t, func() { data, err = readAllSafe(r) })
		return data, err
	}

	cases := []struct {
		in  string
		max int64
	}{
		{"hello", 5},
		{"hel", 5},
		{"", 0},
		{"", 3},
	}
	for _, c := range cases {
		for _, wrap := range []func(io.Reader) io.Reader{
			func(r io.Reader) io.Reader { return r },
			iotest.OneByteReader,
			iotest.DataErrReader,
		} {
			got, err := read(wrap(strings.NewReader(c.in)), c.max)
			if string(got) != c.in || err != nil {
				t.Errorf("LimitStrict(%q, %d) = (%q, %v), mau (%q, nil)", c.in, c.max, got, err, c.in)
			}
		}
	}

	over := []struct {
		in  string
		max int64
	}{
		{"hello!", 5},
		{"a", 0},
		{strings.Repeat("x", 10_000), 4096},
	}
	for _, c := range over {
		for _, wrap := range []func(io.Reader) io.Reader{
			func(r io.Reader) io.Reader { return r },
			iotest.OneByteReader,
			iotest.DataErrReader,
		} {
			got, err := read(wrap(strings.NewReader(c.in)), c.max)
			if !errors.Is(err, ErrTooLarge) {
				t.Errorf("LimitStrict(%d byte, %d): err = %v, mau ErrTooLarge", len(c.in), c.max, err)
			}
			if int64(len(got)) > c.max {
				t.Errorf("LimitStrict(%d byte, %d) meneruskan %d byte, lebih dari batas", len(c.in), c.max, len(got))
			}
		}
	}

	// Sticky: setelah ErrTooLarge, tetap ErrTooLarge.
	var r io.Reader
	call(t, func() { r = LimitStrict(strings.NewReader("abcdef"), 2) })
	if r == nil {
		t.Fatal("LimitStrict mengembalikan nil")
	}
	readAllSafe(r)
	buf := make([]byte, 8)
	var n int
	var err error
	call(t, func() { n, err = r.Read(buf) })
	if n != 0 || !errors.Is(err, ErrTooLarge) {
		t.Errorf("Read setelah ErrTooLarge = (%d, %v), mau (0, ErrTooLarge)", n, err)
	}
}

type errWriter struct{ err error }

func (e errWriter) Write(p []byte) (int, error) { return 0, e.err }

func TestSoal05PrefixWriter(t *testing.T) {
	write := func(prefix string, parts ...string) string {
		var out bytes.Buffer
		var pw *PrefixWriter
		call(t, func() { pw = NewPrefixWriter(&out, prefix) })
		if pw == nil {
			t.Fatal("NewPrefixWriter mengembalikan nil")
		}
		for _, p := range parts {
			b := []byte(p)
			orig := string(b)
			var n int
			var err error
			call(t, func() { n, err = pw.Write(b) })
			if n != len(b) || err != nil {
				t.Errorf("Write(%q) = (%d, %v), mau (%d, nil)", p, n, err, len(b))
			}
			if string(b) != orig {
				t.Errorf("Write mengubah isi p: %q → %q", orig, b)
			}
		}
		return out.String()
	}

	cases := []struct {
		parts []string
		want  string
	}{
		{[]string{"a\nb\n"}, "> a\n> b\n"},
		{[]string{"a\n", "b\n"}, "> a\n> b\n"},
		{[]string{"hal", "o\ndun", "ia\n"}, "> halo\n> dunia\n"},
		{[]string{"tanpa newline"}, "> tanpa newline"},
		{[]string{"x\n", ""}, "> x\n"},
		{[]string{"\n\n"}, "> \n> \n"},
		{[]string{"a\n", "", "b"}, "> a\n> b"},
		{[]string{}, ""},
	}
	for _, c := range cases {
		if got := write("> ", c.parts...); got != c.want {
			t.Errorf("parts %q → %q, mau %q", c.parts, got, c.want)
		}
	}

	// Ditulis byte per byte harus sama dengan sekaligus.
	text := "baris satu\nbaris dua\n\nbaris empat"
	var parts []string
	for i := range len(text) {
		parts = append(parts, text[i:i+1])
	}
	if a, b := write("[log] ", text), write("[log] ", parts...); a != b {
		t.Errorf("byte per byte = %q, sekaligus = %q; harus sama", b, a)
	}

	// Bekerja dengan fmt/io.Copy (n tidak boleh > len(p)).
	var out bytes.Buffer
	var pw *PrefixWriter
	call(t, func() { pw = NewPrefixWriter(&out, "# ") })
	if pw == nil {
		t.Fatal("NewPrefixWriter mengembalikan nil")
	}
	var n int64
	var err error
	call(t, func() { n, err = io.Copy(pw, iotest.HalfReader(strings.NewReader("x\ny\n"))) })
	if err != nil || n != 4 || out.String() != "# x\n# y\n" {
		t.Errorf("io.Copy ke PrefixWriter = (%d, %v), isi %q; mau (4, nil), \"# x\\n# y\\n\"", n, err, out.String())
	}

	// Error dari writer di bawah diteruskan.
	boom := errors.New("tujuan rusak")
	call(t, func() { pw = NewPrefixWriter(errWriter{boom}, "> ") })
	if pw != nil {
		var wn int
		call(t, func() { wn, err = pw.Write([]byte("abc\n")) })
		if !errors.Is(err, boom) || wn > 4 {
			t.Errorf("writer bawah gagal: Write = (%d, %v), mau err %v", wn, err, boom)
		}
	}
}

func gunzip(t *testing.T, r io.Reader) ([]byte, error) {
	t.Helper()
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}

func TestSoal06GzipStream(t *testing.T) {
	stream := func(src io.Reader) io.ReadCloser {
		var rc io.ReadCloser
		call(t, func() { rc = GzipStream(src) })
		if rc == nil {
			t.Fatal("GzipStream mengembalikan nil")
		}
		return rc
	}

	text := strings.Repeat("streaming tanpa buffer penuh\n", 2000)
	rc := stream(iotest.OneByteReader(strings.NewReader(text)))
	got, err := gunzip(t, rc)
	rc.Close()
	if err != nil || string(got) != text {
		t.Errorf("round-trip gagal: err=%v, len=%d mau %d", err, len(got), len(text))
	}

	// Error sumber harus sampai ke pembaca (bukan EOF / gzip "sukses").
	boom := errors.New("sumber putus")
	rc = stream(errAfter("sebagian data", boom))
	_, err = io.ReadAll(rc)
	rc.Close()
	if !errors.Is(err, boom) {
		t.Errorf("membaca hasil dari sumber yang gagal: err = %v, mau %v", err, boom)
	}

	// Close lebih awal: goroutine harus selesai.
	t.Run("tidak bocor", func(t *testing.T) {
		runtime.GC()
		before := runtime.NumGoroutine()
		rc := stream(&patternReader{left: 64 << 20, state: 3}) // 64 MB: jauh lebih besar dari yang dibaca
		buf := make([]byte, 100)
		if _, err := io.ReadFull(rc, buf); err != nil {
			t.Fatalf("membaca 100 byte pertama: %v", err)
		}
		rc.Close()
		deadline := time.Now().Add(3 * time.Second)
		for runtime.NumGoroutine() > before {
			if time.Now().After(deadline) {
				t.Fatalf("goroutine bocor: %d sebelum, %d sesudah Close", before, runtime.NumGoroutine())
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}
