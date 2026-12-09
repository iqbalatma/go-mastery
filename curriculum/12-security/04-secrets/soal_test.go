package secretlab

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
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

func envDari(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

const rahasia = "p4ssw0rd-sangat-rahasia"

func TestPemanasan01Secret(t *testing.T) {
	aman(t, "Secret", func() {
		s := NewSecret(rahasia)
		if s.Reveal() != rahasia {
			t.Fatalf("Reveal = %q", s.Reveal())
		}
		type cfg struct {
			User string
			Pass Secret
		}
		c := cfg{User: "app", Pass: s}
		cek := func(nama, out string) {
			t.Helper()
			if strings.Contains(out, rahasia) {
				t.Errorf("%s membocorkan secret: %s", nama, out)
			}
			if !strings.Contains(out, "[REDACTED]") {
				t.Errorf("%s harus memuat [REDACTED]: %s", nama, out)
			}
		}
		cek("%v", fmt.Sprintf("%v", s))
		cek("%s", fmt.Sprintf("%s", s))
		cek("%+v struct", fmt.Sprintf("%+v", c))
		cek("%#v", fmt.Sprintf("%#v", s))
		if got := fmt.Sprintf("%#v", s); got != "secretlab.Secret([REDACTED])" {
			t.Errorf("%%#v = %q, mau secretlab.Secret([REDACTED])", got)
		}
		cek("Println", fmt.Sprintln("koneksi:", s))

		b, err := json.Marshal(c)
		if err != nil {
			t.Fatalf("json: %v", err)
		}
		cek("json", string(b))
		if string(b) != `{"User":"app","Pass":"[REDACTED]"}` {
			t.Errorf("json = %s", b)
		}

		var buf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&buf, nil))
		log.Info("mulai", "db_pass", s, slog.Group("cfg", "pass", s))
		cek("slog JSON", buf.String())
		buf.Reset()
		slog.New(slog.NewTextHandler(&buf, nil)).Info("mulai", "db_pass", s)
		cek("slog text", buf.String())
	})
}

func TestPemanasan02BacaSecret(t *testing.T) {
	aman(t, "BacaSecret", func() {
		dir := t.TempDir()
		f := filepath.Join(dir, "jwt_key")
		os.WriteFile(f, []byte("dari-file\n"), 0o600)
		fcrlf := filepath.Join(dir, "crlf")
		os.WriteFile(fcrlf, []byte("dari-windows\r\n"), 0o600)
		fkosong := filepath.Join(dir, "kosong")
		os.WriteFile(fkosong, []byte("\n"), 0o600)

		cases := []struct {
			nama string
			env  map[string]string
			want string
		}{
			{"env biasa", map[string]string{"JWT_KEY": "dari-env"}, "dari-env"},
			{"_FILE", map[string]string{"JWT_KEY_FILE": f}, "dari-file"},
			{"_FILE didahulukan", map[string]string{"JWT_KEY": "dari-env", "JWT_KEY_FILE": f}, "dari-file"},
			{"CRLF", map[string]string{"JWT_KEY_FILE": fcrlf}, "dari-windows"},
			{"_FILE kosong diabaikan", map[string]string{"JWT_KEY": "dari-env", "JWT_KEY_FILE": ""}, "dari-env"},
		}
		for _, c := range cases {
			s, err := BacaSecret("JWT_KEY", envDari(c.env))
			if err != nil || s.Reveal() != c.want {
				t.Errorf("%s: = %q, %v; mau %q", c.nama, s.Reveal(), err, c.want)
			}
		}
		for nama, env := range map[string]map[string]string{
			"tidak ada":   {},
			"kosong":      {"JWT_KEY": ""},
			"file kosong": {"JWT_KEY_FILE": fkosong},
		} {
			_, err := BacaSecret("JWT_KEY", envDari(env))
			if !errors.Is(err, ErrSecretKosong) || !strings.Contains(err.Error(), "JWT_KEY") {
				t.Errorf("%s: err = %v, mau ErrSecretKosong yang menyebut JWT_KEY", nama, err)
			}
		}
		_, err := BacaSecret("JWT_KEY", envDari(map[string]string{"JWT_KEY_FILE": filepath.Join(dir, "tidak-ada")}))
		if err == nil || errors.Is(err, ErrSecretKosong) || !strings.Contains(err.Error(), "JWT_KEY_FILE") {
			t.Errorf("file tidak ada: err = %v, mau error baca file yang menyebut JWT_KEY_FILE", err)
		}
	})
}

func jumlahError(err error) int {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		return len(j.Unwrap())
	}
	if err != nil {
		return 1
	}
	return 0
}

func TestSoal01MuatConfig(t *testing.T) {
	aman(t, "MuatConfig", func() {
		key32 := strings.Repeat("k", 32)
		dsn := "postgres://app:" + rahasia + "@db.internal:5432/app"
		c, err := MuatConfig(envDari(map[string]string{"DATABASE_URL": dsn, "JWT_KEY": key32}))
		if err != nil {
			t.Fatalf("config minimal valid: %v", err)
		}
		if c.Port != 8080 || c.Env != "dev" || c.DatabaseURL.Reveal() != dsn || c.JWTKey.Reveal() != key32 {
			t.Errorf("default salah: %+v (db=%q)", c, c.DatabaseURL.Reveal())
		}
		if out := fmt.Sprintf("%+v", c); strings.Contains(out, rahasia) || strings.Contains(out, key32) {
			t.Errorf("mencetak Config membocorkan secret: %s", out)
		}

		dir := t.TempDir()
		kf := filepath.Join(dir, "jwt")
		os.WriteFile(kf, []byte(key32+"\n"), 0o600)
		c, err = MuatConfig(envDari(map[string]string{
			"PORT": "443", "ENV": "prod", "DATABASE_URL": "postgresql://u:p@h/db", "JWT_KEY_FILE": kf,
			"TLS_CERT_FILE": "/etc/tls/cert.pem", "TLS_KEY_FILE": "/etc/tls/key.pem",
		}))
		if err != nil || c.Port != 443 || c.Env != "prod" || c.JWTKey.Reveal() != key32 || c.TLSCertFile != "/etc/tls/cert.pem" || c.TLSKeyFile != "/etc/tls/key.pem" {
			t.Errorf("config prod: %+v, %v", c, err)
		}

		cases := []struct {
			nama  string
			env   map[string]string
			jml   int
			sebut []string
		}{
			{"kosong semua", map[string]string{}, 2, []string{"DATABASE_URL", "JWT_KEY"}},
			{"semua salah", map[string]string{
				"PORT": "abc", "ENV": "production", "DATABASE_URL": "mysql://u:" + rahasia + "@h/db", "JWT_KEY": "pendek-" + rahasia,
			}, 4, []string{"PORT", "ENV", "DATABASE_URL", "JWT_KEY"}},
			{"port di luar rentang", map[string]string{"PORT": "70000", "DATABASE_URL": dsn, "JWT_KEY": key32}, 1, []string{"PORT"}},
			{"port 0", map[string]string{"PORT": "0", "DATABASE_URL": dsn, "JWT_KEY": key32}, 1, []string{"PORT"}},
			{"db tanpa host", map[string]string{"DATABASE_URL": "postgres:///db", "JWT_KEY": key32}, 1, []string{"DATABASE_URL"}},
			{"db tidak bisa di-parse", map[string]string{"DATABASE_URL": "postgres://u:" + rahasia + "@h:port/db", "JWT_KEY": key32}, 1, []string{"DATABASE_URL"}},
			{"prod tanpa TLS", map[string]string{"ENV": "prod", "DATABASE_URL": dsn, "JWT_KEY": key32}, 2, []string{"TLS_CERT_FILE", "TLS_KEY_FILE"}},
		}
		for _, cs := range cases {
			c, err := MuatConfig(envDari(cs.env))
			if err == nil {
				t.Errorf("%s: harus error", cs.nama)
				continue
			}
			if n := jumlahError(err); n != cs.jml {
				t.Errorf("%s: %d error, mau %d (satu per variabel, digabung errors.Join)\n%v", cs.nama, n, cs.jml, err)
			}
			for _, s := range cs.sebut {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("%s: pesan error tidak menyebut %s:\n%v", cs.nama, s, err)
				}
			}
			if strings.Contains(err.Error(), rahasia) {
				t.Errorf("%s: pesan error membocorkan secret:\n%v", cs.nama, err)
			}
			if c != (Config{}) {
				t.Errorf("%s: saat error, Config harus zero value", cs.nama)
			}
		}
	})
}

type setupTLS struct {
	ca, caLain                *CA
	srvCert, kliCert, kliLain tls.Certificate
}

func siapkanTLS(t *testing.T) setupTLS {
	t.Helper()
	ca, err := BuatCA("CA internal")
	if err != nil {
		t.Fatal(err)
	}
	caLain, _ := BuatCA("CA asing")
	srv, _ := ca.Terbitkan("api.internal", false)
	kli, _ := ca.Terbitkan("svc-billing", true)
	lain, _ := caLain.Terbitkan("svc-penyusup", true)
	return setupTLS{ca, caLain, srv, kli, lain}
}

func klienDengan(cfg *tls.Config) *http.Client {
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
}

func TestSoal02TLSServer(t *testing.T) {
	aman(t, "TLSConfigServer", func() {
		s := siapkanTLS(t)
		cfg := TLSConfigServer(s.srvCert)
		if cfg == nil {
			t.Fatal("TLSConfigServer nil")
		}
		if cfg.MinVersion != tls.VersionTLS12 || len(cfg.Certificates) != 1 {
			t.Errorf("MinVersion=%x len(Certificates)=%d; mau TLS1.2 dan 1 sertifikat", cfg.MinVersion, len(cfg.Certificates))
		}
		if cfg.CipherSuites != nil || cfg.InsecureSkipVerify || cfg.MaxVersion != 0 {
			t.Error("jangan set CipherSuites/MaxVersion/InsecureSkipVerify: default Go sudah aman")
		}

		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, tls.VersionName(r.TLS.Version))
		}))
		srv.TLS = cfg
		srv.StartTLS()
		defer srv.Close()

		resp, err := klienDengan(&tls.Config{RootCAs: s.ca.Pool()}).Get(srv.URL)
		if err != nil {
			t.Fatalf("klien TLS default gagal: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "TLS 1.3" {
			t.Errorf("versi negosiasi = %s, mau TLS 1.3", b)
		}
		resp, err = klienDengan(&tls.Config{RootCAs: s.ca.Pool(), MaxVersion: tls.VersionTLS12}).Get(srv.URL)
		if err != nil {
			t.Errorf("klien TLS 1.2 harus diterima: %v", err)
		} else {
			resp.Body.Close()
		}
		if resp, err := klienDengan(&tls.Config{RootCAs: s.ca.Pool(), MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}).Get(srv.URL); err == nil {
			resp.Body.Close()
			t.Error("klien TLS 1.1 harus ditolak")
		}
		if resp, err := klienDengan(&tls.Config{RootCAs: s.caLain.Pool()}).Get(srv.URL); err == nil {
			resp.Body.Close()
			t.Error("klien yang tidak mempercayai CA server harus gagal (sanity check)")
		}
	})
}

func TestSoal03MTLS(t *testing.T) {
	aman(t, "mTLS", func() {
		s := siapkanTLS(t)
		cfg := TLSConfigMTLS(s.srvCert, s.ca.Pool())
		if cfg == nil {
			t.Fatal("TLSConfigMTLS nil")
		}
		if cfg.MinVersion != tls.VersionTLS13 || cfg.ClientAuth != tls.RequireAndVerifyClientCert || cfg.ClientCAs == nil {
			t.Errorf("MinVersion=%x ClientAuth=%v ClientCAs=%v", cfg.MinVersion, cfg.ClientAuth, cfg.ClientCAs != nil)
		}
		kc := TLSConfigKlien(&s.kliCert, s.ca.Pool())
		if kc == nil {
			t.Fatal("TLSConfigKlien nil")
		}
		if kc.InsecureSkipVerify || kc.RootCAs == nil || kc.MinVersion != tls.VersionTLS12 || len(kc.Certificates) != 1 {
			t.Errorf("TLSConfigKlien: Insecure=%v RootCAs=%v Min=%x certs=%d", kc.InsecureSkipVerify, kc.RootCAs != nil, kc.MinVersion, len(kc.Certificates))
		}
		if k0 := TLSConfigKlien(nil, s.ca.Pool()); k0 == nil || len(k0.Certificates) != 0 {
			t.Error("TLSConfigKlien(nil, ...) harus tanpa sertifikat klien")
		}

		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "halo ", r.TLS.PeerCertificates[0].Subject.CommonName)
		}))
		srv.TLS = cfg
		srv.StartTLS()
		defer srv.Close()

		resp, err := klienDengan(kc).Get(srv.URL)
		if err != nil {
			t.Fatalf("klien dengan sertifikat sah gagal: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "halo svc-billing" {
			t.Errorf("body = %q, mau 'halo svc-billing'", b)
		}
		if resp, err := klienDengan(TLSConfigKlien(nil, s.ca.Pool())).Get(srv.URL); err == nil {
			resp.Body.Close()
			t.Error("klien tanpa sertifikat harus ditolak")
		}
		if resp, err := klienDengan(TLSConfigKlien(&s.kliLain, s.ca.Pool())).Get(srv.URL); err == nil {
			resp.Body.Close()
			t.Error("sertifikat klien dari CA lain harus ditolak")
		}
		if resp, err := klienDengan(TLSConfigKlien(&s.kliCert, s.caLain.Pool())).Get(srv.URL); err == nil {
			resp.Body.Close()
			t.Error("klien harus memverifikasi sertifikat server dengan rootCAs")
		}
	})
}

func TestSoal04SecurityHeaders(t *testing.T) {
	aman(t, "SecurityHeaders", func() {
		h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTeapot)
			io.WriteString(w, "isi")
		}))
		wantCSP := "default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"

		r := httptest.NewRequest("GET", "https://app.contoh.id/", nil) // r.TLS terisi
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		hd := w.Result().Header
		if w.Code != http.StatusTeapot || w.Body.String() != "isi" {
			t.Errorf("respons next berubah: %d %q", w.Code, w.Body)
		}
		for k, v := range map[string]string{
			"X-Content-Type-Options":    "nosniff",
			"Content-Security-Policy":   wantCSP,
			"Referrer-Policy":           "strict-origin-when-cross-origin",
			"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
		} {
			if got := hd.Get(k); got != v {
				t.Errorf("HTTPS %s = %q, mau %q", k, got, v)
			}
		}

		r = httptest.NewRequest("GET", "http://app.contoh.id/", nil)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Result().Header.Get("Strict-Transport-Security"); got != "" {
			t.Errorf("HSTS lewat HTTP biasa harus tidak dikirim, dapat %q", got)
		}
		if w.Result().Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Error("header lain tetap dikirim di HTTP")
		}

		rd := RedirectKeHTTPS("app.contoh.id")
		for _, c := range []struct{ url, host, want string }{
			{"http://app.contoh.id/login?next=/a", "app.contoh.id", "https://app.contoh.id/login?next=/a"},
			{"http://evil.example/x", "evil.example", "https://app.contoh.id/x"},
			{"http://app.contoh.id/", "app.contoh.id:80", "https://app.contoh.id/"},
		} {
			r := httptest.NewRequest("POST", c.url, nil)
			r.Host = c.host
			w := httptest.NewRecorder()
			rd.ServeHTTP(w, r)
			if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != c.want {
				t.Errorf("redirect %s (Host %s) = %d %q; mau 308 %q", c.url, c.host, w.Code, w.Header().Get("Location"), c.want)
			}
		}
	})
}

func TestSoal05KeyRing(t *testing.T) {
	aman(t, "KeyRing", func() {
		k1 := bytes.Repeat([]byte{1}, 32)
		k2 := bytes.Repeat([]byte{2}, 32)
		kr := NewKeyRing()
		msg := []byte("user=42")

		if _, err := kr.Tandatangani(msg); err == nil {
			t.Error("Tandatangani tanpa key harus error")
		}
		if kr.Tambah("", k1) == nil || kr.Tambah("a.b", k1) == nil || kr.Tambah("pendek", k1[:31]) == nil {
			t.Error("id kosong, id dengan titik, dan key < 32 byte harus error")
		}
		asli := bytes.Clone(k1)
		if err := kr.Tambah("2026-01", k1); err != nil {
			t.Fatalf("Tambah: %v", err)
		}
		k1[0] = 99 // pemanggil mengubah slice-nya: ring tidak boleh ikut berubah
		if kr.Tambah("2026-01", k2) == nil {
			t.Error("id duplikat harus error")
		}

		tag1, err := kr.Tandatangani(msg)
		m := hmac.New(sha256.New, asli)
		m.Write(msg)
		want := "2026-01." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
		if err != nil || tag1 != want {
			t.Fatalf("Tandatangani = %q, %v\nmau %q (key pertama otomatis aktif, key disalin)", tag1, err, want)
		}
		if !kr.Verifikasi(msg, tag1) || kr.Verifikasi([]byte("user=43"), tag1) {
			t.Error("Verifikasi tag1 salah")
		}

		// Rotasi: tambah key baru, aktifkan. Tag lama tetap valid.
		if err := kr.Tambah("2026-02", k2); err != nil {
			t.Fatal(err)
		}
		if tag, _ := kr.Tandatangani(msg); !strings.HasPrefix(tag, "2026-01.") {
			t.Error("Tambah tidak boleh mengganti key aktif yang sudah ada")
		}
		if kr.Aktifkan("tidak-ada") == nil {
			t.Error("Aktifkan id tidak ada harus error")
		}
		if err := kr.Aktifkan("2026-02"); err != nil {
			t.Fatal(err)
		}
		tag2, _ := kr.Tandatangani(msg)
		if !strings.HasPrefix(tag2, "2026-02.") || !kr.Verifikasi(msg, tag2) || !kr.Verifikasi(msg, tag1) {
			t.Errorf("setelah rotasi: tag2=%q valid=%v, tag1 valid=%v", tag2, kr.Verifikasi(msg, tag2), kr.Verifikasi(msg, tag1))
		}
		if kr.Hapus("2026-02") == nil {
			t.Error("menghapus key aktif harus error")
		}
		if err := kr.Hapus("2026-01"); err != nil {
			t.Fatal(err)
		}
		if kr.Verifikasi(msg, tag1) {
			t.Error("tag dari key yang sudah dihapus harus ditolak")
		}
		if kr.Hapus("2026-01") == nil {
			t.Error("Hapus id yang tidak ada harus error")
		}
		_, sig, _ := strings.Cut(tag2, ".")
		for _, bad := range []string{"", "2026-02", "2026-02.", "x." + sig, "2026-02." + sig + "A", "2026-02.!!!"} {
			if kr.Verifikasi(msg, bad) {
				t.Errorf("Verifikasi(%q) harus false", bad)
			}
		}

		// Paralel (-race).
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { recover() }()
				if i%5 == 0 {
					id := fmt.Sprintf("k%d", i)
					kr.Tambah(id, k2)
					kr.Aktifkan(id)
				}
				tag, _ := kr.Tandatangani(msg)
				kr.Verifikasi(msg, tag)
			}()
		}
		wg.Wait()
	})
}
