package sessionlab

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func aman(t *testing.T, nama string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s panic: %v", nama, r)
		}
	}()
	f()
}

var b64 = base64.RawURLEncoding

type jamPalsu struct {
	mu sync.Mutex
	t  time.Time
}

func (j *jamPalsu) Now() time.Time       { j.mu.Lock(); defer j.mu.Unlock(); return j.t }
func (j *jamPalsu) Maju(d time.Duration) { j.mu.Lock(); j.t = j.t.Add(d); j.mu.Unlock() }

func TestPemanasan01CookieSesi(t *testing.T) {
	c := BuatCookieSesi("abc123", 90*time.Minute+30*time.Second)
	if c == nil {
		t.Fatal("BuatCookieSesi mengembalikan nil")
	}
	if c.Name != "sid" || c.Value != "abc123" || c.Path != "/" {
		t.Errorf("Name/Value/Path = %q/%q/%q, mau sid/abc123//", c.Name, c.Value, c.Path)
	}
	if c.MaxAge != 5430 {
		t.Errorf("MaxAge = %d, mau 5430 (detik)", c.MaxAge)
	}
	if !c.HttpOnly {
		t.Error("HttpOnly harus true: JavaScript (dan XSS) tidak boleh membaca session ID")
	}
	if !c.Secure {
		t.Error("Secure harus true: cookie hanya dikirim lewat HTTPS")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, mau Lax", c.SameSite)
	}
	if c.Domain != "" {
		t.Errorf("Domain = %q, mau kosong (host-only)", c.Domain)
	}
	if err := c.Valid(); err != nil {
		t.Errorf("cookie tidak valid: %v", err)
	}
	s := c.String()
	for _, w := range []string{"HttpOnly", "Secure", "SameSite=Lax", "Max-Age=5430"} {
		if !strings.Contains(s, w) {
			t.Errorf("Set-Cookie %q tidak memuat %q", s, w)
		}
	}
}

func TestPemanasan02BacaPayload(t *testing.T) {
	aman(t, "BacaPayload", func() {
		h := b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
		p := b64.EncodeToString([]byte(`{"sub":"user-42","admin":true,"exp":1767225600,"nama":"Ani?>"}`))
		m, err := BacaPayload(h + "." + p + ".tanda-tangan-tidak-dicek")
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if m["sub"] != "user-42" || m["admin"] != true || m["exp"] != float64(1767225600) || m["nama"] != "Ani?>" {
			t.Errorf("payload = %v", m)
		}
		pStd := base64.StdEncoding.EncodeToString([]byte(`{"a":"??>"}`)) // mengandung '+' / '=' → bukan base64url
		rusak := []string{
			"",
			"satu.dua",
			h + "." + p,
			h + "." + p + ".x.y",
			h + ".!!!." + "sig",
			h + "." + pStd + ".sig",
			h + "." + b64.EncodeToString([]byte("bukan json")) + ".sig",
		}
		for _, r := range rusak {
			if _, err := BacaPayload(r); err == nil {
				t.Errorf("BacaPayload(%q) harus error", r)
			}
		}
	})
}

func TestSoal01SessionStore(t *testing.T) {
	aman(t, "SessionStore", func() {
		jam := &jamPalsu{t: time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)}
		s := NewSessionStore(30*time.Minute, 8*time.Hour, jam.Now)

		id := s.Buat("ani")
		if len(id) < 22 {
			t.Fatalf("session ID %q terlalu pendek (minimal 128 bit acak)", id)
		}
		if uid, ok := s.Ambil(id); !ok || uid != "ani" {
			t.Fatalf("Ambil = %q,%v; mau ani,true", uid, ok)
		}
		if _, ok := s.Ambil("tidak-ada"); ok {
			t.Error("session tidak ada harus false")
		}

		// Sliding: dipakai tiap 20 menit tetap hidup.
		for range 5 {
			jam.Maju(20 * time.Minute)
			if _, ok := s.Ambil(id); !ok {
				t.Fatal("session yang aktif dipakai tiap 20 menit tidak boleh idle-timeout")
			}
		}
		// Idle: tepat 30 menit tidak dipakai → mati.
		jam.Maju(30 * time.Minute)
		if _, ok := s.Ambil(id); ok {
			t.Error("session tidak dipakai 30 menit harus kadaluarsa (idle)")
		}
		s.mu.Lock()
		_, masih := s.data[id]
		s.mu.Unlock()
		if masih {
			t.Error("session kadaluarsa harus dihapus dari data")
		}

		// Absolute: walau aktif, mati setelah 8 jam.
		id2 := s.Buat("budi")
		for i := range 24 {
			jam.Maju(20 * time.Minute)
			_, ok := s.Ambil(id2)
			if i < 23 && !ok {
				t.Fatalf("session mati terlalu cepat di menit ke-%d", (i+1)*20)
			}
			if i == 23 && ok {
				t.Error("session aktif harus mati tepat setelah 8 jam (absolute timeout)")
			}
		}

		// Regenerasi.
		jam.Maju(time.Minute)
		lama := s.Buat("caca")
		jam.Maju(10 * time.Minute)
		baru, ok := s.Regenerasi(lama)
		if !ok || baru == "" || baru == lama {
			t.Fatalf("Regenerasi = %q,%v; mau ID baru yang berbeda", baru, ok)
		}
		if _, ok := s.Ambil(lama); ok {
			t.Error("ID lama harus tidak berlaku setelah Regenerasi")
		}
		if uid, ok := s.Ambil(baru); !ok || uid != "caca" {
			t.Errorf("ID baru = %q,%v; mau caca,true", uid, ok)
		}
		s.mu.Lock()
		e := s.data[baru]
		s.mu.Unlock()
		if e == nil || !e.Dibuat.Equal(jam.Now().Add(-10*time.Minute)) {
			t.Error("Regenerasi harus mempertahankan waktu Dibuat (absolute timeout tidak boleh di-reset)")
		}
		if _, ok := s.Regenerasi("tidak-ada"); ok {
			t.Error("Regenerasi session tidak ada harus false")
		}

		// Logout semua perangkat.
		a1, a2 := s.Buat("dodi"), s.Buat("dodi")
		lain := s.Buat("eka")
		if n := s.HapusSemuaMilik("dodi"); n != 2 {
			t.Errorf("HapusSemuaMilik = %d, mau 2", n)
		}
		_, ok1 := s.Ambil(a1)
		_, ok2 := s.Ambil(a2)
		_, ok3 := s.Ambil(lain)
		if ok1 || ok2 || !ok3 {
			t.Errorf("setelah HapusSemuaMilik(dodi): a1=%v a2=%v eka=%v; mau false false true", ok1, ok2, ok3)
		}

		// Unik & paralel.
		var wg sync.WaitGroup
		ids := make([]string, 50)
		for i := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { recover() }()
				ids[i] = s.Buat("x")
				s.Ambil(ids[i])
			}()
		}
		wg.Wait()
		seen := map[string]bool{}
		for _, v := range ids {
			if v == "" || seen[v] {
				t.Fatalf("session ID kosong/duplikat: %q", v)
			}
			seen[v] = true
		}
	})
}

func jwtManual(t *testing.T, header string, c Claims, key []byte, h func() hash.Hash) string {
	t.Helper()
	p, _ := json.Marshal(c)
	si := b64.EncodeToString([]byte(header)) + "." + b64.EncodeToString(p)
	m := hmac.New(h, key)
	m.Write([]byte(si))
	return si + "." + b64.EncodeToString(m.Sum(nil))
}

const hdrHS256 = `{"alg":"HS256","typ":"JWT"}`

func TestSoal02SignHS256(t *testing.T) {
	aman(t, "SignHS256", func() {
		key := []byte("kunci-rahasia-minimal-32-byte!!!")
		c := Claims{Sub: "user-42", Iss: "auth.contoh.id", Aud: "api", Exp: 1767225600, Iat: 1767222000}
		got, err := SignHS256(c, key)
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		want := jwtManual(t, hdrHS256, c, key, sha256.New)
		if got != want {
			t.Fatalf("token salah\ndapat: %s\nmau:   %s", got, want)
		}
		if strings.ContainsAny(got, "=+/") {
			t.Error("token tidak boleh memuat '=', '+', atau '/': pakai base64.RawURLEncoding")
		}
		if want2 := jwtManual(t, hdrHS256, c, []byte("kunci-lain"), sha256.New); got == want2 {
			t.Error("signature tidak bergantung pada key")
		}
	})
}

func TestSoal03VerifyHS256(t *testing.T) {
	aman(t, "VerifyHS256", func() {
		key := []byte("kunci-rahasia-minimal-32-byte!!!")
		sekarang := time.Unix(1767222000, 0)
		c := Claims{Sub: "user-42", Iss: "auth.contoh.id", Aud: "api", Exp: 1767222000 + 900, Iat: 1767222000}
		v := Validasi{Sekarang: sekarang, Leeway: 30 * time.Second, Issuer: "auth.contoh.id", Audience: "api"}
		tok := jwtManual(t, hdrHS256, c, key, sha256.New)

		got, err := VerifyHS256(tok, key, v)
		if err != nil || got != c {
			t.Fatalf("token valid: %+v, %v; mau %+v, nil", got, err, c)
		}

		cek := func(nama, token string, k []byte, val Validasi, want error) {
			t.Helper()
			_, err := VerifyHS256(token, k, val)
			if !errors.Is(err, want) {
				t.Errorf("%s: err = %v, mau %v", nama, err, want)
			}
		}

		bag := strings.Split(tok, ".")
		cek("2 bagian", bag[0]+"."+bag[1], key, v, ErrTokenRusak)
		cek("header bukan base64", "!!!."+bag[1]+"."+bag[2], key, v, ErrTokenRusak)
		cek("header bukan JSON", b64.EncodeToString([]byte("halo"))+"."+bag[1]+"."+bag[2], key, v, ErrTokenRusak)

		// alg none: header none, signature kosong.
		none := b64.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + bag[1] + "."
		cek("alg none", none, key, v, ErrAlgTidakDidukung)
		noneUp := b64.EncodeToString([]byte(`{"alg":"None"}`)) + "." + bag[1] + "."
		cek("alg None", noneUp, key, v, ErrAlgTidakDidukung)
		cek("alg HS512 (ditandatangani benar)", jwtManual(t, `{"alg":"HS512","typ":"JWT"}`, c, key, sha512.New), key, v, ErrAlgTidakDidukung)
		cek("alg RS256", jwtManual(t, `{"alg":"RS256","typ":"JWT"}`, c, key, sha256.New), key, v, ErrAlgTidakDidukung)
		cek("alg hs256", jwtManual(t, `{"alg":"hs256","typ":"JWT"}`, c, key, sha256.New), key, v, ErrAlgTidakDidukung)

		cek("key salah", tok, []byte("kunci-lain"), v, ErrSignature)
		palsu := c
		palsu.Sub = "admin"
		pp, _ := json.Marshal(palsu)
		cek("payload diubah", bag[0]+"."+b64.EncodeToString(pp)+"."+bag[2], key, v, ErrSignature)
		cek("signature kosong", bag[0]+"."+bag[1]+".", key, v, ErrSignature)

		// Payload rusak tapi ditandatangani benar → ErrTokenRusak (setelah signature lolos).
		sp := bag[0] + "." + b64.EncodeToString([]byte("bukan json"))
		m := hmac.New(sha256.New, key)
		m.Write([]byte(sp))
		cek("payload bukan JSON", sp+"."+b64.EncodeToString(m.Sum(nil)), key, v, ErrTokenRusak)
		tanpaExp := c
		tanpaExp.Exp = 0
		cek("tanpa exp", jwtManual(t, hdrHS256, tanpaExp, key, sha256.New), key, v, ErrTokenRusak)

		// Waktu & leeway (30 detik).
		at := func(d time.Duration) Validasi { w := v; w.Sekarang = sekarang.Add(d); return w }
		if _, err := VerifyHS256(tok, key, at(900*time.Second+29*time.Second)); err != nil {
			t.Errorf("29 detik setelah exp masih dalam leeway: err = %v", err)
		}
		cek("tepat exp+leeway", tok, key, at(930*time.Second), ErrKadaluarsa)
		tanpaLeeway := at(900 * time.Second)
		tanpaLeeway.Leeway = 0
		cek("tepat exp tanpa leeway", tok, key, tanpaLeeway, ErrKadaluarsa)

		nbf := c
		nbf.Nbf = 1767222000 + 60
		tn := jwtManual(t, hdrHS256, nbf, key, sha256.New)
		cek("nbf 60 detik lagi", tn, key, v, ErrBelumBerlaku)
		if _, err := VerifyHS256(tn, key, at(30*time.Second)); err != nil {
			t.Errorf("nbf - leeway sudah tercapai: err = %v", err)
		}

		cek("iss lain", jwtManual(t, hdrHS256, Claims{Sub: "x", Iss: "evil", Aud: "api", Exp: c.Exp}, key, sha256.New), key, v, ErrIssuer)
		cek("aud lain", jwtManual(t, hdrHS256, Claims{Sub: "x", Iss: "auth.contoh.id", Aud: "billing", Exp: c.Exp}, key, sha256.New), key, v, ErrAudience)
		bebas := v
		bebas.Issuer, bebas.Audience = "", ""
		if _, err := VerifyHS256(jwtManual(t, hdrHS256, Claims{Sub: "x", Exp: c.Exp}, key, sha256.New), key, bebas); err != nil {
			t.Errorf("Issuer/Audience kosong di Validasi tidak boleh dicek: err = %v", err)
		}
	})
}

func TestSoal04SignedCookie(t *testing.T) {
	aman(t, "SignedCookie", func() {
		key := []byte("kunci-cookie")
		for _, val := range []string{"user-42", "a.b=c;d", "", "🍪 kue"} {
			s := TandatanganiCookie("prefs", val, key)
			if strings.ContainsAny(s, " ;,\"=") || s == "" {
				t.Errorf("nilai cookie %q memuat karakter yang tidak aman untuk cookie / kosong", s)
			}
			got, err := VerifikasiCookie("prefs", s, key)
			if err != nil || got != val {
				t.Errorf("round-trip %q = %q, %v", val, got, err)
			}
		}
		s := TandatanganiCookie("prefs", "tema=gelap", key)
		want := b64.EncodeToString([]byte("tema=gelap"))
		m := hmac.New(sha256.New, key)
		m.Write([]byte("prefs=tema=gelap"))
		want += "." + b64.EncodeToString(m.Sum(nil))
		if s != want {
			t.Errorf("format salah\ndapat %s\nmau   %s", s, want)
		}

		bag := strings.SplitN(s, ".", 2)
		palsu := b64.EncodeToString([]byte("tema=terang")) + "." + bag[1]
		cases := map[string]struct{ name, val string }{
			"nilai diganti":           {"prefs", palsu},
			"dipindah ke cookie lain": {"role", s},
			"tanpa titik":             {"prefs", bag[0]},
			"base64 rusak":            {"prefs", "!!!." + bag[1]},
			"signature dipotong":      {"prefs", s[:len(s)-2]},
			"kosong":                  {"prefs", ""},
		}
		for nama, c := range cases {
			if got, err := VerifikasiCookie(c.name, c.val, key); !errors.Is(err, ErrCookieTidakValid) {
				t.Errorf("%s: = %q, %v; mau ErrCookieTidakValid", nama, got, err)
			}
		}
		if _, err := VerifikasiCookie("prefs", s, []byte("kunci-lain")); !errors.Is(err, ErrCookieTidakValid) {
			t.Error("key lain harus ditolak")
		}
	})
}

func TestSoal05RefreshRotation(t *testing.T) {
	aman(t, "RefreshStore", func() {
		s := NewRefreshStore()
		r1 := s.Terbitkan("ani")
		if len(r1) < 22 {
			t.Fatalf("refresh token %q terlalu pendek", r1)
		}
		sum := sha256.Sum256([]byte(r1))
		s.mu.Lock()
		_, adaHash := s.token[hex.EncodeToString(sum[:])]
		_, adaMentah := s.token[r1]
		s.mu.Unlock()
		if !adaHash || adaMentah {
			t.Fatal("token harus disimpan dengan key hex(SHA-256(token)), bukan token mentah")
		}

		r2, uid, err := s.Rotasi(r1)
		if err != nil || uid != "ani" || r2 == "" || r2 == r1 {
			t.Fatalf("Rotasi(r1) = %q,%q,%v; mau token baru, ani, nil", r2, uid, err)
		}
		r3, _, err := s.Rotasi(r2)
		if err != nil || r3 == "" {
			t.Fatalf("Rotasi(r2) = %q, %v", r3, err)
		}
		if _, _, err := s.Rotasi("karangan"); !errors.Is(err, ErrRefreshTidakValid) {
			t.Errorf("token tidak dikenal: err = %v, mau ErrRefreshTidakValid", err)
		}

		// Keluarga lain milik user lain tidak terpengaruh.
		b1 := s.Terbitkan("budi")

		// Pencuri memakai r1 (sudah dirotasi) → reuse.
		if _, _, err := s.Rotasi(r1); !errors.Is(err, ErrReuseTerdeteksi) {
			t.Fatalf("pakai ulang r1: err = %v, mau ErrReuseTerdeteksi", err)
		}
		if _, _, err := s.Rotasi(r3); !errors.Is(err, ErrRefreshTidakValid) {
			t.Errorf("setelah reuse, token terbaru keluarga (r3) harus ditolak: err = %v", err)
		}
		if _, _, err := s.Rotasi(r1); !errors.Is(err, ErrRefreshTidakValid) {
			t.Errorf("keluarga sudah dicabut: err = %v, mau ErrRefreshTidakValid", err)
		}
		if _, uid, err := s.Rotasi(b1); err != nil || uid != "budi" {
			t.Errorf("keluarga budi tidak boleh ikut dicabut: %q, %v", uid, err)
		}

		// Login baru ani → keluarga baru, berfungsi.
		a1 := s.Terbitkan("ani")
		if _, _, err := s.Rotasi(a1); err != nil {
			t.Errorf("keluarga baru setelah login ulang harus berfungsi: %v", err)
		}

		// Paralel: token yang sama dirotasi 10x bersamaan → tepat 1 sukses.
		x := s.Terbitkan("paralel")
		var wg sync.WaitGroup
		errs := make([]error, 10)
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { recover() }()
				_, _, errs[i] = s.Rotasi(x)
			}()
		}
		wg.Wait()
		ok := 0
		for _, e := range errs {
			if e == nil {
				ok++
			}
		}
		if ok != 1 {
			t.Errorf("rotasi paralel token yang sama: %d sukses, mau tepat 1", ok)
		}
	})
}
