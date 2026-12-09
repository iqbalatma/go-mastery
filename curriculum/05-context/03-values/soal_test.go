package valuelab

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test,
// supaya satu bug tidak menghentikan test lain.
func aman(t *testing.T, nama string, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Errorf("%s panic: %v", nama, p)
			ok = false
		}
	}()
	f()
	return true
}

func TestPemanasan01RequestID(t *testing.T) {
	if id, ok := RequestID(context.Background()); id != "" || ok {
		t.Errorf("Background: (%q, %v); mau (\"\", false)", id, ok)
	}
	var ctx context.Context
	if !aman(t, "DenganRequestID", func() { ctx = DenganRequestID(context.Background(), "req-42") }) {
		return
	}
	if ctx == nil {
		t.Fatal("DenganRequestID mengembalikan nil")
	}
	if id, ok := RequestID(ctx); id != "req-42" || !ok {
		t.Errorf("RequestID = (%q, %v); mau (\"req-42\", true)", id, ok)
	}
	anak := DenganRequestID(ctx, "req-43")
	if id, _ := RequestID(anak); id != "req-43" {
		t.Errorf("turunan terdekat harus menang: dapat %q, mau req-43", id)
	}
	if id, _ := RequestID(ctx); id != "req-42" {
		t.Errorf("context induk tidak boleh berubah: dapat %q", id)
	}

	// Package lain yang ceroboh memakai string sebagai key tidak boleh terbaca.
	//lint:ignore SA1029 sengaja memakai string untuk menguji tabrakan
	palsu := context.WithValue(context.Background(), "request_id", "palsu") //nolint
	if id, ok := RequestID(palsu); ok || id != "" {
		t.Errorf("RequestID membaca value milik key string: (%q, %v)", id, ok)
	}
}

func TestPemanasan02Langkah(t *testing.T) {
	if got := Langkah(context.Background()); got != nil {
		t.Errorf("Background: %v; mau nil", got)
	}
	var ab context.Context
	if !aman(t, "TambahLangkah", func() {
		ab = TambahLangkah(TambahLangkah(context.Background(), "auth"), "load-user")
	}) {
		return
	}
	if ab == nil {
		t.Fatal("TambahLangkah mengembalikan nil")
	}
	abc := TambahLangkah(ab, "cek-stok")
	cabangD := TambahLangkah(abc, "bayar")
	cabangE := TambahLangkah(abc, "batal") // cabang kedua dari context yang sama

	cek := func(nama string, ctx context.Context, mau []string) {
		t.Helper()
		if got := Langkah(ctx); !reflect.DeepEqual(got, mau) {
			t.Errorf("%s: Langkah = %v; mau %v", nama, got, mau)
		}
	}
	cek("ab", ab, []string{"auth", "load-user"})
	cek("abc", abc, []string{"auth", "load-user", "cek-stok"})
	cek("cabang D", cabangD, []string{"auth", "load-user", "cek-stok", "bayar"})
	cek("cabang E", cabangE, []string{"auth", "load-user", "cek-stok", "batal"})

	// Hasil Langkah adalah salinan.
	if got := Langkah(abc); len(got) > 0 {
		got[0] = "DIUBAH"
	}
	cek("abc setelah hasil Langkah diubah", abc, []string{"auth", "load-user", "cek-stok"})
}

func TestSoal01RequestIDMiddleware(t *testing.T) {
	n := 0
	buatID := func() string { n++; return "gen-" + string(rune('0'+n)) }
	h := RequestIDMiddleware(buatID, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := RequestID(r.Context())
		w.Write([]byte(id))
	}))
	if h == nil {
		t.Fatal("RequestIDMiddleware mengembalikan nil")
	}
	cases := []struct {
		nama, header, mau string
	}{
		{"tanpa header", "", "gen-1"},
		{"header valid", "abc-123_XYZ", "abc-123_XYZ"},
		{"header berisi newline", "abc\r\nSet-Cookie: x=1", "gen-2"},
		{"header berisi spasi", "abc def", "gen-3"},
		{"header terlalu panjang", strings.Repeat("a", 65), "gen-4"},
		{"tepat 64 karakter", strings.Repeat("b", 64), strings.Repeat("b", 64)},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/", nil)
		if c.header != "" {
			req.Header["X-Request-Id"] = []string{c.header}
		}
		rec := httptest.NewRecorder()
		if !aman(t, c.nama, func() { h.ServeHTTP(rec, req) }) {
			continue
		}
		if body := rec.Body.String(); body != c.mau {
			t.Errorf("%s: handler melihat request ID %q; mau %q", c.nama, body, c.mau)
		}
		if got := rec.Header().Get("X-Request-ID"); got != c.mau {
			t.Errorf("%s: header response X-Request-ID = %q; mau %q", c.nama, got, c.mau)
		}
	}
}

func TestSoal02AuthMiddleware(t *testing.T) {
	tokens := map[string]User{
		"tok-budi":  {ID: 7, Nama: "budi"},
		"tok-admin": {ID: 1, Nama: "root", Admin: true},
	}
	dipanggil := 0
	h := AuthMiddleware(tokens, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dipanggil++
		u, ok := UserDari(r.Context())
		if !ok {
			http.Error(w, "user tidak ada di context", 500)
			return
		}
		w.Write([]byte(u.Nama))
	}))
	if h == nil {
		t.Fatal("AuthMiddleware mengembalikan nil")
	}
	cases := []struct {
		nama, auth string
		status     int
		body       string
		lanjut     bool
	}{
		{"token valid", "Bearer tok-budi", 200, "budi", true},
		{"token admin", "Bearer tok-admin", 200, "root", true},
		{"tanpa header", "", 401, "unauthorized", false},
		{"token tidak dikenal", "Bearer ngarang", 401, "unauthorized", false},
		{"skema salah", "Basic tok-budi", 401, "unauthorized", false},
		{"tanpa token", "Bearer ", 401, "unauthorized", false},
	}
	for _, c := range cases {
		dipanggil = 0
		req := httptest.NewRequest("GET", "/", nil)
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		rec := httptest.NewRecorder()
		if !aman(t, c.nama, func() { h.ServeHTTP(rec, req) }) {
			continue
		}
		body := strings.TrimSpace(rec.Body.String())
		if rec.Code != c.status || body != c.body {
			t.Errorf("%s: status %d body %q; mau %d %q", c.nama, rec.Code, body, c.status, c.body)
		}
		if (dipanggil == 1) != c.lanjut {
			t.Errorf("%s: next dipanggil %d kali; mau dipanggil=%v", c.nama, dipanggil, c.lanjut)
		}
	}
	if _, ok := UserDari(context.Background()); ok {
		t.Error("UserDari(Background) harus false")
	}
	aman(t, "DenganUser", func() {
		c := DenganUser(context.Background(), User{ID: 3, Nama: "citra"})
		if c == nil {
			t.Error("DenganUser mengembalikan nil")
			return
		}
		if u, ok := UserDari(c); !ok || u.ID != 3 || u.Nama != "citra" {
			t.Errorf("UserDari(DenganUser(...)) = %+v, %v", u, ok)
		}
	})
}

func TestSoal03Key(t *testing.T) {
	aman(t, "Key", func() {
		k1 := NewKey[string]("user")
		k2 := NewKey[string]("user") // nama dan tipe sama, tapi key berbeda
		kInt := NewKey[int]("retry")
		if k1 == nil || k2 == nil || kInt == nil {
			t.Fatal("NewKey mengembalikan nil")
		}
		ctx := k1.With(context.Background(), "budi")
		if ctx == nil {
			t.Fatal("With mengembalikan nil")
		}
		ctx = kInt.With(ctx, 3)
		if v, ok := k1.Get(ctx); v != "budi" || !ok {
			t.Errorf("k1.Get = (%q, %v); mau (\"budi\", true)", v, ok)
		}
		if v, ok := k2.Get(ctx); v != "" || ok {
			t.Errorf("k2.Get = (%q, %v); key berbeda tidak boleh bertabrakan", v, ok)
		}
		if v, ok := kInt.Get(ctx); v != 3 || !ok {
			t.Errorf("kInt.Get = (%v, %v); mau (3, true)", v, ok)
		}
		if v, ok := kInt.Get(context.Background()); v != 0 || ok {
			t.Errorf("Get pada Background = (%v, %v); mau (0, false)", v, ok)
		}
		// Value zero yang disimpan secara eksplisit tetap "ada".
		kosong := k2.With(context.Background(), "")
		if v, ok := k2.Get(kosong); v != "" || !ok {
			t.Errorf("menyimpan \"\": Get = (%q, %v); mau (\"\", true)", v, ok)
		}
		// Value pointer nil yang disimpan secara eksplisit juga tetap "ada".
		kPtr := NewKey[*User]("user-ptr")
		if v, ok := kPtr.Get(kPtr.With(context.Background(), nil)); v != nil || !ok {
			t.Errorf("menyimpan (*User)(nil): Get = (%v, %v); mau (nil, true)", v, ok)
		}
	})
}

func logUji(buf *bytes.Buffer) slog.Handler {
	return slog.NewTextHandler(buf, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				return slog.Attr{}
			}
			return a
		},
	})
}

func TestSoal04ContextHandler(t *testing.T) {
	var buf bytes.Buffer
	var h slog.Handler = ContextHandler{Inner: logUji(&buf)}

	ctx := context.Background()
	aman(t, "menyiapkan ctx", func() {
		if c := DenganRequestID(ctx, "req-9"); c != nil {
			ctx = c
		}
	})
	var ctxUser context.Context
	aman(t, "DenganUser", func() { ctxUser = DenganUser(ctx, User{ID: 42, Nama: "budi"}) })
	if ctxUser == nil {
		t.Fatal("DenganUser mengembalikan nil (test ini butuh Pemanasan 1 dan DenganUser dari Soal 2)")
	}

	aman(t, "log dengan context lengkap", func() {
		slog.New(h).InfoContext(ctxUser, "pesanan dibuat", "order", 7)
	})
	got := buf.String()
	mau := `level=INFO msg="pesanan dibuat" order=7 request_id=req-9 user_id=42` + "\n"
	if got != mau {
		t.Errorf("log = %q\n      mau %q", got, mau)
	}

	buf.Reset()
	aman(t, "log tanpa value", func() { slog.New(h).InfoContext(context.Background(), "halo") })
	if got := buf.String(); got != "level=INFO msg=halo\n" {
		t.Errorf("tanpa value di ctx: log = %q; mau %q", got, "level=INFO msg=halo\n")
	}

	buf.Reset()
	aman(t, "logger.With", func() {
		h2 := h.WithAttrs([]slog.Attr{slog.String("svc", "order")})
		if h2 == nil {
			t.Error("WithAttrs mengembalikan nil")
			return
		}
		if _, ok := h2.(ContextHandler); !ok {
			t.Errorf("WithAttrs mengembalikan %T; mau ContextHandler", h2)
		}
		slog.New(h2).InfoContext(ctxUser, "x")
	})
	if got, mau := buf.String(), "level=INFO msg=x svc=order request_id=req-9 user_id=42\n"; got != mau {
		t.Errorf("setelah WithAttrs: log = %q; mau %q", got, mau)
	}

	buf.Reset()
	aman(t, "WithGroup", func() {
		h3 := h.WithGroup("http")
		if h3 == nil {
			t.Error("WithGroup mengembalikan nil")
			return
		}
		if _, ok := h3.(ContextHandler); !ok {
			t.Errorf("WithGroup mengembalikan %T; mau ContextHandler", h3)
		}
		slog.New(h3).InfoContext(ctx, "y", "status", 200)
	})
	if got, mau := buf.String(), "level=INFO msg=y http.status=200 http.request_id=req-9\n"; got != mau {
		t.Errorf("setelah WithGroup: log = %q; mau %q", got, mau)
	}

	if ok := aman(t, "Enabled", func() {
		if h.Enabled(context.Background(), slog.LevelDebug) {
			t.Error("Enabled(Debug) harus mengikuti Inner (TextHandler default: Info ke atas)")
		}
		if !h.Enabled(context.Background(), slog.LevelError) {
			t.Error("Enabled(Error) harus true")
		}
	}); !ok {
		return
	}
}

func TestSoal05GabungValue(t *testing.T) {
	type kunci string
	lifetime, stop := context.WithTimeout(context.WithValue(context.Background(), kunci("a"), "dari-lifetime"), time.Hour)
	defer stop()
	req, batalReq := context.WithCancel(context.Background())
	values := context.WithValue(context.WithValue(req, kunci("a"), "dari-request"), kunci("b"), "trace-123")
	batalReq() // request asal sudah selesai

	var g context.Context
	if !aman(t, "GabungValue", func() { g = GabungValue(lifetime, values) }) {
		return
	}
	if g == nil {
		t.Fatal("GabungValue mengembalikan nil")
	}
	aman(t, "memeriksa hasil", func() {
		if g.Err() != nil {
			t.Errorf("Err = %v; lifetime masih hidup, harus nil (pembatalan request tidak boleh terbawa)", g.Err())
		}
		dl, ok := g.Deadline()
		dlL, _ := lifetime.Deadline()
		if !ok || !dl.Equal(dlL) {
			t.Errorf("Deadline = %v, %v; mau deadline milik lifetime", dl, ok)
		}
		if v := g.Value(kunci("a")); v != "dari-lifetime" {
			t.Errorf("Value(a) = %v; lifetime harus dicari lebih dulu", v)
		}
		if v := g.Value(kunci("b")); v != "trace-123" {
			t.Errorf("Value(b) = %v; mau trace-123 dari values", v)
		}
		if v := g.Value(kunci("c")); v != nil {
			t.Errorf("Value(c) = %v; mau nil", v)
		}

		// Turunan tidak boleh membuat goroutine tambahan.
		awal := runtime.NumGoroutine()
		var cancels []context.CancelFunc
		var anak []context.Context
		for range 50 {
			c, cancel := context.WithCancel(g)
			anak = append(anak, c)
			cancels = append(cancels, cancel)
		}
		if tambah := runtime.NumGoroutine() - awal; tambah >= 25 {
			t.Errorf("50 turunan menambah %d goroutine; Value harus meneruskan lookup ke lifetime "+
				"supaya package context mengenali induk bawaan", tambah)
		}

		stop() // lifetime batal
		select {
		case <-g.Done():
		case <-time.After(time.Second):
			t.Fatal("Done tidak tertutup setelah lifetime dibatalkan")
		}
		for i, c := range anak {
			select {
			case <-c.Done():
			case <-time.After(time.Second):
				t.Fatalf("turunan ke-%d tidak ikut batal", i)
			}
		}
		for _, c := range cancels {
			c()
		}
		if g.Err() == nil {
			t.Error("Err harus non-nil setelah lifetime batal")
		}
	})
}
