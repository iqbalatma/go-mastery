package synctestlab

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// gelembung menjalankan f di dalam bubble synctest. Jika bubble panic
// (mis. "deadlock: main bubble goroutine has exited but blocked goroutines
// remain" karena goroutine bocor), panic diubah menjadi kegagalan test biasa
// supaya test lain tetap berjalan.
func gelembung(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("bubble synctest panic: %v\n(goroutine bocor atau deadlock? pastikan semua goroutine selesai)", r)
		}
	}()
	synctest.Test(t, f)
}

func TestPemanasan01TungguHasil(t *testing.T) {
	t.Run("nilai datang sebelum timeout", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ch := make(chan int, 1) // buffer: pengirim tidak bocor walau tidak ada penerima
			go func() {
				time.Sleep(3 * time.Second)
				ch <- 42
			}()
			mulai := time.Now()
			v, err := TungguHasil(t.Context(), ch, 5*time.Second)
			if v != 42 || err != nil {
				t.Errorf("TungguHasil = %d, %v; mau 42, nil", v, err)
			}
			if d := time.Since(mulai); d != 3*time.Second {
				t.Errorf("kembali setelah %v, mau tepat 3s", d)
			}
		})
	})
	t.Run("timeout", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ch := make(chan int)
			mulai := time.Now()
			v, err := TungguHasil(t.Context(), ch, 5*time.Second)
			if !errors.Is(err, ErrTimeout) || v != 0 {
				t.Errorf("TungguHasil = %d, %v; mau 0, ErrTimeout", v, err)
			}
			if d := time.Since(mulai); d != 5*time.Second {
				t.Errorf("timeout setelah %v, mau tepat 5s", d)
			}
		})
	})
	t.Run("channel ditutup", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ch := make(chan int)
			close(ch)
			if _, err := TungguHasil(t.Context(), ch, time.Second); !errors.Is(err, ErrTutup) {
				t.Errorf("err = %v, mau ErrTutup", err)
			}
		})
	})
	t.Run("ctx dibatalkan", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			ch := make(chan int)
			mulai := time.Now()
			if _, err := TungguHasil(ctx, ch, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err = %v, mau context.DeadlineExceeded", err)
			}
			if d := time.Since(mulai); d != 2*time.Second {
				t.Errorf("kembali setelah %v, mau tepat 2s", d)
			}
		})
	})
}

func TestPemanasan02Heartbeat(t *testing.T) {
	gelembung(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		mulai := time.Now()
		var mu sync.Mutex
		var detak []time.Duration
		selesai := make(chan struct{})
		go func() {
			defer close(selesai)
			Heartbeat(ctx, 10*time.Second, func(w time.Time) {
				mu.Lock()
				detak = append(detak, w.Sub(mulai))
				mu.Unlock()
			})
		}()
		time.Sleep(35 * time.Second)
		synctest.Wait()
		mu.Lock()
		got := slices.Clone(detak)
		mu.Unlock()
		want := []time.Duration{10 * time.Second, 20 * time.Second, 30 * time.Second}
		if !slices.Equal(got, want) {
			t.Errorf("setelah 35s, detak pada %v; mau %v", got, want)
		}
		cancel()
		synctest.Wait()
		select {
		case <-selesai:
		default:
			t.Fatal("Heartbeat tidak kembali setelah ctx dibatalkan")
		}
		time.Sleep(time.Minute)
		mu.Lock()
		if len(detak) != 3 {
			t.Errorf("masih ada detak setelah ctx dibatalkan: %v", detak)
		}
		mu.Unlock()
	})
}

func TestSoal01Retry(t *testing.T) {
	t.Run("backoff eksponensial", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			mulai := time.Now()
			var kapan []time.Duration
			errSementara := errors.New("sementara")
			err := Retry(t.Context(), 5, time.Second, func() error {
				kapan = append(kapan, time.Since(mulai))
				if len(kapan) < 4 {
					return errSementara
				}
				return nil
			})
			if err != nil {
				t.Errorf("Retry = %v, mau nil (sukses di percobaan ke-4)", err)
			}
			want := []time.Duration{0, time.Second, 3 * time.Second, 7 * time.Second}
			if !slices.Equal(kapan, want) {
				t.Errorf("percobaan pada %v, mau %v (jeda 1s, 2s, 4s)", kapan, want)
			}
		})
	})
	t.Run("semua gagal", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			mulai := time.Now()
			n := 0
			errAkhir := errors.New("tetap gagal")
			err := Retry(t.Context(), 3, 100*time.Millisecond, func() error { n++; return errAkhir })
			if !errors.Is(err, errAkhir) || n != 3 {
				t.Errorf("Retry = %v setelah %d percobaan; mau membungkus %v setelah 3", err, n, errAkhir)
			}
			if d := time.Since(mulai); d != 300*time.Millisecond {
				t.Errorf("total %v, mau 300ms (100+200, tanpa menunggu setelah percobaan terakhir)", d)
			}
		})
	})
	t.Run("ctx dibatalkan saat menunggu", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
			defer cancel()
			mulai := time.Now()
			n := 0
			err := Retry(ctx, 10, time.Second, func() error { n++; return errors.New("x") })
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err = %v, mau DeadlineExceeded", err)
			}
			if d := time.Since(mulai); d != 1500*time.Millisecond || n != 2 {
				t.Errorf("kembali setelah %v dan %d percobaan; mau 1.5s dan 2", d, n)
			}
		})
	})
	t.Run("maks nol", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			n := 0
			Retry(t.Context(), 0, time.Second, func() error { n++; return nil })
			if n != 1 {
				t.Errorf("maks=0: f dipanggil %d kali, mau 1", n)
			}
		})
	})
}

func TestSoal02Cache(t *testing.T) {
	t.Run("TTL", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			c := NewCache(time.Minute)
			c.Set("a", "1")
			time.Sleep(59 * time.Second)
			if v, ok := c.Get("a"); !ok || v != "1" {
				t.Errorf("Get(a) setelah 59s = %q, %v; mau 1, true", v, ok)
			}
			c.Set("b", "2")
			time.Sleep(time.Second)
			if _, ok := c.Get("a"); ok {
				t.Error("Get(a) tepat 60s setelah Set harus kedaluwarsa")
			}
			if v, ok := c.Get("b"); !ok || v != "2" {
				t.Errorf("Get(b) = %q, %v", v, ok)
			}
			c.Set("a", "baru")
			time.Sleep(30 * time.Second)
			if v, ok := c.Get("a"); !ok || v != "baru" {
				t.Errorf("Set ulang harus memperbarui TTL: Get(a) = %q, %v", v, ok)
			}
			if _, ok := c.Get("tidak-ada"); ok {
				t.Error("Get key yang tidak ada harus false")
			}
		})
	})
	t.Run("Bersihkan", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			c := NewCache(10 * time.Second)
			selesai := make(chan struct{})
			go func() { defer close(selesai); c.Bersihkan(ctx, 5*time.Second) }()
			c.Set("a", "1")
			time.Sleep(3 * time.Second)
			c.Set("b", "2")
			if c.Len() != 2 {
				t.Fatalf("Len = %d, mau 2", c.Len())
			}
			time.Sleep(7 * time.Second) // t=10s: pembersih jalan di t=5 dan t=10
			synctest.Wait()
			if c.Len() != 1 {
				t.Errorf("t=10s: Len = %d, mau 1 (a kedaluwarsa di t=10)", c.Len())
			}
			time.Sleep(5 * time.Second) // t=15s: b kedaluwarsa di t=13
			synctest.Wait()
			if c.Len() != 0 {
				t.Errorf("t=15s: Len = %d, mau 0", c.Len())
			}
			cancel()
			synctest.Wait()
			select {
			case <-selesai:
			default:
				t.Error("Bersihkan tidak kembali setelah ctx dibatalkan")
			}
		})
	})
	t.Run("concurrent", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			c := NewCache(time.Second)
			var wg sync.WaitGroup
			for i := range 20 {
				wg.Go(func() {
					k := fmt.Sprint(i % 5)
					c.Set(k, k)
					c.Get(k)
					c.Len()
				})
			}
			wg.Wait()
			if c.Len() != 5 {
				t.Errorf("Len = %d, mau 5", c.Len())
			}
		})
	})
}

func TestSoal03Debouncer(t *testing.T) {
	t.Run("sekali setelah tenang", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			mulai := time.Now()
			var mu sync.Mutex
			var kapan []time.Duration
			db := NewDebouncer(100*time.Millisecond, func() {
				mu.Lock()
				kapan = append(kapan, time.Since(mulai))
				mu.Unlock()
			})
			db.Trigger()
			time.Sleep(50 * time.Millisecond)
			db.Trigger()
			time.Sleep(40 * time.Millisecond)
			db.Trigger()
			time.Sleep(time.Second)
			synctest.Wait()
			mu.Lock()
			if !slices.Equal(kapan, []time.Duration{190 * time.Millisecond}) {
				t.Errorf("f dipanggil pada %v, mau [190ms]", kapan)
			}
			mu.Unlock()

			db.Trigger() // ledakan kedua, t=1090ms
			time.Sleep(time.Second)
			synctest.Wait()
			mu.Lock()
			if !slices.Equal(kapan, []time.Duration{190 * time.Millisecond, 1190 * time.Millisecond}) {
				t.Errorf("setelah ledakan kedua, f dipanggil pada %v", kapan)
			}
			mu.Unlock()
		})
	})
	t.Run("Stop", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			var mu sync.Mutex
			n := 0
			db := NewDebouncer(time.Second, func() { mu.Lock(); n++; mu.Unlock() })
			db.Trigger()
			time.Sleep(500 * time.Millisecond)
			db.Stop()
			time.Sleep(time.Minute)
			synctest.Wait()
			mu.Lock()
			if n != 0 {
				t.Errorf("f dipanggil %d kali setelah Stop, mau 0", n)
			}
			mu.Unlock()
			db.Stop() // Stop dua kali tidak boleh panic
		})
	})
	t.Run("Trigger bersamaan", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			var mu sync.Mutex
			n := 0
			db := NewDebouncer(time.Second, func() { mu.Lock(); n++; mu.Unlock() })
			var wg sync.WaitGroup
			for range 10 {
				wg.Go(db.Trigger)
			}
			wg.Wait()
			time.Sleep(2 * time.Second)
			synctest.Wait()
			mu.Lock()
			if n != 1 {
				t.Errorf("10 Trigger bersamaan → f dipanggil %d kali, mau 1", n)
			}
			mu.Unlock()
		})
	})
}

type flushRekam struct {
	kapan time.Duration
	isi   []int
}

func TestSoal04Batcher(t *testing.T) {
	jalankan := func(t *testing.T, maks int, tunggu time.Duration, skenario func(b *Batcher)) []flushRekam {
		var mu sync.Mutex
		var rek []flushRekam
		mulai := time.Now()
		b := NewBatcher(maks, tunggu, func(xs []int) {
			mu.Lock()
			rek = append(rek, flushRekam{time.Since(mulai), slices.Clone(xs)})
			mu.Unlock()
		})
		skenario(b)
		b.Tutup()
		mu.Lock()
		defer mu.Unlock()
		return rek
	}
	cocok := func(t *testing.T, got, want []flushRekam) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("flush:\n dapat %v\n  mau %v", got, want)
		}
	}

	t.Run("penuh", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			got := jalankan(t, 3, time.Hour, func(b *Batcher) {
				for i := 1; i <= 7; i++ {
					b.Tambah(i)
				}
			})
			cocok(t, got, []flushRekam{{0, []int{1, 2, 3}}, {0, []int{4, 5, 6}}, {0, []int{7}}})
		})
	})
	t.Run("waktu tunggu dari item pertama", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			got := jalankan(t, 100, time.Second, func(b *Batcher) {
				b.Tambah(1)
				time.Sleep(600 * time.Millisecond)
				b.Tambah(2)
				time.Sleep(600 * time.Millisecond) // t=1.2s: batch [1 2] sudah di-flush di t=1s
				b.Tambah(3)
				time.Sleep(5 * time.Second) // batch [3] di-flush di t=2.2s
			})
			cocok(t, got, []flushRekam{
				{time.Second, []int{1, 2}},
				{2200 * time.Millisecond, []int{3}},
			})
		})
	})
	t.Run("tutup mem-flush sisa", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			got := jalankan(t, 10, time.Minute, func(b *Batcher) {
				b.Tambah(1)
				b.Tambah(2)
				time.Sleep(time.Second)
			})
			cocok(t, got, []flushRekam{{time.Second, []int{1, 2}}})
		})
	})
	t.Run("tanpa item", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			got := jalankan(t, 10, time.Second, func(b *Batcher) { time.Sleep(10 * time.Second) })
			cocok(t, got, nil)
		})
	})
}
