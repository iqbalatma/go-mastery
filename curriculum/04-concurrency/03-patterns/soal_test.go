package patternlab

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// kumpulkan membaca ch sampai ditutup, dengan batas waktu nyata.
func kumpulkan(t *testing.T, ch <-chan int, batas time.Duration) ([]int, bool) {
	t.Helper()
	var out []int
	timeout := time.After(batas)
	for {
		select {
		case v, ok := <-ch:
			if !ok {
				return out, true
			}
			out = append(out, v)
			if len(out) > 10_000 {
				t.Errorf("terlalu banyak nilai (> 10.000); channel tidak pernah berhenti?")
				return out, false
			}
		case <-timeout:
			t.Errorf("channel tidak ditutup dalam %v (sejauh ini %d nilai)", batas, len(out))
			return out, false
		}
	}
}

func tungguGoroutine(t *testing.T, base int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > base {
		if time.Now().After(deadline) {
			t.Errorf("goroutine bocor: sebelum %d, sesudah %d", base, runtime.NumGoroutine())
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// kirimSemua membuat channel yang mengirim vals lalu ditutup (atau berhenti saat batal ditutup).
func kirimSemua(batal <-chan struct{}, vals ...int) <-chan int {
	ch := make(chan int)
	go func() {
		defer close(ch)
		for _, v := range vals {
			select {
			case ch <- v:
			case <-batal:
				return
			}
		}
	}()
	return ch
}

func TestPemanasan01Hitung(t *testing.T) {
	got, _ := kumpulkan(t, Hitung(5), 500*time.Millisecond)
	if !reflect.DeepEqual(got, []int{0, 1, 2, 3, 4}) {
		t.Errorf("Hitung(5) = %v, mau [0 1 2 3 4]", got)
	}
	for _, n := range []int{0, -3} {
		if got, ok := kumpulkan(t, Hitung(n), 500*time.Millisecond); ok && len(got) != 0 {
			t.Errorf("Hitung(%d) = %v, mau langsung ditutup", n, got)
		}
	}
}

func TestPemanasan02Kuadratkan(t *testing.T) {
	batal := make(chan struct{})
	defer close(batal)
	got, _ := kumpulkan(t, Kuadratkan(kirimSemua(batal, 1, -2, 3, 0, 10)), 500*time.Millisecond)
	if !reflect.DeepEqual(got, []int{1, 4, 9, 0, 100}) {
		t.Errorf("Kuadratkan(1,-2,3,0,10) = %v, mau [1 4 9 0 100]", got)
	}
	got, _ = kumpulkan(t, Kuadratkan(kirimSemua(batal)), 500*time.Millisecond)
	if len(got) != 0 {
		t.Errorf("Kuadratkan(input kosong) = %v", got)
	}
}

func TestSoal01PipelineBatal(t *testing.T) {
	base := runtime.NumGoroutine()
	t.Run("ambil 5 lalu batal", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		out := Kali(ctx, Angka(ctx, 1), 10)
		var got []int
		timeout := time.After(2 * time.Second)
		for len(got) < 5 {
			select {
			case v, ok := <-out:
				if !ok {
					t.Fatalf("output ditutup terlalu cepat setelah %v", got)
				}
				got = append(got, v)
			case <-timeout:
				t.Fatalf("tidak ada nilai dari pipeline (sejauh ini %v)", got)
			}
		}
		if !reflect.DeepEqual(got, []int{10, 20, 30, 40, 50}) {
			t.Errorf("5 nilai pertama = %v, mau [10 20 30 40 50]", got)
		}
		cancel()
		// Setelah batal, output harus ditutup (boleh masih keluar beberapa nilai).
		kumpulkan(t, out, time.Second)
	})
	t.Run("in ditutup", func(t *testing.T) {
		batal := make(chan struct{})
		defer close(batal)
		got, _ := kumpulkan(t, Kali(context.Background(), kirimSemua(batal, 1, 2, 3), -2), 500*time.Millisecond)
		if !reflect.DeepEqual(got, []int{-2, -4, -6}) {
			t.Errorf("Kali([1 2 3], -2) = %v, mau [-2 -4 -6]", got)
		}
	})
	t.Run("batal tanpa pembaca", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		Kali(ctx, Angka(ctx, 0), 2) // tidak ada yang membaca output sama sekali
		time.Sleep(10 * time.Millisecond)
		cancel() // semua goroutine harus tetap bisa berhenti
	})
	tungguGoroutine(t, base)
}

func TestSoal02GabungSemua(t *testing.T) {
	base := runtime.NumGoroutine()
	t.Run("tiga input", func(t *testing.T) {
		batal := make(chan struct{})
		defer close(batal)
		out := GabungSemua(context.Background(),
			kirimSemua(batal, 1, 2, 3),
			kirimSemua(batal, 10, 20),
			kirimSemua(batal, 100, 200, 300, 400),
		)
		got, _ := kumpulkan(t, out, time.Second)
		slices.Sort(got)
		if want := []int{1, 2, 3, 10, 20, 100, 200, 300, 400}; !reflect.DeepEqual(got, want) {
			t.Errorf("GabungSemua = %v (diurutkan), mau %v", got, want)
		}
	})
	t.Run("tanpa input", func(t *testing.T) {
		if got, ok := kumpulkan(t, GabungSemua(context.Background()), 500*time.Millisecond); ok && len(got) != 0 {
			t.Errorf("GabungSemua() = %v, mau langsung ditutup", got)
		}
	})
	t.Run("batal walau input tidak pernah ditutup", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		macet := make(chan int) // tidak pernah dikirimi, tidak pernah ditutup
		batal := make(chan struct{})
		defer close(batal)
		out := GabungSemua(ctx, macet, kirimSemua(batal, 7))
		time.AfterFunc(20*time.Millisecond, cancel)
		got, _ := kumpulkan(t, out, time.Second)
		if len(got) > 1 || (len(got) == 1 && got[0] != 7) {
			t.Errorf("dapat %v, mau paling banyak [7]", got)
		}
	})
	tungguGoroutine(t, base)
}

func TestSoal03ProsesBerbatas(t *testing.T) {
	items := make([]string, 20)
	for i := range items {
		items[i] = fmt.Sprintf("item-%02d", i)
	}
	cases := []struct {
		n          int
		wantPuncak int32
		wantDurasi time.Duration
	}{
		{4, 4, 50 * time.Millisecond},    // 20 item / 4 × 10ms
		{1, 1, 200 * time.Millisecond},   // berurutan
		{0, 1, 200 * time.Millisecond},   // n <= 0 → 1
		{100, 20, 10 * time.Millisecond}, // n > len(items)
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("n=%d", c.n), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				defer time.Sleep(time.Second) // beri waktu f yang belum selesai bila tidak ditunggu
				var aktif, puncak atomic.Int32
				f := func(s string) string {
					cur := aktif.Add(1)
					for {
						p := puncak.Load()
						if cur <= p || puncak.CompareAndSwap(p, cur) {
							break
						}
					}
					time.Sleep(10 * time.Millisecond)
					aktif.Add(-1)
					return strings.ToUpper(s)
				}
				start := time.Now()
				got := ProsesBerbatas(items, c.n, f)
				el := time.Since(start)
				if len(got) != len(items) {
					t.Fatalf("len hasil = %d, mau %d", len(got), len(items))
				}
				for i := range items {
					if got[i] != strings.ToUpper(items[i]) {
						t.Fatalf("hasil[%d] = %q, mau %q (urutan harus sama dengan input)", i, got[i], strings.ToUpper(items[i]))
					}
				}
				if p := puncak.Load(); p != c.wantPuncak {
					t.Errorf("puncak pemanggilan bersamaan = %d, mau %d", p, c.wantPuncak)
				}
				if el != c.wantDurasi {
					t.Errorf("durasi (jam synctest) = %v, mau %v", el, c.wantDurasi)
				}
			})
		})
	}
	if got := ProsesBerbatas(nil, 3, strings.ToUpper); len(got) != 0 {
		t.Errorf("ProsesBerbatas(nil) = %v, mau kosong", got)
	}
}

func TestSoal04Semaphore(t *testing.T) {
	t.Run("TryAcquire", func(t *testing.T) {
		s := NewSemaphore(2)
		if !s.TryAcquire() || !s.TryAcquire() {
			t.Fatal("dua TryAcquire pertama harus berhasil (n=2)")
		}
		if s.TryAcquire() {
			t.Fatal("TryAcquire ketiga harus gagal: semua izin terpakai")
		}
		s.Release()
		if !s.TryAcquire() {
			t.Fatal("setelah Release, TryAcquire harus berhasil lagi")
		}
		z := NewSemaphore(0)
		if !z.TryAcquire() || z.TryAcquire() {
			t.Error("NewSemaphore(0) harus berperilaku seperti n=1")
		}
	})
	t.Run("Acquire menunggu dan menghormati ctx", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			defer time.Sleep(time.Second)
			s := NewSemaphore(1)
			if err := s.Acquire(context.Background()); err != nil {
				t.Fatalf("Acquire pertama: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			start := time.Now()
			err := s.Acquire(ctx)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Acquire saat penuh dengan timeout 50ms: err = %v, mau DeadlineExceeded", err)
			}
			if el := time.Since(start); el != 50*time.Millisecond {
				t.Errorf("Acquire return setelah %v, mau 50ms", el)
			}
			go func() {
				time.Sleep(30 * time.Millisecond)
				s.Release()
			}()
			start = time.Now()
			if err := s.Acquire(context.Background()); err != nil {
				t.Errorf("Acquire setelah Release: %v", err)
			}
			if el := time.Since(start); el != 30*time.Millisecond {
				t.Errorf("Acquire mendapat izin setelah %v, mau 30ms (saat Release)", el)
			}
			if s.TryAcquire() {
				t.Error("Acquire yang gagal karena ctx tidak boleh 'menyimpan' izin")
			}
		})
	})
	t.Run("banyak goroutine", func(t *testing.T) {
		s := NewSemaphore(3)
		var aktif, puncak, selesai atomic.Int32
		done := make(chan struct{})
		for range 50 {
			go func() {
				defer func() {
					if selesai.Add(1) == 50 {
						close(done)
					}
				}()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if s.Acquire(ctx) != nil {
					return
				}
				cur := aktif.Add(1)
				for {
					p := puncak.Load()
					if cur <= p || puncak.CompareAndSwap(p, cur) {
						break
					}
				}
				time.Sleep(time.Millisecond)
				aktif.Add(-1)
				s.Release()
			}()
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("timeout")
		}
		if p := puncak.Load(); p < 1 || p > 3 {
			t.Errorf("puncak pemegang izin = %d, mau 1..3", p)
		}
	})
}

var errGagal = errors.New("gagal")

func TestSoal05AmbilHarga(t *testing.T) {
	ids := make([]int, 12)
	for i := range ids {
		ids[i] = i + 1
	}
	t.Run("sukses", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			defer time.Sleep(time.Second)
			var aktif, puncak atomic.Int32
			fetch := func(ctx context.Context, id int) (int, error) {
				cur := aktif.Add(1)
				defer aktif.Add(-1)
				for {
					p := puncak.Load()
					if cur <= p || puncak.CompareAndSwap(p, cur) {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
				return id * 100, nil
			}
			start := time.Now()
			got, err := AmbilHarga(context.Background(), ids, 3, fetch)
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			want := make([]int, len(ids))
			for i, id := range ids {
				want[i] = id * 100
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("hasil = %v, mau %v", got, want)
			}
			if p := puncak.Load(); p != 3 {
				t.Errorf("puncak fetch bersamaan = %d, mau 3", p)
			}
			if el := time.Since(start); el != 40*time.Millisecond {
				t.Errorf("durasi = %v, mau 40ms (12 id / 3 × 10ms)", el)
			}
		})
	})
	t.Run("error pertama membatalkan sisanya", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			defer time.Sleep(time.Second)
			var panggilan, hidup atomic.Int32
			fetch := func(ctx context.Context, id int) (int, error) {
				n := panggilan.Add(1)
				if ctx.Err() != nil {
					return 0, ctx.Err()
				}
				hidup.Add(1)
				d := 10 * time.Millisecond
				if n == 3 {
					d = 5 * time.Millisecond // panggilan ke-3 gagal di t=15ms
				}
				select {
				case <-time.After(d):
				case <-ctx.Done():
					return 0, ctx.Err()
				}
				if n == 3 {
					return 0, fmt.Errorf("id %d: %w", id, errGagal)
				}
				return id, nil
			}
			start := time.Now()
			got, err := AmbilHarga(context.Background(), ids, 2, fetch)
			if !errors.Is(err, errGagal) {
				t.Errorf("err = %v, mau membungkus errGagal (error pertama, bukan context.Canceled)", err)
			}
			if got != nil {
				t.Errorf("hasil saat error = %v, mau nil", got)
			}
			if el := time.Since(start); el != 15*time.Millisecond {
				t.Errorf("return setelah %v, mau 15ms (segera setelah error, fetch lain dibatalkan lewat ctx)", el)
			}
			if h := hidup.Load(); h > 6 {
				t.Errorf("%d fetch dimulai dengan ctx yang masih hidup; setelah error jangan mulai fetch baru", h)
			}
		})
	})
	t.Run("ctx induk dibatalkan", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			defer time.Sleep(time.Second)
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
			defer cancel()
			fetch := func(ctx context.Context, id int) (int, error) {
				select {
				case <-time.After(10 * time.Millisecond):
					return id, nil
				case <-ctx.Done():
					return 0, ctx.Err()
				}
			}
			start := time.Now()
			got, err := AmbilHarga(ctx, ids, 2, fetch)
			if !errors.Is(err, context.DeadlineExceeded) || got != nil {
				t.Errorf("AmbilHarga dengan ctx 25ms = (%v, %v), mau (nil, DeadlineExceeded)", got, err)
			}
			if el := time.Since(start); el != 25*time.Millisecond {
				t.Errorf("return setelah %v, mau 25ms", el)
			}
		})
	})
	t.Run("kosong", func(t *testing.T) {
		got, err := AmbilHarga(context.Background(), nil, 3, func(context.Context, int) (int, error) { return 1, nil })
		if err != nil || len(got) != 0 {
			t.Errorf("AmbilHarga(nil) = (%v, %v), mau ([], nil)", got, err)
		}
	})
}
