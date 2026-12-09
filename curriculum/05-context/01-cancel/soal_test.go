package cancellab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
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

func TestPemanasan01SudahBatal(t *testing.T) {
	if SudahBatal(context.Background()) {
		t.Error("Background tidak pernah batal, harus false")
	}
	ctx, cancel := context.WithCancel(context.Background())
	if SudahBatal(ctx) {
		t.Error("ctx belum dibatalkan, harus false")
	}
	cancel()
	if !SudahBatal(ctx) {
		t.Error("ctx sudah dibatalkan, harus true")
	}
	anak, cancelAnak := context.WithCancel(ctx)
	defer cancelAnak()
	if !SudahBatal(anak) {
		t.Error("anak dari ctx yang batal juga batal, harus true")
	}
	// Tidak boleh memblokir pada ctx yang belum batal.
	hidup, stop := context.WithCancel(context.Background())
	defer stop()
	dalamWaktu(t, time.Second, "SudahBatal(ctx hidup)", func() { _ = SudahBatal(hidup) })
}

func TestPemanasan02Jumlahkan(t *testing.T) {
	ch := make(chan int, 3)
	ch <- 1
	ch <- 2
	ch <- 3
	close(ch)
	total, err := Jumlahkan(context.Background(), ch)
	if total != 6 || err != nil {
		t.Errorf("Jumlahkan(1,2,3) = %d, %v; mau 6, nil", total, err)
	}

	kosong := make(chan int)
	close(kosong)
	if total, err := Jumlahkan(context.Background(), kosong); total != 0 || err != nil {
		t.Errorf("channel kosong = %d, %v; mau 0, nil", total, err)
	}

	// Channel tidak pernah ditutup; ctx dibatalkan setelah dua angka terkirim.
	ctx, cancel := context.WithCancel(context.Background())
	macet := make(chan int)
	go func() {
		macet <- 10
		macet <- 5
		cancel()
	}()
	var got int
	var gotErr error
	if !dalamWaktu(t, 2*time.Second, "Jumlahkan saat ctx batal", func() { got, gotErr = Jumlahkan(ctx, macet) }) {
		return
	}
	if got != 15 || !errors.Is(gotErr, context.Canceled) {
		t.Errorf("saat ctx batal = %d, %v; mau 15, context.Canceled", got, gotErr)
	}
}

func TestSoal01Hitung(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var ch <-chan int
	if !dalamWaktu(t, time.Second, "Hitung", func() { ch = Hitung(ctx, 7) }) {
		return
	}
	if ch == nil {
		t.Fatal("Hitung mengembalikan channel nil")
	}
	for want := 7; want < 12; want++ {
		select {
		case v, ok := <-ch:
			if !ok || v != want {
				t.Fatalf("terima %d (ok=%v), mau %d", v, ok, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("menunggu nilai %d terlalu lama", want)
		}
	}
	// Berhenti membaca, lalu batalkan. Goroutine harus berhenti dan menutup channel.
	time.Sleep(20 * time.Millisecond)
	cancel()
	deadline := time.After(2 * time.Second)
	prev := 11
	for {
		select {
		case v, ok := <-ch:
			if !ok {
				goto ditutup
			}
			if v != prev+1 {
				t.Fatalf("nilai tidak berurutan: %d setelah %d", v, prev)
			}
			prev = v
		case <-deadline:
			t.Fatal("channel tidak ditutup setelah ctx dibatalkan")
		}
	}
ditutup:

	// ctx yang sudah batal sejak awal: channel harus segera tertutup.
	mati, m := context.WithCancel(context.Background())
	m()
	ch2 := Hitung(mati, 0)
	if ch2 == nil {
		t.Fatal("Hitung mengembalikan channel nil")
	}
	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-ch2:
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("ctx sudah batal sejak awal, tapi channel tidak tertutup")
		}
	}
}

func TestSoal02NewHandler(t *testing.T) {
	t.Run("sukses", func(t *testing.T) {
		h := NewHandler(func(ctx context.Context) (string, error) { return "halo", nil })
		if h == nil {
			t.Fatal("NewHandler mengembalikan nil")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code != 200 || rec.Body.String() != "halo" {
			t.Errorf("status %d body %q; mau 200 \"halo\"", rec.Code, rec.Body.String())
		}
	})

	t.Run("pakai context request", func(t *testing.T) {
		type kunci struct{}
		var dapat any
		h := NewHandler(func(ctx context.Context) (string, error) {
			dapat = ctx.Value(kunci{})
			return "ok", nil
		})
		if h == nil {
			t.Fatal("NewHandler mengembalikan nil")
		}
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(context.WithValue(req.Context(), kunci{}, "milik-request"))
		h.ServeHTTP(httptest.NewRecorder(), req)
		if dapat != "milik-request" {
			t.Error("kerja tidak dipanggil dengan r.Context()")
		}
	})

	t.Run("error biasa jadi 500 tanpa bocor detail", func(t *testing.T) {
		h := NewHandler(func(ctx context.Context) (string, error) {
			return "", errors.New("password db: rahasia123")
		})
		if h == nil {
			t.Fatal("NewHandler mengembalikan nil")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		body := rec.Body.String()
		if rec.Code != 500 || !strings.Contains(body, "internal error") || strings.Contains(body, "rahasia") {
			t.Errorf("status %d body %q; mau 500 \"internal error\" tanpa detail", rec.Code, body)
		}
	})

	t.Run("client sudah pergi: tidak menulis apa pun", func(t *testing.T) {
		h := NewHandler(func(ctx context.Context) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		})
		if h == nil {
			t.Fatal("NewHandler mengembalikan nil")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := httptest.NewRecorder()
		dalamWaktu(t, time.Second, "ServeHTTP", func() {
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil).WithContext(ctx))
		})
		if rec.Body.Len() != 0 {
			t.Errorf("body %q; mau kosong karena client sudah pergi", rec.Body.String())
		}
	})

	t.Run("client disconnect membatalkan kerja", func(t *testing.T) {
		batal := make(chan error, 1)
		h := NewHandler(func(ctx context.Context) (string, error) {
			select {
			case <-ctx.Done():
				batal <- ctx.Err()
				return "", ctx.Err()
			case <-time.After(5 * time.Second):
				return "terlambat", nil
			}
		})
		if h == nil {
			t.Fatal("NewHandler mengembalikan nil")
		}
		srv := httptest.NewServer(h)
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
		if resp, err := srv.Client().Do(req); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		select {
		case err := <-batal:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("ctx kerja batal dengan %v; mau context.Canceled", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("client sudah memutus koneksi, tapi ctx milik kerja tidak dibatalkan")
		}
	})
}

func TestSoal03JalankanSemua(t *testing.T) {
	t.Run("semua sukses", func(t *testing.T) {
		var n atomic.Int32
		tugas := func(ctx context.Context) error { n.Add(1); return nil }
		var err error
		if !dalamWaktu(t, 2*time.Second, "JalankanSemua", func() {
			err = JalankanSemua(context.Background(), tugas, tugas, tugas)
		}) {
			return
		}
		if err != nil || n.Load() != 3 {
			t.Errorf("err=%v, tugas jalan=%d; mau nil, 3", err, n.Load())
		}
	})

	t.Run("error pertama jadi cause", func(t *testing.T) {
		errA := errors.New("tugas A gagal")
		causeB := make(chan error, 1)
		var selesai atomic.Int32
		var ctxTugas atomic.Value
		a := func(ctx context.Context) error {
			defer selesai.Add(1)
			time.Sleep(20 * time.Millisecond)
			return errA
		}
		b := func(ctx context.Context) error {
			defer selesai.Add(1)
			ctxTugas.Store(ctx)
			select {
			case <-ctx.Done():
				causeB <- context.Cause(ctx)
				return ctx.Err()
			case <-time.After(3 * time.Second):
				causeB <- nil
				return nil
			}
		}
		var err error
		if !dalamWaktu(t, 5*time.Second, "JalankanSemua", func() {
			err = JalankanSemua(context.Background(), a, b)
		}) {
			return
		}
		if err != errA {
			t.Errorf("return %v; mau error pertama %v", err, errA)
		}
		if selesai.Load() != 2 {
			t.Errorf("JalankanSemua return sebelum semua tugas selesai (%d/2)", selesai.Load())
		}
		select {
		case c := <-causeB:
			if c != errA {
				t.Errorf("tugas B melihat cause %v; mau %v", c, errA)
			}
		default:
			t.Error("tugas B tidak pernah melihat pembatalan")
		}
		if c, ok := ctxTugas.Load().(context.Context); ok && c.Err() == nil {
			t.Error("context tugas belum dibatalkan setelah return")
		}
	})

	t.Run("context dibatalkan setelah semua sukses", func(t *testing.T) {
		var ctxTugas context.Context
		dalamWaktu(t, time.Second, "JalankanSemua", func() {
			_ = JalankanSemua(context.Background(), func(ctx context.Context) error {
				ctxTugas = ctx
				return nil
			})
		})
		if ctxTugas == nil {
			t.Fatal("tugas tidak pernah dijalankan")
		}
		if ctxTugas.Err() == nil {
			t.Error("context turunan harus dibatalkan sebelum return (jangan bocor)")
		}
	})

	t.Run("parent dibatalkan", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		blok := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
		time.AfterFunc(30*time.Millisecond, cancel)
		var err error
		dalamWaktu(t, 2*time.Second, "JalankanSemua", func() { err = JalankanSemua(ctx, blok, blok) })
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v; mau context.Canceled", err)
		}
	})
}

func TestSoal04JalankanDiBelakang(t *testing.T) {
	type kunci struct{}

	t.Run("lepas dari pembatalan request", func(t *testing.T) {
		req, cancelReq := context.WithCancel(context.WithValue(context.Background(), kunci{}, "req-42"))
		laporan := make(chan string, 1)
		var ctxJob atomic.Value
		tunggu := JalankanDiBelakang(req, time.Second, func(ctx context.Context) {
			ctxJob.Store(ctx)
			time.Sleep(50 * time.Millisecond) // request sudah dibatalkan saat ini
			dl, ada := ctx.Deadline()
			sisa := time.Until(dl)
			laporan <- fmt.Sprintf("value=%v err=%v deadline=%v sisaOK=%v",
				ctx.Value(kunci{}), ctx.Err(), ada, sisa > 0 && sisa <= time.Second)
		})
		cancelReq()
		if tunggu == nil {
			t.Fatal("JalankanDiBelakang mengembalikan tunggu == nil")
		}
		if !dalamWaktu(t, 3*time.Second, "tunggu()", tunggu) {
			return
		}
		select {
		case got := <-laporan:
			want := "value=req-42 err=<nil> deadline=true sisaOK=true"
			if got != want {
				t.Errorf("job melihat %q\n                   mau %q", got, want)
			}
		default:
			t.Fatal("tunggu() return sebelum job selesai (atau job tidak dijalankan)")
		}
		if c, ok := ctxJob.Load().(context.Context); ok && c.Err() == nil {
			t.Error("context job harus dibatalkan setelah job selesai (panggil cancel)")
		}
	})

	t.Run("batas waktu sendiri", func(t *testing.T) {
		hasil := make(chan error, 1)
		mulai := time.Now()
		tunggu := JalankanDiBelakang(context.Background(), 50*time.Millisecond, func(ctx context.Context) {
			select {
			case <-ctx.Done():
				hasil <- ctx.Err()
			case <-time.After(3 * time.Second):
				hasil <- nil
			}
		})
		if tunggu == nil {
			t.Fatal("JalankanDiBelakang mengembalikan tunggu == nil")
		}
		if !dalamWaktu(t, 4*time.Second, "tunggu()", tunggu) {
			return
		}
		select {
		case err := <-hasil:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("job selesai dengan %v; mau context.DeadlineExceeded", err)
			}
			if el := time.Since(mulai); el > time.Second {
				t.Errorf("timeout 50ms baru terasa setelah %v", el)
			}
		default:
			t.Fatal("job tidak dijalankan")
		}
	})
}

func TestSoal05Tercepat(t *testing.T) {
	t.Run("yang cepat menang, yang lambat dibatalkan dan ditunggu", func(t *testing.T) {
		var selesai atomic.Int32
		lambat := func(ctx context.Context) (string, error) {
			defer selesai.Add(1)
			select {
			case <-ctx.Done():
				time.Sleep(20 * time.Millisecond) // simulasi cleanup
				return "", ctx.Err()
			case <-time.After(3 * time.Second):
				return "lambat", nil
			}
		}
		cepat := func(ctx context.Context) (string, error) {
			defer selesai.Add(1)
			time.Sleep(10 * time.Millisecond)
			return "cepat", nil
		}
		var got string
		var err error
		mulai := time.Now()
		if !dalamWaktu(t, 5*time.Second, "Tercepat", func() {
			got, err = Tercepat(context.Background(), lambat, cepat, lambat)
		}) {
			return
		}
		if got != "cepat" || err != nil {
			t.Errorf("Tercepat = %q, %v; mau \"cepat\", nil", got, err)
		}
		if el := time.Since(mulai); el > time.Second {
			t.Errorf("butuh %v: sumber lambat tidak dibatalkan", el)
		}
		if n := selesai.Load(); n != 3 {
			t.Errorf("Tercepat return saat baru %d/3 sumber selesai (goroutine bocor)", n)
		}
	})

	t.Run("semua gagal", func(t *testing.T) {
		errA, errB := errors.New("replica A mati"), errors.New("replica B mati")
		var err error
		dalamWaktu(t, 2*time.Second, "Tercepat", func() {
			_, err = Tercepat(context.Background(),
				func(context.Context) (string, error) { return "", errA },
				func(context.Context) (string, error) { return "", errB },
			)
		})
		if !errors.Is(err, errA) || !errors.Is(err, errB) {
			t.Errorf("err = %v; mau gabungan errA dan errB", err)
		}
	})

	t.Run("parent dibatalkan", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(30*time.Millisecond, cancel)
		blok := func(ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() }
		var err error
		dalamWaktu(t, 2*time.Second, "Tercepat", func() { _, err = Tercepat(ctx, blok, blok) })
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v; mau context.Canceled", err)
		}
	})

	t.Run("tanpa sumber", func(t *testing.T) {
		if _, err := Tercepat(context.Background()); !errors.Is(err, ErrTanpaSumber) {
			t.Errorf("err = %v; mau ErrTanpaSumber", err)
		}
	})
}
