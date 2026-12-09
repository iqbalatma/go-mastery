# Latihan: NULL, Scanner/Valuer & Tipe Kustom

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/08-database/03-null-scan/`.

**Database:** SQLite (`modernc.org/sqlite`, driver `"sqlite"`, placeholder `?`). Setiap test membuat file database baru dengan skema yang tertulis di doc comment `soal.go`, berisi tiga user:

| id | name | email | age | nickname | status | balance | prefs |
|---|---|---|---|---|---|---|---|
| 1 | andi | `andi@contoh.id` | 30 | `ndi` | active | 150000 | `{"theme":"dark","langs":["id","en"]}` |
| 2 | budi | NULL | NULL | NULL | suspended | NULL | NULL |
| 3 | cici | `''` | 0 | NULL | deleted | -2500 | `{}` |

Perhatikan user 3: string kosong dan 0 **bukan** NULL. Test memeriksa perbedaan ini.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (membaca dan menulis NULL). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman. Soal 5 memakai tipe dari Soal 1–3, jadi kerjakan berurutan.

---

## Pemanasan 1 — GetUser ⭐

**Test:** `TestPemanasan01GetUser`

Baca `id, name, email, age` ke struct `User` (field `Email sql.Null[string]` dan `Age *int64` sudah disiapkan).

```go
GetUser(ctx, db, 1)  // {1 andi {andi@contoh.id true} → 30}
GetUser(ctx, db, 2)  // Email.Valid false, Age nil
GetUser(ctx, db, 3)  // Email {"" true}, Age → 0
GetUser(ctx, db, 99) // ErrNotFound
```

<details><summary>Petunjuk</summary>

`QueryRowContext(...).Scan(&u.ID, &u.Name, &u.Email, &u.Age)`. Scan langsung ke field bertipe `sql.Null[string]` dan `*int64` sudah menangani NULL. Petakan `sql.ErrNoRows` ke `ErrNotFound`.

</details>

---

## Pemanasan 2 — SetNickname ⭐

**Test:** `TestPemanasan02SetNickname`

Ubah nickname user. String kosong atau hanya spasi (`""`, `"   "`, `"\t\n"`) disimpan sebagai **NULL**; selain itu disimpan apa adanya (termasuk spasi di tepi `" spasi di tepi "`).

```go
SetNickname(ctx, db, 2, "bud") // nickname = 'bud'
SetNickname(ctx, db, 1, "  ")  // nickname IS NULL
```

<details><summary>Petunjuk</summary>

Buat `sql.Null[string]{V: nick, Valid: strings.TrimSpace(nick) != ""}` dan oper sebagai argumen `ExecContext`. `sql.Null[T]` mengimplementasikan `driver.Valuer`: `Valid == false` ditulis sebagai NULL.

</details>

---

## Soal 1 — Status: enum Scanner/Valuer ⭐

**Test:** `TestSoal01Status`

Implementasikan `(*Status).Scan` dan `(Status).Value`. Status disimpan sebagai teks `"active"`, `"suspended"`, `"deleted"` (peta `statusNames` sudah tersedia).

```go
var s Status
s.Scan("active")            // StatusActive
s.Scan([]byte("suspended")) // StatusSuspended
s.Scan("ACTIVE")            // error ErrInvalidStatus (case-sensitive)
s.Scan(nil)                 // error ErrInvalidStatus
StatusDeleted.Value()       // "deleted", nil  (tipe string!)
StatusInvalid.Value()       // nil, error ErrInvalidStatus
```

Test juga melakukan round trip lewat database: `UPDATE ... SET status = ?` dengan `Status`, lalu `Scan(&status)`.

<details><summary>Petunjuk</summary>

`switch v := src.(type)` untuk `string` dan `[]byte`, sisanya error. Bungkus error dengan `fmt.Errorf("%w: ...", ErrInvalidStatus, ...)`. Untuk `Value`, lookup di `statusNames` dengan comma-ok.

</details>

---

## Soal 2 — Money: tolak float ⭐⭐

**Test:** `TestSoal02Money`

`Money` adalah `int64` dalam satuan terkecil. Implementasikan `Scan` dan `Value`:

| `src` | Hasil |
|---|---|
| `int64(150000)` | `150000` |
| `"12345"`, `[]byte("-7")` | di-parse sebagai bilangan bulat |
| `"12.5"`, `"abc"`, `""` | error |
| `19.99` atau `float64(20)` | error yang membungkus `ErrMoneyFloat` |
| `nil`, `true` | error |

`Value()` mengembalikan `int64`, sehingga `typeof(balance)` di SQLite adalah `integer`.

Yang menarik: test juga membaca kolom NULL dengan `sql.Null[Money]` **tanpa** kamu menulis kode tambahan. `sql.Null[T]` menangani NULL lalu memanggil `Scan` milikmu untuk nilai lain.

<details><summary>Petunjuk</summary>

`strconv.ParseInt(s, 10, 64)` untuk teks. Kasus `[]byte` bisa diserahkan ke kasus string: `return m.Scan(string(v))`. Jangan membulatkan float: tolak.

</details>

---

## Soal 3 — JSON[T] generik ⭐⭐

**Test:** `TestSoal03JSON`

Tipe generik yang menyimpan `T` sebagai teks JSON.

```go
var p JSON[Prefs]
db.QueryRow("SELECT prefs FROM users WHERE id = 1").Scan(&p) // p.V = {dark [id en]}
db.QueryRow("SELECT prefs FROM users WHERE id = 3").Scan(&p) // '{}'  → p.V = zero value
db.QueryRow("SELECT prefs FROM users WHERE id = 2").Scan(&p) // NULL  → p.V = zero value, error nil

JSON[Prefs]{V: Prefs{Theme: "solar"}}.Value() // `{"theme":"solar"}` sebagai string
```

Jebakan utama ada di baris kedua: variabel `p` dipakai ulang. Jika kamu `json.Unmarshal` langsung ke `&j.V`, field `Langs` dari baris pertama masih tertinggal karena JSON `{}` tidak menyebutnya. Test juga memeriksa `typeof(prefs)` adalah `text`, jadi `Value` harus mengembalikan `string`, bukan `[]byte`.

<details><summary>Petunjuk</summary>

Deklarasikan `var v T`, unmarshal ke `&v`, baru `j.V = v` jika berhasil. Untuk `nil`, cukup `j.V = v` (zero value). JSON rusak atau tipe `src` lain harus error.

</details>

---

## Soal 4 — Event dalam UTC ⭐⭐

**Test:** `TestSoal04Events`

Dua fungsi untuk tabel `events(id, name, at TEXT)`:

- `SaveEvent(ctx, db, name, at)`: simpan `at` setelah dikonversi ke **UTC** dan diformat dengan `TimeLayout` (`"2006-01-02 15:04:05.000000000"`). Kembalikan id baru.
- `EventsBetween(ctx, db, from, to)`: event dengan `from <= at < to`, urut `at` lalu `id`. `from`/`to` boleh dalam zona apa pun. `Event.At` di-parse kembali dan berlokasi `time.UTC`.

```go
wib := time.FixedZone("WIB", 7*3600)
SaveEvent(ctx, db, "a", time.Date(2026, 3, 1, 9, 30, 0, 0, wib))
// kolom at = "2026-03-01 02:30:00.000000000"
```

Test menyimpan event dari tiga zona (WIB, EST, UTC), salah satunya dengan pecahan detik, lalu meminta rentang yang batas bawahnya dalam WIB dan batas atasnya dalam UTC. Hanya implementasi yang menormalisasi ke UTC di **kedua** sisi (saat menyimpan dan saat membuat argumen query) yang mendapat `[b c a]`.

<details><summary>Petunjuk</summary>

`at.UTC().Format(TimeLayout)` untuk menyimpan dan untuk argumen `from`/`to`. Karena formatnya lebar tetap dan semuanya UTC, perbandingan teks `at >= ? AND at < ?` sama dengan perbandingan waktu. Saat membaca, scan ke `string` lalu `time.Parse(TimeLayout, s)`: layout tanpa zona di-parse sebagai UTC.

</details>

---

## Soal 5 — ScanAll[T] dengan reflection ⭐⭐⭐

**Test:** `TestSoal05ScanAll`

Helper generik ala `sqlx.Select`: baca semua baris ke `[]T` berdasarkan tag `db`, lalu tutup rows.

```go
type Row struct {
    ID      int64           `db:"id"`
    Name    string          `db:"name"`
    Email   *string         `db:"email"`
    Status  Status          `db:"status"`
    Balance sql.Null[Money] `db:"balance"`
    Prefs   JSON[Prefs]     `db:"prefs"`
    Ignored string          // tanpa tag: diabaikan
}

rows, _ := db.QueryContext(ctx, "SELECT name, id, email FROM users ORDER BY id")
users, err := ScanAll[Row](rows) // urutan kolom tidak harus sama dengan urutan field
```

Ketentuan yang diuji:

- Kolom dipetakan ke field exported dengan tag yang sama; urutan `SELECT` bebas.
- Kolom tanpa field (mis. `age`) → error yang membungkus `ErrUnknownColumn`.
- Error `Scan` (mis. `'andi'` ke `Status`) dikembalikan.
- `T` bukan struct (mis. `ScanAll[int]`) → error.
- Rows **selalu** ditutup (test memeriksa `InUse == 0` setelah setiap jalur error).
- Tanpa baris → hasil kosong, error nil.

<details><summary>Petunjuk</summary>

1. `defer rows.Close()` di baris pertama.
2. `rt := reflect.TypeFor[T]()`; cek `rt.Kind() == reflect.Struct`.
3. `cols, _ := rows.Columns()`; untuk setiap kolom cari indeks field dengan `rt.Field(i).Tag.Get("db")` dan `IsExported()`. Lakukan sekali, sebelum loop baris.
4. Per baris: `var v T; rv := reflect.ValueOf(&v).Elem()`, isi `dest[i] = rv.Field(idx).Addr().Interface()`, lalu `rows.Scan(dest...)`.
5. `return out, rows.Err()`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan cache pemetaan kolom→field per pasangan (tipe, daftar kolom) di `ScanAll` dengan `sync.Map`, lalu ukur selisihnya dengan benchmark 10.000 baris.
2. Buat `NullJSON[T]` yang membedakan kolom `NULL` dari JSON `null`, dan pikirkan kapan perbedaan itu penting di API.
3. Tulis fungsi `DescribeQuery(ctx, db, query)` yang memakai `rows.ColumnTypes()` untuk mencetak nama, tipe database, dan `ScanType` setiap kolom. Bandingkan hasilnya untuk kolom `INTEGER`, `REAL`, `BLOB`, `DATETIME`, dan ekspresi seperti `count(*)`.
