package serverlab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// listen membuka listener lokal di port acak; ditutup otomatis di akhir test.
func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// client baru dengan Transport sendiri (koneksi tidak dibagi antar test) dan timeout,
// supaya test tidak pernah menggantung pada stub.
func newClient() *http.Client {
	return &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second}
}

func get(c *http.Client, url string) (int, string, error) {
	res, err := c.Get(url)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, string(b), err
}

func TestPemanasan01NewServer(t *testing.T) {
	h := http.NotFoundHandler()
	srv := NewServer(":8080", h)
	if srv == nil {
		t.Fatal("NewServer mengembalikan nil")
	}
	if srv.Addr != ":8080" {
		t.Errorf("Addr = %q, mau \":8080\"", srv.Addr)
	}
	if srv.Handler == nil {
		t.Error("Handler nil: server akan memakai http.DefaultServeMux!")
	}
	checks := []struct {
		name      string
		got, want time.Duration
	}{
		{"ReadHeaderTimeout", srv.ReadHeaderTimeout, 5 * time.Second},
		{"ReadTimeout", srv.ReadTimeout, 10 * time.Second},
		{"WriteTimeout", srv.WriteTimeout, 30 * time.Second},
		{"IdleTimeout", srv.IdleTimeout, 120 * time.Second},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, mau %v", c.name, c.got, c.want)
		}
	}
	if srv.MaxHeaderBytes != 1<<20 {
		t.Errorf("MaxHeaderBytes = %d, mau %d", srv.MaxHeaderBytes, 1<<20)
	}
}

func TestPemanasan02Serve(t *testing.T) {
	ln := listen(t)
	srv := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }),
		ReadHeaderTimeout: time.Second,
	}
	t.Cleanup(func() { srv.Close() })
	errc := make(chan error, 1)
	go func() { errc <- Serve(srv, ln) }()

	code, body, err := get(newClient(), "http://"+ln.Addr().String()+"/")
	if err != nil || code != 200 || body != "ok" {
		t.Fatalf("GET → %d %q err=%v; Serve harus benar-benar melayani listener", code, body, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Errorf("Serve setelah Shutdown = %v, mau nil (http.ErrServerClosed bukan kegagalan)", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve tidak kembali setelah Shutdown")
	}

	t.Run("error lain diteruskan", func(t *testing.T) {
		ln := listen(t)
		ln.Close() // listener rusak: Serve langsung gagal
		err := Serve(&http.Server{Handler: http.NotFoundHandler()}, ln)
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			t.Errorf("Serve dengan listener tertutup = %v, mau error selain ErrServerClosed", err)
		}
	})
}

func TestSoal01EchoLimited(t *testing.T) {
	h := EchoLimited(10)
	if h == nil {
		t.Fatal("EchoLimited mengembalikan nil")
	}
	cases := []struct {
		body string
		code int
		want string
	}{
		{"halo", 200, "halo"},
		{"", 200, ""},
		{"0123456789", 200, "0123456789"}, // tepat di batas
		{"0123456789X", 413, "request body too large\n"},
		{strings.Repeat("x", 1<<20), 413, "request body too large\n"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/echo", strings.NewReader(c.body)))
		if rec.Code != c.code || rec.Body.String() != c.want {
			t.Errorf("body %d byte → %d %q, mau %d %q", len(c.body), rec.Code, short(rec.Body.String()), c.code, c.want)
		}
	}

	t.Run("lewat server sungguhan", func(t *testing.T) {
		srv := httptest.NewServer(EchoLimited(1024))
		defer srv.Close()
		res, err := newClient().Post(srv.URL, "text/plain", strings.NewReader(strings.Repeat("a", 64<<10)))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 413 {
			t.Errorf("POST 64KB dengan batas 1KB → %d, mau 413", res.StatusCode)
		}
	})
}

func short(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}

func TestSoal02WithTimeout(t *testing.T) {
	fast := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Custom", "1")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "cepat")
	})
	h := WithTimeout(fast, time.Second)
	if h == nil {
		t.Fatal("WithTimeout mengembalikan nil")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 201 || rec.Body.String() != "cepat" || rec.Header().Get("X-Custom") != "1" {
		t.Errorf("handler cepat → %d %q X-Custom=%q, mau 201 \"cepat\" \"1\"", rec.Code, rec.Body.String(), rec.Header().Get("X-Custom"))
	}

	type result struct {
		ctxErr error
	}
	done := make(chan result, 1)
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var res result
		select {
		case <-r.Context().Done():
			res.ctxErr = r.Context().Err()
		case <-time.After(time.Second):
		}
		io.WriteString(w, "terlambat") // diabaikan: response 503 sudah dikirim
		done <- res
	})
	rec = httptest.NewRecorder()
	start := time.Now()
	WithTimeout(slow, 50*time.Millisecond).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	elapsed := time.Since(start)
	if rec.Code != 503 || rec.Body.String() != `{"error":"timeout"}` {
		t.Errorf("handler lambat → %d %q, mau 503 {\"error\":\"timeout\"}", rec.Code, rec.Body.String())
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("response timeout baru dikirim setelah %v, mau sekitar 50ms", elapsed)
	}
	select {
	case res := <-done:
		if !errors.Is(res.ctxErr, context.DeadlineExceeded) {
			t.Errorf("context handler lambat: err = %v, mau context.DeadlineExceeded", res.ctxErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler lambat tidak pernah selesai")
	}
}

func TestSoal03Run(t *testing.T) {
	t.Run("request yang sedang berjalan diselesaikan", func(t *testing.T) {
		ln := listen(t)
		entered := make(chan struct{})
		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				time.Sleep(200 * time.Millisecond)
				io.WriteString(w, "selesai")
			}),
			ReadHeaderTimeout: time.Second,
		}
		t.Cleanup(func() { srv.Close() })
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		errc := make(chan error, 1)
		go func() { errc <- Run(ctx, srv, ln, 2*time.Second) }()

		type resp struct {
			code int
			body string
			err  error
		}
		rc := make(chan resp, 1)
		go func() {
			code, body, err := get(newClient(), "http://"+ln.Addr().String()+"/")
			rc <- resp{code, body, err}
		}()
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("handler tidak pernah dipanggil: apakah Run menjalankan srv.Serve(ln)?")
		}
		cancel() // "SIGTERM"
		r := <-rc
		if r.err != nil || r.code != 200 || r.body != "selesai" {
			t.Errorf("request in-flight → %d %q err=%v, mau 200 \"selesai\"", r.code, r.body, r.err)
		}
		select {
		case err := <-errc:
			if err != nil {
				t.Errorf("Run = %v, mau nil", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Run tidak kembali setelah context dibatalkan")
		}
	})

	t.Run("grace period habis", func(t *testing.T) {
		ln := listen(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		defer close(release)
		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				select {
				case <-release:
				case <-time.After(5 * time.Second):
				}
			}),
			ReadHeaderTimeout: time.Second,
		}
		t.Cleanup(func() { srv.Close() })
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		errc := make(chan error, 1)
		go func() { errc <- Run(ctx, srv, ln, 100*time.Millisecond) }()
		go get(newClient(), "http://"+ln.Addr().String()+"/")
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("handler tidak pernah dipanggil")
		}
		start := time.Now()
		cancel()
		select {
		case err := <-errc:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Run = %v, mau error yang membungkus context.DeadlineExceeded", err)
			}
			if d := time.Since(start); d > time.Second {
				t.Errorf("Run baru kembali setelah %v, grace hanya 100ms", d)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("Run tidak kembali setelah grace period habis (lupa srv.Close()?)")
		}
	})

	t.Run("Serve gagal", func(t *testing.T) {
		ln := listen(t)
		ln.Close()
		errc := make(chan error, 1)
		go func() {
			errc <- Run(context.Background(), &http.Server{Handler: http.NotFoundHandler()}, ln, time.Second)
		}()
		select {
		case err := <-errc:
			if err == nil {
				t.Error("Run dengan listener tertutup = nil, mau error dari Serve")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Run harus langsung kembali jika Serve gagal, tanpa menunggu context")
		}
	})
}

func TestSoal04ConnTracker(t *testing.T) {
	ln := listen(t)
	var oldStates atomic.Int64
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, ConnID(r.Context()))
		}),
		ReadHeaderTimeout: time.Second,
		ConnState:         func(net.Conn, http.ConnState) { oldStates.Add(1) },
	}
	var tr ConnTracker
	tr.Install(srv)
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	url := "http://" + ln.Addr().String() + "/"

	c1, c2 := newClient(), newClient()
	var ids1 []string
	for range 3 {
		code, body, err := get(c1, url)
		if err != nil || code != 200 {
			t.Fatalf("GET → %d err=%v", code, err)
		}
		ids1 = append(ids1, body)
	}
	if ids1[0] == "0" || ids1[0] != ids1[1] || ids1[1] != ids1[2] {
		t.Errorf("3 request lewat satu koneksi keep-alive harus punya ConnID sama dan bukan 0, dapat %v", ids1)
	}
	_, id2, _ := get(c2, url)
	if id2 == "0" || id2 == ids1[0] {
		t.Errorf("client kedua (koneksi lain) harus punya ConnID berbeda: %q vs %q", id2, ids1[0])
	}
	if !eventually(func() bool { return tr.Active() == 2 }) {
		t.Errorf("Active() = %d, mau 2 (dua koneksi idle keep-alive masih terbuka)", tr.Active())
	}
	if oldStates.Load() == 0 {
		t.Error("callback ConnState milik server yang sudah ada harus tetap dipanggil")
	}

	c1.CloseIdleConnections()
	c2.CloseIdleConnections()
	if !eventually(func() bool { return tr.Active() == 0 }) {
		t.Errorf("setelah klien menutup koneksi, Active() = %d, mau 0", tr.Active())
	}
	if got := ConnID(context.Background()); got != 0 {
		t.Errorf("ConnID(context kosong) = %d, mau 0", got)
	}
}

func eventually(cond func() bool) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cond()
}

func TestSoal05GracefulServer(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	var sawCancel atomic.Bool
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select { // long-poll: menunggu event atau context selesai
		case <-r.Context().Done():
			sawCancel.Store(true)
			w.WriteHeader(http.StatusServiceUnavailable)
		case <-release:
		case <-time.After(5 * time.Second):
		}
	})
	srv := NewGracefulServer(h)
	if srv == nil {
		t.Fatal("NewGracefulServer mengembalikan nil")
	}
	if srv.Handler == nil {
		t.Fatal("Handler nil")
	}
	if srv.ReadHeaderTimeout <= 0 {
		t.Error("ReadHeaderTimeout harus diisi (lindungi dari Slowloris)")
	}
	ln := listen(t)
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	go get(newClient(), "http://"+ln.Addr().String()+"/")
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("handler tidak pernah dipanggil")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := srv.Shutdown(ctx)
	if err != nil {
		t.Fatalf("Shutdown = %v: handler long-poll tidak tahu server sedang shutdown", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Shutdown butuh %v, mau < 1s", d)
	}
	if !sawCancel.Load() {
		t.Error("context request harus dibatalkan saat Shutdown dimulai")
	}
}
