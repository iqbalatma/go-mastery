package passwordlab

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// aman menjalankan f dan mengubah panic menjadi kegagalan test biasa.
func aman(t *testing.T, nama string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panic: %v", nama, r)
		}
	}()
	f()
}

func TestPemanasan01HashPassword(t *testing.T) {
	aman(t, "HashPassword", func() {
		h1, err := HashPassword("rahasia123", bcrypt.MinCost)
		if err != nil {
			t.Fatalf("HashPassword error: %v", err)
		}
		if !strings.HasPrefix(h1, "$2") || len(h1) != 60 {
			t.Fatalf("hash %q bukan format bcrypt (diawali $2, panjang 60)", h1)
		}
		if c, err := bcrypt.Cost([]byte(h1)); err != nil || c != bcrypt.MinCost {
			t.Errorf("cost hash = %d (err %v), mau %d", c, err, bcrypt.MinCost)
		}
		h2, _ := HashPassword("rahasia123", bcrypt.MinCost)
		if h1 == h2 {
			t.Error("dua hash untuk password yang sama harus berbeda (salt acak)")
		}
		if !CekPassword(h1, "rahasia123") || !CekPassword(h2, "rahasia123") {
			t.Error("CekPassword menolak password yang benar")
		}
		if CekPassword(h1, "rahasia124") || CekPassword(h1, "") {
			t.Error("CekPassword menerima password yang salah")
		}
		if CekPassword("bukan-hash", "rahasia123") || CekPassword("", "") {
			t.Error("CekPassword harus false untuk hash rusak")
		}

		// 72 byte masih boleh, 73 byte ditolak. Emoji 🔒 = 4 byte.
		if _, err := HashPassword(strings.Repeat("a", 72), bcrypt.MinCost); err != nil {
			t.Errorf("password 72 byte harus diterima, err = %v", err)
		}
		if _, err := HashPassword(strings.Repeat("a", 73), bcrypt.MinCost); !errors.Is(err, ErrPasswordTerlaluPanjang) {
			t.Errorf("password 73 byte: err = %v, mau ErrPasswordTerlaluPanjang", err)
		}
		if _, err := HashPassword(strings.Repeat("🔒", 19), bcrypt.MinCost); !errors.Is(err, ErrPasswordTerlaluPanjang) {
			t.Errorf("19 emoji (76 byte) harus ditolak, err = %v", err)
		}
		if _, err := HashPassword("x", 99); err == nil || errors.Is(err, ErrPasswordTerlaluPanjang) {
			t.Errorf("cost 99 harus menghasilkan error dari bcrypt, dapat %v", err)
		}
	})
}

func TestPemanasan02SamaKonstan(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"sk_live_abc123", "sk_live_abc123", true},
		{"sk_live_abc123", "sk_live_abc124", false},
		{"sk_live_abc123", "sk_live_abc12", false},
		{"", "", true},
		{"a", "", false},
		{"Rahasia", "rahasia", false},
	}
	for _, c := range cases {
		if got := SamaKonstan(c.a, c.b); got != c.want {
			t.Errorf("SamaKonstan(%q, %q) = %v, mau %v", c.a, c.b, got, c.want)
		}
	}
}

var paramUji = Argon2Params{Time: 1, MemoryKiB: 8 * 1024, Threads: 1, SaltLen: 16, KeyLen: 32}

func TestSoal01Argon2id(t *testing.T) {
	aman(t, "Argon2id", func() {
		enc, err := HashArgon2id("kopi-pahit", paramUji)
		if err != nil {
			t.Fatalf("HashArgon2id error: %v", err)
		}
		bagian := strings.Split(enc, "$")
		if len(bagian) != 6 || bagian[0] != "" || bagian[1] != "argon2id" || bagian[2] != "v=19" ||
			bagian[3] != "m=8192,t=1,p=1" {
			t.Fatalf("format salah: %q\nmau: $argon2id$v=19$m=8192,t=1,p=1$<salt>$<hash>", enc)
		}
		salt, err1 := base64.RawStdEncoding.DecodeString(bagian[4])
		key, err2 := base64.RawStdEncoding.DecodeString(bagian[5])
		if err1 != nil || err2 != nil || len(salt) != 16 || len(key) != 32 {
			t.Fatalf("salt/hash harus base64.RawStdEncoding, len 16/32; dapat salt=%d (%v) hash=%d (%v)",
				len(salt), err1, len(key), err2)
		}
		want := argon2.IDKey([]byte("kopi-pahit"), salt, 1, 8*1024, 1, 32)
		if string(want) != string(key) {
			t.Fatal("hash tidak sama dengan argon2.IDKey(password, salt, t, m, p, keyLen)")
		}
		enc2, _ := HashArgon2id("kopi-pahit", paramUji)
		if enc2 == enc {
			t.Error("dua hash password yang sama harus berbeda (salt acak)")
		}

		if ok, err := VerifikasiArgon2id(enc, "kopi-pahit"); !ok || err != nil {
			t.Errorf("Verifikasi password benar = %v, %v; mau true, nil", ok, err)
		}
		if ok, err := VerifikasiArgon2id(enc, "kopi-manis"); ok || err != nil {
			t.Errorf("Verifikasi password salah = %v, %v; mau false, nil", ok, err)
		}

		// Hash dengan parameter lain (dibuat langsung di test) harus bisa diverifikasi:
		// parameter dibaca dari string, bukan dari paramUji.
		fixedSalt := []byte("garam-tetap-1234")
		k := argon2.IDKey([]byte("teh"), fixedSalt, 2, 4096, 2, 24)
		lain := fmt.Sprintf("$argon2id$v=19$m=4096,t=2,p=2$%s$%s",
			base64.RawStdEncoding.EncodeToString(fixedSalt), base64.RawStdEncoding.EncodeToString(k))
		if ok, err := VerifikasiArgon2id(lain, "teh"); !ok || err != nil {
			t.Errorf("Verifikasi hash dengan m=4096,t=2,p=2,keyLen=24 = %v, %v; mau true, nil", ok, err)
		}

		rusak := []string{
			"",
			"$argon2id$v=19$m=8192,t=1,p=1$abc",
			strings.Replace(enc, "argon2id", "argon2i", 1),
			strings.Replace(enc, "v=19", "v=16", 1),
			strings.Replace(enc, "m=8192", "m=x", 1),
			bagian[0] + "$argon2id$v=19$m=8192,t=1,p=1$!!!$" + bagian[5],
			"$2a$10$abcdefghijklmnopqrstuuDdC1dX0bG2vZ3n3tqQ1Yb5p8rCw2v6",
		}
		for _, r := range rusak {
			ok, err := VerifikasiArgon2id(r, "kopi-pahit")
			if ok || !errors.Is(err, ErrFormatHash) {
				t.Errorf("Verifikasi(%q) = %v, %v; mau false, ErrFormatHash", r, ok, err)
			}
		}
	})
}

func TestSoal02VerifikasiDanUpgrade(t *testing.T) {
	aman(t, "VerifikasiDanUpgrade", func() {
		lama, _ := bcrypt.GenerateFromPassword([]byte("nasi-goreng"), bcrypt.MinCost)

		ok, baru, err := VerifikasiDanUpgrade(string(lama), "nasi-goreng", bcrypt.MinCost+1)
		if !ok || err != nil || baru == "" {
			t.Fatalf("password benar + cost naik = (%v, %q, %v); mau (true, hashBaru, nil)", ok, baru, err)
		}
		if c, _ := bcrypt.Cost([]byte(baru)); c != bcrypt.MinCost+1 {
			t.Errorf("cost hashBaru = %d, mau %d", c, bcrypt.MinCost+1)
		}
		if bcrypt.CompareHashAndPassword([]byte(baru), []byte("nasi-goreng")) != nil {
			t.Error("hashBaru tidak cocok dengan password")
		}

		ok, baru, err = VerifikasiDanUpgrade(string(lama), "nasi-goreng", bcrypt.MinCost)
		if !ok || err != nil || baru != "" {
			t.Errorf("cost sudah cukup = (%v, %q, %v); mau (true, \"\", nil)", ok, baru, err)
		}
		ok, baru, err = VerifikasiDanUpgrade(string(lama), "nasi-goreng", bcrypt.MinCost-1)
		if !ok || err != nil || baru != "" {
			t.Errorf("target lebih rendah = (%v, %q, %v); mau (true, \"\", nil), jangan turunkan cost", ok, baru, err)
		}
		ok, baru, err = VerifikasiDanUpgrade(string(lama), "mie-goreng", bcrypt.MinCost+1)
		if ok || err != nil || baru != "" {
			t.Errorf("password salah = (%v, %q, %v); mau (false, \"\", nil). Jangan upgrade sebelum terverifikasi", ok, baru, err)
		}
		ok, baru, err = VerifikasiDanUpgrade("bukan-hash", "nasi-goreng", bcrypt.MinCost+1)
		if ok || err == nil || baru != "" {
			t.Errorf("hash rusak = (%v, %q, %v); mau (false, \"\", error)", ok, baru, err)
		}
	})
}

func TestSoal03Pepper(t *testing.T) {
	aman(t, "Pepper", func() {
		pepper := []byte("pepper-dari-secret-manager")
		h, err := HashDenganPepper("sate-ayam", pepper, bcrypt.MinCost)
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if !CekDenganPepper(h, "sate-ayam", pepper) {
			t.Fatal("password + pepper benar ditolak")
		}
		if CekDenganPepper(h, "sate-kambing", pepper) {
			t.Error("password salah diterima")
		}
		if CekDenganPepper(h, "sate-ayam", []byte("pepper-lain")) {
			t.Error("pepper salah diterima")
		}
		if bcrypt.CompareHashAndPassword([]byte(h), []byte("sate-ayam")) == nil {
			t.Error("hash cocok dengan bcrypt(password) polos: pepper tidak dipakai")
		}
		if CekDenganPepper("bukan-hash", "sate-ayam", pepper) {
			t.Error("hash rusak harus false")
		}

		// Password panjang: 72 byte pertama sama, sisanya beda. Harus dibedakan.
		awal := strings.Repeat("x", 72)
		hp, err := HashDenganPepper(awal+"AAAA-ekor-pertama", pepper, bcrypt.MinCost)
		if err != nil {
			t.Fatalf("password 89 byte harus diterima lewat pepper, err = %v", err)
		}
		if !CekDenganPepper(hp, awal+"AAAA-ekor-pertama", pepper) {
			t.Error("password panjang yang benar ditolak")
		}
		if CekDenganPepper(hp, awal+"BBBB-ekor-kedua", pepper) {
			t.Error("password panjang yang hanya sama di 72 byte pertama diterima: masih terpotong")
		}
	})
}

func TestSoal04LoginTanpaEnumerasi(t *testing.T) {
	aman(t, "Login", func() {
		hashAni, _ := bcrypt.GenerateFromPassword([]byte("ani-123"), bcrypt.MinCost)
		var mu sync.Mutex
		var panggilan [][]byte
		a := &Autentikator{
			Users: map[string]string{"ani@contoh.id": string(hashAni)},
			Compare: func(h, p []byte) error {
				mu.Lock()
				panggilan = append(panggilan, append([]byte(nil), h...))
				mu.Unlock()
				return bcrypt.CompareHashAndPassword(h, p)
			},
		}
		reset := func() int {
			mu.Lock()
			defer mu.Unlock()
			n := len(panggilan)
			panggilan = nil
			return n
		}

		if err := a.Login("ani@contoh.id", "ani-123"); err != nil {
			t.Errorf("login benar: err = %v", err)
		}
		if n := reset(); n != 1 {
			t.Errorf("login benar memanggil Compare %d kali, mau 1", n)
		}
		if err := a.Login("ani@contoh.id", "salah"); err != ErrLoginGagal {
			t.Errorf("password salah: err = %v, mau ErrLoginGagal persis", err)
		}
		reset()

		err := a.Login("tidak-ada@contoh.id", "apa-saja")
		if err != ErrLoginGagal {
			t.Errorf("email tidak terdaftar: err = %v, mau ErrLoginGagal persis (pesan sama)", err)
		}
		mu.Lock()
		got := panggilan
		mu.Unlock()
		if len(got) != 1 {
			t.Fatalf("email tidak terdaftar memanggil Compare %d kali, mau 1 (supaya waktunya sama)", len(got))
		}
		if _, err := bcrypt.Cost(got[0]); err != nil {
			t.Errorf("hash dummy bukan hash bcrypt valid (%v): bcrypt akan return cepat dan waktunya bocor", err)
		}
		if err := a.Login("tidak-ada@contoh.id", ""); err != ErrLoginGagal {
			t.Errorf("password kosong ke email tidak terdaftar harus ErrLoginGagal, dapat %v", err)
		}
		reset()

		// Compare nil → bcrypt asli. Dipanggil paralel untuk -race.
		b := &Autentikator{Users: map[string]string{"ani@contoh.id": string(hashAni)}}
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						errs[i] = fmt.Errorf("panic: %v", r)
					}
				}()
				if i%2 == 0 {
					errs[i] = b.Login("ani@contoh.id", "ani-123")
				} else if e := b.Login("x@contoh.id", "ani-123"); e != ErrLoginGagal {
					errs[i] = fmt.Errorf("email tidak ada: %v", e)
				}
			}()
		}
		wg.Wait()
		for i, e := range errs {
			if e != nil {
				t.Errorf("Login paralel #%d (Compare nil): %v", i, e)
			}
		}
	})
}

type jamPalsu struct {
	mu sync.Mutex
	t  time.Time
}

func (j *jamPalsu) Now() time.Time       { j.mu.Lock(); defer j.mu.Unlock(); return j.t }
func (j *jamPalsu) Maju(d time.Duration) { j.mu.Lock(); j.t = j.t.Add(d); j.mu.Unlock() }

func TestSoal05ResetToken(t *testing.T) {
	aman(t, "ResetStore", func() {
		jam := &jamPalsu{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
		s := NewResetStore(30*time.Minute, jam.Now)

		tok, err := s.Buat("user-1")
		if err != nil || len(tok) < 22 {
			t.Fatalf("Buat = %q, %v; token minimal 22 karakter (128 bit)", tok, err)
		}
		sum := sha256.Sum256([]byte(tok))
		kunci := hex.EncodeToString(sum[:])
		s.mu.Lock()
		e, ada := s.data[kunci]
		_, mentah := s.data[tok]
		jumlah := len(s.data)
		s.mu.Unlock()
		if mentah {
			t.Fatal("token mentah tersimpan sebagai key: bocor jika database bocor")
		}
		if !ada || e.UserID != "user-1" || !e.Kadaluarsa.Equal(jam.Now().Add(30*time.Minute)) {
			t.Fatalf("data[hex(sha256(token))] = %+v (ada=%v), mau UserID user-1, Kadaluarsa now+30m", e, ada)
		}
		if jumlah != 1 {
			t.Errorf("len(data) = %d, mau 1", jumlah)
		}

		uid, err := s.Pakai(tok)
		if uid != "user-1" || err != nil {
			t.Fatalf("Pakai pertama = %q, %v; mau user-1, nil", uid, err)
		}
		if _, err := s.Pakai(tok); !errors.Is(err, ErrTokenTidakValid) {
			t.Errorf("Pakai kedua: err = %v, mau ErrTokenTidakValid (sekali pakai)", err)
		}
		if _, err := s.Pakai("token-karangan"); !errors.Is(err, ErrTokenTidakValid) {
			t.Errorf("token tidak dikenal: err = %v, mau ErrTokenTidakValid", err)
		}

		// Kadaluarsa: tepat di batas sudah tidak berlaku.
		tok2, _ := s.Buat("user-2")
		jam.Maju(30 * time.Minute)
		if _, err := s.Pakai(tok2); !errors.Is(err, ErrTokenKadaluarsa) {
			t.Errorf("token lewat 30 menit: err = %v, mau ErrTokenKadaluarsa", err)
		}
		if _, err := s.Pakai(tok2); !errors.Is(err, ErrTokenTidakValid) {
			t.Errorf("token kadaluarsa harus dihapus; Pakai berikutnya err = %v, mau ErrTokenTidakValid", err)
		}
		tok3, _ := s.Buat("user-3")
		jam.Maju(30*time.Minute - time.Nanosecond)
		if uid, err := s.Pakai(tok3); uid != "user-3" || err != nil {
			t.Errorf("1ns sebelum kadaluarsa = %q, %v; mau user-3, nil", uid, err)
		}

		// Token baru membatalkan token lama milik user yang sama.
		lama, _ := s.Buat("user-4")
		baru, _ := s.Buat("user-4")
		if lama == baru {
			t.Fatal("dua token harus berbeda")
		}
		if _, err := s.Pakai(lama); !errors.Is(err, ErrTokenTidakValid) {
			t.Errorf("token lama setelah token baru dibuat: err = %v, mau ErrTokenTidakValid", err)
		}
		if uid, err := s.Pakai(baru); uid != "user-4" || err != nil {
			t.Errorf("token baru = %q, %v; mau user-4, nil", uid, err)
		}

		// Keunikan & paralel (-race).
		var wg sync.WaitGroup
		toks := make([]string, 50)
		for i := range toks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { recover() }()
				toks[i], _ = s.Buat(fmt.Sprintf("u%d", i))
			}()
		}
		wg.Wait()
		seen := map[string]bool{}
		for _, tk := range toks {
			if tk == "" || seen[tk] {
				t.Fatalf("token kosong atau duplikat: %q", tk)
			}
			seen[tk] = true
		}
		var berhasil sync.WaitGroup
		hasil := make([]error, 10)
		for i := range hasil {
			berhasil.Add(1)
			go func() {
				defer berhasil.Done()
				defer func() { recover() }()
				_, hasil[i] = s.Pakai(toks[0])
			}()
		}
		berhasil.Wait()
		sukses := 0
		for _, e := range hasil {
			if e == nil {
				sukses++
			}
		}
		if sukses != 1 {
			t.Errorf("token yang sama dipakai 10x paralel: %d berhasil, mau tepat 1", sukses)
		}
	})
}
