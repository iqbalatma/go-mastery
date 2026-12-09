package sloglab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// aman menjalankan f dan mengubah panic (mis. karena stub mengembalikan nil) menjadi kegagalan test.
func aman(t *testing.T, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v (fungsi belum diimplementasikan?)", r)
			ok = false
		}
	}()
	f()
	return true
}

// baris mem-parse output JSON per baris.
func baris(t *testing.T, s string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("output bukan JSON valid: %q (%v)", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestPemanasan01NewJSONLogger(t *testing.T) {
	var buf bytes.Buffer
	aman(t, func() {
		l := NewJSONLogger(&buf, slog.LevelWarn)
		l.Info("tidak boleh muncul")
		l.Warn("disk hampir penuh", "persen", 91)
		l.Error("gagal", "kode", 500)
	})
	got := baris(t, buf.String())
	if len(got) != 2 {
		t.Fatalf("mau 2 baris log (Warn & Error), dapat %d: %q", len(got), buf.String())
	}
	if got[0]["msg"] != "disk hampir penuh" || got[0]["level"] != "WARN" || got[0]["persen"] != float64(91) {
		t.Errorf("baris 1 = %v", got[0])
	}
	if got[1]["level"] != "ERROR" || got[1]["kode"] != float64(500) {
		t.Errorf("baris 2 = %v", got[1])
	}

	buf.Reset()
	aman(t, func() {
		l := NewJSONLogger(&buf, slog.LevelDebug)
		l.Debug("detail")
	})
	if got := baris(t, buf.String()); len(got) != 1 || got[0]["level"] != "DEBUG" {
		t.Errorf("dengan level Debug, log Debug harus muncul; output %q", buf.String())
	}
}

func TestPemanasan02LogOrder(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&buf, nil))
	aman(t, func() { LogOrder(l, "A-1", 150000, 7, "pro") })
	got := baris(t, buf.String())
	if len(got) != 1 {
		t.Fatalf("mau tepat 1 baris log, dapat %d: %q", len(got), buf.String())
	}
	m := got[0]
	if m["level"] != "INFO" || m["msg"] != "order dibuat" {
		t.Errorf("level/msg = %v/%v, mau INFO/\"order dibuat\"", m["level"], m["msg"])
	}
	if m["order_id"] != "A-1" {
		t.Errorf("order_id = %#v, mau string \"A-1\"", m["order_id"])
	}
	if m["total"] != float64(150000) {
		t.Errorf("total = %#v, mau angka 150000 (bukan string)", m["total"])
	}
	want := map[string]any{"id": float64(7), "plan": "pro"}
	if !reflect.DeepEqual(m["customer"], want) {
		t.Errorf("customer = %#v, mau objek %v", m["customer"], want)
	}
}

func TestSoal01RequestLogger(t *testing.T) {
	var buf bytes.Buffer
	base := slog.New(slog.NewJSONHandler(&buf, nil))
	r := httptest.NewRequest(http.MethodPost, "/orders/9?x=1", nil)
	aman(t, func() {
		l := RequestLogger(base, r, "r-42")
		l.Info("mulai")
		l.Info("selesai", "status", 201)
		base.Info("dari base")
	})
	got := baris(t, buf.String())
	if len(got) != 3 {
		t.Fatalf("mau 3 baris, dapat %d: %q", len(got), buf.String())
	}
	for i, m := range got[:2] {
		if m["request_id"] != "r-42" || m["method"] != "POST" || m["path"] != "/orders/9" {
			t.Errorf("baris %d tidak membawa request_id/method/path yang benar: %v", i+1, m)
		}
	}
	if got[1]["status"] != float64(201) {
		t.Errorf("atribut record hilang: %v", got[1])
	}
	if _, ada := got[2]["request_id"]; ada {
		t.Errorf("logger base ikut berubah: %v", got[2])
	}
}

func TestSoal02LogValuer(t *testing.T) {
	t.Run("MaskEmail", func(t *testing.T) {
		cases := map[string]string{
			"andi@example.com": "a***@example.com",
			"x@y.id":           "x***@y.id",
			"ña@x.com":         "ñ***@x.com",
			"a@b@c.com":        "a***@c.com",
			"tanpa-at":         "***",
			"@x.com":           "***",
			"":                 "***",
		}
		for in, want := range cases {
			var got string
			aman(t, func() { got = MaskEmail(in) })
			if got != want {
				t.Errorf("MaskEmail(%q) = %q, mau %q", in, got, want)
			}
		}
	})

	t.Run("redaksi di log", func(t *testing.T) {
		var buf bytes.Buffer
		l := slog.New(slog.NewJSONHandler(&buf, nil))
		u := User{ID: 7, Email: "andi@example.com", Password: "rahasia123", Token: "tok-abc"}
		aman(t, func() {
			l.Info("login", "user", u, "token", Secret("tok-xyz"))
			l.Info("ptr", "user", &u)
		})
		out := buf.String()
		for _, bocor := range []string{"rahasia123", "tok-abc", "tok-xyz", "andi@"} {
			if strings.Contains(out, bocor) {
				t.Errorf("data sensitif %q bocor ke log: %s", bocor, out)
			}
		}
		got := baris(t, out)
		if len(got) != 2 {
			t.Fatalf("mau 2 baris, dapat %d", len(got))
		}
		want := map[string]any{"id": float64(7), "email": "a***@example.com"}
		if !reflect.DeepEqual(got[0]["user"], want) {
			t.Errorf("user = %#v, mau %v", got[0]["user"], want)
		}
		if got[0]["token"] != "[REDACTED]" {
			t.Errorf("token = %#v, mau \"[REDACTED]\"", got[0]["token"])
		}
		if !reflect.DeepEqual(got[1]["user"], want) {
			t.Errorf("*User juga harus memakai LogValue: %#v", got[1]["user"])
		}
	})
}

func TestSoal03SafeJSONHandler(t *testing.T) {
	var buf bytes.Buffer
	ok := aman(t, func() {
		h := NewSafeJSONHandler(&buf, "password", "Token", "authorization")
		l := slog.New(h).With("Authorization", "Bearer xyz")
		l.Debug("tidak muncul")
		l.Info("login", "user", "andi", "PASSWORD", "p@ss",
			slog.Group("auth", "token", "abc", "scope", "read"),
			slog.Group("meta", slog.Group("deep", "Token", "t2")))
		l.WithGroup("req").Info("x", "password", "p2", "time", "bukan-waktu-root")
	})
	if !ok {
		return
	}
	out := buf.String()
	for _, bocor := range []string{"Bearer", "p@ss", "abc", "t2", "p2"} {
		if strings.Contains(out, bocor) {
			t.Errorf("nilai sensitif %q bocor: %s", bocor, out)
		}
	}
	got := baris(t, out)
	if len(got) != 2 {
		t.Fatalf("mau 2 baris (Debug tidak muncul), dapat %d: %s", len(got), out)
	}
	m := got[0]
	if _, ada := m["time"]; ada {
		t.Error("atribut time di level teratas harus dibuang")
	}
	if m["user"] != "andi" || m["Authorization"] != "[REDACTED]" || m["PASSWORD"] != "[REDACTED]" {
		t.Errorf("baris 1 = %v", m)
	}
	if !reflect.DeepEqual(m["auth"], map[string]any{"token": "[REDACTED]", "scope": "read"}) {
		t.Errorf("auth = %v", m["auth"])
	}
	if !reflect.DeepEqual(m["meta"], map[string]any{"deep": map[string]any{"Token": "[REDACTED]"}}) {
		t.Errorf("meta = %v", m["meta"])
	}
	want := map[string]any{"password": "[REDACTED]", "time": "bukan-waktu-root"}
	if !reflect.DeepEqual(got[1]["req"], want) {
		t.Errorf("req = %v, mau %v (time di dalam grup bukan time bawaan, jangan dibuang)", got[1]["req"], want)
	}
}

func TestSoal04LevelEndpoint(t *testing.T) {
	var lv slog.LevelVar
	var h http.Handler
	aman(t, func() { h = LevelEndpoint(&lv) })
	if h == nil {
		t.Fatal("LevelEndpoint mengembalikan nil")
	}
	do := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		aman(t, func() { h.ServeHTTP(rec, httptest.NewRequest(method, "/admin/log-level", strings.NewReader(body))) })
		return rec
	}

	if rec := do(http.MethodGet, ""); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "INFO" {
		t.Errorf("GET awal = %d %q, mau 200 \"INFO\"", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "debug\n"); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "DEBUG" {
		t.Errorf("PUT debug = %d %q, mau 200 \"DEBUG\"", rec.Code, rec.Body.String())
	}
	if lv.Level() != slog.LevelDebug {
		t.Errorf("level = %v setelah PUT debug", lv.Level())
	}
	if rec := do(http.MethodPut, "WARN+2"); rec.Code != 200 || lv.Level() != slog.LevelWarn+2 {
		t.Errorf("PUT WARN+2 = %d, level %v", rec.Code, lv.Level())
	}
	if rec := do(http.MethodPut, "verbose"); rec.Code != http.StatusBadRequest {
		t.Errorf("PUT level tidak valid = %d, mau 400", rec.Code)
	}
	if lv.Level() != slog.LevelWarn+2 {
		t.Errorf("level berubah jadi %v padahal input tidak valid", lv.Level())
	}
	if rec := do(http.MethodGet, ""); strings.TrimSpace(rec.Body.String()) != "WARN+2" {
		t.Errorf("GET = %q, mau WARN+2", rec.Body.String())
	}
	rec := do(http.MethodDelete, "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, PUT" {
		t.Errorf("DELETE = %d Allow=%q, mau 405 \"GET, PUT\"", rec.Code, rec.Header().Get("Allow"))
	}

	// level yang dipakai handler benar-benar berubah
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: &lv}))
	do(http.MethodPut, "error")
	l.Warn("tidak muncul")
	do(http.MethodPut, "info")
	l.Info("muncul")
	if strings.Contains(buf.String(), "tidak muncul") || !strings.Contains(buf.String(), "muncul") {
		t.Errorf("output %q", buf.String())
	}
}

func TestSoal05ContextHandler(t *testing.T) {
	ctx := WithRequestID(context.Background(), "r-1")
	if got := RequestIDFrom(ctx); got != "r-1" {
		t.Errorf("RequestIDFrom = %q, mau r-1", got)
	}
	if got := RequestIDFrom(context.Background()); got != "" {
		t.Errorf("RequestIDFrom(tanpa id) = %q, mau \"\"", got)
	}

	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	l := slog.New(ContextHandler{Inner: inner})
	aman(t, func() {
		l.InfoContext(ctx, "langsung")
		l.With("user", "andi").InfoContext(ctx, "setelah With")
		l.WithGroup("http").InfoContext(ctx, "setelah WithGroup", "status", 200)
		l.Info("tanpa ctx")
		l.DebugContext(ctx, "debug tidak boleh muncul")
	})
	got := baris(t, buf.String())
	if len(got) != 4 {
		t.Fatalf("mau 4 baris (Enabled harus mengikuti Inner), dapat %d: %s", len(got), buf.String())
	}
	if got[0]["request_id"] != "r-1" {
		t.Errorf("baris 1 tanpa request_id: %v", got[0])
	}
	if got[1]["request_id"] != "r-1" || got[1]["user"] != "andi" {
		t.Errorf("setelah With, request_id/user hilang: %v (WithAttrs harus membungkus ulang)", got[1])
	}
	want := map[string]any{"status": float64(200), "request_id": "r-1"}
	if !reflect.DeepEqual(got[2]["http"], want) {
		t.Errorf("setelah WithGroup, http = %v, mau %v (WithGroup harus membungkus ulang)", got[2]["http"], want)
	}
	if _, ada := got[3]["request_id"]; ada {
		t.Errorf("tanpa request id di ctx, atribut request_id tidak boleh ada: %v", got[3])
	}
}

func TestSoal06LineHandler(t *testing.T) {
	newL := func(w io.Writer, lv slog.Leveler) (l *slog.Logger) {
		aman(t, func() { l = slog.New(NewLineHandler(w, lv)) })
		return l
	}
	check := func(name string, f func(l *slog.Logger), want string) {
		t.Helper()
		var buf bytes.Buffer
		l := newL(&buf, slog.LevelDebug)
		if l == nil {
			return
		}
		aman(t, func() { f(l) })
		if buf.String() != want {
			t.Errorf("%s:\n dapat %q\n  mau %q", name, buf.String(), want)
		}
	}

	check("dasar", func(l *slog.Logger) { l.Info("halo", "user", "andi", "n", 3) },
		"INFO halo user=andi n=3\n")
	check("quote", func(l *slog.Logger) { l.Warn("x", "a", "b c", "e", "", "q", `x"y`, "eq", "k=v", "ok", true) },
		"WARN x a=\"b c\" e=\"\" q=\"x\\\"y\" eq=\"k=v\" ok=true\n")
	check("group", func(l *slog.Logger) {
		l.Info("m", slog.Group("user", "id", 7, slog.Group("plan", "name", "pro")), "z", 1)
	}, "INFO m user.id=7 user.plan.name=pro z=1\n")
	check("group inline & kosong", func(l *slog.Logger) {
		l.Info("m", slog.Group("", "a", 1), slog.Group("kosong"), slog.Attr{}, "b", 2)
	}, "INFO m a=1 b=2\n")
	check("With lalu WithGroup", func(l *slog.Logger) {
		l.With("a", 1).WithGroup("g").With("b", 2).WithGroup("h").Info("m", "c", 3)
	}, "INFO m a=1 g.b=2 g.h.c=3\n")
	check("WithGroup kosong", func(l *slog.Logger) { l.WithGroup("").Info("m", "a", 1) },
		"INFO m a=1\n")
	check("LogValuer di-resolve", func(l *slog.Logger) {
		l.Info("m", "token", Secret("rahasia"), slog.Group("g", "t", Secret("x")))
	}, "INFO m token=[REDACTED] g.t=[REDACTED]\n")
	check("Debug", func(l *slog.Logger) { l.Debug("d") }, "DEBUG d\n")

	t.Run("turunan tidak saling menimpa", func(t *testing.T) {
		var buf bytes.Buffer
		l := newL(&buf, nil)
		if l == nil {
			return
		}
		aman(t, func() {
			base := l.With("a", 1)
			x := base.With("x", 1)
			y := base.With("y", 2)
			x.Info("m")
			y.Info("m")
			base.Info("m")
		})
		want := "INFO m a=1 x=1\nINFO m a=1 y=2\nINFO m a=1\n"
		if buf.String() != want {
			t.Errorf("dapat %q\n mau %q", buf.String(), want)
		}
	})

	t.Run("level dinamis", func(t *testing.T) {
		var buf bytes.Buffer
		var lv slog.LevelVar
		lv.Set(slog.LevelWarn)
		l := newL(&buf, &lv)
		if l == nil {
			return
		}
		aman(t, func() {
			l.Info("a")
			lv.Set(slog.LevelInfo)
			l.Info("b")
			l.Debug("c")
		})
		if buf.String() != "INFO b\n" {
			t.Errorf("dapat %q, mau %q", buf.String(), "INFO b\n")
		}
		var nb bytes.Buffer
		if l2 := newL(&nb, nil); l2 != nil {
			aman(t, func() { l2.Debug("x"); l2.Info("y") })
			if nb.String() != "INFO y\n" {
				t.Errorf("Level nil harus berarti Info; dapat %q", nb.String())
			}
		}
	})

	t.Run("concurrent: satu Write per record, baris utuh", func(t *testing.T) {
		w := &writeCounter{}
		l := newL(w, nil)
		if l == nil {
			return
		}
		const G, N = 20, 50
		var wg sync.WaitGroup
		for g := range G {
			wg.Add(1)
			go func() {
				defer wg.Done()
				aman(t, func() {
					lg := l.With("g", g).WithGroup("req")
					for i := range N {
						lg.Info("msg", "i", i)
					}
				})
			}()
		}
		wg.Wait()
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.writes != G*N {
			t.Errorf("Write dipanggil %d kali, mau %d (satu per record)", w.writes, G*N)
		}
		lines := strings.Split(strings.TrimSuffix(w.buf.String(), "\n"), "\n")
		if len(lines) != G*N {
			t.Fatalf("mau %d baris, dapat %d", G*N, len(lines))
		}
		seen := map[string]bool{}
		for _, ln := range lines {
			var g, i int
			if _, err := fmt.Sscanf(ln, "INFO msg g=%d req.i=%d", &g, &i); err != nil {
				t.Fatalf("baris rusak: %q", ln)
			}
			seen[ln] = true
		}
		if len(seen) != G*N {
			t.Errorf("ada baris duplikat/hilang: %d unik", len(seen))
		}
	})
}

// writeCounter menghitung panggilan Write dan mendeteksi Write yang tumpang tindih
// (artinya handler tidak memakai mutex bersama).
type writeCounter struct {
	mu     sync.Mutex
	busy   bool
	writes int
	buf    bytes.Buffer
}

func (w *writeCounter) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.busy {
		w.mu.Unlock()
		panic("Write dipanggil bersamaan dari dua goroutine: mutex handler tidak dibagi")
	}
	w.busy = true
	w.mu.Unlock()
	runtime.Gosched() // perlebar jendela supaya Write yang tumpang tindih terdeteksi

	w.mu.Lock()
	w.writes++
	w.buf.Write(p)
	w.busy = false
	w.mu.Unlock()
	return len(p), nil
}
