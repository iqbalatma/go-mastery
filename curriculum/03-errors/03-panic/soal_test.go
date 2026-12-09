package paniclab

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// jaga mengubah panic di solusi menjadi kegagalan test, supaya test lain tetap berjalan.
func jaga(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		t.Fatalf("panic tak terduga: %v", r)
	}
}

// tangkapPanic menjalankan f dan mengembalikan nilai panic-nya (dan apakah panic terjadi).
func tangkapPanic(f func()) (v any, terjadi bool) {
	terjadi = true
	defer func() {
		v = recover()
	}()
	f()
	terjadi = false
	return
}

// denganBatasWaktu menjalankan f di goroutine lain dan gagal jika tidak selesai.
func denganBatasWaktu(t *testing.T, d time.Duration, nama string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s tidak selesai dalam %v", nama, d)
	}
}

// --- log recorder ---

type logRekam struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (h *logRekam) Enabled(context.Context, slog.Level) bool { return true }
func (h *logRekam) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, r.Clone())
	return nil
}
func (h *logRekam) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *logRekam) WithGroup(string) slog.Handler      { return h }
func (h *logRekam) semua() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]slog.Record(nil), h.recs...)
}

func attr(r slog.Record, key string) (string, bool) {
	var v string
	var ok bool
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			v, ok = a.Value.Resolve().String(), true
			return false
		}
		return true
	})
	return v, ok
}

func TestPemanasan01AmanBagi(t *testing.T) {
	defer jaga(t)
	cases := []struct{ a, b, want int }{{10, 2, 5}, {7, -7, -1}, {0, 5, 0}, {9, 4, 2}}
	for _, c := range cases {
		got, err := AmanBagi(c.a, c.b)
		if got != c.want || err != nil {
			t.Errorf("AmanBagi(%d, %d) = %d, %v; mau %d, nil", c.a, c.b, got, err, c.want)
		}
	}
	var got int
	var err error
	v, terjadi := tangkapPanic(func() { got, err = AmanBagi(10, 0) })
	if terjadi {
		t.Fatalf("AmanBagi(10, 0) masih panic: %v (recover di fungsi deferred)", v)
	}
	if got != 0 || err == nil {
		t.Fatalf("AmanBagi(10, 0) = %d, %v; mau 0 dan error", got, err)
	}
	if want := "pembagian gagal: runtime error: integer divide by zero"; err.Error() != want {
		t.Errorf("pesan = %q, mau %q", err.Error(), want)
	}
}

func TestPemanasan02MustPort(t *testing.T) {
	defer jaga(t)
	for s, want := range map[string]int{"80": 80, "8080": 8080, "1": 1, "65535": 65535} {
		var got int
		if v, terjadi := tangkapPanic(func() { got = MustPort(s) }); terjadi {
			t.Errorf("MustPort(%q) panic %v, mau %d", s, v, want)
		} else if got != want {
			t.Errorf("MustPort(%q) = %d, mau %d", s, got, want)
		}
	}
	for _, s := range []string{"abc", "", "0", "-1", "65536", "80a"} {
		v, terjadi := tangkapPanic(func() { MustPort(s) })
		if !terjadi {
			t.Errorf("MustPort(%q) tidak panic, padahal port tidak valid", s)
			continue
		}
		if want := "port tidak valid: " + s; v != want {
			t.Errorf("MustPort(%q) panic dengan %#v, mau string %q", s, v, want)
		}
	}
}

var errSentinel = errors.New("sentinel")

func fungsiYangPanik() { panic("rusak di fungsiYangPanik") }

func TestSoal01Coba(t *testing.T) {
	defer jaga(t)
	var err error
	if v, terjadi := tangkapPanic(func() { err = Coba(func() {}) }); terjadi {
		t.Fatalf("Coba panic: %v", v)
	}
	if err != nil {
		t.Errorf("f tanpa panic: Coba = %#v, mau nil literal", err)
	}

	if v, terjadi := tangkapPanic(func() { err = Coba(fungsiYangPanik) }); terjadi {
		t.Fatalf("Coba tidak me-recover panic: %v", v)
	}
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("Coba(panic) = %#v, mau *PanicError", err)
	}
	if pe.Value != "rusak di fungsiYangPanik" {
		t.Errorf("Value = %#v", pe.Value)
	}
	if !strings.Contains(string(pe.Stack), "fungsiYangPanik") {
		t.Errorf("Stack tidak memuat fungsi yang panic; ambil debug.Stack() DI DALAM fungsi deferred.\nStack:\n%s", pe.Stack)
	}

	err = Coba(func() { panic(fmt.Errorf("lapis: %w", errSentinel)) })
	if !errors.Is(err, errSentinel) {
		t.Errorf("panic(error) harus tetap bisa di-errors.Is lewat PanicError.Unwrap: %v", err)
	}

	err = Coba(func() {
		var m map[string]int
		m["x"] = 1
	})
	var re runtime.Error
	if !errors.As(err, &re) {
		t.Errorf("panic runtime harus menghasilkan error yang membungkus runtime.Error: %#v", err)
	}

	err = Coba(func() { panic(nil) })
	var pne *runtime.PanicNilError
	if err == nil || !errors.As(err, &pne) {
		t.Errorf("panic(nil): Coba = %#v, mau *PanicError berisi *runtime.PanicNilError", err)
	}
}

func handlerPanik(w http.ResponseWriter, r *http.Request) {
	var m map[string]int
	m["x"] = 1
}

func TestSoal02RecoverMiddleware(t *testing.T) {
	defer jaga(t)
	serve := func(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, any, bool) {
		t.Helper()
		if h == nil {
			t.Fatal("RecoverMiddleware mengembalikan nil")
		}
		rec := httptest.NewRecorder()
		v, terjadi := tangkapPanic(func() { h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil)) })
		return rec, v, terjadi
	}

	t.Run("tanpa panic", func(t *testing.T) {
		defer jaga(t)
		rek := &logRekam{}
		h := RecoverMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Coba", "1")
			w.WriteHeader(http.StatusTeapot)
			fmt.Fprint(w, "teh")
		}), slog.New(rek))
		rec, v, terjadi := serve(t, h, "/teh")
		if terjadi {
			t.Fatalf("panic: %v", v)
		}
		if rec.Code != http.StatusTeapot || rec.Body.String() != "teh" || rec.Header().Get("X-Coba") != "1" {
			t.Errorf("respons berubah: %d %q", rec.Code, rec.Body.String())
		}
		if n := len(rek.semua()); n != 0 {
			t.Errorf("ada %d log padahal tidak ada panic", n)
		}
	})

	t.Run("panic jadi 500", func(t *testing.T) {
		defer jaga(t)
		rek := &logRekam{}
		h := RecoverMiddleware(http.HandlerFunc(handlerPanik), slog.New(rek))
		rec, v, terjadi := serve(t, h, "/boom")
		if terjadi {
			t.Fatalf("panic lolos dari middleware: %v", v)
		}
		if rec.Code != 500 || rec.Body.String() != "Internal Server Error\n" {
			t.Errorf("respons = %d %q, mau 500 %q", rec.Code, rec.Body.String(), "Internal Server Error\n")
		}
		recs := rek.semua()
		if len(recs) != 1 {
			t.Fatalf("jumlah log = %d, mau tepat 1", len(recs))
		}
		r := recs[0]
		if r.Level != slog.LevelError {
			t.Errorf("level log = %v, mau ERROR", r.Level)
		}
		if p, _ := attr(r, "panic"); p != "assignment to entry in nil map" {
			t.Errorf("atribut panic = %q", p)
		}
		if p, _ := attr(r, "path"); p != "/boom" {
			t.Errorf("atribut path = %q, mau /boom", p)
		}
		if s, _ := attr(r, "stack"); !strings.Contains(s, "handlerPanik") {
			t.Errorf("atribut stack harus memuat fungsi yang panic (handlerPanik); dapat %d byte", len(s))
		}
	})

	t.Run("ErrAbortHandler diteruskan", func(t *testing.T) {
		defer jaga(t)
		rek := &logRekam{}
		h := RecoverMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}), slog.New(rek))
		rec, v, terjadi := serve(t, h, "/stream")
		if !terjadi || v != http.ErrAbortHandler {
			t.Errorf("panic(http.ErrAbortHandler) harus di-panic ulang dengan nilai sama; dapat terjadi=%v v=%v", terjadi, v)
		}
		if len(rek.semua()) != 0 {
			t.Error("ErrAbortHandler tidak boleh di-log")
		}
		if rec.Body.Len() != 0 {
			t.Errorf("ErrAbortHandler tidak boleh menulis respons, body = %q", rec.Body.String())
		}
	})
}

type txPalsu struct {
	commit, rollback       int
	errCommit, errRollback error
}

func (t *txPalsu) Commit() error   { t.commit++; return t.errCommit }
func (t *txPalsu) Rollback() error { t.rollback++; return t.errRollback }

func TestSoal03DenganTransaksi(t *testing.T) {
	defer jaga(t)
	errBegin := errors.New("koneksi habis")
	errFn := errors.New("saldo kurang")
	errRB := errors.New("rollback gagal")
	errCommit := errors.New("commit gagal")

	t.Run("begin gagal", func(t *testing.T) {
		defer jaga(t)
		dipanggil := false
		err := DenganTransaksi(func() (Tx, error) { return nil, errBegin }, func(Tx) error { dipanggil = true; return nil })
		if !errors.Is(err, errBegin) || err.Error() != "begin: koneksi habis" {
			t.Errorf("err = %v, mau membungkus errBegin dengan pesan %q", err, "begin: koneksi habis")
		}
		if dipanggil {
			t.Error("fn tidak boleh dipanggil jika begin gagal")
		}
	})

	t.Run("sukses → commit", func(t *testing.T) {
		defer jaga(t)
		tx := &txPalsu{}
		var diterima Tx
		err := DenganTransaksi(func() (Tx, error) { return tx, nil }, func(x Tx) error { diterima = x; return nil })
		if err != nil || tx.commit != 1 || tx.rollback != 0 {
			t.Errorf("err=%v commit=%d rollback=%d; mau nil 1 0", err, tx.commit, tx.rollback)
		}
		if diterima != Tx(tx) {
			t.Error("fn harus menerima Tx dari begin")
		}
	})

	t.Run("commit gagal", func(t *testing.T) {
		defer jaga(t)
		tx := &txPalsu{errCommit: errCommit}
		err := DenganTransaksi(func() (Tx, error) { return tx, nil }, func(Tx) error { return nil })
		if !errors.Is(err, errCommit) || tx.rollback != 0 {
			t.Errorf("err=%v rollback=%d; mau errCommit dan tanpa rollback", err, tx.rollback)
		}
	})

	t.Run("fn error → rollback", func(t *testing.T) {
		defer jaga(t)
		tx := &txPalsu{}
		err := DenganTransaksi(func() (Tx, error) { return tx, nil }, func(Tx) error { return errFn })
		if !errors.Is(err, errFn) || err.Error() != "saldo kurang" || tx.rollback != 1 || tx.commit != 0 {
			t.Errorf("err=%v commit=%d rollback=%d; mau errFn, 0, 1", err, tx.commit, tx.rollback)
		}
		tx2 := &txPalsu{errRollback: errRB}
		err = DenganTransaksi(func() (Tx, error) { return tx2, nil }, func(Tx) error { return errFn })
		if !errors.Is(err, errFn) || !errors.Is(err, errRB) {
			t.Errorf("err=%v; mau errors.Join(errFn, errRollback)", err)
		}
	})

	t.Run("fn panic → rollback lalu re-panic", func(t *testing.T) {
		defer jaga(t)
		tx := &txPalsu{}
		nilai := &struct{ s string }{"invariant rusak"}
		v, terjadi := tangkapPanic(func() {
			DenganTransaksi(func() (Tx, error) { return tx, nil }, func(Tx) error { panic(nilai) })
		})
		if !terjadi {
			t.Error("panic di fn harus diteruskan (re-panic), bukan ditelan")
		} else if v != any(nilai) {
			t.Errorf("nilai re-panic = %v, mau nilai panic asli yang sama", v)
		}
		if tx.rollback != 1 || tx.commit != 0 {
			t.Errorf("commit=%d rollback=%d; mau 0 dan 1", tx.commit, tx.rollback)
		}
	})
}

const envAnak = "PANICLAB_ANAK_SOAL04"

// TestSoal04JalankanSemua menjalankan pemeriksaan di PROSES TERPISAH, karena panic yang
// tidak di-recover di goroutine akan mematikan seluruh proses test.
func TestSoal04JalankanSemua(t *testing.T) {
	if os.Getenv(envAnak) == "1" {
		ujiJalankanSemua(t)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSoal04JalankanSemua$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), envAnak+"=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return
	}
	s := string(out)
	if strings.Contains(s, "panic: ") && !strings.Contains(s, "--- FAIL") {
		s = s[strings.Index(s, "panic: "):]
		t.Fatalf("proses test MATI karena panic di goroutine task. recover harus ada DI DALAM goroutine yang menjalankan task.\n%s", kepala(s, 12))
	}
	t.Fatalf("pemeriksaan gagal (%v):\n%s", err, ekor(s, 40))
}

func ekor(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func kepala(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

func ujiJalankanSemua(t *testing.T) {
	errA, errB := errors.New("A gagal"), errors.New("B gagal")

	t.Run("kosong dan sukses", func(t *testing.T) {
		if err := JalankanSemua(); err != nil {
			t.Errorf("tanpa task: %v, mau nil", err)
		}
		if err := JalankanSemua(func() error { return nil }, func() error { return nil }); err != nil {
			t.Errorf("semua sukses: %v, mau nil", err)
		}
	})

	t.Run("error dan panic", func(t *testing.T) {
		err := JalankanSemua(
			func() error { return nil },
			func() error { return errA },
			func() error { panic("rusak") },
			func() error { panic(fmt.Errorf("w: %w", errSentinel)) },
		)
		multi, ok := err.(interface{ Unwrap() []error })
		if !ok {
			t.Fatalf("hasil harus dari errors.Join, dapat %#v", err)
		}
		anak := multi.Unwrap()
		if len(anak) != 3 {
			t.Fatalf("jumlah error = %d, mau 3", len(anak))
		}
		if anak[0] != errA {
			t.Errorf("error[0] = %v, mau errA", anak[0])
		}
		pe, ok := anak[1].(*PanicError)
		if !ok || pe.Value != "rusak" || len(pe.Stack) == 0 {
			t.Errorf("error[1] = %#v, mau *PanicError{Value:\"rusak\", Stack terisi}", anak[1])
		}
		if _, ok := anak[2].(*PanicError); !ok || !errors.Is(err, errSentinel) {
			t.Errorf("error[2] = %#v, mau *PanicError yang membungkus errSentinel", anak[2])
		}
	})

	t.Run("urutan index, bukan urutan selesai", func(t *testing.T) {
		err := JalankanSemua(
			func() error { time.Sleep(50 * time.Millisecond); return errA },
			func() error { return errB },
		)
		multi, ok := err.(interface{ Unwrap() []error })
		if !ok || len(multi.Unwrap()) != 2 || multi.Unwrap()[0] != errA || multi.Unwrap()[1] != errB {
			t.Errorf("hasil = %v, mau Join(errA, errB) sesuai urutan index", err)
		}
	})

	t.Run("benar-benar bersamaan", func(t *testing.T) {
		a, b := make(chan struct{}), make(chan struct{})
		tunggu := func(kirim, terima chan struct{}) func() error {
			return func() error {
				close(kirim)
				select {
				case <-terima:
					return nil
				case <-time.After(2 * time.Second):
					return errors.New("task tidak berjalan bersamaan")
				}
			}
		}
		if err := JalankanSemua(tunggu(a, b), tunggu(b, a)); err != nil {
			t.Errorf("%v", err)
		}
	})
}

func TestSoal05CaraSelesai(t *testing.T) {
	defer jaga(t)
	errX := errors.New("x")
	cases := []struct {
		nama  string
		f     func()
		want  Selesai
		cekV  func(any) bool
		deskV string
	}{
		{"normal", func() {}, SelesaiNormal, func(v any) bool { return v == nil }, "nil"},
		{"panic string", func() { panic("aduh") }, SelesaiPanik, func(v any) bool { return v == "aduh" }, `"aduh"`},
		{"panic error", func() { panic(errX) }, SelesaiPanik, func(v any) bool { return v == errX }, "errX"},
		{"panic(nil)", func() { panic(nil) }, SelesaiPanik, func(v any) bool {
			_, ok := v.(*runtime.PanicNilError)
			return ok
		}, "*runtime.PanicNilError"},
		{"Goexit", func() { runtime.Goexit() }, SelesaiGoexit, func(v any) bool { return v == nil }, "nil"},
		{"Goexit dari fungsi dalam", func() { func() { defer func() {}(); runtime.Goexit() }() }, SelesaiGoexit,
			func(v any) bool { return v == nil }, "nil"},
	}
	for _, c := range cases {
		var got Selesai
		var v any
		var panikDiPemanggil any
		deferJalan := false
		f := func() {
			defer func() { deferJalan = true }()
			c.f()
		}
		denganBatasWaktu(t, 2*time.Second, "CaraSelesai ("+c.nama+"); apakah f dijalankan di goroutine terpisah?", func() {
			defer func() { panikDiPemanggil = recover() }()
			got, v = CaraSelesai(f)
		})
		if panikDiPemanggil != nil {
			t.Errorf("%s: CaraSelesai panic: %v", c.nama, panikDiPemanggil)
			continue
		}
		if got != c.want || !c.cekV(v) {
			t.Errorf("%s: CaraSelesai = (%v, %#v), mau (%v, %s)", c.nama, got, v, c.want, c.deskV)
		}
		if got != 0 && !deferJalan {
			t.Errorf("%s: defer milik f tidak berjalan", c.nama)
		}
	}
}
