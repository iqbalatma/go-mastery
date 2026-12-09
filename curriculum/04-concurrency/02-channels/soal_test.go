package chanlab

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// dalamWaktu menjalankan fn di goroutine lain dan gagal jika tidak selesai dalam d.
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
		t.Errorf("%s tidak selesai dalam %v (terblok selamanya?)", nama, d)
		return false
	}
}

func tungguGoroutine(t *testing.T, base int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for runtime.NumGoroutine() > base {
		if time.Now().After(deadline) {
			t.Errorf("goroutine bocor: sebelum %d, sesudah %d", base, runtime.NumGoroutine())
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// produksi mengirim vals ke channel unbuffered baru, lalu menutupnya.
// Berhenti jika batal ditutup (supaya implementasi yang salah tidak membuat goroutine bocor).
func produksi(batal <-chan struct{}, jeda time.Duration, vals ...int) <-chan int {
	ch := make(chan int)
	go func() {
		defer close(ch)
		for _, v := range vals {
			if jeda > 0 {
				time.Sleep(jeda)
			}
			select {
			case ch <- v:
			case <-batal:
				return
			}
		}
	}()
	return ch
}

func TestPemanasan01Kumpulkan(t *testing.T) {
	batal := make(chan struct{})
	defer close(batal)
	var got []int
	dalamWaktu(t, 2*time.Second, "Kumpulkan", func() { got = Kumpulkan(produksi(batal, 0, 5, 3, 8, 1)) })
	if !reflect.DeepEqual(got, []int{5, 3, 8, 1}) {
		t.Errorf("Kumpulkan = %v, mau [5 3 8 1]", got)
	}

	buf := make(chan int, 3)
	buf <- 10
	buf <- 20
	close(buf) // isi buffer tetap bisa dibaca setelah close
	dalamWaktu(t, time.Second, "Kumpulkan(buffered)", func() { got = Kumpulkan(buf) })
	if !reflect.DeepEqual(got, []int{10, 20}) {
		t.Errorf("Kumpulkan(buffered tertutup berisi 10,20) = %v", got)
	}

	kosong := make(chan int)
	close(kosong)
	dalamWaktu(t, time.Second, "Kumpulkan(kosong)", func() { got = Kumpulkan(kosong) })
	if len(got) != 0 {
		t.Errorf("Kumpulkan(channel kosong tertutup) = %v, mau kosong", got)
	}
}

func TestPemanasan02CobaTerima(t *testing.T) {
	cek := func(nama string, ch <-chan int, wantV int, wantS Status) {
		t.Helper()
		var v int
		var s Status
		if !dalamWaktu(t, time.Second, "CobaTerima("+nama+")", func() { v, s = CobaTerima(ch) }) {
			return
		}
		if v != wantV || s != wantS {
			t.Errorf("CobaTerima(%s) = (%d, %v), mau (%d, %v)", nama, v, s, wantV, wantS)
		}
	}
	var nilCh chan int
	cek("nil", nilCh, 0, Kosong)

	terbuka := make(chan int, 2)
	cek("terbuka kosong", terbuka, 0, Kosong)
	terbuka <- 0 // nilai 0 tetap "Ada"
	terbuka <- 9
	cek("berisi 0", terbuka, 0, Ada)
	close(terbuka)
	cek("tertutup masih berisi 9", terbuka, 9, Ada)
	cek("tertutup habis", terbuka, 0, Tertutup)

	unbuf := make(chan int)
	cek("unbuffered tanpa pengirim", unbuf, 0, Kosong)
}

func TestSoal01PingPong(t *testing.T) {
	base := runtime.NumGoroutine()
	for _, n := range []int{-1, 0, 1, 2, 50} {
		var got []string
		if !dalamWaktu(t, 2*time.Second, fmt.Sprintf("PingPong(%d)", n), func() { got = PingPong(n) }) {
			continue
		}
		want := []string{}
		for range max(n, 0) {
			want = append(want, "ping", "pong")
		}
		if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("PingPong(%d) = %v (len %d), mau ping/pong bergantian sebanyak %d", n, got, len(got), len(want))
		}
	}
	tungguGoroutine(t, base)
}

func TestSoal02TerimaDenganTimeout(t *testing.T) {
	// Setiap bubble diakhiri dengan tidur 1 detik (jam palsu) supaya goroutine
	// pembantu selesai walaupun implementasi return terlalu cepat.
	synctest.Test(t, func(t *testing.T) {
		defer time.Sleep(time.Second)
		ch := make(chan int, 1) // buffered: pengirim tidak pernah terblok
		go func() {
			time.Sleep(30 * time.Millisecond)
			ch <- 7
		}()
		start := time.Now()
		v, err := TerimaDenganTimeout(ch, 100*time.Millisecond)
		if v != 7 || err != nil {
			t.Errorf("nilai datang di 30ms (timeout 100ms): dapat (%d, %v), mau (7, nil)", v, err)
		}
		if el := time.Since(start); el != 30*time.Millisecond {
			t.Errorf("return setelah %v, mau 30ms (segera setelah nilai datang)", el)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan int)
		start := time.Now()
		v, err := TerimaDenganTimeout(ch, 100*time.Millisecond)
		if !errors.Is(err, ErrTimeout) || v != 0 {
			t.Errorf("tidak ada nilai: dapat (%d, %v), mau (0, ErrTimeout)", v, err)
		}
		if el := time.Since(start); el != 100*time.Millisecond {
			t.Errorf("timeout setelah %v, mau tepat 100ms", el)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		defer time.Sleep(time.Second)
		ch := make(chan int)
		go func() {
			time.Sleep(10 * time.Millisecond)
			close(ch)
		}()
		start := time.Now()
		v, err := TerimaDenganTimeout(ch, 100*time.Millisecond)
		if !errors.Is(err, ErrTertutup) || v != 0 {
			t.Errorf("channel ditutup di 10ms: dapat (%d, %v), mau (0, ErrTertutup)", v, err)
		}
		if el := time.Since(start); el != 10*time.Millisecond {
			t.Errorf("return setelah %v, mau 10ms", el)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan int, 1)
		ch <- 0 // nilai nol yang sah, bukan tanda tertutup
		v, err := TerimaDenganTimeout(ch, time.Second)
		if v != 0 || err != nil {
			t.Errorf("nilai 0 tersedia: dapat (%d, %v), mau (0, nil)", v, err)
		}
	})
}

func TestSoal03Gabung(t *testing.T) {
	base := runtime.NumGoroutine()
	cases := []struct {
		nama string
		a, b []int
		jeda time.Duration
	}{
		{"seimbang", []int{1, 3, 5, 7}, []int{2, 4, 6}, 0},
		{"a kosong", nil, []int{10, 20, 30}, 0},
		{"b kosong", []int{11, 12}, nil, 0},
		{"dua-duanya kosong", nil, nil, 0},
		{"dengan jeda", []int{100, 101, 102}, []int{200, 201, 202, 203, 204}, time.Millisecond},
	}
	for _, c := range cases {
		t.Run(c.nama, func(t *testing.T) {
			batal := make(chan struct{})
			defer close(batal)
			out := Gabung(produksi(batal, c.jeda, c.a...), produksi(batal, c.jeda/2, c.b...))
			var got []int
			timeout := time.After(time.Second)
		loop:
			for {
				select {
				case v, ok := <-out:
					if !ok {
						break loop
					}
					got = append(got, v)
					if len(got) > 100 {
						t.Fatalf("terlalu banyak nilai: %v... (membaca channel yang sudah ditutup terus-menerus?)", got[:20])
					}
				case <-timeout:
					t.Fatalf("output tidak pernah ditutup; sejauh ini dapat %v", got)
				}
			}
			want := append(slices.Clone(c.a), c.b...)
			slices.Sort(want)
			slices.Sort(got)
			if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
				t.Errorf("Gabung(%v, %v) menghasilkan %v (diurutkan), mau %v", c.a, c.b, got, want)
			}
		})
	}
	tungguGoroutine(t, base)
}

func TestSoal04Sinyal(t *testing.T) {
	s := BuatSinyal()
	w1, w2 := s.Tunggu(), s.Tunggu()
	if w1 == nil {
		t.Fatal("Tunggu() mengembalikan channel nil")
	}
	if w1 != w2 {
		t.Error("semua pemanggil Tunggu() harus mendapat channel yang sama")
	}
	select {
	case <-w1:
		t.Fatal("channel Tunggu() sudah tertutup padahal Kirim belum dipanggil")
	default:
	}

	const penunggu, pengirim = 100, 50
	var bangun atomic.Int32
	var wg sync.WaitGroup
	for range penunggu {
		wg.Go(func() {
			select {
			case <-s.Tunggu():
				bangun.Add(1)
			case <-time.After(3 * time.Second):
			}
		})
	}
	var sukses, panik atomic.Int32
	mulai := make(chan struct{})
	for range pengirim {
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					panik.Add(1)
				}
			}()
			<-mulai
			if s.Kirim() {
				sukses.Add(1)
			}
		})
	}
	close(mulai)
	dalamWaktu(t, 5*time.Second, "penunggu & pengirim", wg.Wait)
	if p := panik.Load(); p > 0 {
		t.Fatalf("%d pemanggilan Kirim panic (close dua kali?)", p)
	}
	if n := sukses.Load(); n != 1 {
		t.Errorf("Kirim mengembalikan true sebanyak %d kali, mau tepat 1", n)
	}
	if n := bangun.Load(); n != penunggu {
		t.Errorf("%d dari %d penunggu bangun", n, penunggu)
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("Kirim setelah terkirim panic: %v", r)
			}
		}()
		if s.Kirim() {
			t.Error("Kirim kedua harus false")
		}
	}()
	select {
	case <-s.Tunggu():
	default:
		t.Error("Tunggu() setelah Kirim harus sudah tertutup")
	}
	if BuatSinyal().Tunggu() == w1 {
		t.Error("Sinyal berbeda harus punya channel berbeda")
	}
}

func TestSoal05Batch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in := make(chan int)
		out := Batch(in, 3, 100*time.Millisecond)

		kirim := func(v int) bool {
			t.Helper()
			select {
			case in <- v:
				return true
			case <-time.After(time.Hour):
				t.Errorf("tidak ada yang membaca in saat mengirim %d", v)
				return false
			}
		}
		terima := func() ([]int, bool) {
			t.Helper()
			select {
			case b, ok := <-out:
				return b, ok
			case <-time.After(time.Hour):
				t.Error("tidak ada batch yang dikirim (menunggu 1 jam di jam palsu)")
				return nil, false
			}
		}
		defer func() { // bersihkan: tutup in dan kuras out supaya goroutine Batch bisa selesai
			close(in)
			for range 100 {
				select {
				case _, ok := <-out:
					if !ok {
						return
					}
				case <-time.After(time.Hour):
					return
				}
			}
		}()

		// 1) Penuh: 3 nilai → batch langsung dikirim, tanpa menunggu.
		start := time.Now()
		for _, v := range []int{1, 2, 3} {
			if !kirim(v) {
				return
			}
		}
		b1, ok := terima()
		if !ok || !reflect.DeepEqual(b1, []int{1, 2, 3}) {
			t.Fatalf("batch pertama = %v (ok=%v), mau [1 2 3]", b1, ok)
		}
		if el := time.Since(start); el != 0 {
			t.Errorf("batch penuh dikirim setelah %v, mau segera (0)", el)
		}

		// 2) Timeout dihitung sejak nilai PERTAMA di batch.
		start = time.Now()
		kirim(4)
		time.Sleep(90 * time.Millisecond)
		kirim(5)
		b2, ok := terima()
		if !ok || !reflect.DeepEqual(b2, []int{4, 5}) {
			t.Fatalf("batch kedua = %v (ok=%v), mau [4 5]", b2, ok)
		}
		if el := time.Since(start); el != 100*time.Millisecond {
			t.Errorf("batch [4 5] dikirim %v setelah nilai 4, mau tepat 100ms", el)
		}
		if !reflect.DeepEqual(b1, []int{1, 2, 3}) {
			t.Errorf("batch pertama berubah menjadi %v: jangan pakai ulang backing array", b1)
		}

		// 3) Tidak ada batch kosong saat idle.
		select {
		case b := <-out:
			t.Fatalf("idle tapi dapat batch %v", b)
		case <-time.After(time.Second):
		}

		// 4) Timer baru untuk batch berikutnya.
		start = time.Now()
		kirim(6)
		b3, _ := terima()
		if !reflect.DeepEqual(b3, []int{6}) || time.Since(start) != 100*time.Millisecond {
			t.Errorf("batch ketiga = %v setelah %v, mau [6] setelah 100ms", b3, time.Since(start))
		}

		// 5) in ditutup: sisa dikirim segera, lalu out ditutup.
		kirim(7)
		kirim(8)
		close(in)
		start = time.Now()
		b4, ok := terima()
		if !ok || !reflect.DeepEqual(b4, []int{7, 8}) || time.Since(start) != 0 {
			t.Errorf("setelah in ditutup: batch = %v (ok=%v) setelah %v, mau [7 8] segera", b4, ok, time.Since(start))
		}
		if _, ok := terima(); ok {
			t.Error("out harus ditutup setelah in ditutup dan sisa batch terkirim")
		}
		in = make(chan int) // supaya close di defer tidak panic
	})

	synctest.Test(t, func(t *testing.T) {
		in := make(chan int, 3)
		in <- 1
		in <- 2
		close(in)
		out := Batch(in, 0, time.Second) // size <= 0 dianggap 1
		var got [][]int
		for range 5 {
			select {
			case b, ok := <-out:
				if !ok {
					goto selesai
				}
				got = append(got, b)
			case <-time.After(time.Hour):
				t.Error("out tidak pernah ditutup")
				goto selesai
			}
		}
	selesai:
		if !reflect.DeepEqual(got, [][]int{{1}, {2}}) {
			t.Errorf("Batch(size=0) = %v, mau [[1] [2]]", got)
		}
	})
}
