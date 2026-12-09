package errgrouplab

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var errBoom = errors.New("boom")

// dalamWaktu menjalankan fn dan menggagalkan test jika fn tidak selesai dalam d.
// Panic di dalam fn diubah menjadi kegagalan test, bukan crash.
func dalamWaktu(t *testing.T, d time.Duration, nama string, fn func()) bool {
	t.Helper()
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn()
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Errorf("%s panic: %v", nama, p)
			return false
		}
		return true
	case <-time.After(d):
		t.Errorf("%s tidak selesai dalam %v (deadlock atau goroutine tidak dibatalkan?)", nama, d)
		return false
	}
}

// barrier: setiap pemanggil menunggu sampai n pemanggil tiba, atau gagal setelah batas waktu.
// Dipakai untuk membuktikan pekerjaan benar-benar berjalan BERSAMAAN.
type barrier struct {
	n       int32
	tiba    atomic.Int32
	lengkap chan struct{}
}

func newBarrier(n int) *barrier { return &barrier{n: int32(n), lengkap: make(chan struct{})} }

func (b *barrier) tunggu(d time.Duration) error {
	if b.tiba.Add(1) == b.n {
		close(b.lengkap)
	}
	select {
	case <-b.lengkap:
		return nil
	case <-time.After(d):
		return errors.New("tidak berjalan bersamaan")
	}
}

func TestPemanasan01JalankanSemua(t *testing.T) {
	t.Run("menunggu semua dan mengembalikan error", func(t *testing.T) {
		var selesai atomic.Int32
		lambat := func() error {
			time.Sleep(50 * time.Millisecond)
			selesai.Add(1)
			return nil
		}
		gagal := func() error { selesai.Add(1); return errBoom }
		var err error
		dalamWaktu(t, 3*time.Second, "JalankanSemua", func() {
			err = JalankanSemua([]func() error{lambat, gagal, lambat})
		})
		if !errors.Is(err, errBoom) {
			t.Errorf("err = %v, mau %v", err, errBoom)
		}
		if n := selesai.Load(); n != 3 {
			t.Errorf("saat JalankanSemua kembali, baru %d dari 3 task selesai; harus menunggu semua", n)
		}
	})

	t.Run("bersamaan", func(t *testing.T) {
		b := newBarrier(3)
		task := func() error { return b.tunggu(2 * time.Second) }
		var err error
		dalamWaktu(t, 5*time.Second, "JalankanSemua", func() {
			err = JalankanSemua([]func() error{task, task, task})
		})
		if err != nil {
			t.Errorf("err = %v; task harus berjalan bersamaan, bukan satu per satu", err)
		}
		if b.tiba.Load() != 3 {
			t.Errorf("hanya %d task yang dijalankan", b.tiba.Load())
		}
	})

	t.Run("kosong", func(t *testing.T) {
		if err := JalankanSemua(nil); err != nil {
			t.Errorf("JalankanSemua(nil) = %v", err)
		}
	})
}

func TestPemanasan02KuadratParalel(t *testing.T) {
	cases := []struct{ in, want []int }{
		{[]int{1, 2, 3}, []int{1, 4, 9}},
		{[]int{-4, 0, 5, 10}, []int{16, 0, 25, 100}},
		{[]int{7}, []int{49}},
	}
	for _, c := range cases {
		var got []int
		dalamWaktu(t, 3*time.Second, "KuadratParalel", func() { got = KuadratParalel(c.in) })
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("KuadratParalel(%v) = %v, mau %v", c.in, got, c.want)
		}
	}
	in := make([]int, 1000)
	for i := range in {
		in[i] = i
	}
	var got []int
	dalamWaktu(t, 5*time.Second, "KuadratParalel", func() { got = KuadratParalel(in) })
	if len(got) != 1000 {
		t.Fatalf("len = %d, mau 1000", len(got))
	}
	for i, v := range got {
		if v != i*i {
			t.Fatalf("hasil[%d] = %d, mau %d", i, v, i*i)
		}
	}
	if got := KuadratParalel(nil); len(got) != 0 {
		t.Errorf("KuadratParalel(nil) = %v, mau len 0", got)
	}
}

func TestSoal01AmbilSemua(t *testing.T) {
	t.Run("urutan sesuai input", func(t *testing.T) {
		ids := []int{3, 1, 2, 5, 4}
		fetch := func(ctx context.Context, id int) (string, error) {
			time.Sleep(time.Duration(6-id) * 5 * time.Millisecond) // id kecil selesai belakangan
			return fmt.Sprintf("user-%d", id), nil
		}
		var got []string
		var err error
		dalamWaktu(t, 3*time.Second, "AmbilSemua", func() {
			got, err = AmbilSemua(context.Background(), ids, fetch)
		})
		want := []string{"user-3", "user-1", "user-2", "user-5", "user-4"}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("AmbilSemua = %v, %v; mau %v, nil", got, err, want)
		}
	})

	t.Run("bersamaan", func(t *testing.T) {
		b := newBarrier(4)
		fetch := func(ctx context.Context, id int) (string, error) {
			if err := b.tunggu(2 * time.Second); err != nil {
				return "", err
			}
			return "ok", nil
		}
		var err error
		dalamWaktu(t, 5*time.Second, "AmbilSemua", func() {
			_, err = AmbilSemua(context.Background(), []int{1, 2, 3, 4}, fetch)
		})
		if err != nil || b.tiba.Load() != 4 {
			t.Errorf("fetch harus dipanggil bersamaan untuk semua id (err = %v, dipanggil %d)", err, b.tiba.Load())
		}
	})

	t.Run("error membatalkan yang lain", func(t *testing.T) {
		var dibatalkan, selesai atomic.Int32
		fetch := func(ctx context.Context, id int) (string, error) {
			defer selesai.Add(1)
			if id == 3 {
				time.Sleep(20 * time.Millisecond)
				return "", errBoom
			}
			select {
			case <-ctx.Done():
				dibatalkan.Add(1)
				return "", ctx.Err()
			case <-time.After(3 * time.Second):
				return "terlambat", nil
			}
		}
		var got []string
		var err error
		start := time.Now()
		ok := dalamWaktu(t, 5*time.Second, "AmbilSemua", func() {
			got, err = AmbilSemua(context.Background(), []int{1, 2, 3, 4, 5}, fetch)
		})
		if !ok {
			return
		}
		if !errors.Is(err, errBoom) {
			t.Errorf("err = %v, mau %v (error pertama, bukan context.Canceled)", err, errBoom)
		}
		if got != nil {
			t.Errorf("hasil = %v, mau nil saat error", got)
		}
		if el := time.Since(start); el > time.Second {
			t.Errorf("butuh %v; fetch lain harus dibatalkan lewat ctx", el)
		}
		if d := dibatalkan.Load(); d != 4 {
			t.Errorf("%d fetch melihat ctx dibatalkan, mau 4", d)
		}
		if s := selesai.Load(); s != 5 {
			t.Errorf("saat kembali baru %d dari 5 fetch selesai; tunggu semua goroutine", s)
		}
	})

	t.Run("kosong", func(t *testing.T) {
		got, err := AmbilSemua(context.Background(), nil, func(context.Context, int) (string, error) { return "", errBoom })
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("AmbilSemua(nil) = %#v, %v; mau slice kosong non-nil, nil", got, err)
		}
	})
}

func TestSoal02ProsesTerbatas(t *testing.T) {
	t.Run("batas dihormati dan tercapai", func(t *testing.T) {
		var aktif, puncak, total atomic.Int32
		fn := func(ctx context.Context, item int) error {
			n := aktif.Add(1)
			for {
				p := puncak.Load()
				if n <= p || puncak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			total.Add(int32(item))
			aktif.Add(-1)
			return nil
		}
		items := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
		var err error
		dalamWaktu(t, 5*time.Second, "ProsesTerbatas", func() {
			err = ProsesTerbatas(context.Background(), items, 3, fn)
		})
		if err != nil {
			t.Errorf("err = %v", err)
		}
		if total.Load() != 78 {
			t.Errorf("jumlah item yang diproses = %d, mau 78 (semua item)", total.Load())
		}
		if p := puncak.Load(); p != 3 {
			t.Errorf("puncak goroutine aktif = %d, mau tepat 3", p)
		}
	})

	t.Run("berhenti setelah error", func(t *testing.T) {
		var diproses []int
		var mu sync.Mutex
		fn := func(ctx context.Context, item int) error {
			mu.Lock()
			diproses = append(diproses, item)
			mu.Unlock()
			if item == 3 {
				return errBoom
			}
			return nil
		}
		var err error
		dalamWaktu(t, 3*time.Second, "ProsesTerbatas", func() {
			err = ProsesTerbatas(context.Background(), []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 1, fn)
		})
		if !errors.Is(err, errBoom) {
			t.Errorf("err = %v, mau %v", err, errBoom)
		}
		mu.Lock()
		defer mu.Unlock()
		if !reflect.DeepEqual(diproses, []int{1, 2, 3}) {
			t.Errorf("item yang diproses = %v, mau [1 2 3] (berhenti setelah error)", diproses)
		}
	})

	t.Run("ctx fn dibatalkan saat error", func(t *testing.T) {
		var dibatalkan atomic.Int32
		fn := func(ctx context.Context, item int) error {
			if item == 0 {
				time.Sleep(20 * time.Millisecond)
				return errBoom
			}
			select {
			case <-ctx.Done():
				dibatalkan.Add(1)
				return ctx.Err()
			case <-time.After(3 * time.Second):
				return nil
			}
		}
		var err error
		dalamWaktu(t, 5*time.Second, "ProsesTerbatas", func() {
			err = ProsesTerbatas(context.Background(), []int{0, 1, 2}, 3, fn)
		})
		if !errors.Is(err, errBoom) || dibatalkan.Load() != 2 {
			t.Errorf("err = %v, dibatalkan = %d; mau %v dan 2", err, dibatalkan.Load(), errBoom)
		}
	})

	t.Run("limit 0 berarti tanpa batas", func(t *testing.T) {
		b := newBarrier(5)
		fn := func(ctx context.Context, item int) error { return b.tunggu(2 * time.Second) }
		var err error
		dalamWaktu(t, 5*time.Second, "ProsesTerbatas(limit 0)", func() {
			err = ProsesTerbatas(context.Background(), []int{1, 2, 3, 4, 5}, 0, fn)
		})
		if err != nil || b.tiba.Load() != 5 {
			t.Errorf("limit 0: err = %v, dipanggil %d; mau nil dan 5 (semua bersamaan)", err, b.tiba.Load())
		}
	})
}

func TestSoal03Penampung(t *testing.T) {
	var p *Penampung
	if !dalamWaktu(t, 2*time.Second, "NewPenampung", func() { p = NewPenampung(2) }) || p == nil {
		t.Fatal("NewPenampung gagal")
	}
	lepas := make(chan struct{})
	var jalan atomic.Int32
	blokir := func() error { jalan.Add(1); <-lepas; return nil }

	var k1, k2, k3 bool
	if !dalamWaktu(t, 2*time.Second, "Kirim", func() {
		k1 = p.Kirim(blokir)
		k2 = p.Kirim(blokir)
		k3 = p.Kirim(func() error { jalan.Add(100); return nil })
	}) {
		close(lepas)
		return
	}
	if !k1 || !k2 {
		t.Errorf("dua Kirim pertama = %v, %v; mau true, true", k1, k2)
	}
	if k3 {
		t.Error("Kirim ketiga saat kapasitas penuh harus false")
	}
	close(lepas)

	// Setelah slot kosong, Kirim harus diterima lagi.
	diterima := false
	batas := time.Now().Add(2 * time.Second)
	for time.Now().Before(batas) {
		if p.Kirim(func() error { return errBoom }) {
			diterima = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !diterima {
		t.Error("setelah task selesai, Kirim harus diterima lagi")
	}
	var err error
	dalamWaktu(t, 2*time.Second, "Tunggu", func() { err = p.Tunggu() })
	if !errors.Is(err, errBoom) {
		t.Errorf("Tunggu = %v, mau %v", err, errBoom)
	}
	if j := jalan.Load(); j != 2 {
		t.Errorf("task yang berjalan = %d, mau 2 (task yang ditolak tidak boleh jalan)", j)
	}
}

func TestSoal04Loader(t *testing.T) {
	var panggil atomic.Int32
	lepas := make(chan struct{})
	gagalSekali := true
	var muGagal sync.Mutex
	load := func(key string) (string, error) {
		panggil.Add(1)
		if key == "x" {
			muGagal.Lock()
			defer muGagal.Unlock()
			if gagalSekali {
				gagalSekali = false
				return "", errBoom
			}
			return "x-pulih", nil
		}
		if key == "a" {
			<-lepas
		}
		return "nilai-" + key, nil
	}
	l := NewLoader(load)

	t.Run("stampede: satu load untuk banyak Get", func(t *testing.T) {
		const n = 30
		hasil := make([]string, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { recover() }()
				hasil[i], _ = l.Get("a")
			}()
		}
		// tunggu sampai load pertama sedang berjalan, beri waktu Get lain menumpuk
		batas := time.Now().Add(time.Second)
		for panggil.Load() == 0 && time.Now().Before(batas) {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		close(lepas)
		ok := dalamWaktu(t, 3*time.Second, "Get bersamaan", wg.Wait)
		if !ok {
			return
		}
		if c := panggil.Load(); c != 1 {
			t.Errorf("load dipanggil %d kali untuk key yang sama, mau 1", c)
		}
		for i, h := range hasil {
			if h != "nilai-a" {
				t.Fatalf("Get ke-%d = %q, mau %q", i, h, "nilai-a")
			}
		}
	})

	t.Run("cache hit", func(t *testing.T) {
		before := panggil.Load()
		v, err := l.Get("a")
		if v != "nilai-a" || err != nil || panggil.Load() != before {
			t.Errorf("Get kedua = %q, %v, load dipanggil lagi = %v; mau dari cache", v, err, panggil.Load() != before)
		}
		v, err = l.Get("b")
		if v != "nilai-b" || err != nil || panggil.Load() != before+1 {
			t.Errorf("Get(b) = %q, %v; key berbeda harus memanggil load", v, err)
		}
	})

	t.Run("error tidak di-cache", func(t *testing.T) {
		if _, err := l.Get("x"); !errors.Is(err, errBoom) {
			t.Errorf("Get(x) pertama err = %v, mau %v", err, errBoom)
		}
		if v, err := l.Get("x"); v != "x-pulih" || err != nil {
			t.Errorf("Get(x) kedua = %q, %v; error tidak boleh di-cache", v, err)
		}
	})

	t.Run("aman bersamaan", func(t *testing.T) {
		var salah atomic.Int32
		var wg sync.WaitGroup
		for i := range 50 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { recover() }()
				key := fmt.Sprint("k", i%5)
				if v, _ := l.Get(key); v != "nilai-"+key {
					salah.Add(1)
				}
			}()
		}
		if dalamWaktu(t, 3*time.Second, "Get banyak key", wg.Wait) && salah.Load() != 0 {
			t.Errorf("%d dari 50 Get mengembalikan nilai salah", salah.Load())
		}
	})
}

func TestSoal05CariPertama(t *testing.T) {
	var selesai atomic.Int32
	tunda := func(d time.Duration, v string, err error) func(ctx context.Context) (string, error) {
		return func(ctx context.Context) (string, error) {
			defer selesai.Add(1)
			select {
			case <-time.After(d):
				return v, err
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	}

	t.Run("yang tercepat menang, sisanya dibatalkan", func(t *testing.T) {
		selesai.Store(0)
		src := []func(context.Context) (string, error){
			tunda(3*time.Second, "lambat", nil),
			tunda(20*time.Millisecond, "cepat", nil),
			tunda(3*time.Second, "lambat2", nil),
		}
		var v string
		var err error
		start := time.Now()
		if !dalamWaktu(t, 5*time.Second, "CariPertama", func() { v, err = CariPertama(context.Background(), src) }) {
			return
		}
		if v != "cepat" || err != nil {
			t.Errorf("CariPertama = %q, %v; mau %q, nil", v, err, "cepat")
		}
		if el := time.Since(start); el > time.Second {
			t.Errorf("butuh %v; sumber lambat harus dibatalkan", el)
		}
		if s := selesai.Load(); s != 3 {
			t.Errorf("saat kembali, %d dari 3 sumber selesai; tunggu semua goroutine", s)
		}
	})

	t.Run("kegagalan tidak membatalkan yang lain", func(t *testing.T) {
		src := []func(context.Context) (string, error){
			tunda(0, "", errBoom),
			tunda(40*time.Millisecond, "cadangan", nil),
		}
		var v string
		var err error
		dalamWaktu(t, 3*time.Second, "CariPertama", func() { v, err = CariPertama(context.Background(), src) })
		if v != "cadangan" || err != nil {
			t.Errorf("CariPertama = %q, %v; mau %q, nil", v, err, "cadangan")
		}
	})

	t.Run("semua gagal", func(t *testing.T) {
		e1, e2 := errors.New("dns"), errors.New("timeout")
		src := []func(context.Context) (string, error){
			tunda(10*time.Millisecond, "", e1),
			tunda(0, "", e2),
		}
		var err error
		dalamWaktu(t, 3*time.Second, "CariPertama", func() { _, err = CariPertama(context.Background(), src) })
		if !errors.Is(err, e1) || !errors.Is(err, e2) {
			t.Errorf("err = %v; mau gabungan dns dan timeout", err)
		} else if err.Error() != "dns\ntimeout" {
			t.Errorf("err = %q; urutan harus sesuai index sumber", err.Error())
		}
	})

	t.Run("kosong", func(t *testing.T) {
		if _, err := CariPertama(context.Background(), nil); err == nil {
			t.Error("CariPertama(nil) harus mengembalikan error")
		}
	})
}
