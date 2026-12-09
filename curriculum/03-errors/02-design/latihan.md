# Latihan: Sentinel vs Custom Type vs Opaque Error

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/03-errors/02-design/`.

**File pendukung:** `pendukung.go` berisi error domain (`ErrNotFound`, `ErrUnauthorized`, `ErrConflict`, `ErrProdukTidakAda`), `FieldViolation`, `User`, interface `UserStore` (simulasi database) beserta adaptor `StoreFunc`, dan `ErrorResponse` (bentuk body JSON error). Kamu tidak perlu mengubahnya.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (sentinel domain, `io.EOF` sebagai sinyal). Soal 1–5 membangun satu alur lengkap dari bawah ke atas: pemetaan status, error validasi, keputusan retry, repository yang menerjemahkan error, lalu handler yang merangkai semuanya.

---

## Pemanasan 1 — CariHarga ⭐

**Test:** `TestPemanasan01CariHarga`

Kembalikan harga dari katalog. Jika SKU tidak ada, kembalikan error yang membungkus sentinel `ErrProdukTidakAda` dengan pesan `produk <sku>: produk tidak ada`.

```go
katalog := map[string]int{"KOPI-01": 25000, "GRATIS": 0}
CariHarga(katalog, "KOPI-01") // 25000, nil
CariHarga(katalog, "GRATIS")  // 0, nil       ← harga 0 itu ADA
_, err := CariHarga(katalog, "TEH-99")
fmt.Println(err)                                // produk TEH-99: produk tidak ada
fmt.Println(errors.Is(err, ErrProdukTidakAda))  // true
```

<details><summary>Petunjuk</summary>

Pakai bentuk "comma ok" (`h, ok := katalog[sku]`) untuk membedakan "tidak ada" dari "harganya 0". Bungkus dengan `fmt.Errorf("produk %s: %w", sku, ErrProdukTidakAda)`. Map nil aman dibaca.

</details>

---

## Pemanasan 2 — HitungByte ⭐

**Test:** `TestPemanasan02HitungByte`

Baca `r` sampai habis memakai `r.Read` (jangan `io.ReadAll`/`io.Copy`) dan kembalikan jumlah byte. `io.EOF` berarti **sukses**.

```go
HitungByte(strings.NewReader("halo"))           // 4, nil
HitungByte(iotest.ErrReader(errPutus))          // 0, errPutus
```

Edge case yang diuji: reader yang mengembalikan data **bersamaan** dengan `io.EOF` (`iotest.DataErrReader`), dan reader yang mengembalikan `("de", errPutus)` sekaligus. Byte yang menyertai error tetap dihitung, dan error selain EOF dikembalikan **apa adanya** (test membandingkan dengan `==`).

<details><summary>Petunjuk</summary>

Urutannya penting: `total += n` **dulu**, baru periksa `err`. Kontrak `io.Reader` mengizinkan `n > 0` bersama error. Kalau kamu memeriksa `err` sebelum menambah `n`, byte terakhir hilang.

</details>

---

## Soal 1 — StatusHTTP ⭐

**Test:** `TestSoal01StatusHTTP`

Terjemahkan error (yang mungkin dibungkus berlapis) menjadi status HTTP:

| Error | Status |
|---|---|
| `nil` | 200 |
| `*ValidationError` | 400 |
| `ErrUnauthorized` | 401 |
| `ErrNotFound` | 404 |
| `ErrConflict` | 409 |
| `context.Canceled` | 499 |
| `context.DeadlineExceeded` | 504 |
| lainnya | 500 |

Jika satu error cocok dengan beberapa aturan (hasil `errors.Join`), yang paling **atas** di tabel menang.

```go
StatusHTTP(fmt.Errorf("h: %w", fmt.Errorf("s: %w", ErrNotFound))) // 404
StatusHTTP(fmt.Errorf("x: %v", ErrNotFound))                      // 500 (rantai putus)
StatusHTTP(errors.New("not found"))                               // 500 (pesan sama ≠ sentinel)
StatusHTTP(errors.Join(context.Canceled, ErrNotFound))            // 404
```

<details><summary>Petunjuk</summary>

Satu `switch` tanpa ekspresi, dengan `case` berurutan sesuai tabel. Untuk `*ValidationError`, siapkan `var ve *ValidationError` di atas `switch` lalu `case errors.As(err, &ve):`. Urutan `case` adalah urutan prioritas.

</details>

---

## Soal 2 — ValidationError ⭐⭐

**Test:** `TestSoal02ValidationError`

Lengkapi tipe pengumpul pelanggaran validasi:

- `Add(field, pesan)` menambah `FieldViolation` (urutan dipertahankan). Zero value harus siap pakai.
- `Error()` → `validasi gagal: nama: wajib diisi; umur: minimal 17`, atau `validasi gagal` jika kosong.
- `Err()` → `nil` **literal** jika kosong, atau `e` sendiri jika ada pelanggaran.

```go
func validate(in Input) error {
    var v ValidationError
    if in.Nama == "" { v.Add("nama", "wajib diisi") }
    if in.Umur < 17  { v.Add("umur", "minimal 17") }
    return v.Err()
}
```

Test memastikan `validate(inputValid) == nil`. Jika `Err()` mengembalikan `e` saat kosong, kamu terkena **typed nil**: interface `error` bertipe `*ValidationError` yang tidak pernah sama dengan `nil`.

<details><summary>Petunjuk</summary>

`Add` dan `Err` memakai pointer receiver supaya `append` tersimpan dan `Err` bisa mengembalikan `e`. Di `Err`, tulis `return nil` secara eksplisit di cabang kosong. Untuk `Error()`, kumpulkan potongan `field + ": " + pesan` lalu `strings.Join(parts, "; ")`.

</details>

---

## Soal 3 — BisaDiulang ⭐⭐

**Test:** `TestSoal03BisaDiulang`

Kembalikan `true` jika **ada satu saja** simpul di pohon error yang punya `Timeout() bool` bernilai true, atau `Temporary() bool` bernilai true.

```go
BisaDiulang(fmt.Errorf("query: %w", context.DeadlineExceeded)) // true
BisaDiulang(fmt.Errorf("query: %w", context.Canceled))         // false
BisaDiulang(errors.Join(tmo(false), tmo(true)))                // true  ← jebakan
```

Kasus ketiga adalah alasan soal ini ada. `errors.As(err, &t)` dengan `t interface{ Timeout() bool }` berhenti di simpul **pertama** yang punya method `Timeout()`, yaitu `tmo(false)`, lalu kamu hanya bisa bertanya `t.Timeout()` yang bernilai false. Simpul kedua tidak pernah diperiksa.

<details><summary>Petunjuk</summary>

Tulis penelusuran sendiri (seperti `Walk` di topik sebelumnya). Untuk setiap simpul: type assertion ke `interface{ Timeout() bool }` dan `interface{ Temporary() bool }`. Lalu turun lewat `Unwrap() error` atau `Unwrap() []error`. Rekursi sederhana sudah cukup.

</details>

---

## Soal 4 — UserRepo.ByID ⭐⭐

**Test:** `TestSoal04UserRepoByID`

Ini adalah penerjemah di batas lapisan repository. `Store` bisa mengembalikan tiga jenis error, dan masing-masing diperlakukan berbeda:

| Dari Store | Hasil `ByID` |
|---|---|
| `sql.ErrNoRows` (mungkin dibungkus) | pesan `user <id>: not found`, membungkus `ErrNotFound`, **tidak** `errors.Is(err, sql.ErrNoRows)` |
| error context (`Canceled`/`DeadlineExceeded`, mungkin dibungkus driver) | pesan `user repo by id <id>: <pesan asli>`, identitas context **dipertahankan** |
| error lain (driver) | pesan `user repo by id <id>: <pesan asli>`, **opaque**: `errors.Unwrap` nil, tipe driver tidak bisa diambil `errors.As` |

```go
_, err := repo.ByID(ctx, 9) // store: &driverErr{"pq: connection reset by peer"}
fmt.Println(err)                 // user repo by id 9: pq: connection reset by peer
fmt.Println(errors.Unwrap(err))  // <nil>
```

<details><summary>Petunjuk</summary>

`switch` dengan urutan: `err == nil`, lalu `errors.Is(err, sql.ErrNoRows)`, lalu error context, lalu `default`. Cabang context memakai `%w`, cabang default memakai `%v`. Lihat materi bagian 5, "Repository: penerjemah".

</details>

---

## Soal 5 — UserHandler ⭐⭐⭐

**Test:** `TestSoal05UserHandler`

Rangkai semuanya menjadi handler `GET /users?id=<id>`:

1. Parse query `id`. Bukan bilangan bulat atau `<= 0` → respons dengan `*ValidationError` berisi `{"id", "harus bilangan bulat positif"}`. Jangan panggil `find`.
2. Panggil `find(r.Context(), id)` (test memeriksa context-nya adalah context request).
3. Sukses → 200, `Content-Type: application/json`, body JSON `User`.
4. Gagal → status dari `StatusHTTP`, `Content-Type: application/json`, body `ErrorResponse`:
   - `Error` = `http.StatusText(status)`. **Jangan** sertakan `err.Error()`.
   - `Fields` = pelanggaran dari `*ValidationError` jika ada.
5. Log `log.Error` **tepat sekali** untuk status `>= 500`, dengan atribut `"err"` berisi `err.Error()`. Status `< 500` (termasuk 499) tidak di-log di level Error.

Contoh respons:

```
GET /users?id=abc   → 400 {"error":"Bad Request","fields":[{"field":"id","pesan":"harus bilangan bulat positif"}]}
GET /users?id=8     → 404 {"error":"Not Found"}
GET /users?id=7     → 500 {"error":"Internal Server Error"}   (log: err="pq: rahasia di tabel users_secret")
```

<details><summary>Petunjuk</summary>

Buat dua helper di dalam `UserHandler`: `writeJSON(w, code, v)` (set header **sebelum** `WriteHeader`) dan `writeError(w, err)` (hitung status, susun `ErrorResponse`, log jika `>= 500`, panggil `writeJSON`). Untuk input tidak valid, pakai `ValidationError` dari Soal 2 dan oper `v.Err()` ke `writeError`, sehingga jalurnya sama dengan error dari service. `strconv.Atoi` menolak `"1.5"` dan string kosong.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan kode error stabil untuk klien: `ErrConflict` dengan varian `ErrEmailTaken` yang menghasilkan body `{"error":"Conflict","code":"email_taken"}`. Di mana sebaiknya kode itu disimpan?
2. Ganti `UserStore` palsu dengan `*sql.DB` sungguhan memakai `modernc.org/sqlite` (`file::memory:?cache=shared`), lalu pastikan test Soal 4 tetap bermakna dengan `QueryRowContext(...).Scan(...)`.
3. Buat versi `StatusHTTP` berbasis `Kind` (lihat materi bagian 3) dan tulis pemetaan kedua untuk kode gRPC (`codes.NotFound`, `codes.InvalidArgument`, ...). Apa yang berubah di service? Seharusnya tidak ada.
