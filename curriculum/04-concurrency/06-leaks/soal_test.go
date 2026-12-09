package leaklab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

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
		t.Errorf("%s tidak selesai dalam %v (deadlock?)", nama, d)
		return false
	}
}

// gelembung menjalankan f di dalam synctest bubble. Jika bubble berakhir dengan
// goroutine yang masih terblokir (bocor), synctest panic; panic itu diubah
// menjadi kegagalan test supaya test lain tetap jalan.
func gelembung(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("synctest: %v (ada goroutine yang bocor/terblokir?)", r)
		}
	}()
	synctest.Test(t, f)
}

// tenang menunggu sampai jumlah goroutine stabil, lalu mengembalikannya.
func tenang() int {
	prev := runtime.NumGoroutine()
	for range 200 {
		time.Sleep(5 * time.Millisecond)
		n := runtime.NumGoroutine()
		if n == prev {
			return n
		}
		prev = n
	}
	return prev
}

// kembaliKe menunggu sampai jumlah goroutine <= awal, maksimal d.
func kembaliKe(awal int, d time.Duration) int {
	batas := time.Now().Add(d)
	n := runtime.NumGoroutine()
	for n > awal && time.Now().Before(batas) {
		time.Sleep(2 * time.Millisecond)
		n = runtime.NumGoroutine()
	}
	return n
}

func TestPemanasan01Counter(t *testing.T) {
	var c Counter
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				c.Inc()
				_ = c.Value()
			}
		}()
	}
	if !dalamWaktu(t, 5*time.Second, "Counter", wg.Wait) {
		return
	}
	if v := c.Value(); v != 5000 {
		t.Errorf("Value = %d, mau 5000 (ada update yang hilang?)", v)
	}
}

func TestPemanasan02Pertama(t *testing.T) {
	awal := tenang()
	fns := []func() int{
		func() int { time.Sleep(60 * time.Millisecond); return 1 },
		func() int { time.Sleep(5 * time.Millisecond); return 2 },
		func() int { time.Sleep(60 * time.Millisecond); return 3 },
	}
	var got int
	if !dalamWaktu(t, 3*time.Second, "Pertama", func() { got = Pertama(fns) }) {
		return
	}
	if got != 2 {
		t.Errorf("Pertama = %d, mau 2 (yang tercepat)", got)
	}
	if n := kembaliKe(awal, 2*time.Second); n > awal {
		t.Errorf("%d goroutine bocor: pengirim yang kalah macet karena tidak ada yang menerima", n-awal)
	}
	if got := Pertama(nil); got != 0 {
		t.Errorf("Pertama(nil) = %d, mau 0", got)
	}
}

func TestSoal01Inventori(t *testing.T) {
	stok := map[string]int{"kopi": 10, "teh": 2}
	inv := NewInventori(stok)
	if inv == nil {
		t.Fatal("NewInventori mengembalikan nil")
	}

	var berhasil atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if inv.Ambil("kopi", 1) {
				berhasil.Add(1)
			}
		}()
	}
	if !dalamWaktu(t, 5*time.Second, "Ambil bersamaan", wg.Wait) {
		return
	}
	if b := berhasil.Load(); b != 10 {
		t.Errorf("Ambil berhasil %d kali untuk stok 10 (oversell/undersell)", b)
	}
	if s := inv.Sisa("kopi"); s != 0 {
		t.Errorf("Sisa(kopi) = %d, mau 0", s)
	}

	if inv.Ambil("teh", 3) {
		t.Error("Ambil(teh, 3) dengan stok 2 harus false")
	}
	if s := inv.Sisa("teh"); s != 2 {
		t.Errorf("Sisa(teh) = %d setelah Ambil gagal, mau 2 (tidak boleh berubah)", s)
	}
	if !inv.Ambil("teh", 2) || inv.Sisa("teh") != 0 {
		t.Error("Ambil(teh, 2) dengan stok 2 harus true dan sisa 0")
	}
	if inv.Ambil("teh", 0) || inv.Ambil("teh", -1) || inv.Ambil("gula", 1) {
		t.Error("n <= 0 atau item tidak dikenal harus false")
	}
	if inv.Sisa("gula") != 0 {
		t.Error("Sisa item tidak dikenal harus 0")
	}
}

func TestSoal02Transfer(t *testing.T) {
	t.Run("dasar", func(t *testing.T) {
		a, b := NewAkun(1, 100), NewAkun(2, 50)
		var err error
		if !dalamWaktu(t, 2*time.Second, "Transfer", func() { err = Transfer(a, b, 30) }) {
			return
		}
		if err != nil || a.Saldo() != 70 || b.Saldo() != 80 {
			t.Errorf("Transfer(a,b,30) = %v, saldo %d/%d; mau nil, 70/80", err, a.Saldo(), b.Saldo())
		}
		if err := Transfer(a, b, 1000); !errors.Is(err, ErrSaldoKurang) {
			t.Errorf("transfer melebihi saldo: err = %v, mau ErrSaldoKurang", err)
		}
		if a.Saldo() != 70 || b.Saldo() != 80 {
			t.Error("transfer yang gagal tidak boleh mengubah saldo")
		}
		for _, n := range []int{0, -5} {
			if err := Transfer(a, b, n); !errors.Is(err, ErrTransferTidakValid) {
				t.Errorf("Transfer n=%d: err = %v, mau ErrTransferTidakValid", n, err)
			}
		}
	})

	t.Run("ke akun sendiri", func(t *testing.T) {
		a := NewAkun(1, 100)
		var err error
		if dalamWaktu(t, 2*time.Second, "Transfer(a, a)", func() { err = Transfer(a, a, 10) }) &&
			!errors.Is(err, ErrTransferTidakValid) {
			t.Errorf("Transfer(a, a) = %v, mau ErrTransferTidakValid", err)
		}
	})

	t.Run("dua arah bersamaan tanpa deadlock", func(t *testing.T) {
		a, b, c := NewAkun(1, 1000), NewAkun(2, 1000), NewAkun(3, 1000)
		akun := []*Akun{a, b, c}
		var wg sync.WaitGroup
		for i := range 300 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				dari, ke := akun[i%3], akun[(i+1+i/3%2)%3]
				if dari == ke {
					return
				}
				_ = Transfer(dari, ke, 1+i%7)
				runtime.Gosched()
			}()
		}
		if !dalamWaktu(t, 5*time.Second, "300 transfer bersamaan", wg.Wait) {
			return
		}
		if total := a.Saldo() + b.Saldo() + c.Saldo(); total != 3000 {
			t.Errorf("total saldo = %d, mau 3000 (uang tercipta/hilang)", total)
		}
		if a.Saldo() == 1000 && b.Saldo() == 1000 && c.Saldo() == 1000 {
			t.Error("tidak ada saldo yang berubah; apakah Transfer diimplementasikan?")
		}
	})
}

func TestSoal03Angka(t *testing.T) {
	awal := tenang()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := Angka(ctx)
	if ch == nil {
		t.Fatal("Angka mengembalikan channel nil")
	}
	for want := range 5 {
		select {
		case v, ok := <-ch:
			if !ok || v != want {
				t.Fatalf("nilai ke-%d = %d (ok=%v), mau %d", want, v, ok, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("menunggu nilai ke-%d terlalu lama", want)
		}
	}
	cancel()
	// Setelah cancel, channel harus tertutup (mungkin masih ada 1 nilai di jalan).
	tertutup := false
	batas := time.After(2 * time.Second)
loop:
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				tertutup = true
				break loop
			}
		case <-batas:
			break loop
		}
	}
	if !tertutup {
		t.Error("channel tidak ditutup setelah ctx dibatalkan")
	}

	// Kasus bocor klasik: konsumen berhenti membaca TANPA menguras channel.
	ctx2, cancel2 := context.WithCancel(context.Background())
	ch2 := Angka(ctx2)
	select {
	case <-ch2:
	case <-time.After(2 * time.Second):
		t.Fatal("Angka tidak mengirim nilai")
	}
	cancel2()
	if n := kembaliKe(awal, 2*time.Second); n > awal {
		t.Errorf("%d goroutine masih hidup setelah ctx dibatalkan (pengirim macet di send?)", n-awal)
	}
}

func TestSoal04Heartbeat(t *testing.T) {
	t.Run("berdetak tiap interval lalu berhenti", func(t *testing.T) {
		gelembung(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var n atomic.Int32
			mulai := time.Now()
			var waktuPertama time.Time
			var once sync.Once
			beat := func(tm time.Time) {
				once.Do(func() { waktuPertama = tm })
				n.Add(1)
			}
			selesai := make(chan struct{})
			go func() {
				defer close(selesai)
				Heartbeat(ctx, time.Second, beat)
			}()

			time.Sleep(5*time.Second + 500*time.Millisecond) // waktu palsu, instan
			synctest.Wait()
			if got := n.Load(); got != 5 {
				t.Errorf("dalam 5.5 detik beat dipanggil %d kali, mau 5", got)
			}
			if got := n.Load(); got > 0 && waktuPertama.Sub(mulai) != time.Second {
				t.Errorf("beat pertama pada +%v, mau +1s", waktuPertama.Sub(mulai))
			}

			cancel()
			select {
			case <-selesai:
			case <-time.After(time.Minute):
				t.Error("Heartbeat tidak kembali setelah ctx dibatalkan")
				return
			}
			sebelum := n.Load()
			time.Sleep(10 * time.Second)
			if n.Load() != sebelum {
				t.Error("beat masih dipanggil setelah Heartbeat kembali")
			}
		})
	})

	t.Run("interval tidak valid", func(t *testing.T) {
		var dipanggil atomic.Bool
		dalamWaktu(t, 2*time.Second, "Heartbeat(interval 0)", func() {
			Heartbeat(context.Background(), 0, func(time.Time) { dipanggil.Store(true) })
		})
		if dipanggil.Load() {
			t.Error("beat tidak boleh dipanggil untuk interval <= 0")
		}
	})
}

func TestSoal05HitungBocor(t *testing.T) {
	tenang()

	t.Run("mendeteksi goroutine bocor", func(t *testing.T) {
		tahan := make(chan struct{})
		defer close(tahan)
		var got int
		dalamWaktu(t, 3*time.Second, "HitungBocor", func() {
			got = HitungBocor(func() {
				for range 3 {
					go func() { <-tahan }()
				}
			}, 100*time.Millisecond)
		})
		if got != 3 {
			t.Errorf("HitungBocor = %d, mau 3", got)
		}
	})

	tenang()
	t.Run("menunggu goroutine yang sedang selesai", func(t *testing.T) {
		var got int
		dalamWaktu(t, 3*time.Second, "HitungBocor", func() {
			got = HitungBocor(func() {
				for range 4 {
					go func() { time.Sleep(50 * time.Millisecond) }()
				}
			}, time.Second)
		})
		if got != 0 {
			t.Errorf("HitungBocor = %d, mau 0 (goroutine selesai setelah 50ms; periksa berulang)", got)
		}
	})

	tenang()
	t.Run("kembali cepat jika bersih", func(t *testing.T) {
		start := time.Now()
		got := -1
		dalamWaktu(t, 3*time.Second, "HitungBocor", func() { got = HitungBocor(func() {}, 2*time.Second) })
		if got != 0 {
			t.Errorf("HitungBocor(fn bersih) = %d, mau 0", got)
		}
		if el := time.Since(start); el > 500*time.Millisecond {
			t.Errorf("butuh %v untuk fn bersih; jangan menunggu batas jika sudah kembali ke awal", el)
		}
	})
}

func TestSoal06AmbilDenganTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			io.WriteString(w, "halo")
		case "/rusak":
			http.Error(w, "rusak", http.StatusInternalServerError)
		case "/lambat":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
				io.WriteString(w, "terlambat")
			}
		case "/body-lambat":
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, "awal")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
	}))
	defer srv.Close()
	client := srv.Client()

	t.Run("sukses", func(t *testing.T) {
		var body []byte
		var err error
		dalamWaktu(t, 3*time.Second, "AmbilDenganTimeout", func() {
			body, err = AmbilDenganTimeout(context.Background(), client, srv.URL+"/ok", time.Second)
		})
		if err != nil || string(body) != "halo" {
			t.Errorf("= %q, %v; mau %q, nil", body, err, "halo")
		}
	})

	t.Run("status 500", func(t *testing.T) {
		var err error
		dalamWaktu(t, 3*time.Second, "AmbilDenganTimeout", func() {
			_, err = AmbilDenganTimeout(context.Background(), client, srv.URL+"/rusak", time.Second)
		})
		if err == nil {
			t.Error("status 500 harus menjadi error")
		}
	})

	for _, path := range []string{"/lambat", "/body-lambat"} {
		t.Run("timeout "+path, func(t *testing.T) {
			var err error
			start := time.Now()
			dalamWaktu(t, 3*time.Second, "AmbilDenganTimeout", func() {
				_, err = AmbilDenganTimeout(context.Background(), client, srv.URL+path, 100*time.Millisecond)
			})
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err = %v, mau context.DeadlineExceeded", err)
			}
			if el := time.Since(start); el > time.Second {
				t.Errorf("butuh %v untuk timeout 100ms", el)
			}
		})
	}

	t.Run("ctx induk dibatalkan", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		var err error
		dalamWaktu(t, 3*time.Second, "AmbilDenganTimeout", func() {
			_, err = AmbilDenganTimeout(ctx, client, srv.URL+"/lambat", 5*time.Second)
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, mau context.Canceled", err)
		}
	})
}
