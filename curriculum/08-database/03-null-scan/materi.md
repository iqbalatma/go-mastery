# NULL, Scanner/Valuer & Tipe Kustom

Setiap developer Go yang memakai `database/sql` pernah melihat error ini: `converting NULL to string is unsupported`. Itu pintu masuk ke masalah yang lebih besar: bagaimana nilai berpindah antara kolom database dan variabel Go. Di satu sisi ada `NULL`, yang tidak punya padanan langsung di tipe dasar Go. Di sisi lain ada tipe domain milikmu (status, uang, JSON, waktu) yang ingin kamu simpan dan baca tanpa konversi manual di setiap query. Topik ini membahas keduanya, ditambah jebakan waktu dan zona waktu yang paling sering membuat data laporan salah.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membaca kolom yang boleh `NULL` dengan `sql.Null[T]`, `sql.NullString` dkk., atau pointer.
- **(Dasar)** Menulis `NULL` ke database, dan membedakan `NULL` dari string kosong atau 0.
- **(Dasar)** Memahami perilaku `NULL` di SQL (`IS NULL`, `COALESCE`, `SUM` pada himpunan kosong).
- Mengimplementasikan `sql.Scanner` dan `driver.Valuer` untuk enum, uang, dan kolom JSON.
- Menulis helper scan generik, dan memakai `rows.Columns`/`rows.ColumnTypes`.
- Menyimpan waktu dengan aman (UTC, format yang bisa diurutkan) dan menghindari jebakan zona waktu.
- Mengenali error scan karena tipe yang tidak cocok sebelum masuk production.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Semua output dijalankan di SQLite (`modernc.org/sqlite`) dengan Go 1.26.

---

## 🌱 Dasar

### NULL itu "tidak diketahui", bukan "kosong"

Bayangkan formulir pendaftaran dengan kolom "Nomor telepon kantor". Ada tiga kemungkinan jawaban:

- Diisi `021-555-1234`.
- Diisi tanda strip `-` artinya "saya tidak punya", di database mungkin disimpan sebagai string kosong `''`.
- **Tidak diisi sama sekali**: kita tidak tahu. Di database ini `NULL`.

`NULL` berarti **tidak ada nilai**. Ia berbeda dari `''` dan berbeda dari `0`. Masalahnya, tipe dasar Go tidak punya keadaan "tidak ada nilai": `string` selalu berisi sesuatu (paling tidak `""`), `int64` selalu berisi angka (paling tidak `0`).

Data contoh yang dipakai di bagian ini:

```sql
CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT NOT NULL, email TEXT, age INTEGER);
INSERT INTO users VALUES (1, 'andi', 'andi@contoh.id', 30),
                         (2, 'budi', NULL, NULL),
                         (3, 'cici', '', 0);
```

### Error klasik: scan NULL ke string

```go
var email string
err := db.QueryRow("SELECT email FROM users WHERE id = 2").Scan(&email)
fmt.Println(err)
```

Output:

```
sql: Scan error on column index 0, name "email": converting NULL to string is unsupported
```

`database/sql` menolak diam-diam mengubah `NULL` menjadi `""`, karena itu akan menghapus informasi. Kamu harus memilih tipe tujuan yang bisa menampung "tidak ada nilai".

### Pilihan 1: sql.Null[T] (Go 1.22+)

```go
var n sql.Null[string]
db.QueryRow("SELECT email FROM users WHERE id = 1").Scan(&n)
fmt.Printf("%+v\n", n)
```

Output:

```
{V:andi@contoh.id Valid:true}
```

`sql.Null[T]` adalah struct generik `{V T; Valid bool}`. Jika kolomnya `NULL`, `Valid` bernilai `false` dan `V` berisi zero value. Sebelum Go 1.22, standard library hanya menyediakan versi per tipe yang masih sering kamu temui di codebase lama:

| Tipe lama | Field | Setara dengan |
|---|---|---|
| `sql.NullString` | `String`, `Valid` | `sql.Null[string]` |
| `sql.NullInt64` | `Int64`, `Valid` | `sql.Null[int64]` |
| `sql.NullInt32`, `sql.NullInt16`, `sql.NullByte` | | `sql.Null[int32]` dst. |
| `sql.NullFloat64` | `Float64`, `Valid` | `sql.Null[float64]` |
| `sql.NullBool` | `Bool`, `Valid` | `sql.Null[bool]` |
| `sql.NullTime` | `Time`, `Valid` | `sql.Null[time.Time]` |

```go
var ns sql.NullString
db.QueryRow("SELECT email FROM users WHERE id = 2").Scan(&ns)
fmt.Printf("%+v\n", ns)
```

Output:

```
{String: Valid:false}
```

### Pilihan 2: pointer

```go
var email *string
var age *int64
db.QueryRow("SELECT email, age FROM users WHERE id = 2").Scan(&email, &age)
fmt.Println(email == nil, age == nil)

db.QueryRow("SELECT email, age FROM users WHERE id = 3").Scan(&email, &age)
fmt.Printf("%q %d\n", *email, *age)
```

Output:

```
true true
"" 0
```

`NULL` menjadi `nil`, nilai lain menjadi pointer ke nilainya. Baris 3 menunjukkan perbedaan penting: `''` dan `0` **bukan** `NULL`, jadi pointernya tidak nil.

Kapan memakai yang mana?

- **Pointer** cocok untuk struct yang langsung di-encode ke JSON: `nil` menjadi `null`. Kekurangannya: setiap nilai butuh alokasi, dan lupa cek `nil` berarti panic.
- **`sql.Null[T]`** eksplisit dan tanpa alokasi, tapi di-encode ke JSON sebagai object, bukan nilai:

```go
out, _ := json.Marshal(struct {
    Email sql.NullString `json:"email"`
    Nick  *string        `json:"nick"`
}{})
fmt.Println(string(out))
```

Output:

```
{"email":{"String":"","Valid":false},"nick":null}
```

Itu sebabnya banyak codebase memakai `sql.Null[T]` di lapisan repository, lalu mengubahnya ke pointer atau tipe lain di struct response API.

### Menulis NULL

Ketiga cara ini sama-sama menyimpan `NULL`:

```go
db.Exec("INSERT INTO users(id, name, email) VALUES (?, ?, ?)", 4, "dodi", nil)
db.Exec("INSERT INTO users(id, name, email) VALUES (?, ?, ?)", 5, "euis", sql.Null[string]{})
var nilp *string
db.Exec("INSERT INTO users(id, name, email) VALUES (?, ?, ?)", 6, "fani", nilp)
// SELECT count(*) ... WHERE id IN (4,5,6) AND email IS NULL
```

Output:

```
NULL tersimpan: 3
```

Yang **tidak** menyimpan `NULL` adalah `""`. Jika aturan bisnismu "nickname kosong artinya tidak punya nickname", ubah dulu ke `NULL` sebelum menyimpan:

```go
v := sql.Null[string]{V: nick, Valid: strings.TrimSpace(nick) != ""}
db.ExecContext(ctx, "UPDATE users SET nickname = ? WHERE id = ?", v, id)
```

### NULL di dalam SQL

`NULL` juga berperilaku khusus di query. Perbandingan apa pun dengan `NULL` menghasilkan `NULL` (bukan true), sehingga barisnya tidak lolos `WHERE`:

```go
db.QueryRow("SELECT count(*) FROM users WHERE email = NULL").Scan(&a)
db.QueryRow("SELECT count(*) FROM users WHERE email IS NULL").Scan(&b)
db.QueryRow("SELECT count(*) FROM users WHERE email != 'andi@contoh.id'").Scan(&c)
fmt.Println(a, b, c)
```

Output:

```
0 1 1
```

- `= NULL` tidak pernah cocok. Pakai `IS NULL` / `IS NOT NULL`.
- `!= 'andi@contoh.id'` hanya menemukan cici (`''`), **tidak** menemukan budi (`NULL`). Filter "semua kecuali X" diam-diam membuang baris `NULL`. Jika ingin ikut, tulis `email IS NULL OR email != ?` (atau `IS DISTINCT FROM` di Postgres, `IS NOT` di SQLite).

Jebakan yang paling sering kena di production: **agregat pada himpunan kosong** mengembalikan `NULL`.

```go
var total int64
err := db.QueryRow("SELECT SUM(amount) FROM orders WHERE user_id = 1").Scan(&total)
fmt.Println(err)
err = db.QueryRow("SELECT COALESCE(SUM(amount), 0) FROM orders WHERE user_id = 1").Scan(&total)
fmt.Println(total, err)
```

Output:

```
sql: Scan error on column index 0, name "SUM(amount)": converting NULL to int64 is unsupported
0 <nil>
```

Fungsi dashboard "total belanja user" berjalan lancar di test (user selalu punya order), lalu error untuk setiap user baru di production. `COALESCE(x, default)` mengembalikan argumen pertama yang tidak `NULL`. `MAX`, `MIN`, `AVG` berperilaku sama; `COUNT` tidak (selalu angka).

`LEFT JOIN` juga menghasilkan `NULL` di kolom tabel kanan untuk baris yang tidak punya pasangan, walaupun kolom itu `NOT NULL` di definisi tabelnya.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **NULL** | Penanda "tidak ada nilai / tidak diketahui" di SQL. Bukan `''`, bukan `0`. |
| **Nullable** | Kolom yang boleh berisi `NULL` (tidak punya constraint `NOT NULL`). |
| **Scan** | Menyalin nilai kolom hasil query ke variabel Go. |
| **`sql.Scanner`** | Interface `Scan(src any) error`: tipe yang tahu cara membaca dirinya dari nilai database. |
| **`driver.Valuer`** | Interface `Value() (driver.Value, error)`: tipe yang tahu cara menulis dirinya ke database. |
| **`driver.Value`** | Salah satu tipe dasar yang dipahami driver: `nil`, `int64`, `float64`, `bool`, `[]byte`, `string`, `time.Time`. |
| **`COALESCE`** | Fungsi SQL yang mengembalikan argumen pertama yang tidak `NULL`. |
| **Affinity** | Di SQLite, preferensi tipe sebuah kolom (TEXT, INTEGER, REAL, ...). SQLite tetap mengizinkan tipe lain disimpan. |
| **UTC** | Waktu universal tanpa offset. Acuan aman untuk menyimpan waktu. |
| **Offset / zona waktu** | Selisih dari UTC (WIB = +07:00) beserta aturannya. |
| **Reflection** | Memeriksa dan mengubah tipe/nilai saat runtime lewat package `reflect`. |

### Cek pemahaman

**1.** Kolom `deleted_at` boleh `NULL`. Tipe Go apa yang kamu pakai untuk membacanya, dan bagaimana mengecek "belum dihapus"?

<details><summary>Jawaban</summary>

`sql.Null[time.Time]` (atau `sql.NullTime`, atau `*time.Time`). "Belum dihapus" berarti `!deletedAt.Valid` (atau `deletedAt == nil`). Jangan memakai `time.Time` biasa lalu mengecek `IsZero()`: scan `NULL` ke `time.Time` langsung error.

</details>

**2.** Kenapa query ini tidak mengembalikan user yang email-nya `NULL`?

```sql
SELECT * FROM users WHERE email <> 'spam@contoh.id'
```

<details><summary>Jawaban</summary>

`NULL <> 'spam@contoh.id'` menghasilkan `NULL`, bukan `true`, sehingga baris itu tidak lolos `WHERE`. Tambahkan `OR email IS NULL`, atau di Postgres `email IS DISTINCT FROM 'spam@contoh.id'`.

</details>

**3.** `SELECT MAX(created_at) FROM orders WHERE user_id = ?` di-scan ke `time.Time`. Kapan ini error?

<details><summary>Jawaban</summary>

Saat user belum punya order. `MAX` pada himpunan kosong mengembalikan `NULL`. Scan ke `sql.Null[time.Time]` atau pakai `COALESCE` dengan nilai default yang masuk akal.

</details>

**4.** Apa beda menyimpan `""` dan `sql.Null[string]{}`?

<details><summary>Jawaban</summary>

`""` menyimpan string kosong (nilai yang diketahui). `sql.Null[string]{}` (Valid false) menyimpan `NULL`. Keduanya dibedakan oleh `IS NULL`, oleh unique constraint (banyak database mengizinkan banyak `NULL` di kolom unique, tapi hanya satu `''`), dan saat dibaca kembali.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Perjalanan sebuah nilai: dari kolom ke variabel

```
   database               driver                 database/sql            kode kamu
 ┌───────────┐   baca   ┌────────────────┐   Scan(dest...)   ┌──────────────────────┐
 │ TEXT 'x'  │ ───────► │ driver.Value   │ ────────────────► │ convertAssign(dest,  │
 │ INT  42   │          │  string "x"    │                   │               src)   │
 │ NULL      │          │  int64 42      │                   │  ├ dest Scanner? ────┼─► dest.Scan(src)
 │ REAL 1.5  │          │  nil           │                   │  ├ tipe sama? copy   │
 └───────────┘          │  float64 1.5   │                   │  ├ konversi umum     │
                        │  []byte, bool, │                   │  │  (strconv, dll.)  │
                        │  time.Time     │                   │  └ gagal → error     │
                        └────────────────┘                   └──────────────────────┘
```

Driver hanya boleh mengembalikan enam tipe `driver.Value` (plus `nil`). Tipe Go mana yang muncul untuk kolom tertentu **ditentukan oleh driver**, bukan oleh `database/sql`. Contoh di modernc sqlite, scan ke `any`:

```go
for _, q := range []string{"SELECT 'x'", "SELECT 1", "SELECT 1.5", "SELECT x'00ff'", "SELECT NULL", "SELECT CAST('x' AS BLOB)"} {
    var v any
    db.QueryRow(q).Scan(&v)
    fmt.Printf("%s -> %T %v\n", q, v, v)
}
```

Output:

```
SELECT 'x' -> string x
SELECT 1 -> int64 1
SELECT 1.5 -> float64 1.5
SELECT x'00ff' -> []uint8 [0 255]
SELECT NULL -> <nil> <nil>
SELECT CAST('x' AS BLOB) -> []uint8 [120]
```

Driver lain berbeda: go-sql-driver/mysql (tanpa `parseTime=true`) mengembalikan `[]byte` untuk hampir semua kolom termasuk DATETIME, sedangkan pgx mengembalikan tipe yang lebih kaya. Karena itu **Scanner yang baik menerima `string` dan `[]byte`** untuk kolom teks.

### Aturan konversi umum (convertAssign)

`database/sql` mencoba cukup keras untuk mengonversi. Beberapa hasil yang perlu kamu tahu (semua dijalankan di modernc sqlite):

| Sumber → tujuan | Hasil |
|---|---|
| `int64` 30 → `*string` | `"30"`, berhasil |
| `string` `"1.25"` → `*float64` | `1.25`, berhasil |
| `string` `"andi"` → `*int` | `converting driver.Value type string ("andi") to a int: invalid syntax` |
| `int64` 300 → `*int8` | `converting driver.Value type int64 ("300") to a int8: value out of range` |
| `float64` 1.5 → `*int` | `converting driver.Value type float64 ("1.5") to a int: invalid syntax` |
| `float64` 2.0 → `*int` | `2`, **berhasil** |
| `int64` 1 → `*bool` | `true`, berhasil |
| `int64` 2 → `*bool` | `sql/driver: couldn't convert 2 into type bool` |
| `NULL` → `*int` | `converting NULL to int is unsupported` |

Baris `2.0 → int` adalah contoh jebakan yang lolos test: konversi float ke int berhasil selama datanya kebetulan bulat, lalu gagal saat suatu hari ada nilai `2.5`. Error tipe semacam ini hanya muncul saat **data tertentu** dibaca, bukan saat compile. Pertahanannya: tipe kolom yang ketat di skema (`NOT NULL`, `CHECK`), test dengan data tepi, dan tipe Go yang sesuai dengan tipe kolom.

### sql.Null[T] memakai aturan yang sama

`sql.Null[T].Scan` hanya menangani `NULL`, lalu menyerahkan sisanya ke aturan yang sama dengan scan ke `*T`. Artinya `sql.Null[Level]` otomatis memanggil `Level.Scan` milikmu untuk nilai yang tidak `NULL`. Kamu tidak perlu menulis versi nullable dari setiap tipe kustom.

---

## 2. sql.Scanner dan driver.Valuer

Dua interface kecil yang membuat tipe domain bisa langsung dipakai di query:

```go
// database/sql
type Scanner interface {
    Scan(src any) error // src: salah satu driver.Value, atau nil
}

// database/sql/driver
type Valuer interface {
    Value() (driver.Value, error)
}
```

### Contoh: enum yang disimpan sebagai teks

Menyimpan enum sebagai angka (`1`, `2`, `3`) membuat data tidak terbaca saat di-query manual, dan menambah konstanta di tengah urutan `iota` mengubah arti data lama. Teks lebih aman:

```go
type Level int

const (
    LevelBronze Level = iota + 1
    LevelSilver
    LevelGold
)

var levelNames = map[Level]string{LevelBronze: "bronze", LevelSilver: "silver", LevelGold: "gold"}

func (l *Level) Scan(src any) error {
    var s string
    switch v := src.(type) {
    case string:
        s = v
    case []byte:
        s = string(v)
    default:
        return fmt.Errorf("level: tipe %T tidak didukung", src)
    }
    for lv, name := range levelNames {
        if name == s {
            *l = lv
            return nil
        }
    }
    return fmt.Errorf("level: nilai %q tidak dikenal", s)
}

func (l Level) Value() (driver.Value, error) {
    name, ok := levelNames[l]
    if !ok {
        return nil, fmt.Errorf("level: %d tidak valid", l)
    }
    return name, nil
}
```

Pemakaian:

```go
_, err := db.Exec("INSERT INTO members(name, level) VALUES (?, ?), (?, ?)", "andi", LevelGold, "budi", LevelBronze)
fmt.Println("insert:", err)
_, err = db.Exec("INSERT INTO members(name, level) VALUES (?, ?)", "cici", Level(9))
fmt.Println("insert invalid:", err)
db.QueryRow("SELECT level FROM members WHERE id = 1").Scan(&raw)
fmt.Println("tersimpan:", raw)
// baris dengan level 'platinum' dimasukkan lewat SQL mentah
err = db.QueryRow("SELECT level FROM members WHERE name = 'rusak'").Scan(&lv)
fmt.Println(err)
```

Output:

```
insert: <nil>
insert invalid: sql: converting argument $2 type: level: 9 tidak valid
tersimpan: gold
sql: Scan error on column index 0, name "level": level: nilai "platinum" tidak dikenal
```

Validasi terjadi di **kedua arah**: nilai tidak valid tidak bisa masuk dari Go, dan data rusak di database langsung ketahuan saat dibaca, bukan menjadi `Level(0)` diam-diam.

### Aturan receiver

- `Scan` **harus** pointer receiver (`*Level`), karena ia mengubah nilai.
- `Value` sebaiknya **value receiver** (`Level`). Jika kamu menulisnya dengan pointer receiver lalu mengoper nilai (bukan pointer) ke `Exec`, tipe itu **tidak** dianggap Valuer, dan `database/sql` diam-diam memakai konversi default berdasarkan kind-nya:

```go
type Level int
func (l *Level) Value() (driver.Value, error) { return "gold", nil } // pointer receiver

db.Exec("INSERT INTO m VALUES (?)", Level(3)) // bukan pointer → Value tidak dipanggil
lv := Level(3)
db.Exec("INSERT INTO m VALUES (?)", &lv)      // pointer → Value dipanggil
// SELECT level, typeof(level) FROM m
```

Output:

```
3 text
gold text
```

Tidak ada error, hanya data yang salah. Tambahkan assertion compile-time agar kesalahan ini tertangkap:

```go
var (
    _ sql.Scanner   = (*Level)(nil)
    _ driver.Valuer = Level(0)
)
```

### Value yang mengembalikan tipe "salah"

`Value` harus mengembalikan salah satu tipe `driver.Value`. Mengembalikan `int` (bukan `int64`) atau struct akan ditolak driver. Pilihan `string` vs `[]byte` juga berpengaruh: di SQLite, `[]byte` disimpan sebagai BLOB, sehingga `WHERE prefs LIKE '%dark%'` dan fungsi JSON bawaan bisa berperilaku berbeda. Untuk teks, kembalikan `string`.

---

## 3. Uang: jangan pernah float

```go
var f float64
db.QueryRow("SELECT 0.1 + 0.2").Scan(&f)
fmt.Println(f)
```

Output:

```
0.30000000000000004
```

`float64` tidak bisa merepresentasikan sebagian besar pecahan desimal dengan tepat. Untuk uang, kesalahan kecil ini menumpuk di laporan, pembulatan pajak, dan rekonsiliasi.

Pilihan yang benar:

1. **Integer dalam satuan terkecil**: rupiah (tanpa desimal), sen untuk USD, satoshi untuk BTC. Kolom `INTEGER`/`BIGINT`. Paling sederhana dan cepat.
2. **`NUMERIC(19,4)`/`DECIMAL`** di Postgres/MySQL jika butuh desimal dari database. Driver mengembalikannya sebagai **string** (`"12.3400"`) atau tipe khusus (pgx `pgtype.Numeric`); di Go pakai library desimal (mis. `shopspring/decimal`) atau konversi ke integer satuan terkecil. Jangan scan ke `float64`.

Tipe `Money` dengan Scanner yang **menolak float** menjaga aturan ini:

```go
type Money int64 // satuan terkecil

func (m *Money) Scan(src any) error {
    switch v := src.(type) {
    case int64:
        *m = Money(v)
        return nil
    case []byte:
        return m.Scan(string(v))
    case string: // mis. NUMERIC tanpa desimal dari driver tertentu
        n, err := strconv.ParseInt(v, 10, 64)
        if err != nil {
            return fmt.Errorf("money: %w", err)
        }
        *m = Money(n)
        return nil
    case float64:
        return fmt.Errorf("money: menolak float %v", v)
    default:
        return fmt.Errorf("money: tidak bisa scan %T", src)
    }
}

func (m Money) Value() (driver.Value, error) { return int64(m), nil }
```

Menolak float, walaupun nilainya bulat, membuat kolom yang salah tipe (misalnya seseorang mengubah kolom menjadi `REAL`) langsung ketahuan.

Simpan juga **mata uang** jika aplikasimu multi-currency: `amount BIGINT, currency CHAR(3)`. Uang tanpa mata uang adalah angka tanpa arti.

---

## 4. Kolom JSON

Data semi-terstruktur (preferensi user, metadata, payload webhook) sering disimpan sebagai JSON: `jsonb` di Postgres, `JSON` di MySQL, `TEXT` di SQLite. Satu tipe generik cukup untuk semuanya:

```go
type JSON[T any] struct{ V T }

func (j *JSON[T]) Scan(src any) error {
    var v T // mulai dari nol
    switch b := src.(type) {
    case nil:
        // NULL → zero value
    case string:
        if err := json.Unmarshal([]byte(b), &v); err != nil {
            return err
        }
    case []byte:
        if err := json.Unmarshal(b, &v); err != nil {
            return err
        }
    default:
        return fmt.Errorf("json: tidak bisa scan %T", src)
    }
    j.V = v
    return nil
}

func (j JSON[T]) Value() (driver.Value, error) {
    b, err := json.Marshal(j.V)
    if err != nil {
        return nil, err
    }
    return string(b), nil
}
```

Kenapa `var v T` dulu, bukan `json.Unmarshal(b, &j.V)`? Karena `json.Unmarshal` ke struct yang sudah berisi **menggabungkan** data: field yang tidak ada di JSON baru tetap berisi nilai lama. Saat satu variabel dipakai ulang untuk banyak baris (pola umum di loop `rows.Next()`), data baris sebelumnya bocor ke baris berikutnya. Bug ini halus karena hanya muncul jika baris kedua punya lebih sedikit field.

Pertimbangan desain:

- **Query ke dalam JSON** (`prefs->>'theme' = 'dark'` di Postgres) bisa diberi index (GIN, expression index), tapi skema yang sering di-query sebaiknya dijadikan kolom biasa.
- **`json.RawMessage`** cocok jika kamu hanya meneruskan JSON tanpa mem-parse-nya.
- **Validasi**: database tidak tahu struktur `T`. Field baru di struct yang tidak ada di data lama akan bernilai zero value. Rencanakan versi skema JSON-mu.

---

## 5. Waktu dan zona waktu

Waktu adalah sumber bug data yang paling halus, karena salahnya sering "hanya beberapa jam" dan baru terlihat di laporan harian.

### Bagaimana driver menyimpan time.Time

Setiap driver berbeda:

| Driver | Kolom | Perilaku |
|---|---|---|
| pgx | `timestamptz` | Disimpan sebagai titik waktu absolut (UTC di dalam). Dibaca kembali dalam zona sesi/lokal. **Pilihan yang benar di Postgres.** |
| pgx | `timestamp` (tanpa tz) | Offset **dibuang**. `09:00 WIB` dan `09:00 UTC` tersimpan sama. Hindari untuk titik waktu. |
| go-sql-driver/mysql | `DATETIME` | Perlu `parseTime=true` untuk scan ke `time.Time`; parameter `loc` menentukan zona interpretasi. Tidak menyimpan offset. |
| modernc sqlite | `DATETIME`/`TEXT` | Disimpan sebagai **teks**; format default mengikuti `time.Time.String()`. |

Contoh di modernc sqlite, kolom `DATETIME`, menyimpan `08:00 WIB` (= `01:00 UTC`):

```go
wib := time.FixedZone("WIB", 7*3600)
db.Exec("INSERT INTO logins(at) VALUES (?)", time.Date(2026, 3, 1, 8, 0, 0, 0, wib))
db.QueryRow("SELECT CAST(at AS TEXT), typeof(at) FROM logins").Scan(&raw, &typ)
fmt.Println(raw, "|", typ)
```

Output:

```
2026-03-01 08:00:00 +0700 WIB | text
```

### Jebakan: membandingkan waktu sebagai teks

Karena SQLite menyimpan teks, `WHERE at > ?` membandingkan **string**. Mencari login setelah `02:00 UTC`:

```go
batas := time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC)
db.QueryRow("SELECT count(*) FROM logins WHERE at > ?", batas).Scan(&cnt)
fmt.Println("login setelah 02:00 UTC:", cnt)
```

Output:

```
login setelah 02:00 UTC: 1
```

**Salah.** Login terjadi pukul 01:00 UTC. Yang dibandingkan adalah teks `"2026-03-01 08:00:00 +0700 WIB"` dengan `"2026-03-01 02:00:00 +0000 UTC"`, dan `"08" > "02"`. Query yang sama memberi hasil benar jika semua data kebetulan dalam zona yang sama, itulah sebabnya bug ini lolos test dan baru muncul ketika server pindah region atau satu service lain menulis dalam UTC.

Prinsip yang berlaku untuk semua database:

1. **Simpan dalam UTC.** Konversi ke zona user hanya saat menampilkan.
2. **Di SQLite, pakai format lebar tetap tanpa offset** (misalnya `2006-01-02 15:04:05.000000000` dalam UTC) atau simpan sebagai integer (Unix epoch). Format lebar tetap penting: `time.RFC3339Nano` **membuang nol di belakang**, sehingga `"...:05Z"` dan `"...:05.5Z"` tidak bisa diurutkan sebagai teks (`'.'` < `'Z'`).
3. **Di Postgres, pakai `timestamptz`.** Di MySQL, pakai `DATETIME` dengan konvensi UTC (set `loc=UTC` di DSN, dan zona sesi UTC).
4. **Normalisasi saat membaca**: `t.UTC()` atau `t.In(loc)` secara eksplisit. Jangan bergantung pada `time.Local` mesin server.

### Jebakan time.Local

`time.Local` berbeda di laptop developer (WIB), container (biasanya UTC), dan CI. Kode yang memakai `time.Now()` lalu memformat tanpa `.UTC()`, atau driver yang membaca waktu "dalam zona lokal", memberi hasil berbeda di tiap mesin. Test yang lolos di laptop gagal di CI, atau lebih buruk, data production tergeser 7 jam. Selalu eksplisit.

### Hari, bukan waktu

"Laporan penjualan tanggal 1 Maret" adalah rentang `[1 Maret 00:00, 2 Maret 00:00)` **dalam zona bisnis** (misalnya WIB), yang di UTC menjadi `[28 Feb 17:00, 1 Mar 17:00)`. Hitung batasnya di Go dengan `time.Date(..., loc)` lalu konversi ke UTC sebelum query, dan pakai rentang setengah terbuka (`>= from AND < to`) agar tidak ada nanodetik yang jatuh di antara dua hari.

---

## 6. Scan ke struct: manual, helper generik, dan reflection

### Manual

Bentuk paling jelas: urutan kolom di `SELECT` sesuai urutan argumen `Scan`.

```go
var u User
err := row.Scan(&u.ID, &u.Name, &u.Email, &u.Age)
```

Kelemahannya: setiap kali kolom ditambah, `SELECT` dan `Scan` harus diubah bersama, dan urutan yang tertukar antara dua kolom bertipe sama (mis. `first_name`, `last_name`) tidak menghasilkan error.

### Helper generik dengan fungsi scan

Mengurangi boilerplate loop tanpa reflection:

```go
func QueryAll[T any](ctx context.Context, db *sql.DB, query string, args []any,
    scan func(*sql.Rows, *T) error) ([]T, error) {
    rows, err := db.QueryContext(ctx, query, args...)
    if err != nil {
        return nil, err
    }
    defer rows.Close()
    var out []T
    for rows.Next() {
        var v T
        if err := scan(rows, &v); err != nil {
            return nil, err
        }
        out = append(out, v)
    }
    return out, rows.Err()
}

members, err := QueryAll(ctx, db, "SELECT id, name, level FROM members ORDER BY id", nil,
    func(r *sql.Rows, m *Member) error { return r.Scan(&m.ID, &m.Name, &m.Level) })
fmt.Printf("%+v %v\n", members, err)
```

Output:

```
[{ID:1 Name:andi Level:3} {ID:2 Name:budi Level:1}] <nil>
```

`defer rows.Close()` dan `rows.Err()` sekarang hanya ditulis sekali untuk seluruh aplikasi.

### Reflection berdasarkan nama kolom

`rows.Columns()` mengembalikan nama kolom hasil query. Dengan tag struct, kolom bisa dipetakan ke field tanpa peduli urutan:

```go
type User struct {
    ID    int64            `db:"id"`
    Name  string           `db:"name"`
    Email sql.Null[string] `db:"email"`
}
```

Inilah yang dilakukan `sqlx` (`db.Select(&users, q)`), `scany`, dan `pgx.RowToStructByName`. Implementasinya: ambil `rows.Columns()`, cari indeks field untuk setiap kolom (sekali saja, bukan per baris), lalu untuk setiap baris isi slice `dest` dengan `reflect.ValueOf(&v).Elem().Field(i).Addr().Interface()` dan panggil `rows.Scan(dest...)`. Soal 5 di Latihan membangun versi kecilnya.

Keputusan desain yang harus diambil:

- **Kolom tanpa field**: error (aman, ketahuan saat `SELECT *` mendapat kolom baru) atau diabaikan (fleksibel). sqlx memilih error secara default.
- **Field tanpa kolom**: biasanya dibiarkan zero value.
- **Biaya**: reflection per baris punya overhead kecil; cache pemetaan per tipe untuk hot path.

Alternatif tanpa reflection sama sekali: **sqlc** menghasilkan kode scan manual dari file SQL, sehingga kesalahan urutan dan tipe tertangkap saat generate.

---

## 7. rows.Columns dan rows.ColumnTypes

`rows.ColumnTypes()` memberi metadata per kolom: nama, nama tipe database, panjang, presisi, nullable, dan tipe Go yang disarankan untuk scan. Berguna untuk tool generik: export CSV, admin panel, query runner.

```go
rows, _ := db.Query("SELECT id, name, email, age, created_at, price, data, 1+1 AS dua FROM users")
cts, _ := rows.ColumnTypes()
for _, ct := range cts {
    nn, ok := ct.Nullable()
    fmt.Printf("%s %q %v %v/%v\n", ct.Name(), ct.DatabaseTypeName(), ct.ScanType(), nn, ok)
}
```

Output (modernc sqlite; `name` dideklarasikan `NOT NULL`, `price REAL`, `data BLOB`):

```
id "INTEGER" int64 true/true
name "TEXT" string true/true
email "TEXT" string true/true
age "INTEGER" int64 true/true
created_at "DATETIME" string true/true
price "REAL" <nil> true/true
data "BLOB" <nil> true/true
dua "" int64 true/true
```

Perhatikan:

- `name` dilaporkan **nullable** walaupun `NOT NULL`. Driver ini tidak membaca constraint kolom.
- `ScanType` untuk `REAL` dan `BLOB` adalah `<nil>`, dan untuk `DATETIME` adalah `string` walaupun scan ke `any` memberi `time.Time`.
- Ekspresi (`1+1 AS dua`) tidak punya nama tipe database.

Pelajarannya: **metadata ini sepenuhnya bergantung pada driver** (Postgres/pgx jauh lebih lengkap). Pakai untuk tampilan atau heuristik, jangan untuk keputusan yang menyangkut kebenaran data tanpa diuji di driver yang dipakai production.

---

## 8. Checklist best practice

1. **Kolom nullable di skema = tipe nullable di Go** (`sql.Null[T]` atau pointer). Lebih baik lagi, tambahkan `NOT NULL` + `DEFAULT` jika "tidak ada nilai" memang tidak bermakna.
2. **Bedakan `NULL` dan `''`/`0`** secara sadar, dan konsisten di seluruh aplikasi.
3. **`COALESCE` untuk agregat** (`SUM`, `MAX`, `AVG`) dan kolom hasil `LEFT JOIN`.
4. **`IS NULL` / `IS DISTINCT FROM`**, bukan `= NULL` / `<>`.
5. **Tipe domain implementasikan `Scanner` (pointer receiver) dan `Valuer` (value receiver)**, dengan assertion compile-time.
6. **Scanner menerima `string` dan `[]byte`** untuk data teks, dan menolak nilai tidak dikenal dengan error yang jelas.
7. **Uang = integer satuan terkecil** (atau NUMERIC + library desimal). Tidak pernah `float64`.
8. **JSON: unmarshal ke variabel baru**, lalu assign.
9. **Waktu disimpan UTC**, `timestamptz` di Postgres, format lebar tetap di SQLite, konversi zona hanya di tepi (tampilan).
10. **Test dengan data tepi**: `NULL`, string kosong, 0, nilai negatif, tabel kosong, waktu dari zona berbeda.

---

## Ringkasan

- `NULL` adalah "tidak ada nilai". Scan `NULL` ke tipe dasar Go error; pakai `sql.Null[T]` (Go 1.22+), `sql.NullString` dkk., atau pointer.
- Di SQL, perbandingan dengan `NULL` menghasilkan `NULL`; pakai `IS NULL`, dan `COALESCE` untuk agregat pada himpunan kosong.
- Driver mengembalikan salah satu tipe `driver.Value`; `database/sql` mengonversi dengan aturan `convertAssign` yang bisa gagal tergantung data.
- `sql.Scanner` dan `driver.Valuer` membuat tipe domain (enum, uang, JSON) aman dipakai langsung di query, dengan validasi di kedua arah. Perhatikan receiver `Value`.
- Uang sebagai integer, bukan float. JSON di-unmarshal ke variabel baru.
- Waktu disimpan dalam UTC dengan representasi yang bisa dibandingkan; perilaku `time.Time` sangat bergantung driver dan tipe kolom.
- Scan ke struct bisa manual, lewat helper generik, atau reflection berbasis `rows.Columns()`; `ColumnTypes` berguna tapi kualitasnya bergantung driver.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
