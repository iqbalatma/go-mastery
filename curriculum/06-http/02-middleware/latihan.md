# Latihan: Middleware Chain & ResponseWriter Wrapping

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/06-http/02-middleware/`.

Semua test memakai `httptest`, tanpa jaringan luar. Semua middleware memakai tipe `Middleware func(http.Handler) http.Handler` yang sudah dideklarasikan di `soal.go`. Kamu bebas menambah fungsi atau tipe pembantu (misalnya tipe key context).

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar. Soal 1–6 memakai konsep di bagian 🔬 Pendalaman. Soal 6 merakit middleware dari soal-soal sebelumnya, jadi kerjakan terakhir.

---

## Pemanasan 1 — AddHeader ⭐

**Test:** `TestPemanasan01AddHeader`

`AddHeader(key, value)` mengembalikan middleware yang menambahkan header ke response, lalu memanggil handler berikutnya.

```go
h := AddHeader("X-App", "gomastery")(appHandler)
// response: X-App: gomastery, body dari appHandler tetap utuh
```

Dua `AddHeader` dengan key yang sama harus menghasilkan **dua** nilai (`Header().Add`, bukan `Set`).

<details><summary>Petunjuk</summary>

Tiga lapis: `return func(next http.Handler) http.Handler { return http.HandlerFunc(func(w, r) { ...; next.ServeHTTP(w, r) }) }`. Header harus ditambahkan **sebelum** `next`, karena setelah handler menulis body, header sudah terkunci.

</details>

---

## Pemanasan 2 — Chain ⭐

**Test:** `TestPemanasan02Chain`

`Chain(h, A, B, C)` harus sama dengan `A(B(C(h)))`. Test mencatat urutan:

```
masuk A, masuk B, masuk C, handler, keluar C, keluar B, keluar A
```

`Chain(h)` tanpa middleware mengembalikan `h` apa adanya.

<details><summary>Petunjuk</summary>

Bungkus dari middleware **terakhir** ke pertama: `for i := len(mws) - 1; i >= 0; i-- { h = mws[i](h) }`. Atau `for _, mw := range slices.Backward(mws)`.

</details>

---

## Soal 1 — Recover ⭐

**Test:** `TestSoal01Recover`

`Recover(logf)` menangkap panic dari handler berikutnya:

- Panic biasa → panggil `logf` **sekali** dengan pesan yang memuat nilai panic (misalnya `logf("panic: %v", p)`), lalu `http.Error(w, "internal server error", 500)`.
- `panic(http.ErrAbortHandler)` → panic-kan ulang. Test menangkapnya dengan `recover()`.
- Tanpa panic → tidak ada log, response tidak berubah.

<details><summary>Petunjuk</summary>

`defer func() { p := recover(); if p == nil { return }; ... }()` sebelum `next.ServeHTTP`. Bandingkan `p == http.ErrAbortHandler` (nilai panic bertipe `any` yang berisi error yang sama, jadi `==` bekerja).

</details>

---

## Soal 2 — RequestID ⭐⭐

**Test:** `TestSoal02RequestID`

Middleware `RequestID` dan accessor `RequestIDFrom(ctx)`:

- Header request `X-Request-ID` **valid** (1–64 karakter, hanya `A-Z a-z 0-9 -`) → pakai apa adanya.
- Tidak ada / tidak valid (ada spasi, terlalu panjang, `<script>`, byte NUL) → buat ID baru: 8 byte dari `crypto/rand`, di-encode jadi **16 karakter hex huruf kecil**.
- Set header response `X-Request-ID` sebelum memanggil `next`, dan simpan ID ke context.
- `RequestIDFrom` mengembalikan `""` jika tidak ada. Key context **wajib** tipe privat: test memastikan `context.WithValue(ctx, "requestID", "palsu")` tidak terbaca.

Test membuat 1000 request tanpa header dan memeriksa semua ID unik.

<details><summary>Petunjuk</summary>

`type ctxKey int` lalu `const keyRequestID ctxKey = 0`. Untuk ID acak: `var b [8]byte; rand.Read(b[:]); hex.EncodeToString(b[:])`. Validasi karakter dengan loop sederhana atas `range s`.

</details>

---

## Soal 3 — StatusRecorder & Logging ⭐⭐

**Test:** `TestSoal03Logging`

Bagian A, `StatusRecorder` (wrapper `ResponseWriter`):

- `Status()`: status **pertama** yang ditulis. `Write` tanpa `WriteHeader` berarti 200. Belum menulis apa pun → 200.
- `Bytes()`: total byte yang berhasil ditulis.
- `WriteHeader` dan `Write` tetap diteruskan ke writer asli.
- `Unwrap() http.ResponseWriter` mengembalikan writer asli.

```go
sr := NewStatusRecorder(w)
sr.WriteHeader(404)
sr.WriteHeader(500)           // diabaikan oleh klien, juga oleh recorder
io.WriteString(sr, "hilang")
sr.Status(), sr.Bytes()       // 404, 6
```

Bagian B, `Logging(logf)`: bungkus writer dengan `StatusRecorder`, panggil `next`, lalu panggil `logf` **sekali** dengan `LogEntry{Method, Path, Pattern, Status, Bytes, Duration}`.

Test memasang `Logging` di **luar** sebuah `http.ServeMux`, lalu memeriksa:

| Request | Status | Bytes | Pattern |
|---|---|---|---|
| `POST /items/9` | 201 | 6 | `POST /items/{id}` |
| `GET /stream` (handler memanggil `http.NewResponseController(w).Flush()`) | 200 | 3 | `GET /stream` |
| `GET /nope` | 404 | 19 | `""` |

Request `/stream` hanya lolos jika `Flush` menembus wrapper-mu sampai ke `httptest.ResponseRecorder` asli (`rec.Flushed == true`).

<details><summary>Petunjuk</summary>

- Status 0 berarti "belum ditulis". Di `WriteHeader` catat hanya jika masih 0; di `Write` set ke 200 jika masih 0.
- `Flush` lewat `ResponseController` bekerja otomatis begitu ada method `Unwrap()`.
- Baca `r.Pattern` **setelah** `next.ServeHTTP` selesai: mux mengisinya saat memilih route.
- `/nope` berisi `404 page not found\n` = 19 byte.

</details>

---

## Soal 4 — Auth ⭐⭐

**Test:** `TestSoal04Auth`

`Auth(tokens)` memeriksa `Authorization: Bearer <token>`. `tokens` memetakan token ke nama user.

- Skema `Bearer` **case-insensitive** (`bearer`, `BEARER` diterima).
- Token valid → simpan user ke context, panggil `next`. `UserFrom(ctx)` mengembalikan `(user, true)`.
- Gagal (header kosong, `Bearer` tanpa token, skema `Basic`, token tidak dikenal, token tanpa skema) → **401**, header `WWW-Authenticate: Bearer`, `Content-Type: application/json`, body `{"error":"unauthorized"}`, dan `next` **tidak** dipanggil.

```
Authorization: Bearer rahasia-1   → 200 "halo budi"
Authorization: Basic cmFoYXNpYS0x → 401
(tanpa header)                    → 401
```

<details><summary>Petunjuk</summary>

`scheme, token, ok := strings.Cut(header, " ")` lalu `strings.EqualFold(scheme, "Bearer")`. Set semua header sebelum `WriteHeader(401)`, lalu `return`.

</details>

---

## Soal 5 — CORS ⭐⭐⭐

**Test:** `TestSoal05CORS`

`CORS(allowed)` dengan origin dicocokkan persis:

| Kondisi | Perilaku |
|---|---|
| Tidak ada header `Origin` | Teruskan ke `next` tanpa header CORS apa pun. |
| Ada `Origin` (diizinkan atau tidak) | Tambahkan `Vary: Origin`. |
| **Preflight** (`OPTIONS` + header `Access-Control-Request-Method`), origin diizinkan | **204**, body kosong, `next` tidak dipanggil. Header: `Access-Control-Allow-Origin: <origin>`, `Access-Control-Allow-Methods: GET, POST, PUT, PATCH, DELETE`, `Access-Control-Allow-Headers: <isi Access-Control-Request-Headers>` (jika ada), `Access-Control-Max-Age: 600`. |
| Preflight, origin tidak diizinkan | **403**, tanpa `Access-Control-Allow-Origin`, `next` tidak dipanggil. |
| Request biasa, origin diizinkan | Set `Access-Control-Allow-Origin: <origin>`, panggil `next`. |
| Request biasa, origin tidak diizinkan | Panggil `next` **tanpa** `Access-Control-Allow-Origin` (browser yang akan memblokir). |
| `OPTIONS` tanpa `Access-Control-Request-Method` | Bukan preflight: perlakukan sebagai request biasa. |

<details><summary>Petunjuk</summary>

Ubah `allowed` menjadi set (`map[string]bool`) di lapisan factory, sekali saja. Urutan di handler: cek `Origin` kosong → `Vary` → cek preflight → request biasa. Lihat diagram CORS di materi bagian 7.

</details>

---

## Soal 6 — Merakit Aplikasi ⭐⭐

**Test:** `TestSoal06App`

`NewApp(tokens)` merakit `http.ServeMux` dengan middleware dari soal-soal sebelumnya:

```
GET /public       → "public"                  (tanpa login)
GET /admin/stats  → "stats untuk <user>"      (HANYA route ini memakai Auth)
GET /panic        → panic                     (harus menjadi 500, bukan koneksi putus)
```

- `RequestID` dan `Recover` berlaku **global**: setiap response (termasuk 404 dan 500) punya `X-Request-ID`.
- `POST /public` → 405 (pakai method di pattern).
- Test juga mengirim 20 request paralel lewat server sungguhan.

<details><summary>Petunjuk</summary>

`mux.Handle("GET /admin/stats", Auth(tokens)(http.HandlerFunc(...)))` untuk per route, lalu `Chain(mux, RequestID, Recover(...))` untuk global. Pikirkan: kenapa response 500 dari `/panic` tetap membawa `X-Request-ID`, walaupun `Recover` yang menulisnya?

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan method `Flush()` ke `StatusRecorder` yang meneruskan lewat `http.NewResponseController`, lalu buktikan dengan test bahwa `w.(http.Flusher)` kini berhasil.
2. Buat middleware `Metrics` yang menghitung request per `r.Pattern` dan status (`map[string]map[int]int` aman concurrency), dan pastikan route 404 tidak membuat label baru per path.
3. Ubah `Recover` supaya, jika header sudah terkirim sebelum panic, ia memutus koneksi dengan `panic(http.ErrAbortHandler)` alih-alih menulis 500 yang pasti diabaikan.
