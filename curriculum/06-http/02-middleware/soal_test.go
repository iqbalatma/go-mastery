package middlewarelab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// serve menjalankan h untuk satu request. Panic yang lolos dari handler diubah menjadi
// kegagalan test (bukan crash), supaya test lain tetap jalan.
func serve(t *testing.T, h http.Handler, req *http.Request) (*httptest.ResponseRecorder, *http.Response) {
	t.Helper()
	rec := httptest.NewRecorder()
	if h == nil {
		t.Error("handler nil")
		return rec, rec.Result()
	}
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("%s %s: panic lolos dari middleware: %v", req.Method, req.URL.Path, p)
			}
		}()
		h.ServeHTTP(rec, req)
	}()
	return rec, rec.Result()
}

func ok(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
}

// apply memanggil mw(h) dengan aman: stub yang mengembalikan nil diganti handler kosong.
func apply(t *testing.T, mw Middleware, h http.Handler) http.Handler {
	t.Helper()
	if mw == nil {
		t.Error("middleware nil")
		return http.NotFoundHandler()
	}
	out := mw(h)
	if out == nil {
		t.Error("middleware mengembalikan handler nil")
		return http.NotFoundHandler()
	}
	return out
}

func TestPemanasan01AddHeader(t *testing.T) {
	h := apply(t, AddHeader("X-App", "gomastery"), ok("isi"))
	rec, res := serve(t, h, httptest.NewRequest("GET", "/", nil))
	if got := res.Header.Get("X-App"); got != "gomastery" {
		t.Errorf("X-App = %q, mau \"gomastery\"", got)
	}
	if rec.Body.String() != "isi" {
		t.Errorf("body = %q, handler berikutnya harus tetap dipanggil", rec.Body.String())
	}
	// Dua AddHeader dengan key sama: dua-duanya ikut (Add, bukan Set).
	h2 := apply(t, AddHeader("X-Tag", "a"), apply(t, AddHeader("X-Tag", "b"), ok("")))
	_, res = serve(t, h2, httptest.NewRequest("GET", "/", nil))
	if got := res.Header.Values("X-Tag"); len(got) != 2 {
		t.Errorf("X-Tag = %v, mau dua nilai [a b]", got)
	}
}

func TestPemanasan02Chain(t *testing.T) {
	var mu sync.Mutex
	var trace []string
	note := func(s string) { mu.Lock(); trace = append(trace, s); mu.Unlock() }
	mk := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				note("masuk " + name)
				next.ServeHTTP(w, r)
				note("keluar " + name)
			})
		}
	}
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { note("handler") })
	h := Chain(app, mk("A"), mk("B"), mk("C"))
	serve(t, h, httptest.NewRequest("GET", "/", nil))
	want := "masuk A,masuk B,masuk C,handler,keluar C,keluar B,keluar A"
	if got := strings.Join(trace, ","); got != want {
		t.Errorf("urutan = %s\nmau      %s", got, want)
	}

	trace = nil
	serve(t, Chain(app), httptest.NewRequest("GET", "/", nil))
	if strings.Join(trace, ",") != "handler" {
		t.Errorf("Chain tanpa middleware harus mengembalikan handler apa adanya, trace=%v", trace)
	}
}

func TestSoal01Recover(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	logf := func(format string, args ...any) {
		mu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	boom := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Sebelum", "1")
		panic("boom")
	})
	h := apply(t, Recover(logf), boom)
	rec, res := serve(t, h, httptest.NewRequest("GET", "/x", nil))
	if res.StatusCode != 500 {
		t.Errorf("status %d, mau 500", res.StatusCode)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "internal server error" {
		t.Errorf("body = %q, mau \"internal server error\"", got)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "boom") {
		t.Errorf("logf harus dipanggil sekali dengan pesan berisi nilai panic, dapat %q", logs)
	}

	_, res = serve(t, apply(t, Recover(logf), ok("aman")), httptest.NewRequest("GET", "/", nil))
	if res.StatusCode != 200 || len(logs) != 1 {
		t.Errorf("request normal: status %d, jumlah log %d; mau 200 dan log tidak bertambah", res.StatusCode, len(logs))
	}

	t.Run("http.ErrAbortHandler diteruskan", func(t *testing.T) {
		abort := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) })
		h := apply(t, Recover(logf), abort)
		var got any
		func() {
			defer func() { got = recover() }()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		}()
		if got != http.ErrAbortHandler {
			t.Errorf("panic(http.ErrAbortHandler) harus di-panic ulang, dapat recover() = %v", got)
		}
	})
}

var hex16 = regexp.MustCompile(`^[0-9a-f]{16}$`)

func TestSoal02RequestID(t *testing.T) {
	var seen string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFrom(r.Context())
	})
	h := apply(t, RequestID, inner)

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", "abc-123")
	_, res := serve(t, h, req)
	if seen != "abc-123" || res.Header.Get("X-Request-ID") != "abc-123" {
		t.Errorf("ID valid dari klien harus dipakai: context=%q header=%q", seen, res.Header.Get("X-Request-ID"))
	}

	for _, bad := range []string{"", "ada spasi", strings.Repeat("a", 65), "<script>", "a\x00b"} {
		req := httptest.NewRequest("GET", "/", nil)
		if bad != "" {
			req.Header["X-Request-Id"] = []string{bad}
		}
		seen = ""
		_, res := serve(t, h, req)
		if !hex16.MatchString(seen) {
			t.Errorf("header %q tidak valid → harus dibuat ID baru 16 hex, dapat %q", bad, seen)
		}
		if res.Header.Get("X-Request-ID") != seen {
			t.Errorf("header response %q harus sama dengan ID di context %q", res.Header.Get("X-Request-ID"), seen)
		}
	}

	ids := map[string]bool{}
	for range 1000 {
		serve(t, h, httptest.NewRequest("GET", "/", nil))
		ids[seen] = true
	}
	if len(ids) != 1000 {
		t.Errorf("1000 request menghasilkan %d ID unik, mau 1000", len(ids))
	}

	if got := RequestIDFrom(context.Background()); got != "" {
		t.Errorf("RequestIDFrom(context kosong) = %q, mau \"\"", got)
	}
	if got := RequestIDFrom(context.WithValue(context.Background(), "requestID", "palsu")); got != "" {
		t.Errorf("key context harus tipe privat, bukan string; dapat %q", got)
	}
}

func TestSoal03Logging(t *testing.T) {
	t.Run("StatusRecorder", func(t *testing.T) {
		rec := httptest.NewRecorder()
		sr := NewStatusRecorder(rec)
		if sr == nil {
			t.Fatal("NewStatusRecorder mengembalikan nil")
		}
		var w http.ResponseWriter = sr
		if sr.Status() != 200 {
			t.Errorf("Status sebelum menulis = %d, mau 200 (yang akan diterima klien)", sr.Status())
		}
		w.WriteHeader(404)
		w.WriteHeader(500) // superfluous, harus diabaikan
		n, _ := io.WriteString(w, "hilang")
		if sr.Status() != 404 || sr.Bytes() != 6 || n != 6 {
			t.Errorf("Status=%d Bytes=%d, mau 404 6", sr.Status(), sr.Bytes())
		}
		if rec.Code != 404 || rec.Body.String() != "hilang" {
			t.Errorf("response asli: %d %q, mau 404 \"hilang\"", rec.Code, rec.Body.String())
		}
		if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); !ok || u.Unwrap() != rec {
			t.Error("StatusRecorder harus punya method Unwrap() yang mengembalikan ResponseWriter asli")
		}
	})

	var mu sync.Mutex
	var entries []LogEntry
	logf := func(e LogEntry) { mu.Lock(); entries = append(entries, e); mu.Unlock() }

	mux := http.NewServeMux()
	mux.HandleFunc("POST /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "dibuat")
	})
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "a")
		if err := http.NewResponseController(w).Flush(); err != nil {
			http.Error(w, "flush: "+err.Error(), 500)
		}
		io.WriteString(w, "bc")
	})
	h := apply(t, Logging(logf), mux)

	serve(t, h, httptest.NewRequest("POST", "/items/9", nil))
	rec, _ := serve(t, h, httptest.NewRequest("GET", "/stream", nil))
	serve(t, h, httptest.NewRequest("GET", "/nope", nil))

	if !rec.Flushed || rec.Body.String() != "abc" {
		t.Errorf("Flush lewat http.NewResponseController harus tembus wrapper: Flushed=%v body=%q", rec.Flushed, rec.Body.String())
	}
	if len(entries) != 3 {
		t.Fatalf("logf dipanggil %d kali, mau 3", len(entries))
	}
	want := []LogEntry{
		{Method: "POST", Path: "/items/9", Pattern: "POST /items/{id}", Status: 201, Bytes: 6},
		{Method: "GET", Path: "/stream", Pattern: "GET /stream", Status: 200, Bytes: 3},
		{Method: "GET", Path: "/nope", Pattern: "", Status: 404, Bytes: 19},
	}
	for i, w := range want {
		e := entries[i]
		e.Duration = 0
		if e != w {
			t.Errorf("entry %d = %+v\nmau       %+v", i, e, w)
		}
		if entries[i].Duration < 0 {
			t.Errorf("entry %d: Duration negatif", i)
		}
	}
}

func TestSoal04Auth(t *testing.T) {
	tokens := map[string]string{"rahasia-1": "budi", "rahasia-2": "siti"}
	var called int
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		u, _ := UserFrom(r.Context())
		io.WriteString(w, "halo "+u)
	})
	h := apply(t, Auth(tokens), inner)

	for _, hdr := range []string{"Bearer rahasia-1", "bearer rahasia-1", "BEARER rahasia-1"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Authorization", hdr)
		rec, res := serve(t, h, req)
		if res.StatusCode != 200 || rec.Body.String() != "halo budi" {
			t.Errorf("Authorization %q → %d %q, mau 200 \"halo budi\"", hdr, res.StatusCode, rec.Body.String())
		}
	}
	called = 0
	for _, hdr := range []string{"", "Bearer", "Bearer ", "Basic cmFoYXNpYS0x", "Bearer salah", "rahasia-1", "Bearer rahasia-1 x"} {
		req := httptest.NewRequest("GET", "/", nil)
		if hdr != "" {
			req.Header.Set("Authorization", hdr)
		}
		rec, res := serve(t, h, req)
		if res.StatusCode != 401 {
			t.Errorf("Authorization %q → %d, mau 401", hdr, res.StatusCode)
			continue
		}
		if res.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("401 harus menyertakan WWW-Authenticate: Bearer, dapat %q", res.Header.Get("WWW-Authenticate"))
		}
		if res.Header.Get("Content-Type") != "application/json" {
			t.Errorf("401 Content-Type = %q, mau application/json", res.Header.Get("Content-Type"))
		}
		var body map[string]string
		if json.Unmarshal(rec.Body.Bytes(), &body) != nil || body["error"] != "unauthorized" {
			t.Errorf("401 body = %q, mau {\"error\":\"unauthorized\"}", rec.Body.String())
		}
	}
	if called != 0 {
		t.Errorf("handler berikutnya terpanggil %d kali untuk request tanpa token valid", called)
	}
	if _, ok := UserFrom(context.Background()); ok {
		t.Error("UserFrom(context kosong) harus ok=false")
	}
}

func TestSoal05CORS(t *testing.T) {
	var called int
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		io.WriteString(w, "data")
	})
	h := apply(t, CORS([]string{"https://app.example.com", "http://localhost:5173"}), inner)

	t.Run("tanpa Origin", func(t *testing.T) {
		called = 0
		rec, res := serve(t, h, httptest.NewRequest("GET", "/", nil))
		if called != 1 || rec.Body.String() != "data" || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("tanpa Origin harus diteruskan apa adanya: called=%d ACAO=%q", called, res.Header.Get("Access-Control-Allow-Origin"))
		}
	})
	t.Run("request biasa, origin diizinkan", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Origin", "https://app.example.com")
		_, res := serve(t, h, req)
		if called != 1 || res.Header.Get("Access-Control-Allow-Origin") != "https://app.example.com" {
			t.Errorf("called=%d ACAO=%q, mau 1 dan origin dipantulkan", called, res.Header.Get("Access-Control-Allow-Origin"))
		}
		if res.Header.Get("Vary") != "Origin" {
			t.Errorf("Vary = %q, mau Origin", res.Header.Get("Vary"))
		}
	})
	t.Run("request biasa, origin asing", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Origin", "https://evil.example")
		_, res := serve(t, h, req)
		if called != 1 || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("origin asing: handler tetap dipanggil tanpa header CORS; called=%d ACAO=%q", called, res.Header.Get("Access-Control-Allow-Origin"))
		}
		if res.Header.Get("Vary") != "Origin" {
			t.Errorf("Vary = %q, mau Origin (response bergantung pada Origin)", res.Header.Get("Vary"))
		}
	})
	t.Run("preflight diizinkan", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest("OPTIONS", "/items", nil)
		req.Header.Set("Origin", "http://localhost:5173")
		req.Header.Set("Access-Control-Request-Method", "PUT")
		req.Header.Set("Access-Control-Request-Headers", "content-type, authorization")
		rec, res := serve(t, h, req)
		if res.StatusCode != 204 || called != 0 || rec.Body.Len() != 0 {
			t.Errorf("preflight → %d called=%d body=%q, mau 204, handler tidak dipanggil, body kosong", res.StatusCode, called, rec.Body.String())
		}
		checks := map[string]string{
			"Access-Control-Allow-Origin":  "http://localhost:5173",
			"Access-Control-Allow-Methods": "GET, POST, PUT, PATCH, DELETE",
			"Access-Control-Allow-Headers": "content-type, authorization",
			"Access-Control-Max-Age":       "600",
		}
		for k, v := range checks {
			if got := res.Header.Get(k); got != v {
				t.Errorf("%s = %q, mau %q", k, got, v)
			}
		}
	})
	t.Run("preflight origin asing", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest("OPTIONS", "/items", nil)
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Access-Control-Request-Method", "DELETE")
		_, res := serve(t, h, req)
		if res.StatusCode != 403 || called != 0 || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("preflight origin asing → %d called=%d ACAO=%q, mau 403, 0, kosong", res.StatusCode, called, res.Header.Get("Access-Control-Allow-Origin"))
		}
	})
	t.Run("OPTIONS biasa bukan preflight", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest("OPTIONS", "/items", nil)
		req.Header.Set("Origin", "https://app.example.com")
		serve(t, h, req)
		if called != 1 {
			t.Error("OPTIONS tanpa Access-Control-Request-Method harus diteruskan ke handler")
		}
	})
}

func TestSoal06App(t *testing.T) {
	h := NewApp(map[string]string{"tok": "budi"})
	if h == nil {
		t.Fatal("NewApp mengembalikan nil")
	}
	do := func(method, path, token string) (*httptest.ResponseRecorder, *http.Response) {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return serve(t, h, req)
	}

	rec, res := do("GET", "/public", "")
	if res.StatusCode != 200 || rec.Body.String() != "public" {
		t.Errorf("GET /public → %d %q, mau 200 \"public\"", res.StatusCode, rec.Body.String())
	}
	if !hex16.MatchString(res.Header.Get("X-Request-ID")) {
		t.Errorf("RequestID harus global: X-Request-ID = %q", res.Header.Get("X-Request-ID"))
	}

	_, res = do("GET", "/admin/stats", "")
	if res.StatusCode != 401 {
		t.Errorf("GET /admin/stats tanpa token → %d, mau 401", res.StatusCode)
	}
	rec, res = do("GET", "/admin/stats", "tok")
	if res.StatusCode != 200 || rec.Body.String() != "stats untuk budi" {
		t.Errorf("GET /admin/stats dengan token → %d %q, mau 200 \"stats untuk budi\"", res.StatusCode, rec.Body.String())
	}

	rec, res = do("GET", "/panic", "")
	if res.StatusCode != 500 || !hex16.MatchString(res.Header.Get("X-Request-ID")) {
		t.Errorf("GET /panic → %d X-Request-ID=%q, mau 500 dengan X-Request-ID", res.StatusCode, res.Header.Get("X-Request-ID"))
	}

	_, res = do("GET", "/tidak-ada", "")
	if res.StatusCode != 404 || res.Header.Get("X-Request-ID") == "" {
		t.Errorf("GET /tidak-ada → %d X-Request-ID=%q, mau 404 dengan X-Request-ID", res.StatusCode, res.Header.Get("X-Request-ID"))
	}
	_, res = do("POST", "/public", "")
	if res.StatusCode != 405 {
		t.Errorf("POST /public → %d, mau 405 (route bermethod)", res.StatusCode)
	}

	// Server sungguhan + concurrency.
	srv := httptest.NewServer(h)
	defer srv.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := http.Get(srv.URL + "/public")
			if err != nil {
				errs <- err
				return
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				errs <- errors.New(res.Status)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("request paralel: %v", err)
	}
}
