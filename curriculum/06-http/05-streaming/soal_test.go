package streaminglab

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// flushWriter adalah ResponseWriter palsu yang mencatat isi body pada setiap Flush.
type flushWriter struct {
	mu        sync.Mutex
	h         http.Header
	buf       bytes.Buffer
	chunks    []string
	deadlines []time.Time
	failAfter int // >0: Write ke-failAfter+1 dan seterusnya gagal
	writes    int
}

func newFlushWriter() *flushWriter { return &flushWriter{h: http.Header{}} }

func (f *flushWriter) Header() http.Header { return f.h }
func (f *flushWriter) WriteHeader(int)     {}
func (f *flushWriter) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes++
	if f.failAfter > 0 && f.writes > f.failAfter {
		return 0, errors.New("koneksi putus")
	}
	return f.buf.Write(b)
}
func (f *flushWriter) Flush() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chunks = append(f.chunks, f.buf.String())
	f.buf.Reset()
}
func (f *flushWriter) SetWriteDeadline(t time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deadlines = append(f.deadlines, t)
	return nil
}

// noFlushWriter tidak bisa di-flush.
type noFlushWriter struct{ h http.Header }

func (n *noFlushWriter) Header() http.Header         { return n.h }
func (n *noFlushWriter) WriteHeader(int)             {}
func (n *noFlushWriter) Write(b []byte) (int, error) { return len(b), nil }

// tracked membungkus handler dan menutup done saat ServeHTTP selesai.
func tracked(h http.Handler) (http.Handler, <-chan struct{}) {
	done := make(chan struct{})
	var once sync.Once
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer once.Do(func() { close(done) })
		h.ServeHTTP(w, r)
	}), done
}

func readLine(t *testing.T, br *bufio.Reader) string {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		s, _ := br.ReadString('\n')
		ch <- s
	}()
	select {
	case s := <-ch:
		return s
	case <-time.After(3 * time.Second):
		t.Fatal("tidak ada data dalam 3 detik (lupa Flush?)")
		return ""
	}
}

func TestPemanasan01FormatSSE(t *testing.T) {
	cases := []struct {
		ev   Event
		want string
	}{
		{Event{Data: "halo"}, "data: halo\n\n"},
		{Event{ID: "7", Event: "harga", Data: "a\nb"}, "id: 7\nevent: harga\ndata: a\ndata: b\n\n"},
		{Event{Data: ""}, "data: \n\n"},
		{Event{Retry: 3000, Data: "x"}, "retry: 3000\ndata: x\n\n"},
		{Event{Retry: -1, Data: "x"}, "data: x\n\n"},
		{Event{Data: "a\r\nb\rc"}, "data: a\ndata: b\ndata: c\n\n"},
		{Event{ID: "1\ndata: palsu", Event: "x\r\ny", Data: "ok"}, "id: 1data: palsu\nevent: xy\ndata: ok\n\n"},
		{Event{Data: `{"harga":100}`}, "data: {\"harga\":100}\n\n"},
	}
	for _, c := range cases {
		if got := FormatSSE(c.ev); got != c.want {
			t.Errorf("FormatSSE(%+v)\n got %q\nwant %q", c.ev, got, c.want)
		}
	}
}

func TestPemanasan02StreamLines(t *testing.T) {
	fw := newFlushWriter()
	if err := StreamLines(fw, []string{"satu", "dua", "tiga"}); err != nil {
		t.Fatalf("StreamLines error: %v", err)
	}
	want := []string{"satu\n", "dua\n", "tiga\n"}
	if !reflect.DeepEqual(fw.chunks, want) {
		t.Errorf("isi per flush = %q, mau %q (flush setelah SETIAP baris)", fw.chunks, want)
	}

	rec := httptest.NewRecorder()
	if err := StreamLines(rec, []string{"a"}); err != nil || rec.Body.String() != "a\n" || !rec.Flushed {
		t.Errorf("dengan ResponseRecorder: err=%v body=%q flushed=%v", err, rec.Body.String(), rec.Flushed)
	}

	if err := StreamLines(newFlushWriter(), nil); err != nil {
		t.Errorf("lines kosong harus nil, dapat %v", err)
	}

	err := StreamLines(&noFlushWriter{h: http.Header{}}, []string{"a"})
	if !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("writer tanpa Flush: err = %v, mau http.ErrNotSupported", err)
	}

	bad := newFlushWriter()
	bad.failAfter = 1
	if err := StreamLines(bad, []string{"a", "b", "c"}); err == nil {
		t.Error("Write gagal tapi StreamLines mengembalikan nil")
	}
}

func TestSoal01SSEHandler(t *testing.T) {
	events := make(chan Event)
	h, done := tracked(SSEHandler(events, 0))
	srv := httptest.NewServer(h)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)

	type result struct {
		resp *http.Response
		err  error
	}
	got := make(chan result, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		got <- result{resp, err}
	}()
	var resp *http.Response
	select {
	case r := <-got:
		if r.err != nil {
			t.Fatalf("Do: %v", r.err)
		}
		resp = r.resp
	case <-time.After(3 * time.Second):
		t.Fatal("header response belum diterima padahal belum ada event; flush header di awal")
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, mau text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, mau no-cache", cc)
	}

	br := bufio.NewReader(resp.Body)
	send := func(ev Event) {
		select {
		case events <- ev:
		case <-time.After(3 * time.Second):
			t.Fatal("handler tidak menerima event dari channel")
		}
	}
	send(Event{ID: "1", Data: "pertama"})
	if l := readLine(t, br); l != "id: 1\n" {
		t.Fatalf("baris 1 = %q", l)
	}
	if l := readLine(t, br); l != "data: pertama\n" {
		t.Fatalf("baris 2 = %q", l)
	}
	readLine(t, br) // baris kosong
	send(Event{Data: "kedua"})
	if l := readLine(t, br); l != "data: kedua\n" {
		t.Fatalf("event kedua = %q", l)
	}

	cancel() // client disconnect
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handler tidak berhenti setelah client disconnect; pantau r.Context().Done()")
	}

	t.Run("channel ditutup", func(t *testing.T) {
		ev := make(chan Event, 2)
		ev <- Event{Data: "a"}
		ev <- Event{Data: "b"}
		close(ev)
		rec := httptest.NewRecorder()
		finished := make(chan struct{})
		go func() {
			SSEHandler(ev, 0).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			close(finished)
		}()
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Fatal("handler tidak selesai setelah channel ditutup")
		}
		if b := rec.Body.String(); b != "data: a\n\ndata: b\n\n" {
			t.Errorf("body = %q", b)
		}
	})

	t.Run("heartbeat", func(t *testing.T) {
		ev := make(chan Event)
		h, done := tracked(SSEHandler(ev, 30*time.Millisecond))
		srv := httptest.NewServer(h)
		defer srv.Close()
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		br := bufio.NewReader(resp.Body)
		l := readLine(t, br)
		cancel()
		resp.Body.Close()
		if l != ": ping\n" {
			t.Errorf("baris pertama saat idle = %q, mau \": ping\\n\"", l)
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("handler heartbeat tidak berhenti setelah disconnect")
		}
	})
}

func TestSoal02ReadSSE(t *testing.T) {
	stream := ": komentar pembuka\n" +
		"retry: 5000\n" +
		"id: 1\n" +
		"event: harga\n" +
		"data: baris1\n" +
		"data:baris2\n" +
		"\n" +
		"data:  dua spasi\n" +
		"\r\n" +
		"event: tanpa-data\n" +
		"\n" +
		"data\n" +
		"retry: abc\n" +
		"field-aneh: x\n" +
		"\n" +
		"data: terpotong tanpa baris kosong"

	var got []Event
	err := ReadSSE(strings.NewReader(stream), func(ev Event) bool {
		got = append(got, ev)
		return true
	})
	if err != nil {
		t.Fatalf("ReadSSE error: %v", err)
	}
	want := []Event{
		{ID: "1", Event: "harga", Data: "baris1\nbaris2", Retry: 5000},
		{Data: " dua spasi"},
		{Data: ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n got %+v\nwant %+v", got, want)
	}

	t.Run("berhenti saat fn false", func(t *testing.T) {
		n := 0
		err := ReadSSE(strings.NewReader("data: a\n\ndata: b\n\ndata: c\n\n"), func(Event) bool {
			n++
			return n < 2
		})
		if err != nil || n != 2 {
			t.Errorf("n=%d err=%v; mau berhenti setelah event ke-2", n, err)
		}
	})

	t.Run("round trip dengan FormatSSE", func(t *testing.T) {
		in := []Event{{ID: "9", Event: "x", Data: "a\nb", Retry: 10}, {Data: "c"}}
		var buf strings.Builder
		for _, ev := range in {
			buf.WriteString(FormatSSE(ev))
		}
		var out []Event
		ReadSSE(strings.NewReader(buf.String()), func(ev Event) bool { out = append(out, ev); return true })
		if !reflect.DeepEqual(in, out) {
			t.Errorf("round trip: got %+v, want %+v", out, in)
		}
	})

	t.Run("error baca diteruskan", func(t *testing.T) {
		r := io.MultiReader(strings.NewReader("data: a\n\n"), errReader{})
		if err := ReadSSE(r, func(Event) bool { return true }); err == nil {
			t.Error("error dari reader harus dikembalikan")
		}
	})
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("koneksi reset") }

func TestSoal03NDJSONHandler(t *testing.T) {
	gate := make(chan struct{})
	stopped := make(chan struct{})
	seq := func(yield func(any) bool) {
		defer close(stopped)
		for i := 1; ; i++ {
			if i > 1 {
				select {
				case <-gate:
				case <-time.After(5 * time.Second):
					return
				}
			}
			if !yield(map[string]int{"n": i}) {
				return
			}
		}
	}
	srv := httptest.NewServer(NDJSONHandler(seq))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("Content-Type = %q, mau application/x-ndjson", ct)
	}
	br := bufio.NewReader(resp.Body)
	for want := 1; want <= 3; want++ {
		line := readLine(t, br)
		var m map[string]int
		if err := json.Unmarshal([]byte(line), &m); err != nil || m["n"] != want {
			t.Fatalf("baris %d = %q (err %v), mau {\"n\":%d}", want, line, err, want)
		}
		if want < 3 {
			gate <- struct{}{} // item berikutnya baru dibuat setelah baris ini diterima client
		}
	}

	cancel()
	resp.Body.Close()
	// lepaskan iterator yang mungkin sedang menunggu gate
	go func() {
		for {
			select {
			case gate <- struct{}{}:
			case <-stopped:
				return
			}
		}
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("iterator tidak berhenti setelah client disconnect")
	}

	t.Run("item gagal di-encode", func(t *testing.T) {
		calls := 0
		seq := func(yield func(any) bool) {
			for _, v := range []any{1, make(chan int), 3} {
				calls++
				if !yield(v) {
					return
				}
			}
		}
		rec := httptest.NewRecorder()
		NDJSONHandler(seq).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Body.String() != "1\n" || calls != 2 {
			t.Errorf("body=%q calls=%d; mau berhenti di item yang gagal di-encode", rec.Body.String(), calls)
		}
	})
}

func TestSoal04UploadHandler(t *testing.T) {
	srv := httptest.NewServer(UploadHandler(5 << 20))
	defer srv.Close()

	// kirim 3 MiB lewat pipe: body benar-benar mengalir, tidak disiapkan dulu di memori.
	pr, pw := io.Pipe()
	hash := sha256.New()
	go func() {
		chunk := bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64 KiB
		for range 48 {
			hash.Write(chunk)
			if _, err := pw.Write(chunk); err != nil {
				return
			}
		}
		pw.Close()
	}()
	resp, err := http.Post(srv.URL, "application/octet-stream", pr)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, mau 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var res UploadResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := UploadResult{Bytes: 3 << 20, SHA256: hex.EncodeToString(hash.Sum(nil))}
	if res != want {
		t.Errorf("hasil = %+v, mau %+v", res, want)
	}

	t.Run("terlalu besar", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", 101)))
		UploadHandler(100).ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("status = %d, mau 413", rec.Code)
		}
	})
	t.Run("tepat di batas", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", 100)))
		UploadHandler(100).ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"bytes":100`) {
			t.Errorf("status=%d body=%q; 100 byte dengan batas 100 harus diterima", rec.Code, rec.Body.String())
		}
	})
	t.Run("error baca", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", io.MultiReader(strings.NewReader("ab"), errReader{}))
		UploadHandler(100).ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, mau 400", rec.Code)
		}
	})
}

func TestSoal05TickerHandler(t *testing.T) {
	t.Run("deadline diperpanjang per event", func(t *testing.T) {
		fw := newFlushWriter()
		start := time.Now()
		TickerHandler(3, time.Millisecond, 2*time.Second).ServeHTTP(fw, httptest.NewRequest(http.MethodGet, "/", nil))
		if want := []string{"data: 1\n\n", "data: 2\n\n", "data: 3\n\n"}; !reflect.DeepEqual(fw.chunks, want) {
			t.Fatalf("isi per flush = %q, mau %q", fw.chunks, want)
		}
		if ct := fw.h.Get("Content-Type"); ct != "text/event-stream" {
			t.Errorf("Content-Type = %q", ct)
		}
		if len(fw.deadlines) != 3 {
			t.Fatalf("SetWriteDeadline dipanggil %d kali, mau 3 (sekali sebelum setiap event)", len(fw.deadlines))
		}
		for i, d := range fw.deadlines {
			if d.Before(start.Add(2*time.Second)) || d.After(time.Now().Add(2*time.Second)) {
				t.Errorf("deadline ke-%d = %v; mau sekitar time.Now()+perWrite", i+1, d)
			}
		}
	})

	t.Run("recorder tanpa SetWriteDeadline tetap jalan", func(t *testing.T) {
		rec := httptest.NewRecorder()
		TickerHandler(2, time.Millisecond, time.Second).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Body.String() != "data: 1\n\ndata: 2\n\n" {
			t.Errorf("body = %q", rec.Body.String())
		}
	})

	t.Run("server dengan WriteTimeout pendek", func(t *testing.T) {
		srv := httptest.NewUnstartedServer(TickerHandler(5, 60*time.Millisecond, time.Second))
		srv.Config.WriteTimeout = 150 * time.Millisecond // total stream ~240ms > WriteTimeout
		srv.Start()
		defer srv.Close()
		resp, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var got []string
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if sc.Text() != "" {
				got = append(got, sc.Text())
			}
		}
		want := []string{"data: 1", "data: 2", "data: 3", "data: 4", "data: 5"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("client menerima %q (err %v), mau %q; perpanjang write deadline per event", got, sc.Err(), want)
		}
	})

	t.Run("berhenti saat client disconnect", func(t *testing.T) {
		h, done := tracked(TickerHandler(1000, 20*time.Millisecond, time.Second))
		srv := httptest.NewServer(h)
		defer srv.Close()
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		readLine(t, bufio.NewReader(resp.Body))
		cancel()
		resp.Body.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal(fmt.Sprint("handler masih berjalan setelah client disconnect"))
		}
	})
}
