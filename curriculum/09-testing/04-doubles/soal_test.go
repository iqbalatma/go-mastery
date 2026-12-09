package doublelab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Pastikan setiap double memenuhi interface-nya (dicek saat compile).
var (
	_ PenyediaKurs = StubKurs{}
	_ PenyediaKurs = KursFunc(nil)
	_ PenyediaKurs = (*KlienKurs)(nil)
	_ Mailer       = (*SpyMailer)(nil)
	_ UserRepo     = (*FakeUserRepo)(nil)
	_ UserRepo     = (*SQLUserRepo)(nil)
	_ Clock        = (*FakeClock)(nil)
	_ Clock        = JamAsli{}
)

// aman mengubah panic menjadi kegagalan biasa.
func aman(t *testing.T, f func()) (ok bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
			ok = false
		}
	}()
	f()
	return true
}

func TestPemanasan01StubKurs(t *testing.T) {
	ctx := context.Background()
	got, err := Konversi(ctx, StubKurs{Rate: 15000}, 2, "USD", "IDR")
	if err != nil || got != 30000 {
		t.Errorf("Konversi dengan StubKurs{Rate: 15000}: %v, %v; mau 30000, nil", got, err)
	}
	errAPI := errors.New("API mati")
	if _, err := Konversi(ctx, StubKurs{Err: errAPI}, 2, "USD", "IDR"); !errors.Is(err, errAPI) {
		t.Errorf("Konversi dengan StubKurs{Err}: err = %v, mau membungkus %v", err, errAPI)
	}

	var dapat []string
	f := KursFunc(func(ctx context.Context, dari, ke string) (float64, error) {
		dapat = append(dapat, dari+"→"+ke)
		return 0.5, nil
	})
	got, err = Konversi(ctx, f, 10, "EUR", "USD")
	if err != nil || got != 5 {
		t.Errorf("Konversi dengan KursFunc: %v, %v; mau 5, nil", got, err)
	}
	if !slices.Equal(dapat, []string{"EUR→USD"}) {
		t.Errorf("KursFunc dipanggil dengan %v, mau [EUR→USD]", dapat)
	}
}

func TestPemanasan02SpyMailer(t *testing.T) {
	var spy SpyMailer // zero value siap pakai
	ctx := context.Background()
	if err := spy.Kirim(ctx, Email{Ke: "a@x.id", Subjek: "hai"}); err != nil {
		t.Fatalf("Kirim: %v", err)
	}
	got := spy.Terkirim()
	if len(got) != 1 || got[0] != (Email{Ke: "a@x.id", Subjek: "hai"}) {
		t.Fatalf("Terkirim() = %+v", got)
	}
	got[0].Ke = "diubah"
	if spy.Terkirim()[0].Ke != "a@x.id" {
		t.Error("Terkirim harus mengembalikan SALINAN")
	}

	errPenuh := errors.New("kotak masuk penuh")
	spy2 := &SpyMailer{Gagal: map[string]error{"c@x.id": errPenuh}}
	penerima := make([]string, 50)
	for i := range penerima {
		penerima[i] = fmt.Sprintf("u%02d@x.id", i)
	}
	penerima[7] = "c@x.id"
	gagal := KirimMassal(ctx, spy2, penerima, "promo")
	if gagal != 1 {
		t.Errorf("KirimMassal: %d gagal, mau 1", gagal)
	}
	var ke []string
	for _, e := range spy2.Terkirim() {
		ke = append(ke, e.Ke)
		if e.Subjek != "promo" {
			t.Errorf("subjek %q, mau promo", e.Subjek)
		}
	}
	slices.Sort(ke)
	want := slices.Sorted(slices.Values(penerima))
	if !slices.Equal(ke, want) {
		t.Errorf("SpyMailer merekam %d email, mau %d (semua percobaan, termasuk yang gagal)", len(ke), len(want))
	}
}

// kontrakUserRepo adalah CONTRACT TEST: dijalankan untuk implementasi asli
// (SQLUserRepo) dan fake (FakeUserRepo). Jika keduanya lolos, fake bisa
// dipercaya menggantikan yang asli di test lain.
func kontrakUserRepo(t *testing.T, buat func(t *testing.T) UserRepo) {
	ctx := context.Background()
	t0 := time.Date(2025, 5, 1, 9, 30, 0, 123, time.FixedZone("WIB", 7*3600))

	t.Run("simpan lalu cari", func(t *testing.T) {
		r := buat(t)
		u := User{Email: "budi@x.id", Nama: "Budi", DibuatPada: t0}
		if err := r.Simpan(ctx, u); err != nil {
			t.Fatalf("Simpan: %v", err)
		}
		got, err := r.Cari(ctx, "budi@x.id")
		if err != nil {
			t.Fatalf("Cari: %v", err)
		}
		if got.Email != u.Email || got.Nama != u.Nama || !got.DibuatPada.Equal(t0) {
			t.Errorf("Cari = %+v, mau %+v", got, u)
		}
	})
	t.Run("duplikat", func(t *testing.T) {
		r := buat(t)
		r.Simpan(ctx, User{Email: "a@x.id", Nama: "A", DibuatPada: t0})
		if err := r.Simpan(ctx, User{Email: "a@x.id", Nama: "Lain", DibuatPada: t0}); !errors.Is(err, ErrDuplikat) {
			t.Errorf("Simpan duplikat: err = %v, mau ErrDuplikat", err)
		}
		if got, _ := r.Cari(ctx, "a@x.id"); got.Nama != "A" {
			t.Errorf("data lama tertimpa: Nama = %q", got.Nama)
		}
	})
	t.Run("tidak ada", func(t *testing.T) {
		r := buat(t)
		if _, err := r.Cari(ctx, "hantu@x.id"); !errors.Is(err, ErrTidakAda) {
			t.Errorf("Cari email tak ada: err = %v, mau ErrTidakAda", err)
		}
		if err := r.Hapus(ctx, "hantu@x.id"); !errors.Is(err, ErrTidakAda) {
			t.Errorf("Hapus email tak ada: err = %v, mau ErrTidakAda", err)
		}
	})
	t.Run("daftar terurut dan hapus", func(t *testing.T) {
		r := buat(t)
		kosong, err := r.Daftar(ctx)
		if err != nil || kosong == nil || len(kosong) != 0 {
			t.Errorf("Daftar kosong = %v (nil=%v), %v; mau slice kosong non-nil", kosong, kosong == nil, err)
		}
		for _, e := range []string{"c@x.id", "a@x.id", "b@x.id"} {
			if err := r.Simpan(ctx, User{Email: e, Nama: e, DibuatPada: t0}); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Hapus(ctx, "b@x.id"); err != nil {
			t.Fatalf("Hapus: %v", err)
		}
		us, err := r.Daftar(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var es []string
		for _, u := range us {
			es = append(es, u.Email)
		}
		if !slices.Equal(es, []string{"a@x.id", "c@x.id"}) {
			t.Errorf("Daftar = %v, mau [a@x.id c@x.id]", es)
		}
	})
	t.Run("hasil adalah salinan", func(t *testing.T) {
		r := buat(t)
		r.Simpan(ctx, User{Email: "a@x.id", Nama: "Asli", DibuatPada: t0})
		us, _ := r.Daftar(ctx)
		if len(us) == 1 {
			us[0].Nama = "Diubah"
		}
		if got, _ := r.Cari(ctx, "a@x.id"); got.Nama != "Asli" {
			t.Errorf("mengubah hasil Daftar mengubah isi repo: Nama = %q", got.Nama)
		}
	})
	t.Run("ctx dibatalkan", func(t *testing.T) {
		r := buat(t)
		c, cancel := context.WithCancel(ctx)
		cancel()
		if err := r.Simpan(c, User{Email: "a@x.id", DibuatPada: t0}); !errors.Is(err, context.Canceled) {
			t.Errorf("Simpan(ctx batal) = %v, mau context.Canceled", err)
		}
		if _, err := r.Cari(c, "a@x.id"); !errors.Is(err, context.Canceled) {
			t.Errorf("Cari(ctx batal) = %v, mau context.Canceled", err)
		}
		if _, err := r.Daftar(c); !errors.Is(err, context.Canceled) {
			t.Errorf("Daftar(ctx batal) = %v, mau context.Canceled", err)
		}
		if err := r.Hapus(c, "a@x.id"); !errors.Is(err, context.Canceled) {
			t.Errorf("Hapus(ctx batal) = %v, mau context.Canceled", err)
		}
	})
	t.Run("simpan bersamaan", func(t *testing.T) {
		r := buat(t)
		var sukses, dup atomic.Int32
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				switch err := r.Simpan(ctx, User{Email: "rebut@x.id", DibuatPada: t0}); {
				case err == nil:
					sukses.Add(1)
				case errors.Is(err, ErrDuplikat):
					dup.Add(1)
				}
			})
		}
		wg.Wait()
		if sukses.Load() != 1 || dup.Load() != 19 {
			t.Errorf("20 Simpan bersamaan: %d sukses, %d duplikat; mau 1 dan 19", sukses.Load(), dup.Load())
		}
	})
}

func TestSoal01FakeUserRepo(t *testing.T) {
	t.Run("sql (implementasi asli)", func(t *testing.T) {
		kontrakUserRepo(t, func(t *testing.T) UserRepo {
			r, err := BukaSQLUserRepo(filepath.Join(t.TempDir(), "users.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { r.Close() })
			return r
		})
	})
	t.Run("fake", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("FakeUserRepo panic: %v", r)
			}
		}()
		kontrakUserRepo(t, func(t *testing.T) UserRepo { return NewFakeUserRepo() })
	})
}

// tungguTimer menunggu (dengan batas waktu nyata) sampai ada n timer di c.
func tungguTimer(t *testing.T, c *FakeClock, n int) bool {
	t.Helper()
	batas := time.Now().Add(2 * time.Second)
	for c.Menunggu() < n {
		if time.Now().After(batas) {
			t.Errorf("menunggu %d timer di FakeClock, yang ada %d", n, c.Menunggu())
			return false
		}
		time.Sleep(time.Millisecond)
	}
	return true
}

func TestSoal02FakeClock(t *testing.T) {
	t0 := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("Now dan Advance", func(t *testing.T) {
		c := NewFakeClock(t0)
		if !c.Now().Equal(t0) {
			t.Fatalf("Now() = %v, mau %v", c.Now(), t0)
		}
		c.Advance(90 * time.Minute)
		if want := t0.Add(90 * time.Minute); !c.Now().Equal(want) {
			t.Errorf("setelah Advance(90m), Now() = %v, mau %v", c.Now(), want)
		}
	})

	t.Run("After", func(t *testing.T) {
		c := NewFakeClock(t0)
		ch5 := c.After(5 * time.Second)
		ch2 := c.After(2 * time.Second)
		if ch5 == nil || ch2 == nil {
			t.Fatal("After mengembalikan channel nil")
		}
		if c.Menunggu() != 2 {
			t.Errorf("Menunggu() = %d, mau 2", c.Menunggu())
		}
		c.Advance(time.Second)
		select {
		case <-ch2:
			t.Fatal("timer 2s menembak setelah maju 1s")
		default:
		}
		c.Advance(time.Second)
		select {
		case v := <-ch2:
			if !v.Equal(t0.Add(2 * time.Second)) {
				t.Errorf("timer 2s mengirim %v, mau %v", v, t0.Add(2*time.Second))
			}
		default:
			t.Fatal("timer 2s tidak menembak setelah maju 2s")
		}
		if c.Menunggu() != 1 {
			t.Errorf("Menunggu() = %d setelah satu timer menembak, mau 1", c.Menunggu())
		}
		c.Advance(time.Hour)
		select {
		case <-ch5:
		default:
			t.Fatal("timer 5s tidak menembak setelah maju jauh")
		}
		if c.Menunggu() != 0 {
			t.Errorf("Menunggu() = %d, mau 0", c.Menunggu())
		}
		select {
		case <-c.After(0):
		default:
			t.Error("After(0) harus langsung terisi")
		}
	})

	t.Run("Retry tanpa tidur sungguhan", func(t *testing.T) {
		c := NewFakeClock(t0)
		var percobaan atomic.Int32
		hasil := make(chan error, 1)
		mulai := time.Now()
		go func() {
			hasil <- Retry(context.Background(), c, 3, time.Hour, func() error {
				if percobaan.Add(1) < 3 {
					return errors.New("sementara")
				}
				return nil
			})
		}()
		for i := 1; i <= 2; i++ {
			if !tungguTimer(t, c, 1) {
				return
			}
			c.Advance(time.Hour)
		}
		select {
		case err := <-hasil:
			if err != nil || percobaan.Load() != 3 {
				t.Errorf("Retry = %v setelah %d percobaan, mau nil setelah 3", err, percobaan.Load())
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Retry tidak selesai; apakah Advance menembakkan timer?")
		}
		if d := time.Since(mulai); d > time.Second {
			t.Errorf("test butuh %v waktu nyata; jeda 1 jam seharusnya palsu", d)
		}
		if !c.Now().Equal(t0.Add(2 * time.Hour)) {
			t.Errorf("Now() = %v, mau t0+2h", c.Now())
		}
	})

	t.Run("bersamaan", func(t *testing.T) {
		c := NewFakeClock(t0)
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				select {
				case <-c.After(time.Minute):
				case <-time.After(2 * time.Second):
					t.Error("timer tidak pernah menembak")
				}
			})
		}
		if tungguTimer(t, c, 10) {
			c.Advance(time.Minute)
		}
		wg.Wait() // selalu tunggu: goroutine tidak boleh memanggil t.Error setelah subtest selesai
	})
}

func TestSoal03KlienKurs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /kurs", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch q.Get("dari") + "/" + q.Get("ke") {
		case "USD/IDR":
			json.NewEncoder(w).Encode(map[string]float64{"kurs": 15500.5})
		case "A&B/C D": // memastikan query di-encode
			json.NewEncoder(w).Encode(map[string]float64{"kurs": 2})
		case "ERR/X":
			http.Error(w, "sedang pemeliharaan", http.StatusServiceUnavailable)
		case "BAD/X":
			w.Write([]byte("<html>bukan json</html>"))
		case "NOL/X":
			json.NewEncoder(w).Encode(map[string]float64{"kurs": 0})
		case "LAMBAT/X":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	k := &KlienKurs{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()

	cek := func(dari, ke string, want float64, wantErr string) {
		t.Helper()
		var got float64
		var err error
		if !aman(t, func() { got, err = k.Kurs(ctx, dari, ke) }) {
			return
		}
		if wantErr == "" {
			if err != nil || got != want {
				t.Errorf("Kurs(%q, %q) = %v, %v; mau %v, nil", dari, ke, got, err, want)
			}
			return
		}
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("Kurs(%q, %q) err = %v; mau error yang memuat %q", dari, ke, err, wantErr)
		}
	}
	cek("USD", "IDR", 15500.5, "")
	cek("A&B", "C D", 2, "")
	cek("ERR", "X", 0, "503")
	cek("BAD", "X", 0, " ")
	cek("NOL", "X", 0, " ")
	cek("TIDAK", "ADA", 0, "404")

	t.Run("ctx timeout", func(t *testing.T) {
		c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		mulai := time.Now()
		var err error
		aman(t, func() { _, err = k.Kurs(c, "LAMBAT", "X") })
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, mau context.DeadlineExceeded", err)
		}
		if d := time.Since(mulai); d > 2*time.Second {
			t.Errorf("Kurs menunggu %v; ctx harus menghentikan request", d)
		}
	})

	t.Run("HTTP nil", func(t *testing.T) {
		k2 := &KlienKurs{BaseURL: srv.URL}
		var got float64
		var err error
		aman(t, func() { got, err = k2.Kurs(ctx, "USD", "IDR") })
		if err != nil || got != 15500.5 {
			t.Errorf("dengan HTTP nil: %v, %v", got, err)
		}
	})
}

// ----- double lokal untuk Soal 4: func field & spy sederhana -----

type repoFunc struct {
	simpan   func(ctx context.Context, u User) error
	UserRepo // method lain: panic jika dipanggil (nil)
}

func (r repoFunc) Simpan(ctx context.Context, u User) error { return r.simpan(ctx, u) }

type mailerFunc func(ctx context.Context, e Email) error

func (f mailerFunc) Kirim(ctx context.Context, e Email) error { return f(ctx, e) }

type jamTetap time.Time

func (j jamTetap) Now() time.Time                         { return time.Time(j) }
func (j jamTetap) After(d time.Duration) <-chan time.Time { return nil }

func TestSoal04Layanan(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)

	type rekaman struct {
		simpan []User
		kirim  []Email
	}
	buat := func(errSimpan, errKirim error) (*Layanan, *rekaman) {
		rec := &rekaman{}
		l := &Layanan{
			Repo: repoFunc{simpan: func(_ context.Context, u User) error {
				rec.simpan = append(rec.simpan, u)
				return errSimpan
			}},
			Mail: mailerFunc(func(_ context.Context, e Email) error {
				rec.kirim = append(rec.kirim, e)
				return errKirim
			}),
			Jam: jamTetap(t0),
		}
		return l, rec
	}
	jalan := func(l *Layanan, email, nama string) (err error) {
		if !aman(t, func() { err = l.Daftar(ctx, email, nama) }) {
			return errors.New("panic")
		}
		return err
	}

	t.Run("sukses", func(t *testing.T) {
		l, rec := buat(nil, nil)
		if err := jalan(l, "  Budi@X.ID ", "Budi"); err != nil {
			t.Fatalf("Daftar: %v", err)
		}
		want := User{Email: "budi@x.id", Nama: "Budi", DibuatPada: t0}
		if len(rec.simpan) != 1 || rec.simpan[0] != want {
			t.Errorf("Repo.Simpan dipanggil dengan %+v, mau [%+v]", rec.simpan, want)
		}
		wantE := Email{Ke: "budi@x.id", Subjek: "Selamat datang", Isi: "Halo Budi!"}
		if len(rec.kirim) != 1 || rec.kirim[0] != wantE {
			t.Errorf("Mail.Kirim dipanggil dengan %+v, mau [%+v]", rec.kirim, wantE)
		}
	})
	t.Run("email tidak valid", func(t *testing.T) {
		l, rec := buat(nil, nil)
		if err := jalan(l, "bukan-email", "X"); !errors.Is(err, ErrEmailTidakValid) {
			t.Errorf("err = %v, mau ErrEmailTidakValid", err)
		}
		if len(rec.simpan)+len(rec.kirim) != 0 {
			t.Errorf("email tidak valid tidak boleh menyentuh Repo/Mail: simpan=%d kirim=%d", len(rec.simpan), len(rec.kirim))
		}
	})
	t.Run("duplikat", func(t *testing.T) {
		l, rec := buat(ErrDuplikat, nil)
		if err := jalan(l, "a@x.id", "A"); !errors.Is(err, ErrDuplikat) {
			t.Errorf("err = %v, mau membungkus ErrDuplikat", err)
		}
		if len(rec.kirim) != 0 {
			t.Error("email selamat datang tidak boleh dikirim jika Simpan gagal")
		}
	})
	t.Run("mail gagal", func(t *testing.T) {
		errSMTP := errors.New("smtp timeout")
		l, rec := buat(nil, errSMTP)
		if err := jalan(l, "a@x.id", "A"); !errors.Is(err, errSMTP) {
			t.Errorf("err = %v, mau membungkus %v", err, errSMTP)
		}
		if len(rec.simpan) != 1 {
			t.Error("user harus tetap disimpan sebelum email dikirim")
		}
	})
}
