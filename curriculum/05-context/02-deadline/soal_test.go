package deadlinelab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// dalamWaktu menjalankan f di goroutine terpisah dan gagal jika f tidak selesai
// dalam d. Panic di dalam f diubah menjadi kegagalan test.
func dalamWaktu(t *testing.T, d time.Duration, nama string, f func()) bool {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		f()
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Errorf("%s panic: %v", nama, p)
			return false
		}
		return true
	case <-time.After(d):
		t.Errorf("%s tidak selesai dalam %v (macet?)", nama, d)
		return false
	}
}

func TestPemanasan01SisaWaktu(t *testing.T) {
	if d, ok := SisaWaktu(context.Background()); d != 0 || ok {
		t.Errorf("Background: (%v, %v); mau (0, false)", d, ok)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	d, ok := SisaWaktu(ctx)
	if !ok || d <= 59*time.Minute || d > time.Hour {
		t.Errorf("timeout 1 jam: (%v, %v); mau sekitar (1h, true)", d, ok)
	}
	lewat, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Minute))
	defer cancel2()
	if d, ok := SisaWaktu(lewat); d != 0 || !ok {
		t.Errorf("deadline sudah lewat: (%v, %v); mau (0, true)", d, ok)
	}
}

func TestPemanasan02PanggilDenganTimeout(t *testing.T) {
	t.Run("fn mendapat deadline", func(t *testing.T) {
		var sisa time.Duration
		var ada bool
		var ctxFn context.Context
		err := PanggilDenganTimeout(context.Background(), time.Minute, func(ctx context.Context) error {
			ctxFn = ctx
			dl, ok := ctx.Deadline()
			sisa, ada = time.Until(dl), ok
			return errors.New("dari fn")
		})
		if ctxFn == nil {
			t.Fatal("fn tidak pernah dipanggil")
		}
		if err == nil || err.Error() != "dari fn" {
			t.Errorf("err = %v; mau error dari fn diteruskan apa adanya", err)
		}
		if !ada || sisa <= 0 || sisa > time.Minute {
			t.Errorf("fn melihat deadline=%v sisa=%v; mau deadline sekitar 1 menit", ada, sisa)
		}
		if ctxFn.Err() == nil {
			t.Error("context turunan belum dibatalkan setelah return (lupa cancel?)")
		}
	})

	t.Run("timeout benar-benar terjadi", func(t *testing.T) {
		var err error
		mulai := time.Now()
		if !dalamWaktu(t, 2*time.Second, "PanggilDenganTimeout", func() {
			err = PanggilDenganTimeout(context.Background(), 30*time.Millisecond, func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Second):
					return nil
				}
			})
		}) {
			return
		}
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(mulai) > 500*time.Millisecond {
			t.Errorf("err = %v setelah %v; mau DeadlineExceeded sekitar 30ms", err, time.Since(mulai))
		}
	})

	t.Run("deadline induk yang lebih pendek menang", func(t *testing.T) {
		induk, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		var sisa time.Duration
		_ = PanggilDenganTimeout(induk, time.Hour, func(ctx context.Context) error {
			dl, _ := ctx.Deadline()
			sisa = time.Until(dl)
			return nil
		})
		if sisa <= 0 || sisa > 50*time.Millisecond {
			t.Errorf("fn melihat sisa %v; mau <= 50ms (deadline induk)", sisa)
		}
	})
}

func TestSoal01Tidur(t *testing.T) {
	// testing/synctest memakai jam palsu: durasi di bawah ini terukur persis,
	// dan test selesai seketika walaupun "tidur" berjam-jam.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		mulai := time.Now()
		if err := Tidur(ctx, 3*time.Second); err != nil || time.Since(mulai) != 3*time.Second {
			t.Errorf("Tidur(3s) = %v setelah %v; mau nil setelah tepat 3s", err, time.Since(mulai))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		mulai := time.Now()
		err := Tidur(ctx, time.Hour)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(mulai) != time.Second {
			t.Errorf("Tidur(1h) dengan timeout 1s = %v setelah %v; mau DeadlineExceeded setelah tepat 1s", err, time.Since(mulai))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(2*time.Second, cancel)
		mulai := time.Now()
		err := Tidur(ctx, time.Hour)
		if !errors.Is(err, context.Canceled) || time.Since(mulai) != 2*time.Second {
			t.Errorf("dibatalkan setelah 2s: %v setelah %v; mau Canceled setelah tepat 2s", err, time.Since(mulai))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		mulai := time.Now()
		if err := Tidur(ctx, 0); err != nil || time.Since(mulai) != 0 {
			t.Errorf("Tidur(0) = %v setelah %v; mau nil seketika", err, time.Since(mulai))
		}
		cancel()
		if err := Tidur(ctx, -time.Second); !errors.Is(err, context.Canceled) {
			t.Errorf("Tidur(-1s) pada ctx batal = %v; mau Canceled", err)
		}
	})
}

type errTimeout struct{}

func (errTimeout) Error() string   { return "i/o timeout palsu" }
func (errTimeout) Timeout() bool   { return true }
func (errTimeout) Temporary() bool { return true }

type errBukanTimeout struct{}

func (errBukanTimeout) Error() string { return "koneksi ditolak" }
func (errBukanTimeout) Timeout() bool { return false }

func TestSoal02Klasifikasi(t *testing.T) {
	cases := []struct {
		nama string
		err  error
		mau  string
	}{
		{"nil", nil, "ok"},
		{"DeadlineExceeded", context.DeadlineExceeded, "timeout"},
		{"Canceled", context.Canceled, "dibatalkan"},
		{"dibungkus fmt.Errorf", fmt.Errorf("query user: %w", context.DeadlineExceeded), "timeout"},
		{"dibungkus dua kali", fmt.Errorf("handler: %w", fmt.Errorf("repo: %w", context.Canceled)), "dibatalkan"},
		{"url.Error dari http.Client", &url.Error{Op: "Get", URL: "http://x", Err: context.DeadlineExceeded}, "timeout"},
		{"net.Error Timeout()", fmt.Errorf("dial: %w", errTimeout{}), "timeout"},
		{"os.ErrDeadlineExceeded", os.ErrDeadlineExceeded, "timeout"},
		{"Timeout() false", errBukanTimeout{}, "error"},
		{"error biasa", errors.New("duplicate key"), "error"},
		{"errors.Join", errors.Join(errors.New("a"), context.Canceled), "dibatalkan"},
	}
	for _, c := range cases {
		if got := Klasifikasi(c.err); got != c.mau {
			t.Errorf("%s: Klasifikasi(%v) = %q; mau %q", c.nama, c.err, got, c.mau)
		}
	}
}

func TestSoal03BudgetHop(t *testing.T) {
	t.Run("deadline dikurangi cadangan", func(t *testing.T) {
		induk, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		dInduk, _ := induk.Deadline()
		ctx, c, err := BudgetHop(induk, 200*time.Millisecond)
		if err != nil || ctx == nil || c == nil {
			t.Fatalf("BudgetHop = (%v, cancel nil? %v, %v); mau ctx, cancel, nil", ctx, c == nil, err)
		}
		defer c()
		d, ok := ctx.Deadline()
		if !ok || !d.Equal(dInduk.Add(-200*time.Millisecond)) {
			t.Errorf("deadline anak %v; mau tepat deadline induk - 200ms (%v)", d, dInduk.Add(-200*time.Millisecond))
		}
		c()
		if ctx.Err() == nil || induk.Err() != nil {
			t.Error("cancel anak harus membatalkan anak saja, bukan induk")
		}
	})

	t.Run("budget tidak cukup", func(t *testing.T) {
		induk, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		ctx, c, err := BudgetHop(induk, 200*time.Millisecond)
		if !errors.Is(err, ErrBudgetHabis) || ctx != nil || c != nil {
			t.Errorf("BudgetHop = (%v, cancel nil? %v, %v); mau (nil, nil, ErrBudgetHabis)", ctx, c == nil, err)
		}
	})

	t.Run("tanpa deadline", func(t *testing.T) {
		induk, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx, c, err := BudgetHop(induk, time.Second)
		if err != nil || ctx == nil || c == nil {
			t.Fatalf("BudgetHop = (%v, cancel nil? %v, %v); mau ctx, cancel, nil", ctx, c == nil, err)
		}
		if _, ok := ctx.Deadline(); ok {
			t.Error("induk tanpa deadline: anak juga tidak boleh punya deadline")
		}
		cancel()
		if ctx.Err() == nil {
			t.Error("anak harus ikut batal saat induk batal")
		}
		c()
	})
}

func serverUji(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/cepat", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	mux.HandleFunc("/lambat", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			io.WriteString(w, "terlambat")
		}
	})
	mux.HandleFunc("/rusak", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "sedang maintenance", http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/bertahap", func(w http.ResponseWriter, r *http.Request) {
		// Header langsung dikirim, body menyusul pelan-pelan.
		for i := range 4 {
			fmt.Fprintf(w, "bagian%d;", i)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(40 * time.Millisecond):
			}
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestSoal04Ambil(t *testing.T) {
	srv := serverUji(t)
	cl := srv.Client()

	t.Run("sukses", func(t *testing.T) {
		b, err := Ambil(context.Background(), cl, srv.URL+"/cepat", time.Second)
		if err != nil || string(b) != "ok" {
			t.Errorf("Ambil(/cepat) = %q, %v; mau \"ok\", nil", b, err)
		}
	})

	t.Run("body dibaca sampai habis sebelum cancel", func(t *testing.T) {
		b, err := Ambil(context.Background(), cl, srv.URL+"/bertahap", 2*time.Second)
		if err != nil || string(b) != "bagian0;bagian1;bagian2;bagian3;" {
			t.Errorf("Ambil(/bertahap) = %q, %v; mau seluruh body", b, err)
		}
	})

	t.Run("status bukan 2xx", func(t *testing.T) {
		_, err := Ambil(context.Background(), cl, srv.URL+"/rusak", time.Second)
		if !errors.Is(err, ErrStatus) {
			t.Errorf("Ambil(/rusak) err = %v; mau membungkus ErrStatus", err)
		}
	})

	t.Run("timeout sendiri", func(t *testing.T) {
		var err error
		mulai := time.Now()
		if !dalamWaktu(t, 2*time.Second, "Ambil(/lambat)", func() {
			_, err = Ambil(context.Background(), cl, srv.URL+"/lambat", 50*time.Millisecond)
		}) {
			return
		}
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(mulai) > time.Second {
			t.Errorf("err = %v setelah %v; mau DeadlineExceeded sekitar 50ms", err, time.Since(mulai))
		}
	})

	t.Run("timeout saat membaca body", func(t *testing.T) {
		var err error
		dalamWaktu(t, 2*time.Second, "Ambil(/bertahap)", func() {
			_, err = Ambil(context.Background(), cl, srv.URL+"/bertahap", 60*time.Millisecond)
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v; batas waktu harus berlaku juga untuk membaca body", err)
		}
	})

	t.Run("deadline induk lebih pendek", func(t *testing.T) {
		induk, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		var err error
		dalamWaktu(t, 2*time.Second, "Ambil(/lambat)", func() {
			_, err = Ambil(induk, cl, srv.URL+"/lambat", time.Hour)
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v; mau DeadlineExceeded dari induk", err)
		}
	})
}

func TestSoal05Cancellable(t *testing.T) {
	t.Run("fn selesai duluan", func(t *testing.T) {
		v, err := Cancellable(context.Background(), func() (int, error) { return 42, nil })
		if v != 42 || err != nil {
			t.Errorf("= %v, %v; mau 42, nil", v, err)
		}
		_, err = Cancellable(context.Background(), func() (string, error) { return "", errors.New("gagal") })
		if err == nil || err.Error() != "gagal" {
			t.Errorf("err = %v; mau error dari fn", err)
		}
	})

	t.Run("ctx selesai duluan, goroutine tidak bocor", func(t *testing.T) {
		awal := runtime.NumGoroutine()
		lepas := make(chan struct{})
		dipanggil := make(chan struct{}, 1)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		var v string
		var err error
		mulai := time.Now()
		if !dalamWaktu(t, 2*time.Second, "Cancellable", func() {
			v, err = Cancellable(ctx, func() (string, error) {
				dipanggil <- struct{}{}
				<-lepas // fungsi blocking yang tidak mengenal context
				return "terlambat", nil
			})
		}) {
			close(lepas)
			return
		}
		select {
		case <-dipanggil:
		default:
			t.Fatal("fn tidak pernah dipanggil")
		}
		if v != "" || !errors.Is(err, context.DeadlineExceeded) || time.Since(mulai) > time.Second {
			t.Errorf("= %q, %v setelah %v; mau \"\", DeadlineExceeded sekitar 30ms", v, err, time.Since(mulai))
		}
		close(lepas) // fn akhirnya selesai; goroutine-nya harus bisa keluar
		batas := time.Now().Add(2 * time.Second)
		for runtime.NumGoroutine() > awal {
			if time.Now().After(batas) {
				t.Fatalf("goroutine bocor: %d goroutine, awalnya %d (macet saat mengirim hasil?)", runtime.NumGoroutine(), awal)
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
}

func TestSoal06BacaDenganContext(t *testing.T) {
	t.Run("baca normal", func(t *testing.T) {
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		go b.Write([]byte("halo"))
		buf := make([]byte, 16)
		var n int
		var err error
		if !dalamWaktu(t, 2*time.Second, "BacaDenganContext", func() { n, err = BacaDenganContext(context.Background(), a, buf) }) {
			return
		}
		if err != nil || string(buf[:n]) != "halo" {
			t.Errorf("= %q, %v; mau \"halo\", nil", buf[:n], err)
		}
	})

	t.Run("dibatalkan lalu koneksi masih bisa dipakai", func(t *testing.T) {
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(30*time.Millisecond, cancel)
		buf := make([]byte, 16)
		var err error
		mulai := time.Now()
		if !dalamWaktu(t, 2*time.Second, "BacaDenganContext", func() { _, err = BacaDenganContext(ctx, a, buf) }) {
			return
		}
		if !errors.Is(err, context.Canceled) || time.Since(mulai) > time.Second {
			t.Fatalf("err = %v setelah %v; mau context.Canceled sekitar 30ms", err, time.Since(mulai))
		}
		// Koneksi yang sama harus bisa dibaca lagi dengan ctx baru.
		go func() {
			time.Sleep(20 * time.Millisecond)
			b.Write([]byte("lagi"))
		}()
		var n int
		if !dalamWaktu(t, 2*time.Second, "BacaDenganContext kedua", func() { n, err = BacaDenganContext(context.Background(), a, buf) }) {
			return
		}
		if err != nil || string(buf[:n]) != "lagi" {
			t.Errorf("baca kedua = %q, %v; mau \"lagi\", nil (read deadline belum di-reset?)", buf[:n], err)
		}
	})

	t.Run("ctx sudah batal sejak awal", func(t *testing.T) {
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		ctx, cancel := context.WithTimeout(context.Background(), -time.Second)
		defer cancel()
		var err error
		if !dalamWaktu(t, 2*time.Second, "BacaDenganContext", func() { _, err = BacaDenganContext(ctx, a, make([]byte, 4)) }) {
			return
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v; mau context.DeadlineExceeded", err)
		}
		if strings.Contains(fmt.Sprint(err), "i/o timeout") {
			t.Error("kembalikan ctx.Err(), bukan error deadline dari koneksi")
		}
	})
}
