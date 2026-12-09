# Latihan: Connection Pool & Tuning

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/08-database/01-pool/`.

**Database:** semua test memakai SQLite (`modernc.org/sqlite`, nama driver `"sqlite"`, placeholder `?`). Setiap test membuat file database baru di folder sementara berisi tabel:

```sql
CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT, score INTEGER);
-- (1, 'andi', 10), (2, 'budi', 20), (3, 'cici', 30)
```

Kamu tidak perlu menyiapkan apa pun. Banyak test sengaja memakai `SetMaxOpenConns(1)` atau `SetMaxIdleConns(0)` supaya kebocoran koneksi dan salah koneksi langsung ketahuan. Test memakai timeout, jadi implementasi yang bocor akan **gagal**, bukan hang.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (Open + Ping, empat knob pool). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — OpenDB ⭐

**Test:** `TestPemanasan01OpenDB`

Buka pool ke file SQLite di `dsn`, lalu **pastikan** database bisa dihubungi.

```go
db, err := OpenDB(ctx, "/tmp/x/app.db")           // db siap, OpenConnections >= 1
db, err := OpenDB(ctx, "/folder/tidak/ada/app.db") // nil, error dari Ping
```

Test memeriksa bahwa setelah `OpenDB` berhasil sudah ada minimal satu koneksi terbuka (bukti Ping dijalankan), dan saat gagal hasilnya `nil`.

<details><summary>Petunjuk</summary>

`sql.Open("sqlite", dsn)` tidak membuka koneksi. Panggil `db.PingContext(ctx)`. Jika gagal, `db.Close()` dulu sebelum mengembalikan error, supaya pool yang tidak terpakai tidak tertinggal.

</details>

---

## Pemanasan 2 — ConfigurePool ⭐

**Test:** `TestPemanasan02ConfigurePool`

Terapkan keempat field `PoolConfig` ke `db`.

```go
ConfigurePool(db, PoolConfig{MaxOpen: 3, MaxIdle: 2})
// pinjam 3 koneksi lalu lepas → Idle 2, MaxIdleClosed 1
```

Test juga memeriksa `MaxIdleTime` dan `MaxLifetime` dengan menunggu goroutine cleaner `database/sql` (berjalan paling cepat tiap 1 detik), jadi test ini butuh sekitar 1 detik.

<details><summary>Petunjuk</summary>

Satu baris per field: `SetMaxOpenConns`, `SetMaxIdleConns`, `SetConnMaxLifetime`, `SetConnMaxIdleTime`.

</details>

---

## Soal 1 — Names ⭐

**Test:** `TestSoal01Names`

Jalankan query yang mengembalikan satu kolom teks dan kumpulkan semua nilainya.

```go
Names(ctx, db, "SELECT name FROM users ORDER BY id")                       // [andi budi cici]
Names(ctx, db, "SELECT name FROM users WHERE score > ? ORDER BY id DESC", 15) // [cici budi]
Names(ctx, db, "SELECT name FROM users WHERE id > 100")                    // [] atau nil, error nil
```

Test yang menjebak:

- **Error di tengah iterasi.** Sebuah baris membuat `abs()` overflow sehingga SQLite baru gagal saat baris itu diproses. `rows.Next()` berhenti, dan tanpa `rows.Err()` kamu akan mengembalikan 3 nama dengan error `nil`.
- **Scan gagal.** Ada baris `name = NULL`, dan scan `NULL` ke `string` error. Dengan pool berukuran 1, test memanggil `Names` tiga kali lalu memeriksa `InUse == 0`. Jalur error yang tidak menutup rows akan membocorkan satu-satunya koneksi.

<details><summary>Petunjuk</summary>

Pola wajib: `rows, err := db.QueryContext(...)`, cek err, **langsung** `defer rows.Close()`, loop `rows.Next()` dengan cek error `Scan`, lalu `return out, rows.Err()`.

</details>

---

## Soal 2 — GetName dengan batas waktu ⭐⭐

**Test:** `TestSoal02GetName`

Ambil `name` dari `users` berdasarkan `id`.

```go
GetName(ctx, db, 2)  // "budi", nil
GetName(ctx, db, 99) // "", error yang errors.Is(err, ErrNotFound)
```

Bagian pentingnya: test memegang satu-satunya koneksi pool (`MaxOpenConns = 1`), lalu memanggil `GetName` dengan `context.Background()`. Fungsimu harus menyerah setelah `QueryTimeout` (200ms) dengan error yang membungkus `context.DeadlineExceeded`. Test juga memeriksa `WaitCount` bertambah (bukti fungsi benar-benar mengantre di pool) dan bahwa fungsi tidak menyerah terlalu cepat.

<details><summary>Petunjuk</summary>

`ctx, cancel := context.WithTimeout(ctx, QueryTimeout)` lalu `defer cancel()`. Pakai `QueryRowContext(...).Scan(...)`. Petakan `sql.ErrNoRows` ke `ErrNotFound` dengan `errors.Is`. Error lain kembalikan apa adanya (atau dibungkus dengan `%w`).

</details>

---

## Soal 3 — CountDistinctViaTemp: koneksi yang sama ⭐⭐

**Test:** `TestSoal03CountDistinctViaTemp`

Hitung jumlah nama unik dengan tabel TEMP SQLite (hanya terlihat oleh koneksi yang membuatnya):

1. `CREATE TEMP TABLE scratch(name TEXT)`
2. `INSERT INTO scratch VALUES (?)` untuk setiap nama
3. `SELECT count(DISTINCT name) FROM scratch`
4. `DROP TABLE scratch`

```go
CountDistinctViaTemp(ctx, db, []string{"a", "b", "a", "c"}) // 3, nil
CountDistinctViaTemp(ctx, db, nil)                          // 0, nil
```

Test pertama memakai `SetMaxIdleConns(0)`: setiap koneksi yang dikembalikan langsung ditutup, jadi kalau langkah-langkahnya memakai `db.ExecContext` biasa, tabel TEMP-nya hilang di langkah 2. Test kedua memakai pool 1 koneksi yang dipakai ulang dan memanggil fungsimu tiga kali. Kalau `DROP` terlewat, panggilan kedua gagal karena tabel sudah ada. Ini simulasi bug "state sesi bocor ke request berikutnya".

<details><summary>Petunjuk</summary>

`conn, err := db.Conn(ctx)` lalu `defer conn.Close()`. Jalankan semua langkah lewat `conn`. Taruh `DROP TABLE` di `defer` setelah `CREATE` berhasil, supaya tetap dijalankan walaupun `INSERT` gagal. Kalau ctx sudah dibatalkan, `DROP` dengan ctx yang sama ikut gagal; `context.WithoutCancel(ctx)` membantu.

</details>

---

## Soal 4 — Diagnose ⭐⭐

**Test:** `TestSoal04Diagnose`

Fungsi murni (tanpa database) yang membaca dua snapshot `sql.DBStats` dan mengembalikan masalah dalam urutan tetap:

| Kode | Kondisi |
|---|---|
| `IssueUnlimited` | `cur.MaxOpenConnections == 0` |
| `IssueSaturated` | `cur.MaxOpenConnections > 0 && cur.InUse >= cur.MaxOpenConnections` |
| `IssueSlowWait` | selisih `WaitCount` > 0 dan selisih `WaitDuration` / selisih `WaitCount` >= `SlowWait` (10ms) |
| `IssueIdleTooSmall` | selisih `MaxIdleClosed` > 10 |

```go
prev := sql.DBStats{MaxOpenConnections: 10, WaitCount: 100, WaitDuration: time.Second}
cur := prev
cur.WaitCount += 4
cur.WaitDuration += 40 * time.Millisecond // rata-rata 10ms
Diagnose(prev, cur) // [slow-wait]
Diagnose(prev, prev) // nil, walaupun WaitCount kumulatifnya 100
```

Jebakannya: counter di `DBStats` kumulatif sejak pool dibuat. Menilai `cur.WaitCount` mentah akan selalu memberi alarm setelah aplikasi berjalan lama.

<details><summary>Petunjuk</summary>

Hitung `dc := cur.WaitCount - prev.WaitCount`, lalu bagi selisih durasi dengan `time.Duration(dc)`. Mulai dengan `var out []Issue` dan `append` sesuai urutan, sehingga hasilnya `nil` jika tidak ada masalah.

</details>

---

## Soal 5 — StmtCache ⭐⭐⭐

**Test:** `TestSoal05StmtCache`

Cache prepared statement yang aman untuk concurrency:

- `Get(ctx, q)` mengembalikan `*sql.Stmt` yang sama untuk `q` yang sama, **termasuk** saat 50 goroutine memanggilnya bersamaan untuk query yang belum pernah di-prepare.
- Prepare yang gagal (misalnya tabel tidak ada) mengembalikan error dan **tidak disimpan**.
- `Close()` menutup semua statement (statement lama tidak bisa dipakai lagi), membuat `Get` berikutnya mengembalikan `ErrCacheClosed`, dan aman dipanggil dua kali.
- `Len()` mengembalikan jumlah statement tersimpan.

```go
c := NewStmtCache(db)
st, _ := c.Get(ctx, "SELECT name FROM users WHERE id = ?")
st.QueryRowContext(ctx, 3).Scan(&name) // cici
c.Close()
c.Get(ctx, "...")                      // ErrCacheClosed
```

<details><summary>Petunjuk</summary>

Versi paling sederhana yang benar: pegang `mu` selama seluruh `Get`, termasuk saat `PrepareContext`. Cek `closed`, cek map, prepare, simpan. Pola "cek di bawah lock, lepas lock, prepare, kunci lagi, simpan" lebih cepat untuk query berbeda, tapi rawan race dua goroutine mem-prepare query yang sama, dan test memeriksa pointernya identik. Untuk `Close`, kumpulkan error dari setiap `stmt.Close()` dengan `errors.Join`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis fungsi `ListNamesSeq(ctx, db) iter.Seq2[string, error]` yang menutup rows sendiri, termasuk saat pemanggil `break` dari loop `range`.
2. Ubah `StmtCache` agar Prepare query berbeda bisa berjalan paralel (lock per key, atau `sync.Map` + `singleflight`), lalu buktikan dengan `-race` dan benchmark.
3. Jalankan load kecil (100 goroutine × 1.000 query) ke SQLite dengan `MaxOpenConns` 1, 4, dan 16. Catat `WaitCount`, `WaitDuration`, dan total waktu. Di titik mana menambah koneksi tidak membuat lebih cepat?
