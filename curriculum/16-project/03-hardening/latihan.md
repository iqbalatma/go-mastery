# Latihan: Auth, Rate Limit, Observability

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/16-project/03-hardening/`.

**Kode pendukung (`pendukung.go`):** berisi kode JADI dari tahap 1 dan 2 yang dibutuhkan di sini, jadi kamu bisa mengerjakan tahap ini walaupun belum menyelesaikan tahap sebelumnya. Kamu **tidak perlu mengubahnya**. Isinya:

- Domain: `User`, `Link` (+ `OwnedBy`), error domain `ErrNotFound`, `ErrConflict`, `ErrUnauthorized`, `ErrForbidden`, dan `*ValidationError` (sesuai desain tahap 1).
- HTTP helper: `WriteJSON`, `WriteError` (memetakan error domain ke status + JSON error), `WriteErrorCode` (untuk 413/429), `ErrorResponse`, `LinkResponse`, `ToLinkResponse`.
- Context helper: `WithUserID`/`UserIDFrom`, `WithRequestID`/`RequestIDFrom` (key unexported, lihat Modul 5 › context.Value).
- `MemStore`: pengganti repository SQLite tahap 2 (map + mutex) dengan method `CreateUser`, `UserByEmail`, `CreateLink`, `LinkByCode`, `DeleteLink`. Error-nya sama dengan repository SQLite, jadi handler-mu bisa dipindah ke sana tanpa diubah.
- `FakeClock`: jam palsu (`Now`, `Advance`) untuk menguji kode yang bergantung waktu.

**Aturan main:** semua respons error harus lewat `WriteError`/`WriteErrorCode`, supaya bentuk JSON-nya konsisten dengan desain API tahap 1. Test bcrypt memakai `bcrypt.MinCost` agar cepat.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (bcrypt dan middleware). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman. Soal 6 (`Login`) memanggil `SignToken` dari Soal 1 dan `HashPassword`/`CheckPassword` dari Pemanasan 1, jadi selesaikan itu dulu. Soal lain saling independen.

---

## Pemanasan 1 — HashPassword & CheckPassword ⭐

**Test:** `TestPemanasan01HashPassword`

Bungkus `golang.org/x/crypto/bcrypt` dengan validasi panjang.

```go
h, err := HashPassword("rahasia123", bcrypt.DefaultCost) // hash 60 byte, err nil
CheckPassword(h, "rahasia123") // true
CheckPassword(h, "salah")      // false
CheckPassword(nil, "apa saja") // false, tidak panic

HashPassword("1234567", 10)              // nil, ErrPasswordLength (7 byte)
HashPassword(strings.Repeat("é", 37), 10) // nil, ErrPasswordLength (74 BYTE)
```

Test juga memeriksa bahwa cost di dalam hash sama dengan argumen `cost`, dan dua hash password yang sama berbeda (salt acak).

<details><summary>Petunjuk</summary>

`len(password)` menghitung byte, persis yang dibutuhkan. `bcrypt.GenerateFromPassword([]byte(pw), cost)` untuk hash, `bcrypt.CompareHashAndPassword(hash, []byte(pw)) == nil` untuk cek. Jangan bandingkan hash dengan `bytes.Equal`.

</details>

---

## Pemanasan 2 — RequestID ⭐

**Test:** `TestPemanasan02RequestID`

Middleware yang memastikan setiap request punya ID.

```
X-Request-ID: abc-123_X.y      → dipakai ulang
(tidak ada)                    → ID baru, 32 karakter hex
X-Request-ID: <script>         → tidak valid, ganti ID baru
X-Request-ID: aaaa...(65 char) → terlalu panjang, ganti ID baru
```

ID yang dipakai harus (1) tersedia untuk handler lewat `RequestIDFrom(r.Context())` dan (2) dikirim balik di header response `X-Request-ID`.

<details><summary>Petunjuk</summary>

Validasi karakter dengan loop `for _, c := range id`. ID baru: `b := make([]byte, 16); rand.Read(b); hex.EncodeToString(b)` (pakai `crypto/rand`). Set header response **sebelum** memanggil `next`, lalu `next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))`.

</details>

---

## Soal 1 — SignToken & VerifyToken ⭐⭐

**Test:** `TestSoal01Token`

Token sesi stateless bertanda tangan HMAC-SHA256. Formatnya ditetapkan di doc comment (test membandingkan byte per byte):

```
payload = "42.1767225600"
token   = base64url(payload) + "." + base64url(HMAC-SHA256(secret, base64url(payload)))
```

```go
tok := SignToken(secret, 42, exp)
VerifyToken(secret, tok, sebelumExp)    // 42, nil
VerifyToken(secret, tok, exp)           // 0, ErrTokenExpired (now >= exp)
VerifyToken(kunciLain, tok, sebelumExp) // 0, ErrInvalidToken
VerifyToken(secret, payloadDiganti+"."+sigLama, ...) // 0, ErrInvalidToken
```

Edge case yang dites: token tanpa titik, tiga bagian, bagian kosong, signature bukan base64, payload bukan angka, userID `0` atau negatif, payload tanpa exp. Dan satu yang licik: token expired **dengan signature salah** harus `ErrInvalidToken`, bukan `ErrTokenExpired`. Kamu tidak boleh mempercayai isi payload sebelum signature terbukti.

<details><summary>Petunjuk</summary>

- `base64.RawURLEncoding` (tanpa padding `=`, aman di URL dan cookie).
- `strings.Cut(token, ".")` lalu pastikan bagian kedua tidak mengandung titik lagi.
- Hitung ulang HMAC dari bagian pertama (string base64-nya, bukan payload yang sudah di-decode), bandingkan dengan `hmac.Equal`.
- Baru decode payload, `strings.Cut` lagi, `strconv.ParseInt` dua kali.

</details>

---

## Soal 2 — RequireAuth ⭐⭐

**Test:** `TestSoal02RequireAuth`

Middleware autentikasi yang menggantikan header `X-User-ID` dari tahap 2.

```
Authorization: Bearer <token>  → next dipanggil, UserIDFrom(ctx) = 7
Authorization: bearer <token>  → sama (skema case-insensitive)
Cookie: session=<token>        → sama
(tanpa token)                  → 401 {"error":{"code":"unauthorized",...}}
Authorization: Basic <token>   → 401
token expired / rusak          → 401
```

Untuk semua kasus 401, `next` **tidak boleh** dipanggil.

<details><summary>Petunjuk</summary>

`scheme, tok, _ := strings.Cut(r.Header.Get("Authorization"), " ")` lalu `strings.EqualFold(scheme, "Bearer")`. Jika header Authorization kosong, coba `r.Cookie("session")`. Satu panggilan `VerifyToken`; error apa pun → `WriteError(w, ErrUnauthorized)` dan `return`.

</details>

---

## Soal 3 — LinkHandler dengan cek kepemilikan ⭐⭐

**Test:** `TestSoal03LinkOwnership`

Handler untuk `GET` dan `DELETE /api/links/{code}`, dengan otorisasi per resource.

| Kasus | Status |
|---|---|
| GET link sendiri | 200 + `LinkResponse` |
| DELETE link sendiri | 204, body kosong |
| GET/DELETE link milik orang lain | 404 `not_found` |
| GET/DELETE kode tidak ada | 404 `not_found` |
| Tidak ada user di context | 401 `unauthorized` |

Test memeriksa bahwa body 404 untuk "milik orang lain" dan "tidak ada" **identik**, dan bahwa link milik user lain benar-benar tidak terhapus.

<details><summary>Petunjuk</summary>

Buat `http.NewServeMux()` dengan pattern `"GET /api/links/{code}"` dan `"DELETE /api/links/{code}"`, ambil kode dengan `r.PathValue("code")`. Tulis satu helper `owned(r) (Link, error)` yang dipakai kedua handler, supaya cek pemilik tidak mungkin terlupa di salah satunya. Bukan milik → kembalikan `ErrNotFound`.

</details>

---

## Soal 4 — IPRateLimiter ⭐⭐⭐

**Test:** `TestSoal04RateLimit`

Token bucket per IP dengan jam yang di-inject, plus middleware-nya.

```go
clk := NewFakeClock(t0)
l := NewIPRateLimiter(0.5, 3, clk.Now) // 1 token per 2 detik, burst 3
l.Allow("1.1.1.1") // true, 0   (×3)
l.Allow("1.1.1.1") // false, 2s
l.Allow("2.2.2.2") // true, 0   (bucket sendiri)
clk.Advance(time.Second)
l.Allow("1.1.1.1") // false, 1s (baru 0.5 token)
```

Yang dites:

- Isi ulang pecahan dan batas `burst` (setelah lama diam, tetap hanya `burst` token).
- `retryAfter` = waktu sampai 1 token tersedia.
- 200 goroutine paralel ke satu IP dengan rate 0 → tepat `burst` yang lolos (`-race` aktif).
- `Cleanup(idle)` menghapus bucket yang idle ≥ `idle` dan mengembalikan jumlahnya.
- `ClientIP` mengambil host dari `RemoteAddr` (termasuk IPv6 `[2001:db8::1]:80` → `2001:db8::1`) dan **mengabaikan** `X-Forwarded-For`.
- `RateLimit`: 429 `rate_limited` dengan `Retry-After` dalam detik **dibulatkan ke atas** (0,5 s → `"1"`), dan `next` tidak dipanggil.

<details><summary>Petunjuk</summary>

- Satu `sync.Mutex` untuk seluruh map cukup di sini. Sharding baru perlu kalau profil menunjukkan contention (Modul 10 › pprof).
- Saat `Allow`: `tokens = min(burst, tokens + elapsed*rate)`, simpan `last = now`, lalu ambil token jika `tokens >= 1`.
- `retryAfter = (1 - tokens) / rate` detik. Rate 0 → kembalikan durasi sangat besar (jangan bagi nol).
- `net.SplitHostPort` untuk `ClientIP`.
- `math.Ceil(wait.Seconds())`, lalu `max(…, 1)`.

</details>

---

## Soal 5 — Observe & Recover ⭐⭐⭐

**Test:** `TestSoal05Observability`

Dua middleware yang dipasang `Observe(logger, m, now, Recover(logger, mux))`.

**Observe** menghasilkan satu log JSON per request:

```json
{"level":"INFO","msg":"request","request_id":"req-GET/api/links/abc","method":"GET",
 "route":"GET /api/links/{code}","status":200,"bytes":4,"duration_ms":30}
```

dan metrik RED per route:

```go
m.Snapshot()
// map[GET /api/links/{code}:{2 0 60ms} GET /boom:{1 1 0s} POST /api/links:{1 0 5ms} unmatched:{1 0 0s}]
```

- `route` diambil dari `r.Pattern` **setelah** `next` selesai; kosong → `"unmatched"`.
- Status default 200; `Errors` hanya status ≥ 500; level log ERROR untuk status ≥ 500.
- `now()` dipanggil tepat dua kali (awal dan akhir). Test memajukan `FakeClock` di dalam handler.
- `Snapshot` mengembalikan salinan.

**Recover** menangkap panic, menulis log `"panic"` (atribut `panic` dan `request_id`), lalu membalas 500 `internal` **tanpa** detail panic di body. Panic `http.ErrAbortHandler` harus diteruskan (re-panic).

<details><summary>Petunjuk</summary>

- Wrapper `type statusWriter struct { http.ResponseWriter; status, bytes int }` dengan override `WriteHeader` dan `Write`. Inisialisasi `status: 200`.
- `logger.LogAttrs(r.Context(), level, "request", slog.String(...), slog.Int(...), slog.Int64("duration_ms", dur.Milliseconds()))`.
- Kenapa `r.Pattern` terlihat dari luar mux? Baca materi bagian 6 tentang `r.WithContext`.
- Recover: `defer func() { v := recover(); ... }()`. Bandingkan `v == http.ErrAbortHandler`.

</details>

---

## Soal 6 — Register & Login ⭐⭐⭐

**Test:** `TestSoal06RegisterLogin`

Handler `POST /api/register` dan `POST /api/login` lengkap dengan hardening.

```
POST /api/register {"email":"  Ani@Contoh.ID ","password":"rahasia123"}
→ 201 {"id":1,"email":"ani@contoh.id"}

POST /api/register (email sama)                          → 409 conflict
POST /api/register {"email":"Budi <budi@contoh.id>","password":"pendek"}
→ 400 validation_failed, fields: {email: ..., password: ...}   (dua-duanya!)
POST /api/register {bukan json / field "admin" / body kosong} → 400 validation_failed
body > 1 MiB (register maupun login)                     → 413 payload_too_large

POST /api/login {"email":"ANI@contoh.id","password":"rahasia123"}
→ 200 {"token":"..."} + Set-Cookie: session=...; Path=/; Expires=...; HttpOnly; Secure; SameSite=Lax

POST /api/login password salah    → 401 ┐ body identik,
POST /api/login email tak dikenal → 401 ┘ tanpa cookie
```

Token harus sama persis dengan `SignToken(h.Secret, user.ID, h.Now().Add(h.TokenTTL))`.

<details><summary>Petunjuk</summary>

- Tulis helper `decodeBody(w, r, v) bool`: `json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBodyBytes))`, `DisallowUnknownFields()`, lalu `errors.As(err, &*http.MaxBytesError)` → 413, error lain → `ValidationError{"body": ...}`.
- Email: `strings.ToLower(strings.TrimSpace(...))`, lalu `a, err := mail.ParseAddress(email)` dan cek `a.Address == email`.
- Kumpulkan error ke `map[string]string`, kirim sekali.
- Hash dummy untuk login: tambahkan field `sync.Once` + `[]byte` ke `AuthHandler` (boleh), buat dengan `h.Cost`.
- Response register: `map[string]any{"id": u.ID, "email": u.Email}`. Jangan kirim struct `User` (ada `PasswordHash`).

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Rakit `NewServer` dari materi bagian 1 di file test sendiri, lalu tulis satu test end-to-end: register → login → buat link (dengan token) → GET link milik sendiri → GET link milik user lain (404) → 11 request create beruntun (yang ke-11 kena 429).
2. Ganti `IPRateLimiter` dengan `golang.org/x/time/rate` (`AllowN(now, 1)` dan `ReserveN(now, 1).DelayFrom(now)`), dan pastikan `TestSoal04RateLimit` subtest middleware tetap lolos.
3. Tambahkan re-hash otomatis di `Login`: jika `bcrypt.Cost(u.PasswordHash) < h.Cost`, hash ulang password dan simpan (butuh method `UpdatePasswordHash` di store).
