package synclab

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// dalamWaktu menjalankan fn dan gagal (tanpa hang) jika tidak selesai dalam d.
func dalamWaktu(t *testing.T, d time.Duration, nama string, fn func()) bool {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		t.Errorf("%s tidak selesai dalam %v (deadlock?)", nama, d)
		return false
	}
}

func TestPemanasan01Saldo(t *testing.T) {
	var s Saldo
	s.Setor(100)
	if !s.Tarik(30) || s.Nilai() != 70 {
		t.Fatalf("Setor 100, Tarik 30: Nilai = %d, mau 70", s.Nilai())
	}
	if s.Tarik(71) {
		t.Error("Tarik 71 dari saldo 70 harus false")
	}
	if s.Nilai() != 70 {
		t.Errorf("Tarik gagal tidak boleh mengubah saldo: %d", s.Nilai())
	}

	var b Saldo
	var berhasil atomic.Int64
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { b.Setor(10) })
		wg.Go(func() {
			if b.Tarik(15) {
				berhasil.Add(1)
			}
		})
	}
	dalamWaktu(t, 5*time.Second, "Setor/Tarik bersamaan", wg.Wait)
	want := 1000 - 15*berhasil.Load()
	if got := b.Nilai(); got != want || got < 0 {
		t.Errorf("setelah 100×Setor(10) dan %d×Tarik(15) berhasil: Nilai = %d, mau %d (>= 0)", berhasil.Load(), got, want)
	}
}

func TestPemanasan02MuatSekali(t *testing.T) {
	var panggil atomic.Int32
	get := MuatSekali(func() (string, error) {
		panggil.Add(1)
		time.Sleep(10 * time.Millisecond)
		return "dsn=postgres://db", nil
	})
	if get == nil {
		t.Fatal("MuatSekali mengembalikan fungsi nil")
	}
	if panggil.Load() != 0 {
		t.Error("load tidak boleh dipanggil sebelum fungsi hasil dipanggil (harus lazy)")
	}
	var wg sync.WaitGroup
	var salah atomic.Int32
	for range 50 {
		wg.Go(func() {
			if v, err := get(); v != "dsn=postgres://db" || err != nil {
				salah.Add(1)
			}
		})
	}
	dalamWaktu(t, 5*time.Second, "50 pemanggilan bersamaan", wg.Wait)
	if n := panggil.Load(); n != 1 {
		t.Errorf("load dipanggil %d kali, mau 1", n)
	}
	if salah.Load() > 0 {
		t.Errorf("%d pemanggil mendapat hasil yang salah", salah.Load())
	}

	errBoom := errors.New("boom")
	var p2 atomic.Int32
	get2 := MuatSekali(func() (string, error) { p2.Add(1); return "", errBoom })
	if get2 == nil {
		t.Fatal("MuatSekali mengembalikan fungsi nil")
	}
	for range 3 {
		if _, err := get2(); !errors.Is(err, errBoom) {
			t.Errorf("err = %v, mau errBoom", err)
		}
	}
	if p2.Load() != 1 {
		t.Errorf("load yang error dipanggil %d kali, mau 1 (hasil error juga disimpan)", p2.Load())
	}
}

func TestSoal01Statistik(t *testing.T) {
	var s Statistik
	if got := s.Snapshot(); got != (Ringkasan{}) {
		t.Fatalf("zero value Snapshot = %+v", got)
	}
	errX := errors.New("x")
	var wg sync.WaitGroup
	for g := range 50 {
		wg.Go(func() {
			for i := range 200 {
				var err error
				if i%10 == 0 {
					err = errX
				}
				s.Catat(time.Duration((g*200+i)%997)*time.Microsecond, err)
			}
		})
	}
	dalamWaktu(t, 5*time.Second, "Catat bersamaan", wg.Wait)
	want := Ringkasan{Request: 10_000, Error: 1_000, MaksLatensi: 996 * time.Microsecond}
	if got := s.Snapshot(); got != want {
		t.Errorf("Snapshot = %+v, mau %+v", got, want)
	}
	s.Catat(time.Second, nil)
	if got := s.Snapshot().MaksLatensi; got != time.Second {
		t.Errorf("MaksLatensi = %v, mau 1s", got)
	}
}

func TestSoal02ConfigStore(t *testing.T) {
	s := NewConfigStore(Config{Versi: 0, Fitur: map[string]bool{"dark": true}})
	awal := s.Load()
	if awal == nil {
		t.Fatal("Load() = nil")
	}
	if awal.Versi != 0 || !awal.Fitur["dark"] {
		t.Fatalf("Load() = %+v, mau config awal", awal)
	}

	stop := make(chan struct{})
	var pembaca sync.WaitGroup
	for range 4 {
		pembaca.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if c := s.Load(); c != nil {
					_ = len(c.Fitur) // membaca map: race detector menangkap jika ada yang mengubahnya
					_ = c.Fitur["dark"]
				}
			}
		})
	}
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() {
			s.Update(func(lama Config) Config {
				baru := maps.Clone(lama.Fitur)
				if baru == nil {
					baru = map[string]bool{}
				}
				baru[fmt.Sprintf("f%d", i)] = true
				return Config{Versi: lama.Versi + 1, Fitur: baru}
			})
		})
	}
	dalamWaktu(t, 5*time.Second, "100 Update bersamaan", wg.Wait)
	close(stop)
	pembaca.Wait()

	akhir := s.Load()
	if akhir == nil {
		t.Fatal("Load() = nil setelah Update")
	}
	if akhir.Versi != 100 || len(akhir.Fitur) != 101 {
		t.Errorf("setelah 100 Update: Versi=%d, jumlah fitur=%d; mau 100 dan 101 (ada update yang hilang?)", akhir.Versi, len(akhir.Fitur))
	}
	if awal.Versi != 0 || len(awal.Fitur) != 1 {
		t.Errorf("config lama berubah menjadi %+v: config yang sudah disimpan harus immutable", awal)
	}
}

func TestSoal03BufPool(t *testing.T) {
	var p BufPool // zero value harus bisa dipakai
	b := p.Ambil()
	if b == nil {
		t.Fatal("Ambil() = nil")
	}
	if b.Len() != 0 {
		t.Errorf("buffer baru tidak kosong: %q", b.String())
	}
	b.WriteString("data request sebelumnya")
	p.Kembalikan(b)
	for i := range 100 {
		x := p.Ambil()
		if x == nil || x.Len() != 0 {
			t.Fatalf("Ambil ke-%d: buffer tidak kosong (lupa Reset?)", i)
		}
		x.WriteString("kotor lagi")
		p.Kembalikan(x)
	}

	besar := bytes.NewBuffer(make([]byte, 0, 1<<20))
	p.Kembalikan(besar)
	p.Kembalikan(nil) // tidak boleh panic
	for range 100 {
		x := p.Ambil()
		if x != nil && x.Cap() > MaksKapasitas {
			t.Fatalf("Ambil mengembalikan buffer berkapasitas %d (> MaksKapasitas): buffer besar harus dibuang", x.Cap())
		}
	}

	cases := []struct {
		parts []string
		sep   string
		want  string
	}{
		{[]string{"a", "b", "c"}, ", ", "a, b, c"},
		{[]string{"satu"}, "-", "satu"},
		{nil, ",", ""},
	}
	for _, c := range cases {
		if got := Gabung(&p, c.parts, c.sep); got != c.want {
			t.Errorf("Gabung(%q, %q) = %q, mau %q", c.parts, c.sep, got, c.want)
		}
	}
	var wg sync.WaitGroup
	var salah atomic.Int32
	for g := range 50 {
		wg.Go(func() {
			for i := range 50 {
				parts := []string{fmt.Sprint(g), fmt.Sprint(i), strings.Repeat("x", i)}
				if Gabung(&p, parts, "|") != strings.Join(parts, "|") {
					salah.Add(1)
				}
			}
		})
	}
	dalamWaktu(t, 5*time.Second, "Gabung bersamaan", wg.Wait)
	if n := salah.Load(); n > 0 {
		t.Errorf("%d hasil Gabung salah saat dipakai bersamaan", n)
	}
}

func TestSoal04Memo(t *testing.T) {
	t.Run("satu key, banyak pemanggil", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var m Memo[string, int]
			var panggil atomic.Int32
			compute := func(k string) (int, error) {
				panggil.Add(1)
				time.Sleep(10 * time.Millisecond)
				return len(k) * 10, nil
			}
			start := time.Now()
			var wg sync.WaitGroup
			var salah atomic.Int32
			for range 50 {
				wg.Go(func() {
					if v, err := m.Get("abc", compute); v != 30 || err != nil {
						salah.Add(1)
					}
				})
			}
			wg.Wait()
			if n := panggil.Load(); n != 1 {
				t.Errorf("compute dipanggil %d kali untuk key yang sama, mau 1", n)
			}
			if salah.Load() > 0 {
				t.Errorf("%d pemanggil mendapat hasil salah", salah.Load())
			}
			if el := time.Since(start); el != 10*time.Millisecond {
				t.Errorf("durasi = %v, mau 10ms", el)
			}
			if v, _ := m.Get("abc", compute); v != 30 || panggil.Load() != 1 {
				t.Error("hasil sukses harus disimpan (tidak dihitung ulang)")
			}
		})
	})
	t.Run("key berbeda paralel", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var m Memo[int, string]
			start := time.Now()
			var wg sync.WaitGroup
			for k := range 10 {
				wg.Go(func() {
					v, err := m.Get(k, func(k int) (string, error) {
						time.Sleep(10 * time.Millisecond)
						return fmt.Sprint("v", k), nil
					})
					if v != fmt.Sprint("v", k) || err != nil {
						t.Errorf("Get(%d) = %q, %v", k, v, err)
					}
				})
			}
			wg.Wait()
			if el := time.Since(start); el != 10*time.Millisecond {
				t.Errorf("10 key berbeda × 10ms selesai dalam %v, mau 10ms (jangan pegang lock selama compute)", el)
			}
		})
	})
	t.Run("error tidak disimpan", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var m Memo[string, int]
			errSementara := errors.New("sementara")
			var panggil atomic.Int32
			compute := func(string) (int, error) {
				n := panggil.Add(1)
				time.Sleep(10 * time.Millisecond)
				if n == 1 {
					return 0, errSementara
				}
				return 42, nil
			}
			var wg sync.WaitGroup
			var dapatErr atomic.Int32
			for range 5 {
				wg.Go(func() {
					if _, err := m.Get("k", compute); errors.Is(err, errSementara) {
						dapatErr.Add(1)
					}
				})
			}
			wg.Wait()
			if dapatErr.Load() != 5 || panggil.Load() != 1 {
				t.Errorf("5 pemanggil bersamaan: %d mendapat error, compute dipanggil %d kali; mau 5 dan 1", dapatErr.Load(), panggil.Load())
			}
			if v, err := m.Get("k", compute); v != 42 || err != nil {
				t.Errorf("setelah error, Get berikutnya = (%d, %v), mau (42, nil): error tidak boleh disimpan", v, err)
			}
		})
	})
}

func TestSoal05Antrian(t *testing.T) {
	t.Run("FIFO dan Get menunggu", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			q := NewAntrian(2)
			defer q.Close()
			var dapat atomic.Int64
			var selesai atomic.Bool
			go func() {
				v, ok := q.Get()
				if ok {
					dapat.Store(int64(v))
				}
				selesai.Store(true)
			}()
			synctest.Wait()
			if selesai.Load() {
				t.Fatal("Get pada antrian kosong harus menunggu, bukan langsung return")
			}
			q.Put(5)
			synctest.Wait()
			if !selesai.Load() || dapat.Load() != 5 {
				t.Fatalf("setelah Put(5), Get yang menunggu harus mendapat 5 (dapat %d, selesai %v)", dapat.Load(), selesai.Load())
			}
			q.Put(1)
			q.Put(2)
			if a, _ := q.Get(); a != 1 {
				t.Errorf("FIFO: Get = %d, mau 1", a)
			}
			if b, _ := q.Get(); b != 2 {
				t.Errorf("FIFO: Get = %d, mau 2", b)
			}
		})
	})
	t.Run("Put menunggu saat penuh", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			q := NewAntrian(2)
			defer q.Close()
			q.Put(1)
			q.Put(2)
			var selesai atomic.Bool
			go func() {
				q.Put(3)
				selesai.Store(true)
			}()
			synctest.Wait()
			if selesai.Load() {
				t.Fatal("Put pada antrian penuh harus menunggu")
			}
			if v, _ := q.Get(); v != 1 {
				t.Errorf("Get = %d, mau 1", v)
			}
			synctest.Wait()
			if !selesai.Load() {
				t.Error("setelah Get, Put yang menunggu harus berhasil")
			}
		})
	})
	t.Run("Close membangunkan semua", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			q := NewAntrian(1)
			var getFalse atomic.Int32
			var wg sync.WaitGroup
			for range 3 {
				wg.Go(func() {
					if _, ok := q.Get(); !ok {
						getFalse.Add(1)
					}
				})
			}
			synctest.Wait()
			q.Close()
			wg.Wait()
			if getFalse.Load() != 3 {
				t.Errorf("%d dari 3 Get yang menunggu mendapat ok=false setelah Close", getFalse.Load())
			}

			q2 := NewAntrian(1)
			q2.Put(7)
			var putHasil atomic.Int32 // 0 = belum, 1 = true, 2 = false
			go func() {
				if q2.Put(8) {
					putHasil.Store(1)
				} else {
					putHasil.Store(2)
				}
			}()
			synctest.Wait()
			q2.Close()
			q2.Close() // idempoten
			synctest.Wait()
			if putHasil.Load() != 2 {
				t.Errorf("Put yang menunggu saat Close harus return false (status %d)", putHasil.Load())
			}
			if q2.Put(9) {
				t.Error("Put setelah Close harus false")
			}
			if v, ok := q2.Get(); v != 7 || !ok {
				t.Errorf("sisa isi harus tetap bisa diambil setelah Close: (%d, %v), mau (7, true)", v, ok)
			}
			if _, ok := q2.Get(); ok {
				t.Error("setelah sisa habis, Get harus ok=false")
			}
		})
	})
	t.Run("producer-consumer", func(t *testing.T) {
		q := NewAntrian(8)
		var total atomic.Int64
		var prod, kons sync.WaitGroup
		for p := range 4 {
			prod.Go(func() {
				for i := 1; i <= 250; i++ {
					q.Put(p*1000 + i)
				}
			})
		}
		for range 4 {
			kons.Go(func() {
				for {
					v, ok := q.Get()
					if !ok {
						return
					}
					total.Add(int64(v))
				}
			})
		}
		ok := dalamWaktu(t, 5*time.Second, "producer", prod.Wait)
		q.Close()
		if ok {
			dalamWaktu(t, 5*time.Second, "consumer", kons.Wait)
		}
		var want int64
		for p := range 4 {
			for i := 1; i <= 250; i++ {
				want += int64(p*1000 + i)
			}
		}
		if total.Load() != want {
			t.Errorf("total = %d, mau %d", total.Load(), want)
		}
	})
}
