package designlab

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test.
func aman(t *testing.T, nama string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panic: %v", nama, r)
		}
	}()
	f()
}

// readerGagal mengembalikan beberapa byte lalu error.
type readerGagal struct{ sisa int }

var errDisk = errors.New("disk rusak")

func (r *readerGagal) Read(p []byte) (int, error) {
	if r.sisa == 0 {
		return 0, errDisk
	}
	n := min(len(p), r.sisa, 3)
	r.sisa -= n
	return n, nil
}

func TestPemanasan01HitungByte(t *testing.T) {
	cases := []struct {
		nama string
		r    io.Reader
		want int64
	}{
		{"strings.Reader", strings.NewReader("halo dunia"), 10},
		{"bytes.Buffer", bytes.NewBufferString("abc"), 3},
		{"kosong", strings.NewReader(""), 0},
		{"besar via bufio", bufio.NewReader(strings.NewReader(strings.Repeat("x", 100_000))), 100_000},
		{"iotest-like satu byte", io.LimitReader(strings.NewReader("123456789"), 5), 5},
	}
	for _, c := range cases {
		got, err := HitungByte(c.r)
		if got != c.want || err != nil {
			t.Errorf("HitungByte(%s) = %d, %v; mau %d, nil", c.nama, got, err, c.want)
		}
	}
	got, err := HitungByte(&readerGagal{sisa: 7})
	if !errors.Is(err, errDisk) || got != 7 {
		t.Errorf("HitungByte(reader gagal) = %d, %v; mau 7, %v", got, err, errDisk)
	}
}

func TestPemanasan02Greeter(t *testing.T) {
	g := GreeterFunc(func(n string) string { return "Halo, " + n + "!" })
	if got := g.Greet("Ani"); got != "Halo, Ani!" {
		t.Errorf("GreeterFunc.Greet = %q, mau %q", got, "Halo, Ani!")
	}
	got := SapaSemua(g, []string{"Ani", "Budi"})
	if !reflect.DeepEqual(got, []string{"Halo, Ani!", "Halo, Budi!"}) {
		t.Errorf("SapaSemua = %q", got)
	}
	if got := SapaSemua(g, nil); len(got) != 0 {
		t.Errorf("SapaSemua(nil) = %q, mau kosong", got)
	}
	// Greeter lain (struct) juga harus bisa dipakai.
	got = SapaSemua(formal{}, []string{"Citra"})
	if !reflect.DeepEqual(got, []string{"Selamat pagi, Citra"}) {
		t.Errorf("SapaSemua(formal) = %q", got)
	}
}

type formal struct{}

func (formal) Greet(n string) string { return "Selamat pagi, " + n }

// ---- Fake untuk Soal 1: adapter func type, tanpa library mock ----

type getterFunc func(ctx context.Context, id int64) (User, error)

func (f getterFunc) GetUser(ctx context.Context, id int64) (User, error) { return f(ctx, id) }

type senderFunc func(ctx context.Context, to, subject, body string) error

func (f senderFunc) Send(ctx context.Context, to, subject, body string) error {
	return f(ctx, to, subject, body)
}

type kiriman struct{ to, subject, body string }

func TestSoal01Reminder(t *testing.T) {
	users := map[int64]User{
		1: {ID: 1, Nama: "Budi", Email: "budi@x.id"},
		2: {ID: 2, Nama: "Tanpa Email"},
	}
	getter := getterFunc(func(_ context.Context, id int64) (User, error) {
		u, ok := users[id]
		if !ok {
			return User{}, ErrNotFound
		}
		return u, nil
	})
	var sent []kiriman
	okSender := senderFunc(func(_ context.Context, to, subject, body string) error {
		sent = append(sent, kiriman{to, subject, body})
		return nil
	})
	ctx := context.Background()

	t.Run("sukses", func(t *testing.T) {
		sent = nil
		r := &Reminder{Users: getter, Mail: okSender}
		if err := r.Remind(ctx, 1); err != nil {
			t.Fatalf("Remind(1) = %v, mau nil", err)
		}
		want := []kiriman{{"budi@x.id", "Pengingat", "Halo Budi, jangan lupa menyelesaikan pesananmu."}}
		if !reflect.DeepEqual(sent, want) {
			t.Fatalf("kiriman = %+v, mau %+v", sent, want)
		}
	})

	t.Run("user tidak ada", func(t *testing.T) {
		sent = nil
		r := &Reminder{Users: getter, Mail: okSender}
		err := r.Remind(ctx, 99)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Remind(99) = %v, mau membungkus ErrNotFound", err)
		}
		if err != nil && !strings.Contains(err.Error(), "ambil user 99") {
			t.Errorf("pesan error %q harus memuat \"ambil user 99\"", err)
		}
		if len(sent) != 0 {
			t.Error("Send tidak boleh dipanggil")
		}
	})

	t.Run("tanpa email", func(t *testing.T) {
		sent = nil
		r := &Reminder{Users: getter, Mail: okSender}
		if err := r.Remind(ctx, 2); !errors.Is(err, ErrNoEmail) {
			t.Fatalf("Remind(2) = %v, mau ErrNoEmail", err)
		}
		if len(sent) != 0 {
			t.Error("Send tidak boleh dipanggil untuk user tanpa email")
		}
	})

	t.Run("send gagal", func(t *testing.T) {
		errSMTP := errors.New("smtp down")
		r := &Reminder{Users: getter, Mail: senderFunc(func(context.Context, string, string, string) error {
			return errSMTP
		})}
		err := r.Remind(ctx, 1)
		if !errors.Is(err, errSMTP) || !strings.HasPrefix(err.Error(), "kirim: ") {
			t.Fatalf("Remind = %v, mau \"kirim: ...\" yang membungkus errSMTP", err)
		}
	})

	t.Run("context diteruskan", func(t *testing.T) {
		type kunci struct{}
		c := context.WithValue(ctx, kunci{}, "req-42")
		var dapat []any
		r := &Reminder{
			Users: getterFunc(func(c context.Context, id int64) (User, error) {
				dapat = append(dapat, c.Value(kunci{}))
				return users[1], nil
			}),
			Mail: senderFunc(func(c context.Context, _, _, _ string) error {
				dapat = append(dapat, c.Value(kunci{}))
				return nil
			}),
		}
		if err := r.Remind(c, 1); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(dapat, []any{"req-42", "req-42"}) {
			t.Fatalf("ctx tidak diteruskan ke dependency: %v", dapat)
		}
	})
}

func TestSoal02Size(t *testing.T) {
	buf := bytes.NewBufferString("abcdef")
	buf.Next(2) // sisa 4

	dir := t.TempDir()
	path := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	cases := []struct {
		nama   string
		r      io.Reader
		want   int64
		wantOK bool
	}{
		{"strings.Reader", strings.NewReader("halo"), 4, true},
		{"bytes.Reader", bytes.NewReader([]byte{1, 2, 3}), 3, true},
		{"bytes.Buffer sisa", buf, 4, true},
		{"*os.File", f, 10, true},
		{"direktori", d, 0, false},
		{"LimitReader", io.LimitReader(strings.NewReader("halo"), 2), 0, false},
		{"nil", nil, 0, false},
	}
	for _, c := range cases {
		aman(t, "Size("+c.nama+")", func() {
			got, ok := Size(c.r)
			if got != c.want || ok != c.wantOK {
				t.Errorf("Size(%s) = %d,%v; mau %d,%v", c.nama, got, ok, c.want, c.wantOK)
			}
		})
	}
}

func TestSoal03Chain(t *testing.T) {
	var jejak []string
	mw := func(nama string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				jejak = append(jejak, nama+">")
				next.ServeHTTP(w, r)
				jejak = append(jejak, "<"+nama)
			})
		}
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jejak = append(jejak, "h")
		io.WriteString(w, "ok")
	})

	t.Run("urutan", func(t *testing.T) {
		jejak = nil
		c := Chain(h, mw("A"), mw("B"), mw("C"))
		if c == nil {
			t.Fatal("Chain mengembalikan nil")
		}
		c.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		want := []string{"A>", "B>", "C>", "h", "<C", "<B", "<A"}
		if !reflect.DeepEqual(jejak, want) {
			t.Fatalf("jejak = %v, mau %v", jejak, want)
		}
	})

	t.Run("tanpa middleware", func(t *testing.T) {
		jejak = nil
		c := Chain(h)
		if c == nil {
			t.Fatal("Chain(h) mengembalikan nil")
		}
		rec := httptest.NewRecorder()
		c.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Body.String() != "ok" || !reflect.DeepEqual(jejak, []string{"h"}) {
			t.Fatalf("Chain(h) tidak sama dengan h: body=%q jejak=%v", rec.Body.String(), jejak)
		}
	})

	t.Run("RequireHeader", func(t *testing.T) {
		mwReq := RequireHeader("X-Request-ID")
		if mwReq == nil {
			t.Fatal("RequireHeader mengembalikan nil")
		}
		c := Chain(h, mw("log"), mwReq)
		if c == nil {
			t.Fatal("Chain mengembalikan nil")
		}

		jejak = nil
		rec := httptest.NewRecorder()
		c.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("tanpa header: status %d, mau 400", rec.Code)
		}
		if got := rec.Body.String(); got != "header X-Request-ID wajib\n" {
			t.Errorf("tanpa header: body %q, mau %q", got, "header X-Request-ID wajib\n")
		}
		if !reflect.DeepEqual(jejak, []string{"log>", "<log"}) {
			t.Errorf("handler tidak boleh dipanggil; jejak = %v", jejak)
		}

		jejak = nil
		rec = httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Request-ID", "abc")
		c.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
			t.Errorf("dengan header: status %d body %q, mau 200 \"ok\"", rec.Code, rec.Body.String())
		}

		rec = httptest.NewRecorder()
		req = httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Request-ID", "")
		c.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("header kosong: status %d, mau 400", rec.Code)
		}
	})
}

func TestSoal04CountingConn(t *testing.T) {
	deadline := time.Now().Add(5 * time.Second)

	t.Run("baca", func(t *testing.T) {
		a, b := net.Pipe()
		defer b.Close()
		cc := NewCountingConn(a)
		if cc == nil {
			t.Fatal("NewCountingConn mengembalikan nil")
		}
		defer cc.Close()
		cc.SetDeadline(deadline) // diteruskan lewat embedding
		go func() {
			b.Write([]byte("hello "))
			b.Write([]byte("world"))
			b.Close()
		}()
		var got []byte
		buf := make([]byte, 4)
		for {
			n, err := cc.Read(buf)
			got = append(got, buf[:n]...)
			if err != nil {
				break
			}
			if n == 0 {
				t.Fatal("Read mengembalikan 0, nil: jangan begitu")
			}
		}
		if string(got) != "hello world" {
			t.Errorf("data terbaca %q, mau %q", got, "hello world")
		}
		if cc.BytesRead() != 11 {
			t.Errorf("BytesRead = %d, mau 11", cc.BytesRead())
		}
	})

	t.Run("tulis dan method lain", func(t *testing.T) {
		a, b := net.Pipe()
		defer b.Close()
		cc := NewCountingConn(a)
		if cc == nil {
			t.Fatal("NewCountingConn mengembalikan nil")
		}
		cc.SetDeadline(deadline)
		done := make(chan []byte)
		go func() {
			data, _ := io.ReadAll(b)
			done <- data
		}()
		cc.Write([]byte("abc"))
		cc.Write([]byte("defg"))
		if cc.BytesWritten() != 7 {
			t.Errorf("BytesWritten = %d, mau 7", cc.BytesWritten())
		}
		if cc.LocalAddr() == nil {
			t.Error("LocalAddr harus diteruskan ke conn asli")
		}
		if err := cc.Close(); err != nil {
			t.Errorf("Close = %v", err)
		}
		select {
		case data := <-done:
			if string(data) != "abcdefg" {
				t.Errorf("pihak lain menerima %q", data)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timeout: Close tidak diteruskan?")
		}
	})

	t.Run("concurrent", func(t *testing.T) {
		a, b := net.Pipe()
		cc := NewCountingConn(a)
		if cc == nil {
			t.Fatal("NewCountingConn mengembalikan nil")
		}
		cc.SetDeadline(deadline)
		b.SetDeadline(deadline)
		const n = 200
		var wg sync.WaitGroup
		wg.Add(4)
		go func() { // pihak b: echo
			defer wg.Done()
			io.Copy(b, b)
		}()
		go func() {
			defer wg.Done()
			for range n {
				cc.Write([]byte("xy"))
			}
		}()
		go func() {
			defer wg.Done()
			buf := make([]byte, 64)
			total := 0
			for total < 2*n {
				k, err := cc.Read(buf)
				total += k
				if err != nil {
					return
				}
			}
		}()
		go func() { // pembaca statistik paralel
			defer wg.Done()
			for range 100 {
				_ = cc.BytesRead() + cc.BytesWritten()
			}
		}()
		time.Sleep(10 * time.Millisecond)
		waitDone := make(chan struct{})
		go func() {
			for cc.BytesRead() < 2*n && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			cc.Close()
			b.Close()
			wg.Wait()
			close(waitDone)
		}()
		select {
		case <-waitDone:
		case <-time.After(8 * time.Second):
			t.Fatal("timeout")
		}
		if cc.BytesWritten() != 2*n || cc.BytesRead() != 2*n {
			t.Errorf("BytesWritten=%d BytesRead=%d, mau %d dan %d", cc.BytesWritten(), cc.BytesRead(), 2*n, 2*n)
		}
	})
}

// hijackRW adalah ResponseWriter yang mendukung Hijack.
type hijackRW struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (h *hijackRW) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return nil, nil, nil
}

func TestSoal05StatusRecorder(t *testing.T) {
	t.Run("status dan byte", func(t *testing.T) {
		rec := httptest.NewRecorder()
		sr := NewStatusRecorder(rec)
		if sr == nil {
			t.Fatal("NewStatusRecorder mengembalikan nil")
		}
		if sr.Status() != 0 {
			t.Errorf("Status awal = %d, mau 0", sr.Status())
		}
		sr.WriteHeader(http.StatusNotFound)
		sr.WriteHeader(http.StatusInternalServerError) // diabaikan
		sr.Write([]byte("tidak "))
		sr.Write([]byte("ada"))
		if sr.Status() != 404 || sr.BytesWritten() != 9 {
			t.Errorf("Status=%d Bytes=%d, mau 404 dan 9", sr.Status(), sr.BytesWritten())
		}
		if rec.Code != 404 || rec.Body.String() != "tidak ada" {
			t.Errorf("tidak diteruskan: code=%d body=%q", rec.Code, rec.Body.String())
		}

		sr2 := NewStatusRecorder(httptest.NewRecorder())
		sr2.Write([]byte("x"))
		if sr2.Status() != 200 {
			t.Errorf("Write tanpa WriteHeader: Status=%d, mau 200", sr2.Status())
		}
	})

	t.Run("Flusher tetap ada", func(t *testing.T) {
		rec := httptest.NewRecorder()
		sr := NewStatusRecorder(rec)
		if sr == nil {
			t.Fatal("NewStatusRecorder mengembalikan nil")
		}
		var w http.ResponseWriter = sr
		f, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("StatusRecorder harus memenuhi http.Flusher")
		}
		f.Flush()
		if !rec.Flushed {
			t.Error("Flush tidak diteruskan ke ResponseWriter asli")
		}
		// ResponseWriter tanpa Flush: tidak boleh panic.
		aman(t, "Flush pada writer tanpa Flusher", func() {
			NewStatusRecorder(struct{ http.ResponseWriter }{httptest.NewRecorder()}).Flush()
		})
	})

	t.Run("Unwrap untuk ResponseController", func(t *testing.T) {
		hj := &hijackRW{ResponseRecorder: httptest.NewRecorder()}
		sr := NewStatusRecorder(hj)
		if sr == nil {
			t.Fatal("NewStatusRecorder mengembalikan nil")
		}
		if sr.Unwrap() != http.ResponseWriter(hj) {
			t.Fatal("Unwrap harus mengembalikan ResponseWriter asli")
		}
		if _, _, err := http.NewResponseController(sr).Hijack(); err != nil || !hj.hijacked {
			t.Errorf("Hijack lewat ResponseController gagal: %v", err)
		}
	})

	t.Run("LogStatus", func(t *testing.T) {
		type log struct {
			status int
			bytes  int64
		}
		var logs []log
		logFn := func(s int, b int64) { logs = append(logs, log{s, b}) }
		handlers := []http.HandlerFunc{
			func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") },
			func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", http.StatusTeapot) },
			func(w http.ResponseWriter, r *http.Request) {},
			func(w http.ResponseWriter, r *http.Request) {
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Errorf("Flush lewat ResponseController di dalam LogStatus: %v", err)
				}
				io.WriteString(w, "x")
			},
		}
		for _, h := range handlers {
			lh := LogStatus(h, logFn)
			if lh == nil {
				t.Fatal("LogStatus mengembalikan nil")
			}
			lh.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		}
		want := []log{{200, 5}, {418, 5}, {200, 0}, {200, 1}}
		if !reflect.DeepEqual(logs, want) {
			t.Fatalf("logs = %+v, mau %+v", logs, want)
		}
	})
}
