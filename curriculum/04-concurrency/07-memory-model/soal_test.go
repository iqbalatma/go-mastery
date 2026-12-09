package memmodellab

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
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
		t.Errorf("%s tidak selesai dalam %v", nama, d)
		return false
	}
}

func TestPemanasan01Tugas(t *testing.T) {
	lepas := make(chan struct{})
	defer func() {
		select {
		case <-lepas:
		default:
			close(lepas)
		}
	}()
	var data []int
	var tg *Tugas
	if !dalamWaktu(t, 2*time.Second, "MulaiTugas", func() {
		tg = MulaiTugas(func() {
			<-lepas
			data = []int{1, 2, 3}
		})
	}) {
		t.Fatal("MulaiTugas tidak boleh menunggu f selesai (jalankan f di goroutine baru)")
	}
	if tg.Selesai() {
		t.Error("Selesai() = true padahal f masih berjalan")
	}
	close(lepas)

	var wg sync.WaitGroup
	for range 3 { // Tunggu dari beberapa goroutine sekaligus
		wg.Add(1)
		go func() { defer wg.Done(); tg.Tunggu() }()
	}
	if !dalamWaktu(t, 2*time.Second, "Tunggu", func() { tg.Tunggu(); wg.Wait() }) {
		return
	}
	if !tg.Selesai() {
		t.Error("Selesai() = false setelah Tunggu kembali")
	}
	if len(data) != 3 || data[2] != 3 {
		t.Errorf("setelah Tunggu, data = %v; tulisan f harus terlihat", data)
	}
}

func TestPemanasan02Bendera(t *testing.T) {
	var b Bendera
	if b.Naik() {
		t.Fatal("zero value Bendera harus turun")
	}
	var data struct {
		nama  string
		angka []int
	}
	go func() {
		data.nama = "siap"
		data.angka = []int{4, 2}
		b.Naikkan()
	}()
	batas := time.Now().Add(2 * time.Second)
	for !b.Naik() {
		if time.Now().After(batas) {
			t.Fatal("Naik() tidak pernah true setelah Naikkan()")
		}
		runtime.Gosched()
	}
	if data.nama != "siap" || len(data.angka) != 2 {
		t.Errorf("setelah Naik() == true, data = %+v; tulisan sebelum Naikkan harus terlihat", data)
	}
}

func TestSoal01Lazy(t *testing.T) {
	type Config struct {
		DSN  string
		Pool int
		Tags []string
	}
	var l Lazy[*Config]
	var panggil atomic.Int32
	init := func() *Config {
		panggil.Add(1)
		time.Sleep(10 * time.Millisecond)
		return &Config{DSN: "postgres://db", Pool: 10, Tags: []string{"a", "b"}}
	}

	const n = 50
	hasil := make([]*Config, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := l.Get(init)
			if c != nil {
				_ = c.DSN + fmt.Sprint(c.Pool, len(c.Tags)) // baca field
			}
			hasil[i] = c
		}()
	}
	if !dalamWaktu(t, 3*time.Second, "Get bersamaan", wg.Wait) {
		return
	}
	if p := panggil.Load(); p != 1 {
		t.Errorf("init dipanggil %d kali, mau 1", p)
	}
	for i, c := range hasil {
		if c == nil || c.DSN != "postgres://db" || c.Pool != 10 || len(c.Tags) != 2 {
			t.Fatalf("Get ke-%d = %+v; mau Config terinisialisasi penuh", i, c)
		}
		if c != hasil[0] {
			t.Fatalf("Get ke-%d mengembalikan pointer berbeda", i)
		}
	}

	var li Lazy[int]
	if v := li.Get(func() int { return 7 }); v != 7 {
		t.Errorf("Lazy[int] Get pertama = %d, mau 7", v)
	}
	if v := li.Get(func() int { return 8 }); v != 7 {
		t.Errorf("Lazy[int] Get kedua = %d, mau 7 (init tidak boleh dijalankan lagi)", v)
	}
}

func TestSoal02Konfig(t *testing.T) {
	var k Konfig
	if v, ok := k.Ambil("a"); ok || v != "" {
		t.Errorf("Konfig kosong: Ambil = %q, %v", v, ok)
	}
	if s := k.Snapshot(); len(s) != 0 {
		t.Errorf("Konfig kosong: Snapshot = %v", s)
	}

	m := map[string]string{"a": "1", "b": "2"}
	k.Simpan(m)
	m["a"] = "DIUBAH"
	if v, ok := k.Ambil("a"); !ok || v != "1" {
		t.Errorf("Ambil(a) = %q, %v; mau \"1\", true (Simpan harus menyalin input)", v, ok)
	}
	if s := k.Snapshot(); len(s) != 2 || s["b"] != "2" {
		t.Errorf("Snapshot = %v", s)
	}

	// Satu penulis, banyak pembaca. Setiap konfigurasi punya "versi" dan "salinan"
	// yang selalu sama; snapshot yang konsisten tidak boleh mencampur keduanya.
	var tidakKonsisten, mundur atomic.Int32
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			terakhir := -1
			for {
				select {
				case <-stop:
					return
				default:
				}
				s := k.Snapshot()
				v, s2 := s["versi"], s["salinan"]
				if v != s2 {
					tidakKonsisten.Add(1)
				}
				for range s { // iterasi penuh: memicu race jika map diubah di tempat
				}
				if v != "" {
					var n int
					fmt.Sscan(v, &n)
					if n < terakhir {
						mundur.Add(1)
					}
					terakhir = n
				}
				k.Ambil("versi")
			}
		}()
	}
	ok := dalamWaktu(t, 5*time.Second, "Simpan berulang", func() {
		for i := range 300 {
			v := fmt.Sprint(i)
			k.Simpan(map[string]string{"versi": v, "salinan": v, "x": "y"})
		}
	})
	close(stop)
	dalamWaktu(t, 2*time.Second, "pembaca berhenti", wg.Wait)
	if !ok {
		return
	}
	if n := tidakKonsisten.Load(); n != 0 {
		t.Errorf("%d snapshot tidak konsisten (versi != salinan)", n)
	}
	if n := mundur.Load(); n != 0 {
		t.Errorf("%d kali pembaca melihat versi mundur", n)
	}
	if v, _ := k.Ambil("versi"); v != "299" {
		t.Errorf("versi akhir = %q, mau \"299\"", v)
	}
}

func TestSoal03Maks(t *testing.T) {
	m := NewMaks()
	if m == nil {
		t.Fatal("NewMaks mengembalikan nil")
	}
	if v := m.Nilai(); v != math.MinInt64 {
		t.Errorf("Nilai awal = %d, mau math.MinInt64", v)
	}
	for _, x := range []int64{5, -3, 12, 7} {
		m.Amati(x)
	}
	if v := m.Nilai(); v != 12 {
		t.Errorf("Nilai = %d, mau 12", v)
	}
	neg := NewMaks()
	neg.Amati(-10)
	neg.Amati(-20)
	if v := neg.Nilai(); v != -10 {
		t.Errorf("Nilai (semua negatif) = %d, mau -10", v)
	}

	c := NewMaks()
	stop := make(chan struct{})
	var turun atomic.Int32
	pembaca := make(chan struct{})
	go func() {
		defer close(pembaca)
		var lalu int64 = math.MinInt64
		for {
			select {
			case <-stop:
				return
			default:
			}
			v := c.Nilai()
			if v < lalu {
				turun.Add(1)
			}
			lalu = v
		}
	}()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 20000 {
				// nilai naik-turun supaya ada banyak persaingan
				x := int64((i*7919+g*104729)%100000) - 50000
				c.Amati(x)
			}
		}()
	}
	ok := dalamWaktu(t, 10*time.Second, "Amati bersamaan", wg.Wait)
	close(stop)
	<-pembaca
	if !ok {
		return
	}
	var want int64 = math.MinInt64
	for g := range 8 {
		for i := range 20000 {
			want = max(want, int64((i*7919+g*104729)%100000)-50000)
		}
	}
	if v := c.Nilai(); v != want {
		t.Errorf("Nilai = %d, mau %d", v, want)
	}
	if n := turun.Load(); n != 0 {
		t.Errorf("Nilai sempat turun %d kali (Load lalu Store tanpa CompareAndSwap?)", n)
	}
}

func TestSoal04Future(t *testing.T) {
	type Hasil struct {
		Nama string
		Item []int
	}
	lepas := make(chan struct{})
	var dijalankan atomic.Int32
	var f *Future[*Hasil]
	if !dalamWaktu(t, 2*time.Second, "NewFuture", func() {
		f = NewFuture(func() (*Hasil, error) {
			dijalankan.Add(1)
			<-lepas
			return &Hasil{Nama: "laporan", Item: []int{1, 2, 3}}, nil
		})
	}) {
		close(lepas)
		t.Fatal("NewFuture tidak boleh menunggu f selesai")
	}
	select {
	case <-f.Done():
		t.Error("Done() sudah tertutup padahal f belum selesai")
	default:
	}
	close(lepas)
	select {
	case <-f.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("Done() tidak tertutup setelah f selesai")
	}

	var wg sync.WaitGroup
	var salah atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := f.Get()
			if err != nil || h == nil || h.Nama != "laporan" || len(h.Item) != 3 {
				salah.Add(1)
			}
		}()
	}
	if dalamWaktu(t, 2*time.Second, "Get bersamaan", wg.Wait) && salah.Load() != 0 {
		t.Errorf("%d dari 20 Get mengembalikan hasil salah", salah.Load())
	}
	if d := dijalankan.Load(); d != 1 {
		t.Errorf("f dijalankan %d kali, mau 1", d)
	}
	if h, err := f.Tunggu(context.Background()); err != nil || h == nil || h.Nama != "laporan" {
		t.Errorf("Tunggu setelah selesai = %+v, %v", h, err)
	}

	t.Run("error", func(t *testing.T) {
		fe := NewFuture(func() (int, error) { return 0, errBoom })
		var err error
		dalamWaktu(t, 2*time.Second, "Get", func() { _, err = fe.Get() })
		if !errors.Is(err, errBoom) {
			t.Errorf("Get err = %v, mau %v", err, errBoom)
		}
	})

	t.Run("Tunggu dengan ctx", func(t *testing.T) {
		tahan := make(chan struct{})
		defer close(tahan)
		fl := NewFuture(func() (int, error) { <-tahan; return 1, nil })
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		var err error
		var v int
		start := time.Now()
		dalamWaktu(t, 2*time.Second, "Tunggu", func() { v, err = fl.Tunggu(ctx) })
		if !errors.Is(err, context.DeadlineExceeded) || v != 0 {
			t.Errorf("Tunggu = %d, %v; mau 0, context.DeadlineExceeded", v, err)
		}
		if el := time.Since(start); el > time.Second {
			t.Errorf("Tunggu butuh %v; harus berhenti saat ctx selesai", el)
		}
	})
}

func TestSoal05Antrean(t *testing.T) {
	t.Run("FIFO dan kapasitas", func(t *testing.T) {
		q := NewAntrean(3)
		if q == nil {
			t.Fatal("NewAntrean mengembalikan nil")
		}
		if _, ok := q.Keluarkan(); ok {
			t.Error("Keluarkan dari antrean kosong harus false")
		}
		for round := range 10 { // berputar melewati ujung buffer berkali-kali
			for i := range 3 {
				if !q.Masukkan(round*10 + i) {
					t.Fatalf("putaran %d: Masukkan ke-%d gagal padahal belum penuh", round, i)
				}
			}
			if q.Masukkan(999) {
				t.Fatalf("putaran %d: Masukkan saat penuh (kapasitas 3) harus false", round)
			}
			for i := range 3 {
				v, ok := q.Keluarkan()
				if !ok || v != round*10+i {
					t.Fatalf("putaran %d: Keluarkan = %d, %v; mau %d, true", round, v, ok, round*10+i)
				}
			}
			if _, ok := q.Keluarkan(); ok {
				t.Fatalf("putaran %d: antrean harus kosong", round)
			}
		}
		q1 := NewAntrean(1)
		if !q1.Masukkan(5) || q1.Masukkan(6) {
			t.Error("kapasitas 1: Masukkan pertama true, kedua false")
		}
		if v, ok := q1.Keluarkan(); !ok || v != 5 {
			t.Errorf("kapasitas 1: Keluarkan = %d, %v", v, ok)
		}
	})

	t.Run("satu produsen satu konsumen", func(t *testing.T) {
		const n = 20000
		q := NewAntrean(64)
		batas := time.Now().Add(10 * time.Second)
		var gagal atomic.Bool
		go func() {
			for i := 0; i < n; {
				if gagal.Load() || time.Now().After(batas) {
					return
				}
				if q.Masukkan(i) {
					i++
				} else {
					runtime.Gosched()
				}
			}
		}()
		terakhirMaju := time.Now()
		for want := 0; want < n; {
			if time.Now().After(batas) || time.Since(terakhirMaju) > 2*time.Second {
				gagal.Store(true)
				t.Fatalf("konsumen baru menerima %d dari %d elemen (macet?)", want, n)
			}
			v, ok := q.Keluarkan()
			if !ok {
				runtime.Gosched()
				continue
			}
			terakhirMaju = time.Now()
			if v != want {
				gagal.Store(true)
				t.Fatalf("Keluarkan = %d, mau %d (urutan rusak/elemen hilang)", v, want)
			}
			want++
		}
		if _, ok := q.Keluarkan(); ok {
			t.Error("antrean harus kosong setelah semua elemen diambil")
		}
	})
}
