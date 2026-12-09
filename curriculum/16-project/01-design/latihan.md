# Latihan: Desain & Struktur Proyek

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/16-project/01-design/`.

**File pendukung:** `pendukung.go` berisi bagian proyek yang sudah jadi: konstanta `Alphabet` dan `MaxURLLength`, variabel `Version`, error domain (`ErrNotFound`, `ErrConflict`, `ErrUnauthorized`, `ErrForbidden`, `ErrInvalidURL`), tipe `ValidationError`, `User`, `Link`, `CreateLinkInput`, `ErrorBody`/`ErrorResponse`, `Config`, dan fungsi `IsReserved`. Kamu tidak perlu mengubahnya. Tahap 2–4 memakai salinan tipe-tipe ini, jadi apa pun hasil tahap ini, kamu tetap bisa lanjut ke tahap berikutnya.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (aturan alias, menyusun URL pendek). Soal 1–6 membangun fondasi domain Linkpendek dari bawah: validasi URL, generator kode, konfigurasi, error domain, aturan "buat link", lalu `Run` yang merangkai config dan output. Pakai stdlib saja.

---

## Pemanasan 1 — ValidCode ⭐

**Test:** `TestPemanasan01ValidCode`

Alias kustom (`POST /api/links` dengan `"code": "promo-2026"`) boleh dipakai jika panjangnya **3–32 byte** dan hanya berisi `A-Z`, `a-z`, `0-9`, `_`, `-`.

```go
ValidCode("promo_2026-x")  // true
ValidCode("ab")            // false (terlalu pendek)
ValidCode("a/b")           // false (akan merusak routing)
ValidCode("émoji")         // false (non-ASCII)
ValidCode("API")           // true  (kata tercadang dicek terpisah oleh IsReserved)
```

<details><summary>Petunjuk</summary>

Iterasi per **byte** (`for i := 0; i < len(s); i++`), bukan per rune. Karakter non-ASCII terdiri dari byte ≥ 0x80, yang otomatis gagal pemeriksaan rentang `'a'..'z'` dan kawan-kawannya. Paket `regexp` juga bisa, tapi untuk aturan sesederhana ini loop lebih jelas dan lebih cepat.

</details>

---

## Pemanasan 2 — ShortURL ⭐

**Test:** `TestPemanasan02ShortURL`

Gabungkan `BaseURL` dari konfigurasi dengan kode menjadi URL pendek, dengan **tepat satu** `/` di antaranya.

```go
ShortURL("https://lnk.example", "abc")    // "https://lnk.example/abc"
ShortURL("https://lnk.example/", "abc")   // "https://lnk.example/abc"
ShortURL("https://x.example/s//", "Zz9")  // "https://x.example/s/Zz9"
```

<details><summary>Petunjuk</summary>

`strings.TrimRight(base, "/")` membuang semua `/` di ujung kanan. Hati-hati dengan `strings.TrimSuffix`, yang hanya membuang satu.

</details>

---

## Soal 1 — ValidateTargetURL ⭐⭐

**Test:** `TestSoal01ValidateTargetURL`

Validasi dan normalkan URL tujuan. Aturannya (lihat materi bagian "Validasi URL secara lengkap"):

1. Trim spasi. Kosong → error.
2. Panjang maksimal `MaxURLLength` (2048) byte.
3. `url.Parse` berhasil, scheme `http`/`https` (case-insensitive).
4. Host tidak kosong.
5. Tanpa userinfo.
6. Normalkan scheme dan host ke huruf kecil. Path, query, fragment tidak diubah.

Semua error wajib membungkus `ErrInvalidURL`, dan hasil string saat error harus `""`.

```go
ValidateTargetURL("  http://Example.COM/Path?q=Go#Frag  ") // "http://example.com/Path?q=Go#Frag", nil
ValidateTargetURL("HTTPS://EXAMPLE.com:8443/x")             // "https://example.com:8443/x", nil
ValidateTargetURL("example.com")                            // "", error (tanpa scheme)
ValidateTargetURL("javascript:alert(1)")                    // "", error
ValidateTargetURL("https://bank.example@evil.example/")     // "", error (userinfo)
```

<details><summary>Petunjuk</summary>

Setelah `u, err := url.Parse(s)`, periksa `u.Scheme`, `u.Host`, dan `u.User != nil`. Set `u.Host = strings.ToLower(u.Host)` lalu kembalikan `u.String()`. Bungkus dengan `fmt.Errorf("%w: alasan", ErrInvalidURL)` supaya pesan untuk pengguna tetap informatif dan `errors.Is` tetap bekerja. Pesan ini nanti muncul di `fields.url` respons API.

</details>

---

## Soal 2 — GenerateCode ⭐⭐

**Test:** `TestSoal02GenerateCode`

Buat kode acak `n` karakter dari `Alphabet` (base62) dengan membaca byte dari `r`, **tanpa bias modulo**:

- byte `b < 248` → karakter `Alphabet[b % 62]`,
- byte `b >= 248` → dibuang, baca byte berikutnya,
- satu byte menghasilkan paling banyak satu karakter, dibaca berurutan.

```go
GenerateCode(bytes.NewReader([]byte{0, 61, 62, 247, 248, 255, 1}), 5) // "0z0z1", nil
GenerateCode(rand.Reader, 7)                                         // mis. "aZ3k9Qx", nil
GenerateCode(rand.Reader, 0)                                         // "", error
```

Test juga memeriksa: dengan 256 byte berurutan (0–255) dan `n = 248`, **setiap** karakter muncul tepat 4 kali. Reader yang gagal atau habis sebelum `n` karakter terkumpul → `""` dan error yang membungkus error dari reader.

<details><summary>Petunjuk</summary>

Cara paling sederhana: buffer 1 byte dan `io.ReadFull(r, buf)` di dalam loop sampai `len(out) == n`. `io.ReadFull` menangani reader yang mengembalikan 0 byte tanpa error. Konstanta batasnya bisa ditulis `256 - 256%len(Alphabet)` supaya jelas asalnya. Kalau ingin lebih efisien, baca beberapa byte sekaligus, tapi pastikan urutan pemakaian byte tetap sama.

</details>

---

## Soal 3 — LoadConfig ⭐⭐

**Test:** `TestSoal03LoadConfig`

Muat `Config` dari map env. Nilai `""` dianggap tidak diset.

| Env | Field | Default | Validasi |
|---|---|---|---|
| `LINKPENDEK_ADDR` | `Addr` | `":8080"` | |
| `LINKPENDEK_BASE_URL` | `BaseURL` | **wajib** | URL absolut, scheme http/https, ada host. `/` di akhir dibuang. |
| `LINKPENDEK_DB_PATH` | `DBPath` | `"linkpendek.db"` | |
| `LINKPENDEK_SECRET` | `Secret` | **wajib** | minimal 32 byte |
| `LINKPENDEK_CODE_LENGTH` | `CodeLength` | `7` | bilangan bulat 4..16 |
| `LINKPENDEK_RATE_PER_MIN` | `RatePerMin` | `10` | bilangan bulat ≥ 1 |
| `LINKPENDEK_SHUTDOWN_TIMEOUT` | `ShutdownTimeout` | `10s` | `time.ParseDuration`, > 0 |
| `LINKPENDEK_ADMIN_ADDR` | `AdminAddr` | `"127.0.0.1:6060"` | |

Aturan error:

- **Kumpulkan semua** masalah, gabungkan dengan `errors.Join`.
- Setiap pesan **menyebut nama env**-nya.
- **Jangan pernah** memuat nilai `LINKPENDEK_SECRET` di pesan error.

```go
cfg, err := LoadConfig(map[string]string{
    "LINKPENDEK_BASE_URL": "https://lnk.example/",
    "LINKPENDEK_SECRET":   "0123456789abcdef0123456789abcdef",
})
// cfg.BaseURL == "https://lnk.example", cfg.CodeLength == 7, err == nil

_, err = LoadConfig(nil)
// err menyebut LINKPENDEK_BASE_URL dan LINKPENDEK_SECRET sekaligus
```

<details><summary>Petunjuk</summary>

Buat helper kecil `get(key, def)` yang mengembalikan default bila nilainya kosong, dan helper untuk int dengan rentang. Kumpulkan ke `var errs []error`, lalu di akhir `if err := errors.Join(errs...); err != nil { return Config{}, err }`. Untuk `SECRET`, sebutkan panjangnya saja (`len(secret)`), bukan isinya. `"10"` bukan durasi yang sah untuk `time.ParseDuration` (butuh satuan), dan itu memang diuji.

</details>

---

## Soal 4 — Error domain ⭐⭐

**Test:** `TestSoal04ErrorDomain`

Dua bagian:

**a.** `(*ValidationError).Error()`: `"validasi gagal: code: terlalu pendek; url: wajib diisi"`. Field diurutkan alfabetis, dipisah `"; "`. Tanpa field: `"validasi gagal"`.

**b.** `ToHTTPError(err)` memetakan error (yang mungkin dibungkus berlapis) ke status dan body:

| Error | Status | `code` | `message` | `fields` |
|---|---|---|---|---|
| `*ValidationError` | 400 | `validation_failed` | `input tidak valid` | `ve.Fields` |
| `ErrInvalidURL` | 400 | `validation_failed` | `input tidak valid` | `{"url": err.Error()}` |
| `ErrUnauthorized` | 401 | `unauthorized` | `butuh login` | |
| `ErrForbidden` | 403 | `forbidden` | `akses ditolak` | |
| `ErrNotFound` | 404 | `not_found` | `tidak ditemukan` | |
| `ErrConflict` | 409 | `conflict` | `sudah dipakai` | |
| lainnya | 500 | `internal` | `terjadi kesalahan internal` | |

```go
status, body := ToHTTPError(fmt.Errorf("handler: %w", fmt.Errorf("repo: %w", ErrNotFound)))
// 404, {"error":{"code":"not_found","message":"tidak ditemukan"}}

status, body = ToHTTPError(errors.New("pq: password=rahasia123"))
// 500, pesan generik; "rahasia123" tidak boleh muncul di body
```

<details><summary>Petunjuk</summary>

`switch { case errors.As(err, &ve): ... case errors.Is(err, ErrNotFound): ... }`. Untuk urutan field, kumpulkan key lalu `slices.Sort`. Biarkan `Fields` bernilai `nil` untuk error non-validasi supaya `omitempty` menghilangkannya dari JSON.

</details>

---

## Soal 5 — NewLink & OwnedBy ⭐⭐

**Test:** `TestSoal05NewLink`

Aturan bisnis "buat link", yang nanti dipanggil service di tahap 2:

1. `ownerID <= 0` → error yang membungkus `ErrUnauthorized`.
2. Validasi **semua** field, kumpulkan ke satu `*ValidationError`:
   - `"url"` → pesan error dari `ValidateTargetURL`,
   - `"code"` → jika `in.Code` tidak kosong dan tidak lolos `ValidCode` atau `IsReserved`.
3. Kalau valid dan `in.Code` kosong, panggil `gen()`. Error dari `gen` dibungkus. `gen` **tidak boleh** dipanggil jika input tidak valid atau owner tidak ada.
4. Hasil: `Link{Code, TargetURL (sudah dinormalkan), OwnerID, CreatedAt: now}`.

Lalu `Link.OwnedBy(userID)`: `true` hanya jika `userID > 0` dan sama dengan `OwnerID`.

```go
gen := func() (string, error) { return GenerateCode(rand.Reader, 7) }
l, _ := NewLink(CreateLinkInput{URL: " HTTPS://Example.COM/A "}, 42, gen, now)
// l.TargetURL == "https://example.com/A", l.OwnerID == 42, l.Code dari gen

_, err := NewLink(CreateLinkInput{URL: "ftp://x", Code: "a!"}, 1, gen, now)
// *ValidationError dengan Fields "url" dan "code"; gen tidak dipanggil
```

<details><summary>Petunjuk</summary>

Kenapa `gen` berupa fungsi, bukan `io.Reader`? Karena `NewLink` tidak peduli *bagaimana* kode dibuat, hanya bahwa ia perlu satu. Test memberi fungsi yang menghitung jumlah panggilannya. Di tahap 2, service mengoper closure yang memanggil `GenerateCode(rand.Reader, cfg.CodeLength)`.

</details>

---

## Soal 6 — Run: main yang bisa dites ⭐⭐⭐

**Test:** `TestSoal06Run`

Implementasikan `Run(args, env, stdout, stderr) int`:

| Perintah | stdout | stderr | Exit |
|---|---|---|---|
| `version` | `linkpendek <Version>\n` | | 0 |
| `check-config` (valid) | konfigurasi, format di bawah | (kosong) | 0 |
| `check-config` (tidak valid) | (kosong) | `config tidak valid:\n` + `err.Error()` + `\n` | 1 |
| tanpa argumen / perintah lain | (kosong) | teks yang memuat `usage` | 2 |

Format `check-config` (urutan dan format persis, durasi memakai `time.Duration.String()`):

```
addr=:8080
base_url=https://lnk.example
db_path=linkpendek.db
secret=[REDACTED]
code_length=7
rate_per_min=10
shutdown_timeout=10s
admin_addr=127.0.0.1:6060
```

Test memastikan nilai secret **tidak** muncul di stdout maupun stderr, baik saat valid maupun tidak.

<details><summary>Petunjuk</summary>

`switch args[0]` setelah memeriksa `len(args) == 0`. Pakai `fmt.Fprintf(stdout, ...)`, jangan `fmt.Println` (yang menulis ke `os.Stdout` dan tidak terlihat oleh test). Jangan memanggil `os.Exit` di dalam `Run`. Inilah inti polanya: `main` asli tinggal `os.Exit(Run(os.Args[1:], envMap(os.Environ()), os.Stdout, os.Stderr))`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Buat folder proyek sungguhan di luar repo ini: `go mod init`, `cmd/linkpendek/main.go` yang memanggil `Run`, dan pindahkan fungsi-fungsi tahap ini ke `internal/link` dan `internal/config`. Jalankan `go run ./cmd/linkpendek check-config` dengan env yang berbeda-beda.
2. Tulis fuzz test untuk `ValidateTargetURL` (lihat Modul 9 › Fuzzing) dengan properti: jika hasilnya sukses, maka memanggil `ValidateTargetURL` lagi pada hasil itu memberi string yang sama (idempoten), dan `url.Parse` pada hasil itu punya scheme http/https.
3. Tambahkan method `LogValue() slog.Value` pada `Config` yang menyembunyikan `Secret`, lalu buktikan dengan test bahwa `slog` tidak pernah mencetaknya.
