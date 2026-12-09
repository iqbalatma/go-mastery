package linkhardenlab

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// safe menjalankan f dan mengubah panic menjadi kegagalan test (bukan crash paket).
func safe(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	f()
}

func decodeErr(t *testing.T, rec *httptest.ResponseRecorder) ErrorBody {
	t.Helper()
	var er ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &er); err != nil {
		t.Fatalf("body bukan JSON error yang valid: %q", rec.Body.String())
	}
	return er.Error
}

// refSign adalah implementasi acuan format token, dipakai untuk memalsukan/menguji token.
func refSign(secret []byte, payload string) string {
	p := base64.RawURLEncoding.EncodeToString([]byte(payload))
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func TestPemanasan01HashPassword(t *testing.T) {
	safe(t, func() {
		h, err := HashPassword("rahasia123", bcrypt.MinCost)
		if err != nil || len(h) == 0 {
			t.Fatalf("HashPassword valid: hash=%q err=%v", h, err)
		}
		if string(h) == "rahasia123" {
			t.Fatal("password disimpan mentah")
		}
		if c, err := bcrypt.Cost(h); err != nil || c != bcrypt.MinCost {
			t.Errorf("hash harus bcrypt dengan cost %d, dapat cost=%d err=%v", bcrypt.MinCost, c, err)
		}
		h2, _ := HashPassword("rahasia123", bcrypt.MinCost)
		if bytes.Equal(h, h2) {
			t.Error("dua hash password sama harus berbeda (salt acak)")
		}
		if !CheckPassword(h, "rahasia123") {
			t.Error("CheckPassword password benar harus true")
		}
		if CheckPassword(h, "rahasia124") {
			t.Error("CheckPassword password salah harus false")
		}
		if CheckPassword(nil, "rahasia123") || CheckPassword([]byte("bukan-hash"), "rahasia123") {
			t.Error("hash rusak harus false")
		}
		for _, pw := range []string{"", "1234567", strings.Repeat("a", 73), strings.Repeat("é", 37)} {
			if _, err := HashPassword(pw, bcrypt.MinCost); !errors.Is(err, ErrPasswordLength) {
				t.Errorf("HashPassword(len %d byte) err = %v, mau ErrPasswordLength", len(pw), err)
			}
		}
		if _, err := HashPassword(strings.Repeat("a", 72), bcrypt.MinCost); err != nil {
			t.Errorf("72 byte harus diterima, err = %v", err)
		}
		if _, err := HashPassword("12345678", bcrypt.MinCost); err != nil {
			t.Errorf("8 byte harus diterima, err = %v", err)
		}
	})
}

func TestPemanasan02RequestID(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFrom(r.Context())
	}))
	do := func(hdr string) (ctxID, respID string) {
		seen = ""
		req := httptest.NewRequest("GET", "/", nil)
		if hdr != "" {
			req.Header.Set("X-Request-ID", hdr)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return seen, rec.Header().Get("X-Request-ID")
	}
	isHex32 := func(s string) bool {
		if len(s) != 32 {
			return false
		}
		for _, c := range s {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
		return true
	}

	c, r := do("abc-123_X.y")
	if c != "abc-123_X.y" || r != c {
		t.Errorf("ID valid dari klien harus dipakai ulang: ctx=%q resp=%q", c, r)
	}
	c1, r1 := do("")
	if !isHex32(c1) || r1 != c1 {
		t.Errorf("tanpa header harus dibuat ID hex 32 karakter, ctx=%q resp=%q", c1, r1)
	}
	c2, _ := do("")
	if c2 == c1 {
		t.Error("dua request harus mendapat ID berbeda")
	}
	for _, bad := range []string{"ada spasi", "<script>", strings.Repeat("a", 65), "baris\nbaru"} {
		c, r := do(bad)
		if !isHex32(c) || r != c {
			t.Errorf("header tidak valid %q harus diganti ID baru, ctx=%q resp=%q", bad, c, r)
		}
	}
}

func TestSoal01Token(t *testing.T) {
	secret := []byte("kunci-rahasia-minimal-32-byte-!!!")
	exp := t0.Add(time.Hour)

	tok := SignToken(secret, 42, exp)
	want := refSign(secret, "42."+strconv.FormatInt(exp.Unix(), 10))
	if tok != want {
		t.Fatalf("SignToken = %q\nmau        %q (cek format di doc comment)", tok, want)
	}

	id, err := VerifyToken(secret, tok, t0)
	if err != nil || id != 42 {
		t.Fatalf("VerifyToken token valid = %d, %v; mau 42, nil", id, err)
	}
	if _, err := VerifyToken(secret, tok, exp.Add(-time.Second)); err != nil {
		t.Errorf("1 detik sebelum exp masih valid, err = %v", err)
	}
	if _, err := VerifyToken(secret, tok, exp); !errors.Is(err, ErrTokenExpired) {
		t.Errorf("tepat di exp err = %v, mau ErrTokenExpired", err)
	}
	if _, err := VerifyToken([]byte("kunci-lain-kunci-lain-kunci-lain!!"), tok, t0); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("secret lain err = %v, mau ErrInvalidToken", err)
	}

	// Payload diganti (user 1 menyamar jadi admin 1) dengan signature lama.
	parts := strings.Split(tok, ".")
	forged := base64.RawURLEncoding.EncodeToString([]byte("1."+strconv.FormatInt(exp.Unix(), 10))) + "." + parts[1]
	if _, err := VerifyToken(secret, forged, t0); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("payload dipalsukan err = %v, mau ErrInvalidToken", err)
	}

	bad := []string{
		"", "abc", tok + ".x", "." + parts[1], parts[0] + ".",
		parts[0] + ".!!!bukan-base64",
		refSign(secret, "bukan-angka.123"),
		refSign(secret, "0."+strconv.FormatInt(exp.Unix(), 10)),
		refSign(secret, "-5."+strconv.FormatInt(exp.Unix(), 10)),
		refSign(secret, "42"),
		refSign(secret, "42.1.2"),
	}
	for _, b := range bad {
		if id, err := VerifyToken(secret, b, t0); !errors.Is(err, ErrInvalidToken) || id != 0 {
			t.Errorf("VerifyToken(%q) = %d, %v; mau 0, ErrInvalidToken", b, id, err)
		}
	}
	// Token expired tapi signature salah → harus ErrInvalidToken (signature dicek dulu).
	old := refSign([]byte("salah"), "42."+strconv.FormatInt(t0.Add(-time.Hour).Unix(), 10))
	if _, err := VerifyToken(secret, old, t0); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("signature salah + expired err = %v, mau ErrInvalidToken", err)
	}
}

func TestSoal02RequireAuth(t *testing.T) {
	secret := []byte("kunci-rahasia-minimal-32-byte-!!!")
	clk := NewFakeClock(t0)
	called := 0
	var gotID int64
	h := RequireAuth(secret, clk.Now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		id, ok := UserIDFrom(r.Context())
		if !ok {
			id = -1
		}
		gotID = id
		w.WriteHeader(http.StatusTeapot)
	}))
	good := refSign(secret, "7."+strconv.FormatInt(t0.Add(time.Hour).Unix(), 10))

	run := func(setup func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/links", nil)
		setup(req)
		rec := httptest.NewRecorder()
		safe(t, func() { h.ServeHTTP(rec, req) })
		return rec
	}
	expect401 := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, mau 401", name, rec.Code)
			return
		}
		if e := decodeErr(t, rec); e.Code != "unauthorized" {
			t.Errorf("%s: error code %q, mau unauthorized", name, e.Code)
		}
	}

	for name, setup := range map[string]func(*http.Request){
		"bearer":           func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+good) },
		"bearer lowercase": func(r *http.Request) { r.Header.Set("Authorization", "bearer "+good) },
		"cookie":           func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "session", Value: good}) },
	} {
		called, gotID = 0, 0
		rec := run(setup)
		if rec.Code != http.StatusTeapot || called != 1 || gotID != 7 {
			t.Errorf("%s: status=%d called=%d userID=%d; mau next dipanggil dengan userID 7", name, rec.Code, called, gotID)
		}
	}

	called = 0
	expect401("tanpa token", run(func(*http.Request) {}))
	expect401("token rusak", run(func(r *http.Request) { r.Header.Set("Authorization", "Bearer xxx") }))
	expect401("skema Basic", run(func(r *http.Request) { r.Header.Set("Authorization", "Basic "+good) }))
	expect401("cookie lain", run(func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "sess", Value: good}) }))
	clk.Advance(2 * time.Hour)
	expect401("expired", run(func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+good) }))
	if called != 0 {
		t.Errorf("next dipanggil %d kali untuk request tanpa autentikasi valid", called)
	}
}

func TestSoal03LinkOwnership(t *testing.T) {
	ctx := context.Background()
	st := NewMemStore()
	mine, _ := st.CreateLink(ctx, Link{Code: "punyaku", TargetURL: "https://go.dev", OwnerID: 1, Clicks: 3, CreatedAt: t0})
	_, _ = st.CreateLink(ctx, Link{Code: "punyabudi", TargetURL: "https://budi.example", OwnerID: 2, CreatedAt: t0})
	h := LinkHandler(st, "https://lnk.example/")

	do := func(method, code string, user int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/links/"+code, nil)
		if user != 0 {
			req = req.WithContext(WithUserID(req.Context(), user))
		}
		rec := httptest.NewRecorder()
		safe(t, func() { h.ServeHTTP(rec, req) })
		return rec
	}

	rec := do("GET", "punyaku", 1)
	if rec.Code != 200 {
		t.Fatalf("GET link sendiri status %d, mau 200 (body %q)", rec.Code, rec.Body.String())
	}
	var lr LinkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil {
		t.Fatal(err)
	}
	if want := ToLinkResponse(mine, "https://lnk.example/"); lr != want {
		t.Errorf("body = %+v, mau %+v", lr, want)
	}

	for _, c := range []struct {
		name, method, code string
		user               int64
		status             int
		errCode            string
	}{
		{"GET milik orang lain", "GET", "punyabudi", 1, 404, "not_found"},
		{"GET tidak ada", "GET", "tidakada", 1, 404, "not_found"},
		{"DELETE milik orang lain", "DELETE", "punyabudi", 1, 404, "not_found"},
		{"DELETE tidak ada", "DELETE", "tidakada", 1, 404, "not_found"},
		{"GET tanpa user", "GET", "punyaku", 0, 401, "unauthorized"},
		{"DELETE tanpa user", "DELETE", "punyaku", 0, 401, "unauthorized"},
	} {
		rec := do(c.method, c.code, c.user)
		if rec.Code != c.status {
			t.Errorf("%s: status %d, mau %d", c.name, rec.Code, c.status)
			continue
		}
		if e := decodeErr(t, rec); e.Code != c.errCode {
			t.Errorf("%s: error code %q, mau %q", c.name, e.Code, c.errCode)
		}
	}
	// Respons "milik orang lain" dan "tidak ada" harus identik (tidak membocorkan keberadaan).
	a, b := do("GET", "punyabudi", 1).Body.String(), do("GET", "tidakada", 1).Body.String()
	if a != b {
		t.Errorf("respons 404 berbeda:\n%q\n%q", a, b)
	}
	if _, err := st.LinkByCode(ctx, "punyabudi"); err != nil {
		t.Error("link milik budi terhapus oleh user lain (IDOR!)")
	}

	rec = do("DELETE", "punyaku", 1)
	if rec.Code != 204 || rec.Body.Len() != 0 {
		t.Errorf("DELETE link sendiri: status %d body %q, mau 204 tanpa body", rec.Code, rec.Body.String())
	}
	if _, err := st.LinkByCode(ctx, "punyaku"); !errors.Is(err, ErrNotFound) {
		t.Error("link sendiri tidak terhapus")
	}
	if rec := do("GET", "punyaku", 1); rec.Code != 404 {
		t.Errorf("GET setelah DELETE status %d, mau 404", rec.Code)
	}
}

func TestSoal04RateLimit(t *testing.T) {
	t.Run("token bucket", func(t *testing.T) {
		clk := NewFakeClock(t0)
		l := NewIPRateLimiter(0.5, 3, clk.Now) // 1 token tiap 2 detik, burst 3
		for i := range 3 {
			if ok, _ := l.Allow("1.1.1.1"); !ok {
				t.Fatalf("request ke-%d dalam burst harus lolos", i+1)
			}
		}
		ok, ra := l.Allow("1.1.1.1")
		if ok || ra != 2*time.Second {
			t.Fatalf("request ke-4 = %v, retryAfter %v; mau false, 2s", ok, ra)
		}
		if ok, _ := l.Allow("2.2.2.2"); !ok {
			t.Error("IP lain punya bucket sendiri")
		}
		clk.Advance(time.Second)
		ok, ra = l.Allow("1.1.1.1")
		if ok || ra != time.Second {
			t.Errorf("setelah 1s (0.5 token) = %v, %v; mau false, 1s", ok, ra)
		}
		clk.Advance(time.Second)
		if ok, _ := l.Allow("1.1.1.1"); !ok {
			t.Error("setelah 2s harus ada 1 token")
		}
		if ok, _ := l.Allow("1.1.1.1"); ok {
			t.Error("token baru saja dipakai, harus ditolak")
		}
		clk.Advance(time.Hour)
		n := 0
		for {
			if ok, _ := l.Allow("1.1.1.1"); !ok {
				break
			}
			n++
			if n > 10 {
				break
			}
		}
		if n != 3 {
			t.Errorf("setelah lama diam, token terisi %d; mau dibatasi burst 3", n)
		}
	})

	t.Run("cleanup", func(t *testing.T) {
		clk := NewFakeClock(t0)
		l := NewIPRateLimiter(1, 1, clk.Now)
		l.Allow("a")
		l.Allow("b")
		clk.Advance(30 * time.Second)
		l.Allow("b")
		if l.Len() != 2 {
			t.Fatalf("Len = %d, mau 2", l.Len())
		}
		clk.Advance(30 * time.Second)
		if n := l.Cleanup(time.Minute); n != 1 || l.Len() != 1 {
			t.Errorf("Cleanup = %d, Len = %d; mau 1, 1 (hanya 'a' yang idle 60s)", n, l.Len())
		}
	})

	t.Run("concurrent", func(t *testing.T) {
		l := NewIPRateLimiter(0, 50, NewFakeClock(t0).Now)
		var wg sync.WaitGroup
		var mu sync.Mutex
		allowed := 0
		for range 200 {
			wg.Go(func() {
				if ok, _ := l.Allow("9.9.9.9"); ok {
					mu.Lock()
					allowed++
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if allowed != 50 {
			t.Errorf("200 request paralel, lolos %d; mau tepat 50 (burst)", allowed)
		}
	})

	t.Run("ClientIP", func(t *testing.T) {
		for remote, want := range map[string]string{
			"203.0.113.5:4321": "203.0.113.5",
			"[2001:db8::1]:80": "2001:db8::1",
			"tanpa-port":       "tanpa-port",
		} {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = remote
			r.Header.Set("X-Forwarded-For", "6.6.6.6")
			if got := ClientIP(r); got != want {
				t.Errorf("ClientIP(%q) = %q, mau %q", remote, got, want)
			}
		}
	})

	t.Run("middleware", func(t *testing.T) {
		clk := NewFakeClock(t0)
		l := NewIPRateLimiter(1.0/3, 2, clk.Now) // 1 token tiap 3 detik
		called := 0
		h := RateLimit(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called++
			w.WriteHeader(http.StatusCreated)
		}))
		do := func(remote, xff string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "/api/links", nil)
			r.RemoteAddr = remote
			if xff != "" {
				r.Header.Set("X-Forwarded-For", xff)
			}
			rec := httptest.NewRecorder()
			safe(t, func() { h.ServeHTTP(rec, r) })
			return rec
		}
		do("10.0.0.1:1000", "")
		do("10.0.0.1:2000", "") // port beda, IP sama → bucket sama
		rec := do("10.0.0.1:3000", "1.2.3.4")
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("request ke-3 status %d, mau 429 (X-Forwarded-For tidak boleh dipercaya)", rec.Code)
		}
		if ra := rec.Header().Get("Retry-After"); ra != "3" {
			t.Errorf("Retry-After = %q, mau \"3\"", ra)
		}
		if e := decodeErr(t, rec); e.Code != "rate_limited" {
			t.Errorf("error code %q, mau rate_limited", e.Code)
		}
		if called != 2 {
			t.Errorf("next dipanggil %d kali, mau 2", called)
		}
		clk.Advance(2500 * time.Millisecond) // sisa tunggu 0.5s → dibulatkan ke atas jadi 1
		rec = do("10.0.0.1:3000", "")
		if rec.Code != 429 || rec.Header().Get("Retry-After") != "1" {
			t.Errorf("status %d Retry-After %q; mau 429, \"1\"", rec.Code, rec.Header().Get("Retry-After"))
		}
		if rec := do("10.0.0.2:1", ""); rec.Code != http.StatusCreated {
			t.Errorf("IP lain status %d, mau 201", rec.Code)
		}
	})
}

type logLine map[string]any

func parseLogs(t *testing.T, buf *bytes.Buffer) []logLine {
	t.Helper()
	var out []logLine
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m logLine
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log bukan JSON: %q", line)
		}
		out = append(out, m)
	}
	return out
}

func TestSoal05Observability(t *testing.T) {
	clk := NewFakeClock(t0)
	var buf bytes.Buffer
	var bufMu sync.Mutex
	logger := slog.New(slog.NewJSONHandler(lockedWriter{&buf, &bufMu}, nil))
	m := NewMetrics()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/links/{code}", func(w http.ResponseWriter, r *http.Request) {
		clk.Advance(30 * time.Millisecond)
		io.WriteString(w, "halo")
	})
	mux.HandleFunc("POST /api/links", func(w http.ResponseWriter, r *http.Request) {
		clk.Advance(5 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /boom", func(w http.ResponseWriter, r *http.Request) {
		panic("nil map write")
	})
	h := Observe(logger, m, clk.Now, Recover(logger, mux))

	do := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req = req.WithContext(WithRequestID(req.Context(), "req-"+method+path))
		rec := httptest.NewRecorder()
		safe(t, func() { h.ServeHTTP(rec, req) })
		return rec
	}

	if rec := do("GET", "/api/links/abc"); rec.Code != 200 || rec.Body.String() != "halo" {
		t.Fatalf("handler harus tetap jalan normal: %d %q", rec.Code, rec.Body.String())
	}
	do("GET", "/api/links/xyz")
	do("POST", "/api/links")
	do("GET", "/tidak/ada/123")
	rec := do("GET", "/boom")
	if rec.Code != 500 {
		t.Fatalf("panic harus jadi 500, dapat %d", rec.Code)
	}
	if e := decodeErr(t, rec); e.Code != "internal" || strings.Contains(rec.Body.String(), "nil map") {
		t.Errorf("body 500 harus error internal generik tanpa detail panic: %q", rec.Body.String())
	}

	snap := m.Snapshot()
	want := map[string]RouteStats{
		"GET /api/links/{code}": {Requests: 2, Errors: 0, TotalDuration: 60 * time.Millisecond},
		"POST /api/links":       {Requests: 1, Errors: 0, TotalDuration: 5 * time.Millisecond},
		"unmatched":             {Requests: 1, Errors: 0},
		"GET /boom":             {Requests: 1, Errors: 1},
	}
	if fmt.Sprint(snap) != fmt.Sprint(want) {
		t.Errorf("Snapshot =\n%v\nmau\n%v", snap, want)
	}
	snap["POST /api/links"] = RouteStats{Requests: 999}
	if m.Snapshot()["POST /api/links"].Requests != 1 {
		t.Error("Snapshot harus mengembalikan salinan")
	}

	logs := parseLogs(t, &buf)
	var reqLogs []logLine
	var panicLog logLine
	for _, l := range logs {
		switch l["msg"] {
		case "request":
			reqLogs = append(reqLogs, l)
		case "panic":
			panicLog = l
		}
	}
	if len(reqLogs) != 5 {
		t.Fatalf("harus ada 5 log \"request\", dapat %d: %v", len(reqLogs), logs)
	}
	first := reqLogs[0]
	checks := map[string]any{
		"level": "INFO", "request_id": "req-GET/api/links/abc", "method": "GET",
		"route": "GET /api/links/{code}", "status": float64(200), "bytes": float64(4), "duration_ms": float64(30),
	}
	for k, v := range checks {
		if first[k] != v {
			t.Errorf("log pertama %s = %v (%T), mau %v", k, first[k], first[k], v)
		}
	}
	last := reqLogs[4]
	if last["level"] != "ERROR" || last["status"] != float64(500) || last["route"] != "GET /boom" {
		t.Errorf("log request panic = %v; mau level ERROR, status 500, route GET /boom", last)
	}
	if reqLogs[3]["route"] != "unmatched" || reqLogs[3]["status"] != float64(404) {
		t.Errorf("request tanpa route: %v; mau route unmatched, status 404", reqLogs[3])
	}
	if panicLog == nil || panicLog["level"] != "ERROR" || panicLog["panic"] != "nil map write" || panicLog["request_id"] != "req-GET/boom" {
		t.Errorf("log panic = %v; mau msg panic, level ERROR, panic=\"nil map write\", request_id", panicLog)
	}

	t.Run("ErrAbortHandler dipanik ulang", func(t *testing.T) {
		h := Recover(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}))
		var got any
		func() {
			defer func() { got = recover() }()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		}()
		if got != http.ErrAbortHandler {
			t.Errorf("recover() di luar = %v, mau http.ErrAbortHandler", got)
		}
	})
}

type lockedWriter struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func TestSoal06RegisterLogin(t *testing.T) {
	secret := []byte("kunci-rahasia-minimal-32-byte-!!!")
	clk := NewFakeClock(t0)
	st := NewMemStore()
	ah := &AuthHandler{Store: st, Secret: secret, Cost: bcrypt.MinCost, Now: clk.Now, TokenTTL: time.Hour}

	post := func(hf http.HandlerFunc, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		safe(t, func() { hf(rec, req) })
		return rec
	}

	rec := post(ah.Register, `{"email":"  Ani@Contoh.ID ","password":"rahasia123"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status %d, mau 201 (body %q)", rec.Code, rec.Body.String())
	}
	var reg map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &reg)
	if reg["email"] != "ani@contoh.id" || reg["id"] == nil || len(reg) != 2 {
		t.Errorf("body register = %v, mau tepat {id, email lowercase}", reg)
	}
	u, err := st.UserByEmail(context.Background(), "ani@contoh.id")
	if err != nil || bcrypt.CompareHashAndPassword(u.PasswordHash, []byte("rahasia123")) != nil {
		t.Fatalf("user tidak tersimpan dengan hash bcrypt yang benar: %v", err)
	}

	if rec := post(ah.Register, `{"email":"ani@contoh.id","password":"lainlagi99"}`); rec.Code != 409 || decodeErr(t, rec).Code != "conflict" {
		t.Errorf("email duplikat: status %d %q, mau 409 conflict", rec.Code, rec.Body.String())
	}

	rec = post(ah.Register, `{"email":"Budi <budi@contoh.id>","password":"pendek"}`)
	if rec.Code != 400 {
		t.Fatalf("input invalid status %d, mau 400", rec.Code)
	}
	e := decodeErr(t, rec)
	if e.Code != "validation_failed" || e.Fields["email"] == "" || e.Fields["password"] == "" {
		t.Errorf("harus validation_failed dengan field email DAN password: %+v", e)
	}
	for _, body := range []string{`{bukan json`, `{"email":"c@d.id","password":"rahasia123","admin":true}`, ``} {
		if rec := post(ah.Register, body); rec.Code != 400 || decodeErr(t, rec).Code != "validation_failed" {
			t.Errorf("body %q: status %d, mau 400 validation_failed", body, rec.Code)
		}
	}
	big := `{"email":"x@y.id","password":"` + strings.Repeat("a", MaxBodyBytes) + `"}`
	for name, hf := range map[string]http.HandlerFunc{"register": ah.Register, "login": ah.Login} {
		if rec := post(hf, big); rec.Code != 413 || decodeErr(t, rec).Code != "payload_too_large" {
			t.Errorf("%s body > 1 MiB: status %d, mau 413 payload_too_large", name, rec.Code)
		}
	}

	rec = post(ah.Login, `{"email":"ANI@contoh.id","password":"rahasia123"}`)
	if rec.Code != 200 {
		t.Fatalf("login status %d, mau 200 (body %q)", rec.Code, rec.Body.String())
	}
	var lr struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &lr)
	wantTok := refSign(secret, strconv.FormatInt(u.ID, 10)+"."+strconv.FormatInt(t0.Add(time.Hour).Unix(), 10))
	if lr.Token != wantTok {
		t.Errorf("token = %q, mau %q (SignToken dengan exp = Now+TTL)", lr.Token, wantTok)
	}
	res := rec.Result()
	var ck *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "session" {
			ck = c
		}
	}
	if ck == nil {
		t.Fatal("cookie session tidak di-set")
	}
	if ck.Value != wantTok || !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || !ck.Expires.Equal(t0.Add(time.Hour)) {
		t.Errorf("cookie = %+v; mau value=token, HttpOnly, Secure, SameSite=Lax, Path=/, Expires=Now+TTL", ck)
	}

	wrong := post(ah.Login, `{"email":"ani@contoh.id","password":"salahsalah"}`)
	unknown := post(ah.Login, `{"email":"siapa@contoh.id","password":"rahasia123"}`)
	if wrong.Code != 401 || unknown.Code != 401 {
		t.Fatalf("login gagal status %d / %d, mau 401", wrong.Code, unknown.Code)
	}
	if wrong.Body.String() != unknown.Body.String() {
		t.Errorf("respons password salah vs email tak dikenal harus identik:\n%q\n%q", wrong.Body.String(), unknown.Body.String())
	}
	if len(wrong.Result().Cookies()) != 0 {
		t.Error("login gagal tidak boleh men-set cookie")
	}
}
