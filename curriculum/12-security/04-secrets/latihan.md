# Latihan: Secret, TLS & Konfigurasi Aman

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/12-security/04-secrets/`.

**File pendukung:** `pendukung.go` berisi helper pembuat sertifikat untuk test: `BuatCA(nama)` membuat CA self-signed (ECDSA P-256), `(*CA).Pool()` mengembalikan `*x509.CertPool`, dan `(*CA).Terbitkan(cn, klien)` membuat sertifikat server (untuk `127.0.0.1`/`localhost`) atau sertifikat klien. Kamu tidak perlu mengubahnya. Konstruktor `NewSecret` dan `NewKeyRing` sudah jadi.

**Aturan main:** test tidak memakai `os.Setenv`. Fungsi konfigurasi menerima `lookup func(string) (string, bool)` (di `main`, kamu akan mengoper `os.LookupEnv`). Server TLS di test berjalan di `127.0.0.1` lewat `httptest`. Jangan ubah `soal_test.go`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (tipe `Secret` dan membaca secret dari env/file). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Tipe Secret ⭐

**Test:** `TestPemanasan01Secret`

Lengkapi method `Secret`:

| Method | Hasil |
|---|---|
| `Reveal()` | nilai asli |
| `String()` | `[REDACTED]` (untuk `%v`, `%s`, `Println`) |
| `GoString()` | `secretlab.Secret([REDACTED])` (untuk `%#v`) |
| `LogValue()` | `slog.StringValue("[REDACTED]")` |
| `MarshalJSON()` | `"[REDACTED]"` (string JSON, dengan tanda kutip) |

```go
c := struct{ User string; Pass Secret }{"app", NewSecret("p4ss")}
fmt.Sprintf("%+v", c) // {User:app Pass:[REDACTED]}
json.Marshal(c)       // {"User":"app","Pass":"[REDACTED]"}
```

<details><summary>Petunjuk</summary>

Semuanya satu baris. `MarshalJSON` harus mengembalikan JSON yang valid, jadi ``[]byte(`"[REDACTED]"`)`` dengan tanda kutip.

</details>

---

## Pemanasan 2 — BacaSecret ⭐

**Test:** `TestPemanasan02BacaSecret`

Baca secret `nama` lewat `lookup`:

1. Jika `<nama>_FILE` diset dan tidak kosong: `os.ReadFile`, buang `\n`/`\r\n` di akhir. Gagal baca → error yang menyebut `<nama>_FILE`.
2. Jika tidak: nilai `<nama>`.
3. Hasil kosong → error yang membungkus `ErrSecretKosong` dan menyebut `nama`.

```go
BacaSecret("JWT_KEY", envDari{"JWT_KEY": "abc"})                    // "abc"
BacaSecret("JWT_KEY", envDari{"JWT_KEY_FILE": "/run/secrets/jwt"})  // isi file tanpa newline
BacaSecret("JWT_KEY", envDari{})                                    // ErrSecretKosong
```

<details><summary>Petunjuk</summary>

`strings.TrimRight(s, "\r\n")` membuang semua `\r` dan `\n` di akhir. Bungkus error dengan `fmt.Errorf("%s: %w", nama, ErrSecretKosong)`.

</details>

---

## Soal 1 — MuatConfig (fail fast) ⭐⭐

**Test:** `TestSoal01MuatConfig`

| Variabel | Aturan |
|---|---|
| `PORT` | opsional, default 8080, bilangan bulat 1..65535 |
| `ENV` | opsional, default `dev`, salah satu dari `dev`/`staging`/`prod` |
| `DATABASE_URL` | wajib (boleh `_FILE`), skema `postgres`/`postgresql`, host tidak kosong |
| `JWT_KEY` | wajib (boleh `_FILE`), minimal 32 byte |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | wajib jika `ENV=prod` |

- **Satu error per variabel** yang bermasalah, digabung dengan `errors.Join`. Test menghitung jumlahnya lewat `Unwrap() []error`.
- Setiap pesan menyebut nama variabelnya.
- Pesan **tidak boleh** memuat nilai secret. Hati-hati: error dari `url.Parse` memuat URL lengkap, termasuk password (lihat materi bagian 2).
- Ada error → `Config{}`.

```
PORT harus 1..65535, dapat "abc"
ENV harus dev|staging|prod, dapat "production"
DATABASE_URL harus URL postgres:// dengan host
JWT_KEY minimal 32 byte, dapat 30 byte
```

<details><summary>Petunjuk</summary>

Kumpulkan ke `var errs []error`, lalu `errors.Join(errs...)` di akhir. Pakai `BacaSecret` dari Pemanasan 2 untuk `DATABASE_URL` dan `JWT_KEY`. Untuk URL: `u, err := url.Parse(...)`, cek `err`, `u.Scheme`, `u.Host`, tapi **jangan** sertakan `err` di pesanmu.

</details>

---

## Soal 2 — TLSConfigServer ⭐

**Test:** `TestSoal02TLSServer`

Kembalikan `&tls.Config{Certificates: ..., MinVersion: tls.VersionTLS12}`. Tidak lebih.

Test menjalankan server HTTPS sungguhan: klien biasa harus bernegosiasi **TLS 1.3**, klien yang dibatasi TLS 1.2 diterima, dan klien yang dibatasi TLS 1.0–1.1 ditolak. Test juga memastikan kamu tidak mengisi `CipherSuites`, `MaxVersion`, atau `InsecureSkipVerify`.

<details><summary>Petunjuk</summary>

Soal ini sengaja pendek. Pelajarannya: default Go sudah benar, dan konfigurasi tambahan lebih sering merusak daripada memperbaiki.

</details>

---

## Soal 3 — mTLS ⭐⭐

**Test:** `TestSoal03MTLS`

- `TLSConfigMTLS(cert, clientCAs)`: `MinVersion` TLS 1.3, `ClientAuth: tls.RequireAndVerifyClientCert`, `ClientCAs`.
- `TLSConfigKlien(cert, rootCAs)`: `RootCAs`, `MinVersion` TLS 1.2, `Certificates` hanya jika `cert != nil`.

Test memastikan:

- klien dengan sertifikat dari CA internal → 200, dan server melihat `CN=svc-billing`,
- klien tanpa sertifikat → gagal,
- klien dengan sertifikat dari CA lain → gagal,
- klien yang tidak mempercayai CA server → gagal (klien juga memverifikasi server).

<details><summary>Petunjuk</summary>

`cert` di `TLSConfigKlien` bertipe pointer supaya bisa `nil`: `c.Certificates = []tls.Certificate{*cert}`.

</details>

---

## Soal 4 — SecurityHeaders & RedirectKeHTTPS ⭐⭐

**Test:** `TestSoal04SecurityHeaders`

`SecurityHeaders(next)` men-set header berikut **sebelum** memanggil `next`:

```
X-Content-Type-Options: nosniff
Content-Security-Policy: default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'
Referrer-Policy: strict-origin-when-cross-origin
Strict-Transport-Security: max-age=63072000; includeSubDomains     ← hanya jika r.TLS != nil
```

Status dan body dari `next` tidak boleh berubah.

`RedirectKeHTTPS(host)` membalas **308** dengan `Location: https://<host><RequestURI>`. Header `Host` dari request diabaikan:

```
POST http://evil.example/x  (Host: evil.example)  →  308 https://app.contoh.id/x
```

<details><summary>Petunjuk</summary>

`httptest.NewRequest` dengan URL `https://...` otomatis mengisi `r.TLS`. Untuk redirect, `http.Redirect(w, r, url, http.StatusPermanentRedirect)` dan `r.URL.RequestURI()` (path + query).

</details>

---

## Soal 5 — KeyRing untuk rotasi ⭐⭐⭐

**Test:** `TestSoal05KeyRing`

- `Tambah(id, key)`: error jika id kosong, mengandung `.`, sudah ada, atau key < 32 byte. Simpan **salinan** key. Key pertama otomatis aktif.
- `Aktifkan(id)`: error jika id tidak ada.
- `Hapus(id)`: error jika tidak ada atau sedang aktif.
- `Tandatangani(msg)`: `"<idAktif>.<base64url(HMAC-SHA256(key, msg))>"`. Error jika belum ada key.
- `Verifikasi(msg, tag)`: cari key berdasarkan id di tag (aktif atau tidak), lalu `hmac.Equal`. Tag rusak → false.

```go
kr.Tambah("2026-01", k1)       // aktif: 2026-01
t1, _ := kr.Tandatangani(msg)  // "2026-01.…"
kr.Tambah("2026-02", k2)
kr.Aktifkan("2026-02")
kr.Verifikasi(msg, t1)         // true: key lama masih di ring
kr.Hapus("2026-01")
kr.Verifikasi(msg, t1)         // false
```

Dipanggil dari 20 goroutine sekaligus (`-race`).

<details><summary>Petunjuk</summary>

`sync.RWMutex`: `Lock` untuk Tambah/Aktifkan/Hapus, `RLock` untuk Tandatangani/Verifikasi. `strings.Cut(tag, ".")` memisahkan id dan signature. Salinan key: `append([]byte(nil), key...)` atau `bytes.Clone`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis `main.go` kecil di luar folder ini yang memakai `MuatConfig(os.LookupEnv)`, `SecurityHeaders`, server HTTPS dengan `TLSConfigServer`, dan server `:8080` dengan `RedirectKeHTTPS`.
2. Ganti `Certificates` di `TLSConfigServer` dengan `GetCertificate` yang memuat ulang sertifikat dari disk ketika file berubah, supaya rotasi sertifikat tidak butuh restart.
3. Pasang `govulncheck` (`go install golang.org/x/vuln/cmd/govulncheck@latest`) dan jalankan `govulncheck ./...` di proyek ini. Kerentanan mana yang terjangkau dan mana yang hanya informasi?
