// Package owasplab berisi latihan untuk topik "SQL Injection, XSS, CSRF & SSRF di Go".
//
// Tujuannya defensif: menulis kode yang tidak bisa disalahgunakan. Input "jahat" di
// test hanya berfungsi sebagai test case.
//
// Tipe User, Produk, Catatan, fungsi SiapkanDB, UserIDDariRequest, dan DenganUserID
// ada di pendukung.go.
package owasplab

import (
	"database/sql"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

// ===== Pemanasan 1 =====

// CariUserByEmail mencari user berdasarkan email dengan query berparameter (placeholder ?).
// Tidak ditemukan → sql.ErrNoRows (boleh dibungkus; test memakai errors.Is).
// JANGAN merangkai query dengan fmt.Sprintf atau +.
func CariUserByEmail(db *sql.DB, email string) (User, error) {
	// TODO: implementasikan
	return User{}, nil
}

// ===== Pemanasan 2 =====

// RenderSapaan merender template `<p>Halo, {{.}}!</p>` dengan nama sebagai data,
// memakai html/template sehingga karakter HTML di nama di-escape.
func RenderSapaan(nama string) (string, error) {
	// TODO: implementasikan
	return "", nil
}

// ===== Soal 1 =====

// ErrSortTidakValid dikembalikan bila kolom/arah sort tidak ada di allowlist.
var ErrSortTidakValid = errors.New("parameter sort tidak valid")

// DaftarProduk mengembalikan produk terurut sesuai permintaan user (mis. dari query
// string ?sort=harga&arah=desc&limit=2).
//
//   - sortBy: "nama", "harga", atau "id" (kosong = "id"). Lainnya → ErrSortTidakValid.
//   - arah: "asc" atau "desc" (kosong = "asc", tidak peka huruf besar). Lainnya → ErrSortTidakValid.
//   - limit: di-clamp ke rentang 1..100 (limit <= 0 → 1, > 100 → 100), dikirim sebagai placeholder.
//
// Nama kolom TIDAK bisa memakai placeholder, jadi petakan input user ke string SQL
// yang kamu tulis sendiri (allowlist). Jangan pernah menempelkan sortBy mentah ke query.
func DaftarProduk(db *sql.DB, sortBy, arah string, limit int) ([]Produk, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 2 =====

// LindungiCSRF membungkus next dengan dua lapis proteksi CSRF:
//
//  1. http.CrossOriginProtection (Go 1.25+): menolak request non-safe lintas origin
//     berdasarkan header Sec-Fetch-Site / Origin. Ditolak → 403.
//  2. Double-submit token:
//     - Method aman (GET, HEAD, OPTIONS): jika belum ada cookie "csrf_token", set cookie
//     baru (Path "/", Secure, SameSite Strict, TIDAK HttpOnly supaya JS bisa membacanya)
//     berisi token acak >= 128 bit. Lalu lanjut ke next.
//     - Method lain: header "X-CSRF-Token" harus tidak kosong dan sama (constant-time)
//     dengan cookie "csrf_token". Selain itu → 403 tanpa memanggil next.
func LindungiCSRF(next http.Handler) http.Handler {
	// TODO: implementasikan
	return next
}

// ===== Soal 3 =====

// ErrTujuanDiblokir dikembalikan bila URL/IP tujuan tidak boleh dihubungi server.
var ErrTujuanDiblokir = errors.New("tujuan diblokir")

// IPDiizinkan melaporkan apakah server boleh membuka koneksi ke ip (pertahanan SSRF).
// Tolak: invalid, unspecified (0.0.0.0, ::), loopback, private (RFC 1918, fc00::/7),
// link-local unicast & multicast (termasuk 169.254.169.254, metadata cloud),
// multicast, dan shared address space 100.64.0.0/10 (CGNAT).
// Alamat IPv4-mapped IPv6 (::ffff:a.b.c.d) diperlakukan sebagai IPv4-nya.
func IPDiizinkan(ip netip.Addr) bool {
	// TODO: implementasikan
	return false
}

// ValidasiURLTujuan mem-parse raw (mis. URL webhook dari user) dan menolak:
//   - parse gagal, skema selain "http"/"https", host kosong, atau ada userinfo (user:pass@);
//   - host berupa IP literal yang tidak lolos IPDiizinkan;
//   - host "localhost" atau berakhiran ".localhost" (tidak peka huruf besar).
//
// Semua penolakan membungkus ErrTujuanDiblokir. Nama host biasa (mis. "api.contoh.id")
// lolos di sini; pengecekan IP hasil DNS dilakukan saat dial (Soal 4).
func ValidasiURLTujuan(raw string) (*url.URL, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 4 =====

// KlienAman membuat http.Client untuk mengambil URL milik user.
//
//   - Setiap koneksi TCP diperiksa di net.Dialer.Control: IP yang SUDAH di-resolve
//     harus lolos izinkan, selain itu dial gagal dengan error yang membungkus
//     ErrTujuanDiblokir. (Ini menutup DNS rebinding: yang dicek adalah IP yang
//     benar-benar dihubungi, bukan hasil lookup terpisah.)
//   - Jangan memakai proxy dari environment (Transport.Proxy = nil).
//   - Timeout total client = timeout.
//   - Maksimal 3 redirect; redirect ke-4 → error. (Tujuan redirect tetap lewat Control.)
func KlienAman(izinkan func(netip.Addr) bool, timeout time.Duration) *http.Client {
	// TODO: implementasikan
	return &http.Client{}
}

// ===== Soal 5 =====

// ErrPathTidakValid dikembalikan bila nama file tidak lokal.
var ErrPathTidakValid = errors.New("path tidak valid")

// BacaFileAman membaca file nama di dalam direktori dir, dan tidak pernah keluar dari dir.
//
//   - nama yang tidak lolos filepath.IsLocal (absolut, "../", kosong) → ErrPathTidakValid.
//   - Baca lewat os.OpenRoot(dir), sehingga symlink yang mengarah ke luar dir juga ditolak
//     (error dari os.Root diteruskan).
func BacaFileAman(dir, nama string) ([]byte, error) {
	// TODO: implementasikan
	return nil, nil
}

// ===== Soal 6 =====

// HandlerAmbilCatatan dipasang di "GET /catatan/{id}".
//
//   - Tidak login (UserIDDariRequest false) → 401.
//   - id bukan angka → 404.
//   - Catatan tidak ada ATAU bukan milik user yang login → 404 (sama persis, supaya
//     penyerang tidak bisa membedakan "ada tapi milik orang lain").
//   - Berhasil → 200, Content-Type application/json, body JSON Catatan.
//
// Kepemilikan dicek di query (WHERE id = ? AND pemilik = ?), bukan setelah data diambil.
func HandlerAmbilCatatan(db *sql.DB) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}

// HandlerUpdateProfil dipasang di "PATCH /profil". Body JSON yang diizinkan hanya
// {"nama": "...", "bio": "..."} (keduanya opsional).
//
//   - Tidak login → 401.
//   - Body bukan JSON valid, ada data lain setelah object JSON, ada field lain
//     (mis. "role", "id", "email"), atau nama dikirim tapi kosong → 400, tanpa
//     mengubah apa pun.
//   - Berhasil → update hanya field yang dikirim untuk user yang login, lalu 204.
//
// Decode ke struct DTO khusus (bukan User!) dengan json.Decoder.DisallowUnknownFields.
func HandlerUpdateProfil(db *sql.DB) http.Handler {
	// TODO: implementasikan
	return http.NotFoundHandler()
}
