package tablelab

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// rekamTB adalah test double untuk testing.TB: ia MEREKAM panggilan, bukan
// menggagalkan test sungguhan. Method yang tidak di-override akan panic
// (karena TB yang di-embed nil), jadi helper hanya boleh memakai method di bawah.
type rekamTB struct {
	testing.TB
	mu       sync.Mutex
	helper   int
	errorfs  []string
	fatalfs  []string
	cleanups []func()
	ctx      context.Context
}

func (r *rekamTB) Helper() { r.mu.Lock(); r.helper++; r.mu.Unlock() }
func (r *rekamTB) Errorf(f string, a ...any) {
	r.mu.Lock()
	r.errorfs = append(r.errorfs, fmt.Sprintf(f, a...))
	r.mu.Unlock()
}
func (r *rekamTB) Error(a ...any) { r.Errorf("%s", fmt.Sprint(a...)) }
func (r *rekamTB) Fatalf(f string, a ...any) {
	r.mu.Lock()
	r.fatalfs = append(r.fatalfs, fmt.Sprintf(f, a...))
	r.mu.Unlock()
}
func (r *rekamTB) Fatal(a ...any)           { r.Fatalf("%s", fmt.Sprint(a...)) }
func (r *rekamTB) Cleanup(f func())         { r.cleanups = append(r.cleanups, f) }
func (r *rekamTB) Context() context.Context { return r.ctx }
func (r *rekamTB) Name() string             { return "TestPalsu" }
func (r *rekamTB) Log(a ...any)             {}
func (r *rekamTB) Logf(f string, a ...any)  {}
func (r *rekamTB) Failed() bool             { return len(r.errorfs)+len(r.fatalfs) > 0 }
func (r *rekamTB) runCleanups() {
	for i := len(r.cleanups) - 1; i >= 0; i-- {
		r.cleanups[i]()
	}
}

func TestPemanasan01TabelAbs(t *testing.T) {
	tabel := TabelAbs()
	if len(tabel) == 0 {
		t.Fatal("TabelAbs mengembalikan tabel kosong")
	}
	for _, k := range tabel {
		if got := Abs(k.Input); got != k.Want {
			t.Errorf("kasus %q salah: Abs(%d) = %d, tapi Want = %d", k.Nama, k.Input, got, k.Want)
		}
	}
	for nama, f := range VarianAbs {
		ketahuan := slices.ContainsFunc(tabel, func(k KasusAbs) bool { return f(k.Input) != k.Want })
		if !ketahuan {
			t.Errorf("varian buggy %q lolos dari semua kasus; tambahkan kasus yang menangkapnya", nama)
		}
	}
}

func TestPemanasan02Helper(t *testing.T) {
	t.Run("SamaDengan beda", func(t *testing.T) {
		r := &rekamTB{}
		SamaDengan(r, 41, 42)
		if r.helper == 0 {
			t.Error("SamaDengan tidak memanggil t.Helper()")
		}
		if len(r.fatalfs) > 0 {
			t.Error("SamaDengan memakai Fatal; seharusnya Errorf supaya test tetap lanjut")
		}
		if len(r.errorfs) != 1 {
			t.Fatalf("SamaDengan(41, 42) harus memanggil Errorf tepat sekali, dapat %d", len(r.errorfs))
		}
		if msg := r.errorfs[0]; !strings.Contains(msg, "41") || !strings.Contains(msg, "42") {
			t.Errorf("pesan %q harus memuat got (41) dan want (42)", msg)
		}
	})
	t.Run("SamaDengan sama", func(t *testing.T) {
		r := &rekamTB{}
		SamaDengan(r, "go", "go")
		if r.Failed() {
			t.Errorf("SamaDengan(\"go\", \"go\") tidak boleh gagal: %v %v", r.errorfs, r.fatalfs)
		}
	})
	t.Run("TanpaError", func(t *testing.T) {
		r := &rekamTB{}
		TanpaError(r, nil)
		if r.Failed() {
			t.Error("TanpaError(nil) tidak boleh gagal")
		}
		TanpaError(r, errors.New("koneksi putus"))
		if r.helper == 0 {
			t.Error("TanpaError tidak memanggil t.Helper()")
		}
		if len(r.fatalfs) != 1 || len(r.errorfs) != 0 {
			t.Fatalf("TanpaError(err) harus memanggil Fatalf sekali (bukan Errorf); Fatalf=%d Errorf=%d", len(r.fatalfs), len(r.errorfs))
		}
		if !strings.Contains(r.fatalfs[0], "koneksi putus") {
			t.Errorf("pesan %q harus memuat error-nya", r.fatalfs[0])
		}
	})
}

func TestSoal01TabelSlug(t *testing.T) {
	tabel := TabelSlug()
	if len(tabel) == 0 {
		t.Fatal("TabelSlug mengembalikan tabel kosong")
	}
	seen := map[string]bool{}
	for _, k := range tabel {
		switch {
		case k.Nama == "":
			t.Errorf("kasus dengan Input %q tidak punya Nama", k.Input)
		case strings.ContainsFunc(k.Nama, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }):
			t.Errorf("Nama %q mengandung spasi (akan ditulis ulang jadi '_' oleh t.Run)", k.Nama)
		case seen[k.Nama]:
			t.Errorf("Nama %q dipakai lebih dari sekali (subtest kedua akan bernama %s#01)", k.Nama, k.Nama)
		}
		seen[k.Nama] = true
	}

	// Jalankan tabelmu terhadap implementasi yang benar, persis seperti table test sungguhan.
	for _, k := range tabel {
		t.Run(k.Nama, func(t *testing.T) {
			t.Parallel()
			if got := Slugify(k.Input); got != k.Want {
				t.Errorf("Slugify(%q) = %q, tapi Want di tabel = %q", k.Input, got, k.Want)
			}
		})
	}

	for nama, f := range VarianSlug {
		ketahuan := slices.ContainsFunc(tabel, func(k KasusSlug) bool { return f(k.Input) != k.Want })
		if !ketahuan {
			t.Errorf("varian buggy %q lolos dari semua kasus; tambahkan kasus yang menangkapnya", nama)
		}
	}
}

func TestSoal02SamaConfig(t *testing.T) {
	base := time.Date(2025, 3, 1, 10, 0, 0, 0, time.UTC)
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Now()
	mk := func() Config {
		return Config{
			Nama: "api", Port: 8080, Tags: []string{"a", "b"},
			Labels: map[string]string{"env": "prod"}, DibuatPada: base, Timeout: time.Second,
		}
	}
	tests := []struct {
		nama string
		ubah func(a, b *Config)
		want bool
	}{
		{"identik", func(a, b *Config) {}, true},
		{"nama beda", func(a, b *Config) { b.Nama = "web" }, false},
		{"port beda", func(a, b *Config) { b.Port = 9090 }, false},
		{"timeout beda", func(a, b *Config) { b.Timeout = 2 * time.Second }, false},
		{"tags nil vs kosong", func(a, b *Config) { a.Tags = nil; b.Tags = []string{} }, true},
		{"tags urutan beda", func(a, b *Config) { b.Tags = []string{"b", "a"} }, false},
		{"tags panjang beda", func(a, b *Config) { b.Tags = []string{"a"} }, false},
		{"tags isi beda", func(a, b *Config) { b.Tags = []string{"a", "c"} }, false},
		{"labels nil vs kosong", func(a, b *Config) { a.Labels = nil; b.Labels = map[string]string{} }, true},
		{"labels beda nilai", func(a, b *Config) { b.Labels = map[string]string{"env": "dev"} }, false},
		{"labels beda key", func(a, b *Config) { b.Labels = map[string]string{"env": "prod", "x": ""} }, false},
		{"labels kosong vs isi", func(a, b *Config) { a.Labels = nil; b.Labels = map[string]string{"x": ""} }, false},
		{"labels key hilang vs nilai kosong", func(a, b *Config) {
			a.Labels = map[string]string{"a": ""}
			b.Labels = map[string]string{"b": ""}
		}, false},
		{"waktu zona beda instant sama", func(a, b *Config) { b.DibuatPada = base.In(wib) }, true},
		{"waktu beda", func(a, b *Config) { b.DibuatPada = base.Add(time.Nanosecond) }, false},
		{"monotonic vs tanpa", func(a, b *Config) { a.DibuatPada = now; b.DibuatPada = now.Round(0) }, true},
		{"zero time", func(a, b *Config) { a.DibuatPada = time.Time{}; b.DibuatPada = time.Time{} }, true},
	}
	for _, tc := range tests {
		t.Run(tc.nama, func(t *testing.T) {
			a, b := mk(), mk()
			tc.ubah(&a, &b)
			if got := SamaConfig(a, b); got != tc.want {
				t.Errorf("SamaConfig = %v, mau %v\na = %+v\nb = %+v", got, tc.want, a, b)
			}
			if got := SamaConfig(b, a); got != tc.want {
				t.Errorf("SamaConfig tidak simetris: SamaConfig(b, a) = %v, mau %v", got, tc.want)
			}
		})
	}
}

func TestSoal03MulaiWorker(t *testing.T) {
	jalankan := func(t *testing.T, w *Worker) *rekamTB {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := &rekamTB{ctx: ctx}
		MulaiWorker(r, w)
		if r.helper == 0 {
			t.Error("MulaiWorker tidak memanggil t.Helper()")
		}
		if len(r.cleanups) == 0 {
			t.Fatal("MulaiWorker tidak mendaftarkan t.Cleanup")
		}
		deadline := time.Now().Add(2 * time.Second)
		for !w.Running() {
			if time.Now().After(deadline) {
				t.Fatal("w.Run tidak pernah dijalankan (atau tidak memakai goroutine)")
			}
			time.Sleep(time.Millisecond)
		}
		cancel() // meniru package testing: Context dibatalkan sebelum Cleanup
		selesai := make(chan struct{})
		go func() { r.runCleanups(); close(selesai) }()
		select {
		case <-selesai:
		case <-time.After(2 * time.Second):
			t.Fatal("Cleanup tidak selesai dalam 2 detik; apakah Run memakai t.Context()?")
		}
		if w.Running() {
			t.Error("Cleanup selesai tapi w.Run masih berjalan; Cleanup harus MENUNGGU Run selesai")
		}
		return r
	}

	t.Run("shutdown bersih", func(t *testing.T) {
		r := jalankan(t, &Worker{})
		if r.Failed() {
			t.Errorf("shutdown bersih tidak boleh melaporkan error: %v %v", r.errorfs, r.fatalfs)
		}
	})
	t.Run("shutdown gagal", func(t *testing.T) {
		r := jalankan(t, &Worker{ErrSaatBerhenti: errors.New("flush gagal")})
		if len(r.errorfs) != 1 || !strings.Contains(r.errorfs[0], "flush gagal") {
			t.Errorf("Run mengembalikan error: harus ada tepat satu Errorf yang memuat error itu, dapat %q", r.errorfs)
		}
	})
}

func TestSoal04NamaSubtest(t *testing.T) {
	inputs := [][]string{
		{"a b", "x", "x", ""},
		{"x", "x", "x", "y", "x"},
		{"", "", ""},
		{"tab\there", "baris\nbaru", "nul\x00", "é ok", "a/b", "  "},
		{"sama", "Sama", "sama"},
	}
	for _, in := range inputs {
		// Jawaban sebenarnya diambil dari t.Run itu sendiri.
		var want []string
		t.Run("acuan", func(t *testing.T) {
			parent := t.Name() + "/"
			for _, n := range in {
				t.Run(n, func(t *testing.T) {
					want = append(want, strings.TrimPrefix(t.Name(), parent))
				})
			}
		})
		got := NamaSubtest(in)
		if !slices.Equal(got, want) {
			t.Errorf("NamaSubtest(%q)\n dapat %q\n  mau %q", in, got, want)
		}
	}
}

func TestSoal05CocokRun(t *testing.T) {
	tests := []struct {
		pola, nama string
		want       bool
	}{
		{"", "TestApa/saja", true},
		{"Slug", "TestSlug", true},
		{"Slug", "TestSlugify/kosong", true},
		{"^Slug", "TestSlug", false},
		{"^TestSlug$", "TestSlugify", false},
		{"^TestSlug$", "TestSlug/apa_pun", true},
		{"TestSlug/kosong", "TestSlug", true}, // parent tetap jalan
		{"TestSlug/kosong", "TestSlug/kosong", true},
		{"TestSlug/kosong", "TestSlug/spasi", false},
		{"TestSlug/kosong", "TestLain/kosong", false},
		{"TestSlug/^a$", "TestSlug/ab", false},
		{"TestSlug/^a$", "TestSlug/a/dalam", true},
		{"/kosong", "TestApa/kosong", true},
		{"/kosong", "TestApa/isi", false},
		{"TestA//c", "TestA/x/c", true},
		{"TestA//c", "TestA/x/d", false},
		{"TestSlug/dua kata", "TestSlug/dua_kata", true},
		{"TestA|TestB", "TestB", true},
		{"TestA|TestB", "TestC", false},
		{"TestA/x|TestB/y", "TestB/y", true},
		{"TestA/x|TestB/y", "TestB/x", false},
		{"TestA/x|TestB/y", "TestA/x", true},
		{"Test(A|B)/x", "TestB/x", true},
		{"Test(A|B)/x", "TestB/y", false},
		{"Test[/|]", "Test|", true},
		{`Test\/x`, "Test/x", false}, // \/ tidak memecah, dan level "Test" tidak cocok dengan `Test\/x`
		{`Test\|x`, "Test|x", true},
		{`Test\|x`, "TestA", false},
		{"Test(", "Test(", false},
		{"Test/[", "Test/x", false},
		{"a/b/c/d", "a/b", true},
	}
	for _, tc := range tests {
		if got := CocokRun(tc.pola, tc.nama); got != tc.want {
			t.Errorf("CocokRun(%q, %q) = %v, mau %v", tc.pola, tc.nama, got, tc.want)
		}
	}
}
