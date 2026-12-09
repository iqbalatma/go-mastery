# Latihan: SQL Injection, XSS, CSRF & SSRF di Go

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/12-security/03-owasp/`.

**File pendukung:** `pendukung.go` berisi tipe `User`, `Produk`, `Catatan`, fungsi `SiapkanDB` (membuat tabel dan data contoh), `UserIDDariRequest` (mensimulasikan middleware autentikasi), dan `DenganUserID` (dipakai test untuk "login"). Kamu tidak perlu mengubahnya. Test membuka database SQLite baru di folder sementara untuk setiap test (`modernc.org/sqlite`, placeholder `?`). Server HTTP di test berjalan di `127.0.0.1` lewat `httptest`, tanpa jaringan eksternal.

**Tentang input "jahat" di test:** string seperti `' OR '1'='1` atau `http://169.254.169.254/` hanya test case. Tugasmu memastikan kode **menolak** atau **menetralkannya**. Jangan ubah `soal_test.go`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (placeholder dan `html/template`). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — CariUserByEmail ⭐

**Test:** `TestPemanasan01CariUser`

Cari user dengan query berparameter:

```go
u, err := CariUserByEmail(db, "budi@contoh.id") // {2 budi@contoh.id Budi  user}, nil
_, err = CariUserByEmail(db, "' OR '1'='1")     // sql.ErrNoRows
```

Kolom tabel `users`: `id, email, nama, bio, role`. Test juga mengirim `x'; DROP TABLE users; --` dan memastikan tabel masih utuh.

<details><summary>Petunjuk</summary>

`db.QueryRow("SELECT id, email, nama, bio, role FROM users WHERE email = ?", email).Scan(...)`. `QueryRow(...).Scan` sudah mengembalikan `sql.ErrNoRows` jika tidak ada baris.

</details>

---

## Pemanasan 2 — RenderSapaan ⭐

**Test:** `TestPemanasan02RenderSapaan`

Render `<p>Halo, {{.}}!</p>` dengan `html/template`.

```go
RenderSapaan("Ani")                       // <p>Halo, Ani!</p>
RenderSapaan("<script>alert(1)</script>") // <p>Halo, &lt;script&gt;alert(1)&lt;/script&gt;!</p>
RenderSapaan(`Budi "B" & 'Co'`)           // <p>Halo, Budi &#34;B&#34; &amp; &#39;Co&#39;!</p>
```

<details><summary>Petunjuk</summary>

Parse template sekali di level package dengan `template.Must(template.New("s").Parse(...))`, lalu `Execute` ke `strings.Builder`. Pastikan import-nya `html/template`, bukan `text/template`.

</details>

---

## Soal 1 — ORDER BY dengan allowlist ⭐⭐

**Test:** `TestSoal01OrderByAllowlist`

`DaftarProduk(db, sortBy, arah, limit)`:

| Parameter | Nilai sah | Default |
|---|---|---|
| `sortBy` | `id`, `nama`, `harga` | `""` → `id` |
| `arah` | `asc`, `desc` (tidak peka huruf besar) | `""` → `asc` |
| `limit` | clamp ke 1..100, kirim sebagai placeholder | |

Nilai lain (`"harga; DROP TABLE produk"`, `"(SELECT 1)"`, `"Harga "`, `"naik"`) → `ErrSortTidakValid`.

```go
DaftarProduk(db, "harga", "desc", 2) // [Mangga Apel]
DaftarProduk(db, "id", "desc", 0)    // [Pisang] (limit 0 → 1)
```

<details><summary>Petunjuk</summary>

Placeholder tidak bisa dipakai untuk nama kolom (materi bagian 1). Pakai map `input → string SQL milikmu`: `map[string]string{"": "id", "id": "id", ...}[sortBy]`. Hasil kosong berarti tidak ada di allowlist. `min(max(limit, 1), 100)` untuk clamp.

</details>

---

## Soal 2 — LindungiCSRF ⭐⭐

**Test:** `TestSoal02CSRF`

Dua lapis:

1. Bungkus dengan `http.NewCrossOriginProtection().Handler(...)`. Request non-safe dengan `Sec-Fetch-Site: cross-site` atau `Origin` lain → 403, **walaupun token cocok**.
2. Double-submit token:
   - GET/HEAD/OPTIONS tanpa cookie `csrf_token` → set cookie baru (`Path=/`, `Secure`, `SameSite=Strict`, **tidak** `HttpOnly`) berisi token acak ≥ 128 bit, lalu lanjut ke `next`.
   - Method lain: header `X-CSRF-Token` tidak kosong dan sama dengan cookie (constant-time) → lanjut. Selain itu 403, dan `next` **tidak** dipanggil.

<details><summary>Petunjuk</summary>

Tulis handler double-submit sebagai `http.HandlerFunc`, lalu `return http.NewCrossOriginProtection().Handler(h)`. Kenapa cookie ini tidak HttpOnly? Karena JavaScript milikmu harus membacanya untuk mengisi header. Situs lain tetap tidak bisa membacanya (same-origin policy).

</details>

---

## Soal 3 — IPDiizinkan & ValidasiURLTujuan ⭐⭐

**Test:** `TestSoal03ValidasiTujuan`

`IPDiizinkan(ip)` mengembalikan `false` untuk: invalid, unspecified, loopback, private, link-local (unicast dan multicast), multicast, dan `100.64.0.0/10`. IPv4-mapped IPv6 (`::ffff:10.0.0.1`) diperlakukan sebagai IPv4.

`ValidasiURLTujuan(raw)` menolak (membungkus `ErrTujuanDiblokir`): parse gagal, skema selain `http`/`https`, host kosong, userinfo (`user:pass@`), host `localhost`/`*.localhost`, dan IP literal yang tidak diizinkan.

```go
IPDiizinkan(netip.MustParseAddr("169.254.169.254")) // false
IPDiizinkan(netip.MustParseAddr("100.64.0.1"))      // false (IsPrivate tidak mencakup ini!)
ValidasiURLTujuan("https://api.contoh.id/webhook")  // ok
ValidasiURLTujuan("http://[::ffff:127.0.0.1]/")     // ErrTujuanDiblokir
```

<details><summary>Petunjuk</summary>

`ip = ip.Unmap()` dulu, lalu gabungkan method `IsLoopback`, `IsPrivate`, dan seterusnya. Untuk CGNAT: `netip.MustParsePrefix("100.64.0.0/10").Contains(ip)`. Di URL, `u.Hostname()` sudah membuang kurung siku IPv6 dan port. Coba `netip.ParseAddr(host)`: kalau berhasil, berarti host adalah IP literal.

</details>

---

## Soal 4 — KlienAman dengan Dialer.Control ⭐⭐⭐

**Test:** `TestSoal04KlienAman`

Buat `*http.Client` yang:

- memakai `*http.Transport` sendiri dengan `Proxy: nil` dan `DialContext` dari `net.Dialer` yang `Control`-nya memeriksa IP tujuan dengan `izinkan`. Ditolak → error yang membungkus `ErrTujuanDiblokir` (test memakai `errors.Is` pada error dari `client.Get`),
- `Timeout` = `timeout`,
- mengikuti maksimal 3 redirect.

Test menjalankan server di `127.0.0.1`. Dengan `izinkan` yang menolak semua, request ke `127.0.0.1` dan ke `localhost` harus gagal. Dengan `izinkan` yang mengizinkan loopback, request berhasil, dan `izinkan` harus menerima `127.0.0.1`.

<details><summary>Petunjuk</summary>

Signature `Control` adalah `func(network, address string, c syscall.RawConn) error`. `address` berbentuk `"127.0.0.1:54321"` atau `"[::1]:443"`, jadi `netip.ParseAddrPort(address)`. Batas redirect: `CheckRedirect` menerima `via` (request sebelumnya). Error jika `len(via) > 3`.

</details>

---

## Soal 5 — BacaFileAman ⭐⭐

**Test:** `TestSoal05BacaFileAman`

- `filepath.IsLocal(nama)` false → `ErrPathTidakValid` (`../rahasia.txt`, `img/../../rahasia.txt`, path absolut, string kosong).
- Selain itu baca lewat `os.OpenRoot(dir)`. Symlink di dalam dir boleh. Symlink yang mengarah ke luar (relatif maupun absolut) harus gagal.

```go
BacaFileAman(pub, "img/logo.svg")    // "<svg/>", nil
BacaFileAman(pub, "img/../halo.txt") // "halo", nil
BacaFileAman(pub, "bocor.txt")       // error (symlink ke ../rahasia.txt)
```

<details><summary>Petunjuk</summary>

`root, err := os.OpenRoot(dir)`, `defer root.Close()`, `return root.ReadFile(nama)`. Pengecekan `IsLocal` saja tidak cukup untuk kasus symlink. Itulah gunanya `os.Root`.

</details>

---

## Soal 6 — IDOR & mass assignment ⭐⭐

**Test:** `TestSoal06IDORDanMassAssignment`

**`HandlerAmbilCatatan`** (`GET /catatan/{id}`):

- belum login → 401,
- id bukan angka, catatan tidak ada, atau **milik user lain** → 404 dengan body yang sama persis,
- milik sendiri → 200, `Content-Type: application/json`, body `{"id":1,"pemilik":1,"isi":"..."}`.

**`HandlerUpdateProfil`** (`PATCH /profil`):

- belum login → 401,
- hanya `{"nama","bio"}` yang diizinkan. Field lain (`role`, `id`, `email`, bahkan `Role`), JSON rusak, data tambahan setelah object, atau `"nama":""` → 400 tanpa perubahan,
- berhasil → update hanya field yang dikirim, untuk user yang login, lalu 204.

<details><summary>Petunjuk</summary>

- `r.PathValue("id")` + `strconv.ParseInt`. Query `WHERE id = ? AND pemilik = ?`. `http.NotFound(w, r)` untuk semua kasus 404 supaya body-nya identik.
- DTO dengan `*string` supaya "tidak dikirim" (nil) berbeda dari "kosong". `dec.DisallowUnknownFields()`. Setelah decode pertama, `dec.Decode(&struct{}{})` harus mengembalikan `io.EOF`.
- `UPDATE users SET nama = COALESCE(?, nama), bio = COALESCE(?, bio) WHERE id = ?`. Pointer nil dikirim sebagai NULL.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan `DaftarProdukByID(db, ids []int64)` dengan `IN (...)` dinamis yang tetap memakai placeholder.
2. Batasi ukuran respons di `KlienAman` (misalnya 1 MiB) dengan membungkus `resp.Body`, lalu tulis test dengan server yang mengirim 10 MiB.
3. Tulis test untuk `HandlerAmbilCatatan` yang memastikan respons 404 untuk "tidak ada" dan "milik orang lain" juga memiliki header yang identik.
