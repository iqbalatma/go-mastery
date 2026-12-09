# Interview: NULL, Scanner/Valuer & Tipe Kustom

Pertanyaan tentang NULL dan tipe kustom jarang menjadi pertanyaan utama, tapi sering muncul sebagai "pertanyaan lanjutan" saat live coding repository: "bagaimana kalau kolom ini boleh kosong?", "bagaimana menyimpan status sebagai enum?", "kenapa saldo jangan float?". Jawaban yang baik menunjukkan kamu pernah mengalami bug data nyata. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda NULL, string kosong, dan 0? Kenapa Go tidak bisa langsung scan NULL ke string?

<details><summary>Lihat jawaban</summary>

`NULL` berarti tidak ada nilai / tidak diketahui. `''` dan `0` adalah nilai yang diketahui. Tipe dasar Go tidak punya keadaan "tidak ada nilai" (zero value `""` adalah nilai), jadi `database/sql` menolak scan `NULL` ke `string` alih-alih diam-diam menghapus informasi. Gunakan `sql.Null[string]`/`sql.NullString` atau `*string`.

Poin plus: perbedaan ini juga berpengaruh di SQL (`IS NULL`, unique index mengizinkan banyak `NULL`, agregat mengabaikan `NULL`).

</details>

### Kapan memakai `sql.Null[T]` dan kapan pointer?

<details><summary>Lihat jawaban</summary>

- `sql.Null[T]` (Go 1.22+): eksplisit, tanpa alokasi, tidak bisa panic karena nil. Tapi di-encode JSON sebagai object `{"V":...,"Valid":...}`. Cocok untuk lapisan repository/domain.
- Pointer: `nil` alami menjadi `null` di JSON, cocok untuk DTO API dan field opsional di PATCH. Kekurangannya: alokasi per nilai dan risiko nil dereference.

Banyak codebase memakai `sql.Null[T]` di repository dan mengonversinya ke pointer di response. Yang penting konsisten.

</details>

### Kenapa `SELECT SUM(amount) FROM orders WHERE user_id = ?` bisa error di production padahal lolos test?

<details><summary>Lihat jawaban</summary>

`SUM` (juga `MAX`, `MIN`, `AVG`) pada himpunan kosong mengembalikan `NULL`, bukan 0. Scan ke `int64` error untuk user yang belum punya order. Test biasanya memakai user yang sudah punya data. Perbaikan: `COALESCE(SUM(amount), 0)` atau scan ke `sql.Null[int64]`. `COUNT` tidak terpengaruh.

</details>

### Jelaskan `sql.Scanner` dan `driver.Valuer`. Receiver apa yang dipakai masing-masing?

<details><summary>Lihat jawaban</summary>

- `Scanner.Scan(src any) error`: mengisi nilai dari `driver.Value` (`nil`, `int64`, `float64`, `bool`, `[]byte`, `string`, `time.Time`). **Pointer receiver**, karena mengubah nilai.
- `Valuer.Value() (driver.Value, error)`: mengubah nilai menjadi salah satu tipe `driver.Value` saat dipakai sebagai argumen query. **Value receiver**, supaya bekerja baik untuk nilai maupun pointer.

Jika `Value` memakai pointer receiver dan pemanggil mengoper nilai, method tidak dipanggil dan `database/sql` memakai konversi default (misalnya menyimpan angka mentah enum). Tambahkan `var _ driver.Valuer = T{}` sebagai pengaman compile-time.

</details>

### Bagaimana kamu menyimpan enum di database, dan bagaimana membuatnya aman?

<details><summary>Lihat jawaban</summary>

Simpan sebagai teks (atau tipe ENUM/CHECK constraint di DB), bukan angka `iota`: teks terbaca saat debugging, dan menambah konstanta tidak menggeser arti data lama. Di Go, tipe enum mengimplementasikan `Scan` (menolak nilai tidak dikenal dengan error) dan `Value` (menolak nilai tidak valid). Tambahkan `CHECK (status IN ('active','suspended','deleted'))` di skema sebagai pertahanan kedua. Hasilnya, data rusak ketahuan saat ditulis maupun dibaca.

</details>

### Kenapa uang tidak boleh disimpan sebagai float? Apa alternatifnya?

<details><summary>Lihat jawaban</summary>

`float64` adalah biner, sehingga sebagian besar pecahan desimal tidak bisa direpresentasikan tepat (`0.1 + 0.2 = 0.30000000000000004`). Kesalahan menumpuk di penjumlahan, pembulatan, dan perbandingan, dan muncul sebagai selisih rekonsiliasi.

Alternatif: integer dalam satuan terkecil (rupiah, sen) di kolom `BIGINT`, atau `NUMERIC/DECIMAL` di database yang dibaca sebagai string/tipe desimal di Go (`shopspring/decimal`, `pgtype.Numeric`). Simpan mata uang di kolom terpisah. Scanner untuk tipe `Money` sebaiknya menolak `float64` agar kesalahan skema langsung ketahuan.

</details>

### Bagaimana mengimplementasikan kolom JSON? Apa jebakannya?

<details><summary>Lihat jawaban</summary>

Tipe (bisa generik, `JSON[T]`) dengan `Scan` yang menerima `string`/`[]byte` lalu `json.Unmarshal`, dan `Value` yang `json.Marshal`. Jebakan:

1. **Unmarshal ke nilai lama menggabungkan field**: jika variabel dipakai ulang di loop, field dari baris sebelumnya tertinggal. Unmarshal ke variabel baru lalu assign.
2. **NULL** harus ditangani (zero value atau tipe nullable terpisah).
3. **`[]byte` vs `string`** di `Value` memengaruhi cara penyimpanan (BLOB vs TEXT di SQLite).
4. Data yang sering di-query sebaiknya dijadikan kolom biasa; JSON tidak punya skema yang dijaga database.

</details>

### Bagaimana menyimpan waktu dengan benar di database?

<details><summary>Lihat jawaban</summary>

Simpan titik waktu dalam UTC dan konversi ke zona user hanya saat menampilkan. Di Postgres pakai `timestamptz` (bukan `timestamp`, yang membuang offset). Di MySQL, `DATETIME` dengan konvensi UTC dan `parseTime=true&loc=UTC`. Di SQLite, teks lebar tetap dalam UTC atau epoch integer, karena perbandingannya leksikografis. Jangan bergantung pada `time.Local` server. Untuk "per hari", hitung batas hari dalam zona bisnis lalu konversi ke UTC, dan pakai rentang setengah terbuka `[from, to)`.

</details>

### Apa gunanya `rows.ColumnTypes()` dan apa batasannya?

<details><summary>Lihat jawaban</summary>

Memberi metadata per kolom hasil query: nama, nama tipe database, panjang/presisi, nullable, dan `ScanType` yang disarankan. Berguna untuk kode generik: export CSV, admin panel, query runner. Batasannya: kelengkapannya sepenuhnya bergantung driver. Contohnya modernc sqlite melaporkan kolom `NOT NULL` sebagai nullable dan `ScanType` nil untuk `REAL`. Jangan jadikan dasar logika bisnis tanpa diuji di driver production.

</details>

### Scan manual, sqlx/scany (reflection), atau sqlc (codegen)? Apa trade-off-nya?

<details><summary>Lihat jawaban</summary>

- **Manual**: eksplisit, tanpa magic, tercepat; tapi boilerplate dan rawan urutan kolom tertukar (terutama kolom bertipe sama).
- **Reflection berbasis nama kolom** (sqlx, scany, `pgx.RowToStructByName`): ringkas, urutan bebas; error baru ketahuan saat runtime, sedikit overhead.
- **Codegen** (sqlc): menulis SQL, kode Go dihasilkan dengan tipe yang cocok; kesalahan tertangkap saat generate; butuh langkah build tambahan dan kurang fleksibel untuk query dinamis.

Jawaban yang baik menyebut konteks: tim besar dengan banyak query statis cocok dengan sqlc; query dinamis (filter opsional) sering tetap butuh builder + scan manual/reflection.

</details>

---

## Tebak Output

### Soal 1

Tabel `users`: andi (email `andi@contoh.id`), budi (email `NULL`), cici (email `''`).

```go
var a, b, c int
db.QueryRow("SELECT count(*) FROM users WHERE email = NULL").Scan(&a)
db.QueryRow("SELECT count(*) FROM users WHERE email IS NULL").Scan(&b)
db.QueryRow("SELECT count(*) FROM users WHERE email != 'andi@contoh.id'").Scan(&c)
fmt.Println(a, b, c)
```

<details><summary>Lihat jawaban</summary>

`0 1 1`

`= NULL` tidak pernah benar. `IS NULL` menemukan budi. `!=` hanya menemukan cici, karena `NULL != '...'` menghasilkan `NULL`, sehingga budi tidak lolos.

</details>

### Soal 2

Tabel `orders` kosong.

```go
var total int64
err := db.QueryRow("SELECT SUM(amount) FROM orders WHERE user_id = 1").Scan(&total)
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
sql: Scan error on column index 0, name "SUM(amount)": converting NULL to int64 is unsupported
```

`SUM` pada himpunan kosong adalah `NULL`. Pakai `COALESCE(SUM(amount), 0)`.

</details>

### Soal 3

```go
out, _ := json.Marshal(struct {
    Email sql.NullString `json:"email"`
    Nick  *string        `json:"nick"`
}{})
fmt.Println(string(out))
```

<details><summary>Lihat jawaban</summary>

```
{"email":{"String":"","Valid":false},"nick":null}
```

`sql.NullString` tidak mengimplementasikan `json.Marshaler`, jadi di-encode sebagai struct biasa. Pointer nil menjadi `null`.

</details>

### Soal 4

```go
type Level int

func (l *Level) Value() (driver.Value, error) { return "gold", nil }

// tabel m(level TEXT)
db.Exec("INSERT INTO m VALUES (?)", Level(3))
lv := Level(3)
db.Exec("INSERT INTO m VALUES (?)", &lv)
// SELECT level, typeof(level) FROM m → cetak setiap baris
```

<details><summary>Lihat jawaban</summary>

```
3 text
gold text
```

`Level` (bukan pointer) tidak mengimplementasikan `driver.Valuer` karena method-nya ada di `*Level`. `database/sql` memakai konversi default berdasarkan kind (`int` → `int64` 3), lalu kolom ber-affinity TEXT menyimpannya sebagai `'3'`. Tidak ada error. Gunakan value receiver untuk `Value`.

</details>

### Soal 5

```go
var f float64
db.QueryRow("SELECT 0.1 + 0.2").Scan(&f)
fmt.Println(f, f == 0.3)
```

<details><summary>Lihat jawaban</summary>

```
0.30000000000000004 false
```

Representasi biner floating point. Alasan uang disimpan sebagai integer satuan terkecil atau NUMERIC.

</details>

---

## Live Coding

### Implementasikan tipe `Email` yang selalu tersimpan dalam huruf kecil dan menolak nilai tanpa `@`.

<details><summary>Lihat jawaban</summary>

```go
type Email string

var ErrInvalidEmail = errors.New("email tidak valid")

func ParseEmail(s string) (Email, error) {
    s = strings.ToLower(strings.TrimSpace(s))
    if i := strings.IndexByte(s, '@'); i <= 0 || i == len(s)-1 {
        return "", fmt.Errorf("%w: %q", ErrInvalidEmail, s)
    }
    return Email(s), nil
}

func (e Email) Value() (driver.Value, error) {
    v, err := ParseEmail(string(e))
    if err != nil {
        return nil, err
    }
    return string(v), nil
}

func (e *Email) Scan(src any) error {
    var s string
    switch v := src.(type) {
    case string:
        s = v
    case []byte:
        s = string(v)
    default:
        return fmt.Errorf("email: tidak bisa scan %T", src)
    }
    v, err := ParseEmail(s)
    if err != nil {
        return err
    }
    *e = v
    return nil
}

var (
    _ driver.Valuer = Email("")
    _ sql.Scanner   = (*Email)(nil)
)
```

Yang dicari interviewer:

- Satu fungsi validasi/normalisasi (`ParseEmail`) dipakai di kedua arah dan di lapisan HTTP.
- Receiver yang benar dan assertion compile-time.
- Menerima `string` dan `[]byte`.
- Diskusi: normalisasi juga di database (`UNIQUE` pada `lower(email)` atau kolom `citext` di Postgres) supaya dua jalur tulis yang berbeda tidak menghasilkan duplikat.

</details>

### Tulis query dan kode Go untuk laporan "total penjualan per hari (WIB) selama 7 hari terakhir", termasuk hari tanpa penjualan.

<details><summary>Lihat jawaban</summary>

```go
func DailySales(ctx context.Context, db *sql.DB, now time.Time) ([]DaySales, error) {
    wib, err := time.LoadLocation("Asia/Jakarta")
    if err != nil {
        return nil, err
    }
    n := now.In(wib)
    today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, wib)

    out := make([]DaySales, 7)
    for i := range out {
        from := today.AddDate(0, 0, i-6) // 6 hari lalu ... hari ini
        to := from.AddDate(0, 0, 1)
        out[i].Day = from
        // ilustrasi Postgres: created_at timestamptz, amount BIGINT
        err := db.QueryRowContext(ctx,
            `SELECT COALESCE(SUM(amount), 0) FROM orders
             WHERE created_at >= $1 AND created_at < $2`,
            from.UTC(), to.UTC()).Scan(&out[i].Total)
        if err != nil {
            return nil, err
        }
    }
    return out, nil
}
```

Poin yang dicari:

- Batas hari dihitung di zona bisnis, lalu dikirim sebagai UTC. Rentang setengah terbuka.
- `COALESCE` agar hari tanpa penjualan bernilai 0, bukan error scan.
- `now` sebagai parameter supaya bisa dites dengan waktu tetap.
- Diskusi optimasi: 7 query kecil vs satu query `GROUP BY date_trunc('day', created_at AT TIME ZONE 'Asia/Jakarta')` lalu mengisi hari kosong di Go; index pada `created_at`.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Refleks terhadap data tepi.** Begitu melihat kolom, kandidat yang baik bertanya: boleh NULL? bisa kosong? zona waktunya apa?
- **Kemampuan mengangkat aturan ke tipe.** Status, uang, email sebagai tipe dengan Scanner/Valuer menunjukkan kamu berpikir dalam domain, bukan string dan int mentah.
- **Pengetahuan driver-spesifik secukupnya.** Menyebut `timestamptz`, `parseTime=true`, atau bahwa MySQL mengembalikan `[]byte` menunjukkan pengalaman production.

**Red flag yang harus dihindari:**

- Memakai `float64` untuk uang, atau tidak bisa menjelaskan kenapa itu salah.
- Mengganti semua kolom menjadi `NOT NULL DEFAULT ''` tanpa memikirkan arti "tidak diketahui".
- Menyimpan waktu dalam zona lokal server.
- Menulis `WHERE x = NULL`.
- Scanner yang diam-diam mengembalikan zero value untuk data tidak dikenal.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari model data: "Kolom ini nullable karena ..., jadi di Go saya pakai ...".
2. Tunjukkan perjalanan nilai: driver → `driver.Value` → `Scan` → tipe domain, dan sebaliknya lewat `Value`.
3. Sebutkan satu bug nyata (SUM kosong, enum bergeser, zona waktu) dan cara mencegahnya dengan test data tepi.

**Pertanyaan balik yang bagus:** "Apakah kalian punya konvensi untuk kolom nullable dan waktu (UTC, `timestamptz`)? Apakah memakai sqlc atau scan manual?" Ini menunjukkan kamu peduli konsistensi data lintas tim.
