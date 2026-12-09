package clientlab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// connServer menjalankan server lokal yang menghitung koneksi TCP baru.
func connServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var n atomic.Int64
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			n.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, &n
}

// slowHandler menunggu sampai d berlalu atau request dibatalkan.
func slowHandler(d time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(d):
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "telat")
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeResp(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func TestPemanasan01NewClient(t *testing.T) {
	c := NewClient(150 * time.Millisecond)
	if c == nil {
		t.Fatal("NewClient mengembalikan nil")
	}
	if c == http.DefaultClient {
		t.Fatal("jangan kembalikan http.DefaultClient: ia global dan tanpa timeout")
	}
	if c.Timeout != 150*time.Millisecond {
		t.Fatalf("Timeout = %v, mau 150ms", c.Timeout)
	}
	if c2 := NewClient(time.Second); c2 == c {
		t.Fatal("setiap panggilan NewClient harus membuat client baru")
	}

	srv, _ := connServer(t, slowHandler(5*time.Second))
	start := time.Now()
	_, err := c.Get(srv.URL)
	if err == nil {
		t.Fatal("request ke server lambat harus gagal karena timeout")
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("timeout baru terjadi setelah %v; Timeout client tidak bekerja", el)
	}
}

func TestPemanasan02GetBody(t *testing.T) {
	srv, conns := connServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			io.WriteString(w, "halo dunia")
		case "/big":
			io.WriteString(w, strings.Repeat("a", 2<<20))
		case "/slow":
			slowHandler(5*time.Second)(w, r)
		default:
			http.Error(w, "tidak ada", http.StatusNotFound)
		}
	})
	c := &http.Client{Transport: &http.Transport{}}
	ctx := context.Background()

	got, err := GetBody(ctx, c, srv.URL+"/ok")
	if err != nil || got != "halo dunia" {
		t.Fatalf("GetBody(/ok) = %q, %v; mau \"halo dunia\", nil", got, err)
	}

	_, err = GetBody(ctx, c, srv.URL+"/hilang")
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("GetBody(/hilang) error = %v; mau error yang memuat 404", err)
	}

	got, err = GetBody(ctx, c, srv.URL+"/big")
	if err != nil || len(got) != 1<<20 {
		t.Fatalf("GetBody(/big): len = %d, err = %v; mau tepat 1 MiB (1048576)", len(got), err)
	}

	conns.Store(0)
	for range 5 {
		GetBody(ctx, c, srv.URL+"/ok")
		GetBody(ctx, c, srv.URL+"/hilang")
	}
	if n := conns.Load(); n > 1 {
		t.Errorf("10 request berurutan membuka %d koneksi baru; body harus dibaca habis & ditutup supaya koneksi dipakai ulang", n)
	}

	ctx2, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := GetBody(ctx2, c, srv.URL+"/slow"); err == nil {
		t.Fatal("GetBody dengan context yang habis harus error")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("GetBody tidak menghormati context (request harus dibuat dengan NewRequestWithContext)")
	}
}

func TestSoal01NewTransport(t *testing.T) {
	dt := http.DefaultTransport.(*http.Transport)
	beforeIdle, beforePerHost := dt.MaxIdleConns, dt.MaxIdleConnsPerHost
	tr := NewTransport()
	if tr == nil {
		t.Fatal("NewTransport mengembalikan nil")
	}
	if tr == http.DefaultTransport {
		t.Fatal("jangan kembalikan http.DefaultTransport; buat salinannya dengan Clone()")
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"MaxIdleConns", tr.MaxIdleConns, 200},
		{"MaxIdleConnsPerHost", tr.MaxIdleConnsPerHost, 50},
		{"IdleConnTimeout", tr.IdleConnTimeout, 90 * time.Second},
		{"TLSHandshakeTimeout", tr.TLSHandshakeTimeout, 5 * time.Second},
		{"ResponseHeaderTimeout", tr.ResponseHeaderTimeout, 10 * time.Second},
		{"ForceAttemptHTTP2", tr.ForceAttemptHTTP2, true},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, mau %v", c.name, c.got, c.want)
		}
	}
	if tr.Proxy == nil || tr.DialContext == nil {
		t.Error("Proxy/DialContext kosong: mulai dari http.DefaultTransport.(*http.Transport).Clone()")
	}
	if dt.MaxIdleConnsPerHost != beforePerHost || dt.MaxIdleConns != beforeIdle {
		t.Error("http.DefaultTransport ikut berubah; jangan mutasi transport global")
	}
	if t.Failed() {
		return
	}

	srv, conns := connServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})
	c := &http.Client{Transport: tr}
	defer tr.CloseIdleConnections()
	for range 3 {
		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp, err := c.Get(srv.URL)
				if err != nil {
					return
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}()
		}
		wg.Wait()
	}
	if n := conns.Load(); n > 20 {
		t.Errorf("3 gelombang x 20 request paralel membuka %d koneksi; dengan pool yang cukup, maksimal 20", n)
	}
}

func TestSoal02DrainAndClose(t *testing.T) {
	srv, conns := connServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/endless" {
			chunk := []byte(strings.Repeat("z", 32<<10))
			rc := http.NewResponseController(w)
			for r.Context().Err() == nil {
				if _, err := w.Write(chunk); err != nil {
					return
				}
				rc.Flush()
			}
			return
		}
		io.WriteString(w, strings.Repeat("x", 8<<10))
	})
	c := &http.Client{Transport: &http.Transport{}}

	for range 5 {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 10)
		io.ReadFull(resp.Body, buf) // hanya baca sebagian
		if err := DrainAndClose(resp.Body); err != nil {
			t.Fatalf("DrainAndClose error: %v", err)
		}
	}
	if n := conns.Load(); n != 1 {
		t.Errorf("5 request membuka %d koneksi; DrainAndClose harus membuat koneksi dipakai ulang (mau 1)", n)
	}

	t.Run("body tanpa ujung", func(t *testing.T) {
		resp, err := c.Get(srv.URL + "/endless")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close() // jaring pengaman bila DrainAndClose belum menutup
		done := make(chan struct{})
		go func() {
			DrainAndClose(resp.Body)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			resp.Body.Close()
			t.Fatal("DrainAndClose terus membaca body tanpa ujung; batasi dengan MaxDrain")
		}
	})

	t.Run("body sudah tertutup dipanggil", func(t *testing.T) {
		var closed atomic.Bool
		body := struct {
			io.Reader
			io.Closer
		}{strings.NewReader("sisa"), closerFunc(func() error { closed.Store(true); return nil })}
		DrainAndClose(body)
		if !closed.Load() {
			t.Error("Close tidak dipanggil")
		}
	})
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }

func TestSoal03AuthTransport(t *testing.T) {
	var gotAuth atomic.Value
	srv, _ := connServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		io.WriteString(w, "ok")
	})

	c := &http.Client{Transport: &AuthTransport{Token: "rahasia"}}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("X-Asli", "1")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("Do error: %v", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if v, _ := gotAuth.Load().(string); v != "Bearer rahasia" {
		t.Errorf("server menerima Authorization %q, mau \"Bearer rahasia\"", v)
	}
	if req.Header.Get("Authorization") != "" {
		t.Error("header request milik pemanggil ikut berubah; clone request dulu (req.Clone)")
	}
	if req.Header.Get("X-Asli") != "1" {
		t.Error("header asli pemanggil hilang")
	}

	var seen *http.Request
	base := rtFunc(func(r *http.Request) (*http.Response, error) {
		seen = r
		return fakeResp(r, 200, "ok"), nil
	})
	c2 := &http.Client{Transport: &AuthTransport{Base: base, Token: "t2"}}
	resp, err = c2.Get("http://contoh.invalid/x")
	if err != nil {
		t.Fatalf("dengan Base kustom: %v", err)
	}
	resp.Body.Close()
	if seen == nil || seen.Header.Get("Authorization") != "Bearer t2" {
		t.Error("Base kustom tidak dipakai atau header tidak terpasang")
	}
}

func TestSoal04RetryTransport(t *testing.T) {
	// script: status yang dikembalikan base per percobaan; 0 = error jaringan.
	run := func(t *testing.T, req *http.Request, max int, script ...int) (*http.Response, error, int) {
		t.Helper()
		var calls int
		base := rtFunc(func(r *http.Request) (*http.Response, error) {
			i := calls
			calls++
			if i >= len(script) {
				i = len(script) - 1
			}
			if script[i] == 0 {
				return nil, errors.New("koneksi putus")
			}
			return fakeResp(r, script[i], fmt.Sprint("percobaan ", calls)), nil
		})
		rt := &RetryTransport{Base: base, MaxAttempts: max, Backoff: time.Millisecond}
		resp, err := rt.RoundTrip(req)
		return resp, err, calls
	}
	get := func() *http.Request { r, _ := http.NewRequest(http.MethodGet, "http://x.invalid/", nil); return r }

	t.Run("GET 503 lalu 200", func(t *testing.T) {
		resp, err, calls := run(t, get(), 5, 503, 503, 200)
		if err != nil || resp == nil || resp.StatusCode != 200 || calls != 3 {
			t.Fatalf("calls=%d err=%v resp=%v; mau 3 percobaan berakhir 200", calls, err, resp)
		}
	})
	t.Run("GET error jaringan lalu 200", func(t *testing.T) {
		resp, err, calls := run(t, get(), 3, 0, 200)
		if err != nil || resp == nil || resp.StatusCode != 200 || calls != 2 {
			t.Fatalf("calls=%d err=%v; mau 2 percobaan berakhir 200", calls, err)
		}
	})
	t.Run("4xx tidak diulang", func(t *testing.T) {
		resp, _, calls := run(t, get(), 5, 404)
		if resp == nil || resp.StatusCode != 404 || calls != 1 {
			t.Fatalf("calls=%d; 404 harus langsung dikembalikan", calls)
		}
	})
	t.Run("habis percobaan", func(t *testing.T) {
		resp, err, calls := run(t, get(), 3, 500)
		if err != nil || resp == nil || resp.StatusCode != 500 || calls != 3 {
			t.Fatalf("calls=%d err=%v; mau 3 percobaan, response 500 terakhir dikembalikan", calls, err)
		}
		b, _ := io.ReadAll(resp.Body)
		if string(b) != "percobaan 3" {
			t.Errorf("body = %q, mau body percobaan terakhir", b)
		}
	})
	t.Run("MaxAttempts 0 berarti 1", func(t *testing.T) {
		_, _, calls := run(t, get(), 0, 503)
		if calls != 1 {
			t.Fatalf("calls=%d, mau 1", calls)
		}
	})
	t.Run("POST tidak diulang", func(t *testing.T) {
		r, _ := http.NewRequest(http.MethodPost, "http://x.invalid/", strings.NewReader("data"))
		resp, _, calls := run(t, r, 5, 503, 200)
		if calls != 1 || resp == nil || resp.StatusCode != 503 {
			t.Fatalf("calls=%d; POST tanpa Idempotency-Key tidak boleh diulang", calls)
		}
	})
	t.Run("body gagal ditutup", func(t *testing.T) {
		var closed atomic.Int64
		calls := 0
		base := rtFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			resp := fakeResp(r, 503, "x")
			if calls == 3 {
				resp.StatusCode = 200
			}
			resp.Body = struct {
				io.Reader
				io.Closer
			}{strings.NewReader("x"), closerFunc(func() error { closed.Add(1); return nil })}
			return resp, nil
		})
		rt := &RetryTransport{Base: base, MaxAttempts: 3, Backoff: time.Millisecond}
		resp, err := rt.RoundTrip(get())
		if err != nil || resp == nil {
			t.Fatalf("err=%v", err)
		}
		if closed.Load() != 2 {
			t.Errorf("body response yang gagal ditutup %d kali, mau 2 (bocor koneksi)", closed.Load())
		}
	})
	t.Run("context batal saat backoff", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://x.invalid/", nil)
		base := rtFunc(func(r *http.Request) (*http.Response, error) {
			cancel()
			return fakeResp(r, 503, ""), nil
		})
		rt := &RetryTransport{Base: base, MaxAttempts: 5, Backoff: 10 * time.Second}
		done := make(chan error, 1)
		go func() {
			resp, err := rt.RoundTrip(r)
			if resp != nil {
				err = fmt.Errorf("resp harus nil, dapat status %d", resp.StatusCode)
			}
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, mau context.Canceled", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("RetryTransport tetap menunggu backoff padahal context sudah dibatalkan")
		}
	})

	t.Run("POST dengan Idempotency-Key ke server sungguhan", func(t *testing.T) {
		var hits atomic.Int64
		var mu sync.Mutex
		var bodies []string
		srv, _ := connServer(t, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies = append(bodies, string(b))
			mu.Unlock()
			if hits.Add(1) < 3 {
				http.Error(w, "sibuk", http.StatusServiceUnavailable)
				return
			}
			io.WriteString(w, "tersimpan")
		})
		c := &http.Client{Transport: &RetryTransport{MaxAttempts: 4, Backoff: time.Millisecond}}
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"jumlah":100}`))
		req.Header.Set("Idempotency-Key", "abc-123")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(b) != "tersimpan" || hits.Load() != 3 {
			t.Fatalf("status=%d body=%q hits=%d; mau 200 \"tersimpan\" setelah 3 percobaan", resp.StatusCode, b, hits.Load())
		}
		mu.Lock()
		defer mu.Unlock()
		for i, got := range bodies {
			if got != `{"jumlah":100}` {
				t.Errorf("percobaan %d mengirim body %q; pakai req.GetBody untuk body baru", i+1, got)
			}
		}
	})
}

func TestSoal05SameHostRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "host lain")
	}))
	defer other.Close()

	srv, _ := connServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/a":
			http.Redirect(w, r, "/b", http.StatusFound)
		case r.URL.Path == "/b":
			http.Redirect(w, r, "/final", http.StatusFound)
		case r.URL.Path == "/final":
			io.WriteString(w, "sampai")
		case r.URL.Path == "/keluar":
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		case r.URL.Path == "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	})

	policy := SameHostRedirect(3)
	if policy == nil {
		t.Fatal("SameHostRedirect mengembalikan nil")
	}
	c := &http.Client{CheckRedirect: policy}

	resp, err := c.Get(srv.URL + "/a")
	if err != nil {
		t.Fatalf("/a: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "sampai" {
		t.Errorf("/a → body %q, mau \"sampai\" (2 redirect di host sama harus diikuti)", b)
	}

	resp, err = c.Get(srv.URL + "/keluar")
	if err != nil {
		t.Fatalf("/keluar: err = %v; redirect ke host lain harus menghasilkan response 3xx tanpa error", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(resp.Header.Get("Location"), other.URL) {
		t.Errorf("/keluar → status %d Location %q; mau 302 ke host lain", resp.StatusCode, resp.Header.Get("Location"))
	}

	_, err = c.Get(srv.URL + "/loop")
	if !errors.Is(err, ErrTooManyRedirects) {
		t.Errorf("/loop → err = %v, mau ErrTooManyRedirects", err)
	}

	c1 := &http.Client{CheckRedirect: SameHostRedirect(1)}
	if _, err := c1.Get(srv.URL + "/a"); !errors.Is(err, ErrTooManyRedirects) {
		t.Errorf("max=1, /a butuh 2 redirect → err = %v, mau ErrTooManyRedirects", err)
	}
}

func TestSoal06Classify(t *testing.T) {
	srv, _ := connServer(t, slowHandler(5*time.Second))

	if k := Classify(nil); k != KindNone {
		t.Errorf("Classify(nil) = %v, mau KindNone", k)
	}

	c := &http.Client{Timeout: 50 * time.Millisecond}
	_, err := c.Get(srv.URL)
	if k := Classify(err); k != KindTimeout {
		t.Errorf("Client.Timeout: Classify(%v) = %v, mau KindTimeout", err, k)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	_, err = http.DefaultClient.Do(req)
	cancel()
	if k := Classify(err); k != KindTimeout {
		t.Errorf("deadline context: Classify(%v) = %v, mau KindTimeout", err, k)
	}

	ctx, cancel = context.WithCancel(context.Background())
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	time.AfterFunc(30*time.Millisecond, cancel)
	_, err = http.DefaultClient.Do(req)
	if k := Classify(err); k != KindCanceled {
		t.Errorf("context dibatalkan: Classify(%v) = %v, mau KindCanceled", err, k)
	}

	tr := &http.Transport{ResponseHeaderTimeout: 50 * time.Millisecond}
	_, err = (&http.Client{Transport: tr}).Get(srv.URL)
	if k := Classify(err); k != KindTimeout {
		t.Errorf("ResponseHeaderTimeout: Classify(%v) = %v, mau KindTimeout", err, k)
	}

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close() // port ini sekarang (hampir pasti) menolak koneksi
	_, err = http.Get("http://" + addr)
	if k := Classify(err); k != KindOther {
		t.Errorf("koneksi ditolak: Classify(%v) = %v, mau KindOther", err, k)
	}
	if k := Classify(errors.New("acak")); k != KindOther {
		t.Errorf("error biasa: Classify = %v, mau KindOther", k)
	}
}
