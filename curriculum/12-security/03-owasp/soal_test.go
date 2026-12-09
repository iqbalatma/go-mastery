package owasplab

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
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

func bukaDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "uji.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := SiapkanDB(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPemanasan01CariUser(t *testing.T) {
	aman(t, "CariUserByEmail", func() {
		db := bukaDB(t)
		u, err := CariUserByEmail(db, "budi@contoh.id")
		if err != nil || u.ID != 2 || u.Nama != "Budi" || u.Role != "user" || u.Email != "budi@contoh.id" {
			t.Fatalf("CariUserByEmail(budi) = %+v, %v", u, err)
		}
		for _, input := range []string{
			"tidak-ada@contoh.id",
			"' OR '1'='1",
			"x' OR role='admin' --",
			"admin@contoh.id' --",
		} {
			u, err := CariUserByEmail(db, input)
			if !errors.Is(err, sql.ErrNoRows) {
				t.Errorf("CariUserByEmail(%q) = %+v, %v; mau sql.ErrNoRows (input harus diperlakukan sebagai data)", input, u, err)
			}
		}
		// Tabel tetap utuh setelah input yang mencoba menjalankan statement kedua.
		CariUserByEmail(db, "x'; DROP TABLE users; --")
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&n); err != nil || n != 3 {
			t.Errorf("tabel users rusak: n=%d err=%v", n, err)
		}
	})
}

func TestPemanasan02RenderSapaan(t *testing.T) {
	aman(t, "RenderSapaan", func() {
		cases := map[string]string{
			"Ani":                          "<p>Halo, Ani!</p>",
			"<script>alert(1)</script>":    "<p>Halo, &lt;script&gt;alert(1)&lt;/script&gt;!</p>",
			`Budi "B" & 'Co'`:              "<p>Halo, Budi &#34;B&#34; &amp; &#39;Co&#39;!</p>",
			`<img src=x onerror=alert(1)>`: "<p>Halo, &lt;img src=x onerror=alert(1)&gt;!</p>",
		}
		for in, want := range cases {
			got, err := RenderSapaan(in)
			if err != nil || got != want {
				t.Errorf("RenderSapaan(%q) = %q, %v\nmau %q", in, got, err, want)
			}
		}
	})
}

func TestSoal01OrderByAllowlist(t *testing.T) {
	aman(t, "DaftarProduk", func() {
		db := bukaDB(t)
		nama := func(ps []Produk) string {
			var s []string
			for _, p := range ps {
				s = append(s, p.Nama)
			}
			return strings.Join(s, ",")
		}
		cases := []struct {
			sort, arah string
			limit      int
			want       string
		}{
			{"", "", 10, "Apel,Jeruk,Mangga,Pisang"},
			{"harga", "desc", 2, "Mangga,Apel"},
			{"harga", "ASC", 10, "Pisang,Jeruk,Apel,Mangga"},
			{"nama", "desc", 1, "Pisang"},
			{"id", "desc", 0, "Pisang"},
			{"nama", "asc", 1000, "Apel,Jeruk,Mangga,Pisang"},
		}
		for _, c := range cases {
			ps, err := DaftarProduk(db, c.sort, c.arah, c.limit)
			if err != nil || nama(ps) != c.want {
				t.Errorf("DaftarProduk(%q,%q,%d) = %q, %v; mau %q", c.sort, c.arah, c.limit, nama(ps), err, c.want)
			}
		}
		if ps, _ := DaftarProduk(db, "harga", "desc", 1); len(ps) == 1 && (ps[0].Harga != 25000 || ps[0].ID != 3) {
			t.Errorf("field Produk tidak terisi lengkap: %+v", ps[0])
		}
		jahat := []struct{ sort, arah string }{
			{"harga; DROP TABLE produk", "asc"},
			{"(SELECT 1)", "asc"},
			{"harga", "asc; --"},
			{"Harga ", "asc"},
			{"rahasia", "asc"},
			{"nama", "naik"},
		}
		for _, j := range jahat {
			if _, err := DaftarProduk(db, j.sort, j.arah, 10); !errors.Is(err, ErrSortTidakValid) {
				t.Errorf("DaftarProduk(%q,%q) err = %v, mau ErrSortTidakValid", j.sort, j.arah, err)
			}
		}
		var n int
		if db.QueryRow("SELECT COUNT(*) FROM produk").Scan(&n); n != 4 {
			t.Errorf("tabel produk rusak, n=%d", n)
		}
	})
}

func TestSoal02CSRF(t *testing.T) {
	aman(t, "LindungiCSRF", func() {
		dipanggil := 0
		h := LindungiCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dipanggil++
			io.WriteString(w, "ok")
		}))
		do := func(method string, hdr map[string]string, cookie string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, "http://bank.contoh.id/transfer", nil)
			for k, v := range hdr {
				r.Header.Set(k, v)
			}
			if cookie != "" {
				r.AddCookie(&http.Cookie{Name: "csrf_token", Value: cookie})
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}

		// GET pertama: dapat cookie.
		w := do("GET", nil, "")
		if w.Code != 200 || dipanggil != 1 {
			t.Fatalf("GET: code %d, next dipanggil %d", w.Code, dipanggil)
		}
		var tok *http.Cookie
		for _, c := range w.Result().Cookies() {
			if c.Name == "csrf_token" {
				tok = c
			}
		}
		if tok == nil || len(tok.Value) < 22 {
			t.Fatalf("GET tanpa cookie harus men-set cookie csrf_token (>=128 bit), dapat %v", tok)
		}
		if tok.HttpOnly || !tok.Secure || tok.SameSite != http.SameSiteStrictMode || tok.Path != "/" {
			t.Errorf("flag cookie: HttpOnly=%v Secure=%v SameSite=%v Path=%q; mau false/true/Strict//", tok.HttpOnly, tok.Secure, tok.SameSite, tok.Path)
		}
		if w := do("GET", nil, "sudah-ada"); len(w.Result().Cookies()) != 0 {
			t.Error("GET dengan cookie yang sudah ada tidak perlu men-set cookie baru")
		}
		if w := do("GET", map[string]string{"Sec-Fetch-Site": "cross-site"}, "x"); w.Code != 200 {
			t.Errorf("GET lintas situs harus diizinkan (method aman), dapat %d", w.Code)
		}

		dipanggil = 0
		cases := []struct {
			nama   string
			method string
			hdr    map[string]string
			cookie string
			want   int
		}{
			{"POST same-origin token cocok", "POST", map[string]string{"Sec-Fetch-Site": "same-origin", "X-CSRF-Token": tok.Value}, tok.Value, 200},
			{"POST tanpa header browser, token cocok", "DELETE", map[string]string{"X-CSRF-Token": tok.Value}, tok.Value, 200},
			{"POST cross-site walau token cocok", "POST", map[string]string{"Sec-Fetch-Site": "cross-site", "X-CSRF-Token": tok.Value}, tok.Value, 403},
			{"POST Origin lain", "POST", map[string]string{"Origin": "https://evil.example", "X-CSRF-Token": tok.Value}, tok.Value, 403},
			{"POST tanpa header token", "POST", map[string]string{"Sec-Fetch-Site": "same-origin"}, tok.Value, 403},
			{"POST tanpa cookie", "POST", map[string]string{"Sec-Fetch-Site": "same-origin", "X-CSRF-Token": tok.Value}, "", 403},
			{"POST token beda", "PUT", map[string]string{"X-CSRF-Token": tok.Value + "x"}, tok.Value, 403},
			{"POST keduanya kosong", "POST", map[string]string{"X-CSRF-Token": ""}, "", 403},
		}
		sukses := 0
		for _, c := range cases {
			w := do(c.method, c.hdr, c.cookie)
			if w.Code != c.want {
				t.Errorf("%s: code %d, mau %d", c.nama, w.Code, c.want)
			}
			if c.want == 200 {
				sukses++
			}
		}
		if dipanggil != sukses {
			t.Errorf("next dipanggil %d kali, mau %d (request yang ditolak tidak boleh sampai ke handler)", dipanggil, sukses)
		}
	})
}

func TestSoal03ValidasiTujuan(t *testing.T) {
	aman(t, "SSRF validasi", func() {
		ipCases := map[string]bool{
			"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true, "100.63.255.255": true, "100.128.0.0": true,
			"127.0.0.1": false, "127.9.9.9": false, "10.0.0.5": false, "172.16.0.1": false, "192.168.1.10": false,
			"169.254.169.254": false, "0.0.0.0": false, "::": false, "::1": false, "fd00::1": false,
			"fe80::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "::ffff:8.8.8.8": true,
			"100.64.0.1": false, "100.127.255.255": false, "224.0.0.1": false, "ff02::1": false,
		}
		for s, want := range ipCases {
			if got := IPDiizinkan(netip.MustParseAddr(s)); got != want {
				t.Errorf("IPDiizinkan(%s) = %v, mau %v", s, got, want)
			}
		}
		if IPDiizinkan(netip.Addr{}) {
			t.Error("IPDiizinkan(netip.Addr{}) harus false")
		}

		ok := []string{"https://api.contoh.id/webhook", "http://8.8.8.8:8080/x", "https://[2606:4700:4700::1111]/"}
		for _, s := range ok {
			u, err := ValidasiURLTujuan(s)
			if err != nil || u == nil || u.String() != s {
				t.Errorf("ValidasiURLTujuan(%q) = %v, %v; mau lolos", s, u, err)
			}
		}
		blok := []string{
			"", "://x", "ftp://contoh.id/file", "file:///etc/passwd", "gopher://contoh.id",
			"http://", "https://user:pass@contoh.id/", "http://127.0.0.1/admin", "http://[::1]:8080/",
			"http://169.254.169.254/latest/meta-data/", "http://10.0.0.1", "http://localhost:6379",
			"http://LOCALHOST/", "http://api.localhost/", "http://0.0.0.0:80", "http://[::ffff:127.0.0.1]/",
		}
		for _, s := range blok {
			if _, err := ValidasiURLTujuan(s); !errors.Is(err, ErrTujuanDiblokir) {
				t.Errorf("ValidasiURLTujuan(%q) err = %v, mau ErrTujuanDiblokir", s, err)
			}
		}
	})
}

func TestSoal04KlienAman(t *testing.T) {
	aman(t, "KlienAman", func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "rahasia-internal") })
		mux.HandleFunc("/r/{n}", func(w http.ResponseWriter, r *http.Request) {
			var n int
			fmt.Sscan(r.PathValue("n"), &n)
			if n == 0 {
				io.WriteString(w, "sampai")
				return
			}
			http.Redirect(w, r, fmt.Sprintf("/r/%d", n-1), http.StatusFound)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		tolakSemua := func(netip.Addr) bool { return false }
		c := KlienAman(tolakSemua, 2*time.Second)
		if c == nil {
			t.Fatal("KlienAman nil")
		}
		if c.Timeout != 2*time.Second {
			t.Errorf("Timeout = %v, mau 2s", c.Timeout)
		}
		tr, ok := c.Transport.(*http.Transport)
		if !ok || tr == nil {
			t.Fatalf("Transport harus *http.Transport sendiri, dapat %T", c.Transport)
		}
		if tr.Proxy != nil {
			t.Error("Transport.Proxy harus nil (jangan ikuti HTTP_PROXY dari environment)")
		}

		resp, err := c.Get(srv.URL + "/ok")
		if err == nil {
			resp.Body.Close()
			t.Fatal("koneksi ke 127.0.0.1 harus ditolak oleh Dialer.Control")
		}
		if !errors.Is(err, ErrTujuanDiblokir) {
			t.Errorf("err = %v, mau membungkus ErrTujuanDiblokir", err)
		}
		// Nama host yang resolve ke loopback juga harus ditolak (IP dicek setelah DNS).
		lh := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
		if resp, err := c.Get(lh + "/ok"); err == nil {
			resp.Body.Close()
			t.Error("localhost → 127.0.0.1 harus ditolak saat dial")
		}

		var dicek []netip.Addr
		izinLoopback := func(a netip.Addr) bool { dicek = append(dicek, a); return a.IsLoopback() }
		c2 := KlienAman(izinLoopback, 2*time.Second)
		resp, err = c2.Get(srv.URL + "/ok")
		if err != nil {
			t.Fatalf("izinkan loopback: err = %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "rahasia-internal" {
			t.Errorf("body = %q", b)
		}
		if len(dicek) == 0 || dicek[0] != netip.MustParseAddr("127.0.0.1") {
			t.Errorf("izinkan harus dipanggil dengan IP tujuan 127.0.0.1, dapat %v", dicek)
		}

		resp, err = c2.Get(srv.URL + "/r/3")
		if err != nil {
			t.Errorf("3 redirect harus diizinkan: %v", err)
		} else {
			resp.Body.Close()
		}
		if resp, err := c2.Get(srv.URL + "/r/4"); err == nil {
			resp.Body.Close()
			t.Error("redirect ke-4 harus error")
		}
	})
}

func TestSoal05BacaFileAman(t *testing.T) {
	aman(t, "BacaFileAman", func() {
		base := t.TempDir()
		pub := filepath.Join(base, "publik")
		os.MkdirAll(filepath.Join(pub, "img"), 0o755)
		os.WriteFile(filepath.Join(base, "rahasia.txt"), []byte("JANGAN"), 0o644)
		os.WriteFile(filepath.Join(pub, "halo.txt"), []byte("halo"), 0o644)
		os.WriteFile(filepath.Join(pub, "img", "logo.svg"), []byte("<svg/>"), 0o644)
		symOK := os.Symlink("halo.txt", filepath.Join(pub, "alias.txt")) == nil
		symKeluar := os.Symlink("../rahasia.txt", filepath.Join(pub, "bocor.txt")) == nil
		symAbs := os.Symlink(filepath.Join(base, "rahasia.txt"), filepath.Join(pub, "bocor-abs.txt")) == nil

		for nama, want := range map[string]string{"halo.txt": "halo", "img/logo.svg": "<svg/>", "img/../halo.txt": "halo"} {
			b, err := BacaFileAman(pub, nama)
			if err != nil || string(b) != want {
				t.Errorf("BacaFileAman(%q) = %q, %v; mau %q", nama, b, err, want)
			}
		}
		if symOK {
			if b, err := BacaFileAman(pub, "alias.txt"); err != nil || string(b) != "halo" {
				t.Errorf("symlink di dalam dir harus boleh: %q, %v", b, err)
			}
		}
		for _, nama := range []string{"../rahasia.txt", "img/../../rahasia.txt", "/etc/passwd", filepath.Join(base, "rahasia.txt"), ""} {
			b, err := BacaFileAman(pub, nama)
			if !errors.Is(err, ErrPathTidakValid) || len(b) != 0 {
				t.Errorf("BacaFileAman(%q) = %q, %v; mau ErrPathTidakValid", nama, b, err)
			}
		}
		for nama, ada := range map[string]bool{"bocor.txt": symKeluar, "bocor-abs.txt": symAbs} {
			if !ada {
				continue
			}
			b, err := BacaFileAman(pub, nama)
			if err == nil || string(b) == "JANGAN" {
				t.Errorf("symlink %s keluar dir harus ditolak, dapat %q, %v", nama, b, err)
			}
		}
		if _, err := BacaFileAman(pub, "tidak-ada.txt"); err == nil {
			t.Error("file tidak ada harus error")
		}
	})
}

func TestSoal06IDORDanMassAssignment(t *testing.T) {
	aman(t, "Handler", func() {
		db := bukaDB(t)
		mux := http.NewServeMux()
		mux.Handle("GET /catatan/{id}", HandlerAmbilCatatan(db))
		mux.Handle("PATCH /profil", HandlerUpdateProfil(db))
		do := func(method, path, body string, user int64) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			if user != 0 {
				r = DenganUserID(r, user)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			return w
		}

		w := do("GET", "/catatan/1", "", 1)
		var c Catatan
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || c.ID != 1 || c.Pemilik != 1 || c.Isi != "catatan pribadi Ani" {
			t.Errorf("Ani GET /catatan/1: %d %s", w.Code, w.Body)
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("Content-Type = %q", ct)
		}
		if w := do("GET", "/catatan/1", "", 0); w.Code != 401 {
			t.Errorf("tanpa login: %d, mau 401", w.Code)
		}
		milikLain := do("GET", "/catatan/2", "", 1)
		tidakAda := do("GET", "/catatan/999", "", 1)
		if milikLain.Code != 404 || tidakAda.Code != 404 {
			t.Errorf("catatan milik Budi: %d, tidak ada: %d; keduanya mau 404", milikLain.Code, tidakAda.Code)
		}
		if milikLain.Body.String() != tidakAda.Body.String() {
			t.Errorf("body 'milik orang lain' (%q) dan 'tidak ada' (%q) harus sama", milikLain.Body, tidakAda.Body)
		}
		for _, p := range []string{"/catatan/abc", "/catatan/1%20OR%201=1", "/catatan/-1"} {
			if w := do("GET", p, "", 1); w.Code != 404 {
				t.Errorf("GET %s: %d, mau 404", p, w.Code)
			}
		}

		ambil := func(id int64) User {
			var u User
			db.QueryRow("SELECT id, email, nama, bio, role FROM users WHERE id = ?", id).Scan(&u.ID, &u.Email, &u.Nama, &u.Bio, &u.Role)
			return u
		}
		if w := do("PATCH", "/profil", `{"nama":"Ani Baru"}`, 0); w.Code != 401 {
			t.Errorf("PATCH tanpa login: %d, mau 401", w.Code)
		}
		jahat := []string{
			`{"nama":"Ani","role":"admin"}`,
			`{"id":3}`,
			`{"email":"admin@contoh.id"}`,
			`{"Role":"admin"}`,
			`{"nama":""}`,
			`bukan json`,
			`{"nama":"A"}{"role":"admin"}`,
		}
		for _, b := range jahat {
			if w := do("PATCH", "/profil", b, 1); w.Code != 400 {
				t.Errorf("PATCH %s: %d, mau 400", b, w.Code)
			}
		}
		if u := ambil(1); u.Role != "user" || u.Nama != "Ani" || u.Email != "ani@contoh.id" {
			t.Fatalf("setelah request jahat, data Ani berubah: %+v", u)
		}
		if w := do("PATCH", "/profil", `{"nama":"Ani Baru"}`, 1); w.Code != 204 {
			t.Errorf("PATCH nama: %d, mau 204 (%s)", w.Code, w.Body)
		}
		if w := do("PATCH", "/profil", `{"bio":"suka kopi"}`, 1); w.Code != 204 {
			t.Errorf("PATCH bio: %d, mau 204", w.Code)
		}
		if u := ambil(1); u.Nama != "Ani Baru" || u.Bio != "suka kopi" || u.Role != "user" {
			t.Errorf("Ani setelah update = %+v; mau Nama 'Ani Baru', Bio 'suka kopi', Role user", u)
		}
		if u := ambil(2); u.Nama != "Budi" || u.Bio != "" {
			t.Errorf("Budi ikut berubah: %+v", u)
		}
	})
}
