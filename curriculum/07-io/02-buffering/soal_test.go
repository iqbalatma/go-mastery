package bufferinglab

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
)

// call menjalankan f dan mengubah panic menjadi kegagalan test.
func call(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	f()
}

// bubble menjalankan f di dalam synctest. Deadlock (goroutine bocor yang blok selamanya)
// dan panic diubah menjadi kegagalan test, bukan menghentikan semua test.
func bubble(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("deadlock/goroutine bocor: %v", r)
		}
	}()
	synctest.Test(t, func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		f(t)
	})
}

type countW struct {
	calls []int // panjang setiap Write
	buf   bytes.Buffer
	fail  error // jika non-nil, Write gagal
	short bool  // jika true, Write menulis satu byte lebih sedikit tanpa error
}

func (c *countW) Write(p []byte) (int, error) {
	c.calls = append(c.calls, len(p))
	if c.fail != nil {
		return 0, c.fail
	}
	if c.short && len(p) > 0 {
		c.buf.Write(p[:len(p)-1])
		return len(p) - 1, nil
	}
	return c.buf.Write(p)
}

func TestPemanasan01CountLines(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"satu", 1},
		{"satu\n", 1},
		{"satu\ndua\ntiga", 3},
		{"a\n\nb\n", 3},
		{"x\r\ny\r\n", 2},
		{strings.Repeat("baris\n", 10_000), 10_000},
	}
	for _, c := range cases {
		var got int
		var err error
		call(t, func() { got, err = CountLines(iotest.HalfReader(strings.NewReader(c.in))) })
		if got != c.want || err != nil {
			t.Errorf("CountLines(%.20q...) = (%d, %v), mau (%d, nil)", c.in, got, err, c.want)
		}
	}

	boom := errors.New("disk rusak")
	var err error
	call(t, func() { _, err = CountLines(io.MultiReader(strings.NewReader("a\nb\n"), iotest.ErrReader(boom))) })
	if !errors.Is(err, boom) {
		t.Errorf("error reader: err = %v, mau %v", err, boom)
	}
}

func TestPemanasan02WriteLines(t *testing.T) {
	lines := make([]string, 1000)
	var want strings.Builder
	for i := range lines {
		lines[i] = fmt.Sprintf("baris ke-%d", i)
		want.WriteString(lines[i] + "\n")
	}
	c := &countW{}
	var err error
	call(t, func() { err = WriteLines(c, lines) })
	if err != nil {
		t.Fatalf("WriteLines error: %v", err)
	}
	if c.buf.String() != want.String() {
		t.Errorf("isi tidak cocok: dapat %d byte, mau %d byte (lupa Flush?)", c.buf.Len(), want.Len())
	}
	if len(c.calls) > 10 {
		t.Errorf("w menerima %d panggilan Write untuk 1000 baris; pakai bufio.Writer", len(c.calls))
	}

	c = &countW{}
	call(t, func() { err = WriteLines(c, []string{"a", "", "b"}) })
	if err != nil || c.buf.String() != "a\n\nb\n" {
		t.Errorf("WriteLines([a, \"\", b]) = %q, %v; mau \"a\\n\\nb\\n\", nil", c.buf.String(), err)
	}

	c = &countW{}
	call(t, func() { err = WriteLines(c, nil) })
	if err != nil || c.buf.Len() != 0 {
		t.Errorf("WriteLines(nil) = %q, %v; mau kosong, nil", c.buf.String(), err)
	}

	boom := errors.New("socket tertutup")
	call(t, func() { err = WriteLines(&countW{fail: boom}, []string{"x"}) })
	if !errors.Is(err, boom) {
		t.Errorf("writer gagal: err = %v, mau %v", err, boom)
	}
}

func TestSoal01LongestLine(t *testing.T) {
	check := func(in string, maxLen int, want string) {
		t.Helper()
		var got string
		var err error
		call(t, func() { got, err = LongestLine(strings.NewReader(in), maxLen) })
		if err != nil || got != want {
			t.Errorf("LongestLine(%d byte, max %d) = (%d byte, %v), mau (%d byte, nil)", len(in), maxLen, len(got), err, len(want))
		}
	}
	check("a\nccc\nbb\n", 100, "ccc")
	check("aa\nbb\n", 100, "aa")
	check("", 100, "")
	check("tanpa newline", 100, "tanpa newline")

	// Tepat di batas: harus berhasil, dengan atau tanpa newline.
	exact := strings.Repeat("x", 50)
	check("a\n"+exact+"\nb\n", 50, exact)
	check("a\n"+exact, 50, exact)

	// Jauh di atas 64 KB.
	big := strings.Repeat("y", 300_000)
	check("pendek\n"+big+"\nlagi\n", 1<<20, big)

	// Lewat batas: ErrTooLong.
	for _, in := range []string{
		"a\n" + strings.Repeat("z", 51) + "\n",
		strings.Repeat("z", 51),
		strings.Repeat("z", 200_000) + "\n",
	} {
		var err error
		call(t, func() { _, err = LongestLine(strings.NewReader(in), 50) })
		if !errors.Is(err, bufio.ErrTooLong) {
			t.Errorf("baris %d byte dengan max 50: err = %v, mau bufio.ErrTooLong", len(in), err)
		}
	}
}

func TestSoal02TailLines(t *testing.T) {
	tail := func(in string, n int) [][]byte {
		t.Helper()
		var got [][]byte
		var err error
		call(t, func() { got, err = TailLines(iotest.HalfReader(strings.NewReader(in)), n) })
		if err != nil {
			t.Fatalf("TailLines error: %v", err)
		}
		return got
	}
	str := func(b [][]byte) []string {
		out := []string{}
		for _, x := range b {
			out = append(out, string(x))
		}
		return out
	}

	var sb strings.Builder
	for i := range 50_000 {
		fmt.Fprintf(&sb, "log-%06d %s\n", i, strings.Repeat("=", i%37))
	}
	big := sb.String()
	got := str(tail(big, 3))
	want := []string{
		"log-049997 " + strings.Repeat("=", 49997%37),
		"log-049998 " + strings.Repeat("=", 49998%37),
		"log-049999 " + strings.Repeat("=", 49999%37),
	}
	if !slices.Equal(got, want) {
		t.Errorf("TailLines(50.000 baris, 3) = %q, mau %q", got, want)
	}

	cases := []struct {
		in   string
		n    int
		want []string
	}{
		{"a\nb\nc\n", 2, []string{"b", "c"}},
		{"a\nb\nc", 5, []string{"a", "b", "c"}},
		{"a\nb\nc\n", 3, []string{"a", "b", "c"}},
		{"", 3, []string{}},
		{"a\nb\n", 0, []string{}},
		{"a\nb\n", -1, []string{}},
		{"x\n\ny\n", 2, []string{"", "y"}},
	}
	for _, c := range cases {
		if got := str(tail(c.in, c.n)); !slices.Equal(got, c.want) {
			t.Errorf("TailLines(%q, %d) = %q, mau %q", c.in, c.n, got, c.want)
		}
	}

	// Hasil tidak boleh saling berbagi memori dengan buffer Scanner.
	res := tail(big, 500) // ~15 KB: lebih besar dari buffer awal Scanner
	if len(res) == 500 {
		for i, line := range res {
			want := fmt.Sprintf("log-%06d %s", 49500+i, strings.Repeat("=", (49500+i)%37))
			if string(line) != want {
				t.Errorf("baris ke-%d dari 500 = %q, mau %q (menyimpan sc.Bytes() tanpa salin?)", i, line, want)
				break
			}
		}
	} else {
		t.Errorf("TailLines(big, 500) mengembalikan %d baris", len(res))
	}
}

func TestSoal03BufferPool(t *testing.T) {
	var p *BufferPool
	call(t, func() { p = NewBufferPool(1024) })
	if p == nil {
		t.Fatal("NewBufferPool mengembalikan nil")
	}
	get := func() *bytes.Buffer {
		t.Helper()
		var b *bytes.Buffer
		call(t, func() { b = p.Get() })
		if b == nil {
			t.Fatal("Get mengembalikan nil")
		}
		return b
	}

	// Selalu kosong, walaupun pemakai sebelumnya meninggalkan data.
	for range 50 {
		b := get()
		if b.Len() != 0 {
			t.Fatalf("Get mengembalikan buffer berisi %q; harus kosong", b.String())
		}
		b.WriteString("rahasia request sebelumnya")
		call(t, func() { p.Put(b) })
	}

	// Dipakai ulang: dari 100 kali Get/Put, sebagian besar harus buffer yang sama.
	// (Di bawah -race, sync.Pool sengaja membuang ~25% Put, jadi batasnya longgar.)
	seen := map[*bytes.Buffer]bool{}
	for range 100 {
		b := get()
		seen[b] = true
		b.WriteString("x")
		call(t, func() { p.Put(b) })
	}
	if len(seen) >= 75 {
		t.Errorf("%d buffer berbeda dari 100 Get/Put; pool tidak memakai ulang buffer", len(seen))
	}

	// Buffer raksasa tidak boleh kembali.
	huge := get()
	huge.Grow(1 << 20)
	call(t, func() { p.Put(huge) })
	for range 20 {
		b := get()
		if b == huge {
			t.Fatal("buffer dengan Cap > maxCap kembali dari pool")
		}
		if b.Cap() > 1024 {
			t.Errorf("Get mengembalikan buffer Cap %d > maxCap 1024", b.Cap())
		}
		call(t, func() { p.Put(b) })
	}
}

func TestSoal04Produce(t *testing.T) {
	items := make([]int, 20)
	for i := range items {
		items[i] = i * 10
	}

	t.Run("backpressure", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			ch := Produce(context.Background(), items, 3)
			if ch == nil {
				t.Fatal("Produce mengembalikan nil")
			}
			if cap(ch) != 3 {
				t.Errorf("cap(ch) = %d, mau 3", cap(ch))
			}
			synctest.Wait() // producer sekarang blok karena channel penuh
			if len(ch) != 3 {
				t.Errorf("tanpa consumer, len(ch) = %d; mau 3 (producer menunggu saat penuh)", len(ch))
			}
			var got []int
			for v := range ch {
				got = append(got, v)
			}
			if !slices.Equal(got, items) {
				t.Errorf("diterima %v, mau %v", got, items)
			}
		})
	})

	t.Run("cancel", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			ch := Produce(ctx, items, 2)
			if ch == nil {
				t.Fatal("Produce mengembalikan nil")
			}
			synctest.Wait()
			<-ch // ambil satu, producer mengisi lagi
			synctest.Wait()
			cancel()
			synctest.Wait() // producer harus sudah berhenti dan menutup channel
			n := 0
			for range ch {
				n++
			}
			if n > 3 {
				t.Errorf("setelah cancel masih menerima %d item; producer harus berhenti", n)
			}
			// Jika goroutine producer masih blok, bubble melaporkan deadlock.
		})
	})

	t.Run("unbuffered & kosong", func(t *testing.T) {
		bubble(t, func(t *testing.T) {
			ch := Produce(context.Background(), []int{1, 2}, -5)
			if ch == nil {
				t.Fatal("Produce mengembalikan nil")
			}
			if cap(ch) != 0 {
				t.Errorf("capacity negatif: cap(ch) = %d, mau 0", cap(ch))
			}
			var got []int
			for v := range ch {
				got = append(got, v)
			}
			if !slices.Equal(got, []int{1, 2}) {
				t.Errorf("diterima %v, mau [1 2]", got)
			}
			ch = Produce(context.Background(), nil, 4)
			if ch == nil {
				t.Fatal("Produce mengembalikan nil")
			}
			if _, ok := <-ch; ok {
				t.Error("items kosong: channel harus langsung ditutup")
			}
		})
	})
}

func TestSoal05BufWriter(t *testing.T) {
	newW := func(w io.Writer, size int) *BufWriter {
		t.Helper()
		var b *BufWriter
		call(t, func() { b = NewBufWriter(w, size) })
		if b == nil {
			t.Fatal("NewBufWriter mengembalikan nil")
		}
		return b
	}
	write := func(b *BufWriter, p []byte) (int, error) {
		t.Helper()
		var n int
		var err error
		call(t, func() { n, err = b.Write(p) })
		return n, err
	}
	flush := func(b *BufWriter) error {
		t.Helper()
		var err error
		call(t, func() { err = b.Flush() })
		return err
	}

	t.Run("tulisan kecil digabung", func(t *testing.T) {
		c := &countW{}
		b := newW(c, 16)
		var want []byte
		for i := range 10 {
			p := []byte(fmt.Sprintf("%05d", i)) // 5 byte
			want = append(want, p...)
			if n, err := write(b, p); n != 5 || err != nil {
				t.Fatalf("Write = (%d, %v), mau (5, nil)", n, err)
			}
		}
		// 50 byte, buffer 16: tiga kali penuh (48 byte), 2 byte tertahan.
		if !slices.Equal(c.calls, []int{16, 16, 16}) {
			t.Errorf("panjang Write ke w = %v, mau [16 16 16]", c.calls)
		}
		if b.Buffered() != 2 {
			t.Errorf("Buffered() = %d, mau 2", b.Buffered())
		}
		if err := flush(b); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(c.buf.Bytes(), want) {
			t.Errorf("isi = %q, mau %q", c.buf.Bytes(), want)
		}
		if !slices.Equal(c.calls, []int{16, 16, 16, 2}) || b.Buffered() != 0 {
			t.Errorf("setelah Flush: calls %v, Buffered %d; mau [16 16 16 2], 0", c.calls, b.Buffered())
		}
		flush(b) // Flush kosong tidak boleh memanggil w
		if len(c.calls) != 4 {
			t.Errorf("Flush pada buffer kosong memanggil w: calls %v", c.calls)
		}
	})

	t.Run("tulisan besar langsung", func(t *testing.T) {
		c := &countW{}
		b := newW(c, 16)
		big := bytes.Repeat([]byte("B"), 100)
		if n, err := write(b, big); n != 100 || err != nil {
			t.Fatalf("Write(100) = (%d, %v)", n, err)
		}
		if !slices.Equal(c.calls, []int{100}) || b.Buffered() != 0 {
			t.Errorf("buffer kosong + p besar: calls %v, Buffered %d; mau [100], 0", c.calls, b.Buffered())
		}

		c2 := &countW{}
		b2 := newW(c2, 16)
		write(b2, []byte("ab"))
		write(b2, big)
		flush(b2)
		if !bytes.Equal(c2.buf.Bytes(), append([]byte("ab"), big...)) {
			t.Errorf("isi salah setelah tulisan kecil + besar")
		}
		// "ab" + 14 byte mengisi buffer (16), lalu sisa 86 byte langsung.
		if !slices.Equal(c2.calls, []int{16, 86}) {
			t.Errorf("calls = %v, mau [16 86]", c2.calls)
		}
	})

	t.Run("p tidak disimpan", func(t *testing.T) {
		c := &countW{}
		b := newW(c, 16)
		p := []byte("abc")
		write(b, p)
		copy(p, "XYZ") // pemanggil memakai ulang buffernya
		flush(b)
		if c.buf.String() != "abc" {
			t.Errorf("isi = %q, mau \"abc\" (BufWriter harus menyalin p)", c.buf.String())
		}
	})

	t.Run("error sticky", func(t *testing.T) {
		boom := errors.New("koneksi putus")
		c := &countW{fail: boom}
		b := newW(c, 4)
		write(b, []byte("ab"))
		_, err := write(b, []byte("cdef")) // memicu flush → gagal
		if !errors.Is(err, boom) {
			t.Errorf("Write yang memicu flush: err = %v, mau %v", err, boom)
		}
		calls := len(c.calls)
		if _, err := write(b, []byte("x")); !errors.Is(err, boom) {
			t.Errorf("Write setelah gagal: err = %v, mau %v", err, boom)
		}
		if err := flush(b); !errors.Is(err, boom) {
			t.Errorf("Flush setelah gagal: err = %v, mau %v", err, boom)
		}
		if len(c.calls) != calls {
			t.Errorf("w masih dipanggil setelah error (%d → %d panggilan)", calls, len(c.calls))
		}
	})

	t.Run("short write", func(t *testing.T) {
		c := &countW{short: true}
		b := newW(c, 8)
		write(b, []byte("abc"))
		if err := flush(b); !errors.Is(err, io.ErrShortWrite) {
			t.Errorf("Flush dengan short write: err = %v, mau io.ErrShortWrite", err)
		}
	})

	t.Run("ukuran default", func(t *testing.T) {
		c := &countW{}
		b := newW(c, 0)
		write(b, make([]byte, 4000))
		if len(c.calls) != 0 {
			t.Errorf("size 0 → buffer 4096; 4000 byte harus masih ditampung, calls %v", c.calls)
		}
		flush(b)
		if c.buf.Len() != 4000 {
			t.Errorf("setelah Flush %d byte, mau 4000", c.buf.Len())
		}
	})
}
