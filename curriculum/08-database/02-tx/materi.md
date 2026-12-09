# Transaction Pattern & Isolation Level

Transfer saldo, checkout keranjang, membuat order beserta item-nya: semua butuh **beberapa query yang harus berhasil bersama atau gagal bersama**. Itu tugas transaksi. Tapi transaksi saja tidak cukup. Dua request yang berjalan bersamaan bisa saling menimpa data walaupun keduanya memakai transaksi, tergantung **isolation level** dan cara kamu menulis query. Topik ini membahas pola transaksi yang aman di Go, lalu masuk ke anomali concurrency yang sering menjadi bug uang hilang di production.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Memakai `BeginTx`, `Commit`, dan `Rollback` dengan benar, termasuk `defer tx.Rollback()`.
- **(Dasar)** Menulis helper `WithTx(ctx, db, fn)` yang menangani commit, rollback, dan panic.
- **(Dasar)** Menjelaskan kenapa memakai `db` di dalam transaksi bisa membuat aplikasi macet.
- **(Dasar)** Mengenali *lost update* dan memperbaikinya dengan update atomik.
- Membedakan read committed, repeatable read, dan serializable, beserta anomali yang dicegah masing-masing.
- Memilih antara pessimistic locking (`SELECT ... FOR UPDATE`) dan optimistic locking (kolom `version`).
- Mengulang transaksi dengan aman saat terjadi serialization failure atau deadlock.
- Membuat operasi idempotent dengan idempotency key.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Contoh yang disertai output dijalankan di SQLite (`modernc.org/sqlite`). Contoh Postgres/MySQL ditandai sebagai ilustrasi tanpa output.

---

## 🌱 Dasar

### Analogi: keranjang belanja di kasir

Bayangkan kamu belanja dengan keranjang. Barang yang kamu ambil belum menjadi milikmu sampai kamu membayar di kasir. Kalau di tengah jalan kamu berubah pikiran, seluruh isi keranjang dikembalikan ke rak, tidak ada yang "setengah terbeli".

Transaksi database bekerja seperti itu:

- **`BeginTx`**: ambil keranjang.
- **Query di dalam transaksi**: masukkan barang ke keranjang. Orang lain belum melihat perubahannya.
- **`Commit`**: bayar. Semua perubahan berlaku sekaligus.
- **`Rollback`**: kembalikan semua barang. Database kembali seperti sebelum `BeginTx`.

Sifat ini disebut **atomik**: semua atau tidak sama sekali.

### Tanpa transaksi: perubahan setengah jadi

Transfer 30 dari akun 1 ke akun 2, dengan typo nama tabel di query kedua:

```go
db.ExecContext(ctx, "UPDATE accounts SET balance = balance - 30 WHERE id = 1")
_, err := db.ExecContext(ctx, "UPDATE acounts SET balance = balance + 30 WHERE id = 2") // typo
fmt.Println("err:", err)
fmt.Println("tanpa tx:", saldo(db))
```

Output:

```
err: SQL logic error: no such table: acounts (1)
tanpa tx: 70 50
```

Uang 30 **hilang**: akun 1 sudah dikurangi, akun 2 tidak bertambah. Dalam kasus nyata penyebabnya bukan typo, melainkan constraint yang gagal, timeout, atau server crash di antara dua query.

### Dengan transaksi

```go
tx, err := db.BeginTx(ctx, nil)
if err != nil {
    return err
}
tx.ExecContext(ctx, "UPDATE accounts SET balance = balance - 30 WHERE id = 1")
_, err = tx.ExecContext(ctx, "UPDATE acounts SET balance = balance + 30 WHERE id = 2")
if err != nil {
    tx.Rollback()
} else {
    tx.Commit()
}
fmt.Println("dengan tx:", saldo(db))
```

Output:

```
dengan tx: 100 50
```

Query pertama ikut dibatalkan. Perhatikan bahwa semua query memakai **`tx.ExecContext`**, bukan `db.ExecContext`. Query lewat `db` berjalan di luar transaksi.

### Pola standar: defer Rollback

Menulis `Rollback` di setiap jalur error itu rawan terlewat. Pola idiomatik Go:

```go
func Transfer(ctx context.Context, db *sql.DB, from, to, amount int64) error {
    tx, err := db.BeginTx(ctx, nil)
    if err != nil {
        return err
    }
    defer tx.Rollback() // aman: tidak berpengaruh jika sudah Commit

    if _, err := tx.ExecContext(ctx, "UPDATE accounts SET balance = balance - ? WHERE id = ?", amount, from); err != nil {
        return err
    }
    if _, err := tx.ExecContext(ctx, "UPDATE accounts SET balance = balance + ? WHERE id = ?", amount, to); err != nil {
        return err
    }
    return tx.Commit()
}
```

`Rollback` setelah `Commit` tidak melakukan apa-apa selain mengembalikan error `sql.ErrTxDone`, yang boleh diabaikan:

```go
fmt.Println("commit:", tx.Commit())
err = tx.Rollback()
fmt.Println("rollback setelah commit:", err, errors.Is(err, sql.ErrTxDone))
```

Output:

```
commit: <nil>
rollback setelah commit: sql: transaction has already been committed or rolled back true
```

### Helper WithTx

Supaya pola ini tidak ditulis ulang di setiap fungsi, banyak codebase punya helper seperti ini:

```go
func WithTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
    tx, err := db.BeginTx(ctx, nil)
    if err != nil {
        return err
    }
    defer tx.Rollback() // jalan saat error ATAU panic

    if err := fn(tx); err != nil {
        return err
    }
    return tx.Commit()
}

// pemakaian
err := WithTx(ctx, db, func(tx *sql.Tx) error {
    if _, err := tx.ExecContext(ctx, "..."); err != nil {
        return err
    }
    _, err := tx.ExecContext(ctx, "...")
    return err
})
```

Karena `defer` tetap berjalan saat panic, transaksi pasti di-rollback dan koneksi kembali ke pool, lalu panic diteruskan ke atas.

### Jebakan: memakai db di dalam transaksi

Transaksi **memegang satu koneksi** dari pool sampai Commit/Rollback. Kalau di dalam transaksi kamu memanggil `db.QueryRowContext` (bukan `tx`), query itu butuh koneksi **lain**. Dengan pool berukuran 1:

```go
db.SetMaxOpenConns(1)
tx, _ := db.BeginTx(ctx, nil)
tx.Exec("UPDATE accounts SET balance = balance - 10 WHERE id = 1")

tctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
err = db.QueryRowContext(tctx, "SELECT balance FROM accounts WHERE id = 1").Scan(&b)
cancel()
fmt.Println("db di dalam tx:", err)

err = tx.QueryRowContext(ctx, "SELECT balance FROM accounts WHERE id = 1").Scan(&b)
fmt.Println("tx di dalam tx:", b, err)
```

Output:

```
db di dalam tx: context deadline exceeded
tx di dalam tx: 90 <nil>
```

Query lewat `db` menunggu koneksi yang sedang dipegang transaksinya sendiri: **deadlock**. Tanpa timeout, ia menunggu selamanya. Dengan pool 20, bug ini baru muncul saat 20 request bersamaan masing-masing memegang satu transaksi dan menunggu koneksi kedua, yaitu saat traffic tinggi. Perhatikan juga hasil kedua: lewat `tx`, kamu melihat perubahanmu sendiri (90) yang belum di-commit.

**Aturan:** di dalam transaksi, semua query lewat `tx`. Fungsi repository sebaiknya menerima interface yang bisa diisi `*sql.DB` maupun `*sql.Tx` (dibahas di Pendalaman).

### Dua request bersamaan: lost update

Transaksi menjamin atomik, tapi tidak otomatis mencegah dua request saling menimpa. Simulasi dua request yang masing-masing menarik saldo, dengan pola "baca, hitung di Go, tulis":

```go
var a, b int
db.QueryRow("SELECT balance FROM accounts WHERE id = 1").Scan(&a) // request A membaca 100
db.QueryRow("SELECT balance FROM accounts WHERE id = 1").Scan(&b) // request B membaca 100
db.Exec("UPDATE accounts SET balance = ? WHERE id = 1", a-30)     // A menulis 70
db.Exec("UPDATE accounts SET balance = ? WHERE id = 1", b-50)     // B menulis 50
```

Output (saldo akhir):

```
lost update: 50
```

Seharusnya 20. Penarikan 30 milik request A **hilang** karena B menimpanya dengan nilai yang dihitung dari data lama. Ini disebut **lost update**.

Perbaikan paling sederhana: biarkan database yang menghitung, dalam satu statement atomik.

```go
db.Exec("UPDATE accounts SET balance = balance - ? WHERE id = 1", 30)
db.Exec("UPDATE accounts SET balance = balance - ? WHERE id = 1", 50)
```

Output:

```
atomic: 20
```

Untuk mencegah saldo negatif sekaligus, tambahkan syarat: `UPDATE accounts SET balance = balance - ? WHERE id = ? AND balance >= ?`, lalu periksa `RowsAffected()`. Jika 0, saldo tidak cukup (atau akun tidak ada).

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Transaksi** | Sekelompok operasi yang berlaku bersama (commit) atau batal bersama (rollback). |
| **ACID** | Atomicity, Consistency, Isolation, Durability: empat jaminan transaksi. |
| **Commit / Rollback** | Menyimpan permanen / membatalkan semua perubahan transaksi. |
| **Isolation level** | Seberapa jauh transaksi terlindung dari perubahan transaksi lain yang berjalan bersamaan. |
| **Anomali** | Hasil "aneh" akibat transaksi yang berjalan bersamaan: dirty read, non-repeatable read, phantom, lost update, write skew. |
| **Lost update** | Dua transaksi membaca nilai yang sama lalu menulis; tulisan pertama hilang. |
| **Write skew** | Dua transaksi membaca data yang saling terkait dan menulis baris berbeda, sehingga aturan bisnis bersama dilanggar. |
| **Lock** | Penanda bahwa sebuah baris/tabel sedang dipakai, sehingga transaksi lain harus menunggu. |
| **Pessimistic locking** | Kunci dulu (`SELECT ... FOR UPDATE`), baru ubah. |
| **Optimistic locking** | Tidak mengunci; saat menulis, periksa apakah data masih versi yang sama (kolom `version`). |
| **Deadlock** | Dua transaksi saling menunggu lock milik yang lain. Database membatalkan salah satunya. |
| **Serialization failure** | Database membatalkan transaksi karena tidak bisa menjamin hasil yang setara dengan eksekusi berurutan. SQLSTATE `40001`. |
| **Idempotent** | Menjalankan operasi berkali-kali menghasilkan efek yang sama dengan menjalankannya sekali. |
| **SQLSTATE** | Kode error standar 5 karakter dari database, mis. `23505` unique violation, `40001` serialization failure. |

### Cek pemahaman

**1.** Kenapa `defer tx.Rollback()` aman ditulis walaupun fungsinya akan memanggil `tx.Commit()`?

<details><summary>Jawaban</summary>

Setelah `Commit` berhasil, transaksi sudah selesai. `Rollback` hanya mengembalikan `sql.ErrTxDone` tanpa mengubah apa pun. Sebaliknya, jika fungsi keluar lebih awal karena error atau panic, `defer` memastikan rollback terjadi dan koneksi kembali ke pool.

</details>

**2.** Apa yang salah dari kode ini?

```go
tx, _ := db.BeginTx(ctx, nil)
defer tx.Rollback()
tx.ExecContext(ctx, "INSERT INTO orders ...")
var stock int
db.QueryRowContext(ctx, "SELECT stock FROM products WHERE id = ?", pid).Scan(&stock)
```

<details><summary>Jawaban</summary>

Query `stock` memakai `db`, bukan `tx`. Ia berjalan di koneksi lain, di luar transaksi (tidak melihat perubahan yang belum di-commit dan tidak ikut lock), dan butuh koneksi kedua dari pool. Jika pool penuh oleh transaksi serupa, semua request saling menunggu: deadlock pool. Error dari `BeginTx` dan `ExecContext` juga diabaikan.

</details>

**3.** Dua request menjalankan `SELECT stock` lalu `UPDATE products SET stock = ?` dengan nilai `stock - 1`. Stok awal 1. Apa yang bisa terjadi?

<details><summary>Jawaban</summary>

Keduanya membaca 1, keduanya menulis 0, dan dua pesanan berhasil untuk satu barang (lost update / overselling). Perbaikan: `UPDATE products SET stock = stock - 1 WHERE id = ? AND stock >= 1` lalu cek `RowsAffected`, atau kunci baris dengan `SELECT ... FOR UPDATE`, atau optimistic locking dengan kolom version.

</details>

**4.** Fungsi `fn` di dalam `WithTx` panic. Apa yang terjadi dengan transaksi dan koneksinya?

<details><summary>Jawaban</summary>

`defer tx.Rollback()` tetap dijalankan saat panic menjalar ke atas, jadi transaksi dibatalkan dan koneksi kembali ke pool. Panic tetap diteruskan ke pemanggil (atau ditangkap middleware recover).

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. sql.Tx dari dalam

`*sql.Tx` adalah **satu koneksi yang dipinjam** dari pool, ditambah status "sedang dalam transaksi":

```
db.BeginTx(ctx, opts)
   │  1. pinjam koneksi dari pool (bisa menunggu, menghormati ctx)
   │  2. driver menjalankan BEGIN (dengan opsi isolation/read-only)
   │  3. jalankan goroutine yang memantau ctx.Done()
   ▼
 *sql.Tx ──► semua tx.Exec/Query memakai koneksi ITU
   │
   ├─ tx.Commit()   → COMMIT, koneksi kembali ke pool
   ├─ tx.Rollback() → ROLLBACK, koneksi kembali ke pool
   └─ ctx dibatalkan → ROLLBACK otomatis, koneksi kembali ke pool
```

Poin ketiga sering tidak diketahui. Context yang diberikan ke `BeginTx` **mengikat umur transaksi**:

```go
cctx, ccancel := context.WithCancel(ctx)
tx, _ := db.BeginTx(cctx, nil)
tx.Exec("UPDATE accounts SET balance = 0 WHERE id = 1")
ccancel()
time.Sleep(10 * time.Millisecond)
fmt.Println("commit setelah cancel:", tx.Commit())
// lalu baca saldo dan InUse
```

Output:

```
commit setelah cancel: sql: transaction has already been committed or rolled back
balance: 100 inuse: 0
```

Konsekuensi praktis:

- Jangan memberi `BeginTx` context yang lebih pendek umurnya dari pekerjaan transaksi (misalnya context dari goroutine yang sudah selesai).
- Context request HTTP yang dibatalkan (klien menutup koneksi) akan me-rollback transaksi yang sedang berjalan. Biasanya itu yang kamu mau. Untuk pekerjaan yang harus selesai walau klien pergi, pakai `context.WithoutCancel(r.Context())` dengan timeout sendiri.
- `*sql.Tx` **tidak aman** dipakai dari beberapa goroutine sekaligus untuk query yang saling tumpang tindih. Satu transaksi = satu koneksi = satu percakapan berurutan.

### Rows yang masih terbuka di dalam transaksi

Satu koneksi hanya bisa menjalankan satu hal pada satu waktu. Jika kamu membuka `rows` lewat `tx.QueryContext` lalu memanggil `tx.ExecContext` sebelum rows ditutup, perilakunya tergantung driver, dan driver jaringan seperti pgx atau MySQL umumnya menolak dengan error (misalnya `conn busy` atau `busy buffer`). Kumpulkan hasil ke slice dulu, tutup rows, baru jalankan query berikutnya.

### Postgres: transaksi yang "rusak"

Di Postgres, begitu satu statement di dalam transaksi gagal, seluruh transaksi masuk keadaan *aborted*. Semua statement berikutnya ditolak dengan `current transaction is aborted, commands ignored until end of transaction block` (SQLSTATE `25P02`) sampai kamu `ROLLBACK`. Jadi pola "coba INSERT, kalau duplicate lanjutkan UPDATE" di dalam satu transaksi tidak bekerja di Postgres. Gunakan `INSERT ... ON CONFLICT`, atau `SAVEPOINT`:

```sql
-- ilustrasi Postgres
SAVEPOINT sp1;
INSERT INTO ...;            -- gagal unique violation
ROLLBACK TO SAVEPOINT sp1;  -- transaksi utama tetap hidup
```

`database/sql` tidak punya API savepoint atau nested transaction. Kamu menjalankannya sebagai SQL biasa lewat `tx.ExecContext`.

---

## 2. Pola WithTx yang lengkap

Versi dasar di atas sudah benar untuk sebagian besar kasus. Versi yang sering dipakai di production menambahkan opsi dan membuat repository bisa dipakai di dalam maupun di luar transaksi.

### Interface yang dipenuhi *sql.DB dan *sql.Tx

```go
// DBTX dipenuhi oleh *sql.DB, *sql.Tx, dan *sql.Conn.
type DBTX interface {
    ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
    QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
    QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type AccountRepo struct{ q DBTX }

func (r AccountRepo) Debit(ctx context.Context, id, amount int64) error { ... }

// di luar transaksi
AccountRepo{q: db}.Debit(ctx, 1, 10)

// di dalam transaksi
WithTx(ctx, db, func(tx *sql.Tx) error {
    repo := AccountRepo{q: tx}
    if err := repo.Debit(ctx, 1, 10); err != nil {
        return err
    }
    return repo.Credit(ctx, 2, 10)
})
```

Ini juga pola yang dihasilkan `sqlc` (interface bernama `DBTX` dan method `WithTx`). Dengan cara ini, kode repository tidak bisa "tidak sengaja" memakai `db` saat sedang di dalam transaksi, karena ia hanya kenal `q`.

### Menangkap error Commit

```go
func WithTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) (err error) {
    tx, err := db.BeginTx(ctx, nil)
    if err != nil {
        return fmt.Errorf("begin: %w", err)
    }
    defer func() {
        if p := recover(); p != nil {
            tx.Rollback()
            panic(p) // teruskan panic setelah bersih-bersih
        }
        if err != nil {
            if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
                err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
            }
        }
    }()
    if err = fn(tx); err != nil {
        return err
    }
    if err = tx.Commit(); err != nil {
        return fmt.Errorf("commit: %w", err)
    }
    return nil
}
```

`Commit` **bisa gagal**: serialization failure di Postgres SERIALIZABLE sering baru dilaporkan saat commit, constraint `DEFERRABLE` diperiksa saat commit, dan koneksi bisa putus. Mengabaikan error `Commit` berarti melaporkan sukses untuk data yang tidak tersimpan.

Satu kasus menyebalkan: jika koneksi putus **saat** commit, kamu tidak tahu apakah commit sampai ke server atau tidak. Itulah salah satu alasan operasi penting harus idempotent (bagian 7).

### Jangan lakukan I/O lambat di dalam transaksi

```go
WithTx(ctx, db, func(tx *sql.Tx) error {
    reserveStock(ctx, tx, items)
    chargeCard(ctx, paymentGateway, total) // HTTP 2 detik, transaksi & lock tertahan!
    return createOrder(ctx, tx, ...)
})
```

Selama transaksi terbuka, koneksi tertahan dan lock baris dipegang. Panggilan HTTP 2 detik di dalamnya membuat request lain yang menyentuh baris yang sama ikut menunggu, dan pool cepat habis. Di Postgres, transaksi panjang juga menghambat VACUUM. Prinsipnya: **transaksi sependek mungkin**, I/O eksternal di luar transaksi, dan konsistensi lintas sistem ditangani dengan pola lain (outbox, saga, idempotency).

---

## 3. Isolation level dan anomali

Standar SQL mendefinisikan level isolasi berdasarkan anomali yang **boleh** terjadi:

| Level | Dirty read | Non-repeatable read | Phantom | Lost update | Write skew |
|---|---|---|---|---|---|
| Read Uncommitted | mungkin | mungkin | mungkin | mungkin | mungkin |
| Read Committed | **tidak** | mungkin | mungkin | mungkin | mungkin |
| Repeatable Read | tidak | **tidak** | mungkin* | tergantung DB | mungkin |
| Serializable | tidak | tidak | **tidak** | **tidak** | **tidak** |

\* Di Postgres, Repeatable Read juga mencegah phantom (berbasis snapshot).

Penjelasan anomali:

- **Dirty read**: membaca perubahan transaksi lain yang belum di-commit (dan mungkin di-rollback).
- **Non-repeatable read**: membaca baris yang sama dua kali dalam satu transaksi dan mendapat nilai berbeda, karena transaksi lain commit di antaranya.
- **Phantom**: menjalankan `WHERE` yang sama dua kali dan mendapat **himpunan baris** berbeda.
- **Lost update**: lihat contoh di bagian Dasar.
- **Write skew**: dua transaksi membaca kondisi bersama, masing-masing menulis baris **berbeda**, dan hasil gabungannya melanggar aturan.

### Contoh write skew (ilustrasi Postgres, tanpa output)

Aturan: minimal satu dokter harus jaga. Saat ini Andi dan Budi sama-sama jaga.

```sql
-- T1 (Andi minta izin)                -- T2 (Budi minta izin), bersamaan
BEGIN ISOLATION LEVEL REPEATABLE READ;  BEGIN ISOLATION LEVEL REPEATABLE READ;
SELECT count(*) FROM doctors            SELECT count(*) FROM doctors
  WHERE on_call;          -- 2            WHERE on_call;          -- 2
UPDATE doctors SET on_call = false      UPDATE doctors SET on_call = false
  WHERE name = 'andi';                    WHERE name = 'budi';
COMMIT;                                 COMMIT;
-- hasil: tidak ada dokter jaga
```

Tidak ada baris yang ditulis dua kali, jadi tidak ada konflik write-write, dan Repeatable Read mengizinkan keduanya commit. Hanya **Serializable** yang mendeteksinya: Postgres memakai *Serializable Snapshot Isolation* (SSI) yang melacak dependensi baca-tulis dan membatalkan salah satu dengan SQLSTATE `40001`. Alternatifnya: kunci baris yang dibaca (`SELECT ... FOR UPDATE`) atau buat constraint yang dijaga database.

### Default tiap database

| Database | Default | Catatan |
|---|---|---|
| Postgres | Read Committed | Repeatable Read = snapshot isolation; lost update pada baris yang sama → error `40001` ("could not serialize access due to concurrent update"). Serializable = SSI. |
| MySQL InnoDB | Repeatable Read | Snapshot untuk SELECT biasa, tapi UPDATE membaca versi terbaru. Lost update dengan pola baca-hitung-tulis **tetap bisa terjadi** tanpa `FOR UPDATE`. |
| SQLite | Serializable | Hanya satu penulis untuk seluruh database. Level yang diminta lewat `TxOptions` diabaikan oleh driver modernc. |

### Memilih level di Go

```go
tx, err := db.BeginTx(ctx, &sql.TxOptions{
    Isolation: sql.LevelSerializable,
    ReadOnly:  false,
})
```

Driver menerjemahkannya ke `BEGIN ISOLATION LEVEL SERIALIZABLE` (pgx) atau `SET TRANSACTION ISOLATION LEVEL ...` (MySQL). Hati-hati: bagaimana driver menangani opsi yang tidak didukung berbeda-beda. Di SQLite modernc, semua level dan `ReadOnly` **diterima tanpa error tapi tidak ditegakkan**:

```go
for _, lvl := range []sql.IsolationLevel{sql.LevelDefault, sql.LevelReadCommitted, sql.LevelRepeatableRead, sql.LevelSerializable} {
    tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: lvl})
    fmt.Println(lvl, err)
    tx.Rollback()
}
tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
fmt.Println("readonly:", err)
_, err = tx.Exec("UPDATE accounts SET balance = 0")
fmt.Println("write in ro:", err)
```

Output:

```
Default <nil>
Read Committed <nil>
Repeatable Read <nil>
Serializable <nil>
readonly: <nil>
write in ro: <nil>
```

Pelajarannya: **jangan mengandalkan opsi transaksi tanpa mengujinya di database yang sama dengan production.** Test di SQLite tidak membuktikan perilaku isolation di Postgres.

### SQLite: serializable dengan cara sederhana

SQLite mencapai serializable dengan mengizinkan hanya satu penulis. Dua transaksi yang sama-sama membaca lalu menulis:

```go
t1, _ := db.BeginTx(ctx, nil)
t2, _ := db.BeginTx(ctx, nil)
t1.QueryRow("SELECT balance FROM accounts WHERE id = 1").Scan(&a)
t2.QueryRow("SELECT balance FROM accounts WHERE id = 1").Scan(&b)
_, e1 := t1.Exec("UPDATE accounts SET balance = ? WHERE id = 1", a-30)
_, e2 := t2.Exec("UPDATE accounts SET balance = ? WHERE id = 1", b-50)
fmt.Println("tx1 update:", e1)
fmt.Println("tx2 update:", e2)
t2.Rollback()
fmt.Println("tx1 commit:", t1.Commit())
```

Output:

```
tx1 update: <nil>
tx2 update: database is locked (5) (SQLITE_BUSY)
tx1 commit: <nil>
balance: 70
```

Transaksi kedua ditolak, tidak ada lost update. Ini prinsip yang sama dengan Postgres Serializable: **database lebih memilih membatalkan transaksi daripada memberi hasil yang salah**, dan aplikasi yang harus mengulanginya (bagian 6).

---

## 4. Pessimistic locking: SELECT ... FOR UPDATE

Kunci baris yang akan diubah, supaya transaksi lain yang ingin mengunci/mengubah baris yang sama **menunggu** sampai kamu selesai. Ilustrasi Postgres (tanpa output; SQLite tidak mendukung `FOR UPDATE`):

```go
err := WithTx(ctx, db, func(tx *sql.Tx) error {
    var bal int64
    err := tx.QueryRowContext(ctx,
        "SELECT balance FROM accounts WHERE id = $1 FOR UPDATE", from).Scan(&bal)
    if err != nil {
        return err
    }
    if bal < amount {
        return ErrInsufficientFunds
    }
    _, err = tx.ExecContext(ctx,
        "UPDATE accounts SET balance = $1 WHERE id = $2", bal-amount, from)
    return err
})
```

```
T1: SELECT ... FOR UPDATE (id=1)  → dapat lock
T2: SELECT ... FOR UPDATE (id=1)  → MENUNGGU
T1: UPDATE, COMMIT                → lock dilepas
T2: dapat lock, membaca saldo TERBARU (hasil T1)
```

Varian yang berguna:

- `FOR UPDATE NOWAIT`: langsung error jika baris sedang dikunci, daripada menunggu.
- `FOR UPDATE SKIP LOCKED`: lewati baris yang sedang dikunci. Ini dasar antrean job di Postgres: banyak worker mengambil job berbeda tanpa saling menunggu.
- `FOR SHARE`: kunci baca, mencegah perubahan tapi mengizinkan pembaca lain.

### Deadlock

```
T1: lock akun 1, lalu ingin lock akun 2
T2: lock akun 2, lalu ingin lock akun 1
→ saling menunggu selamanya
```

Database mendeteksi siklus ini dan membatalkan salah satu transaksi (Postgres SQLSTATE `40P01`, MySQL error 1213). Pencegahan klasik: **selalu kunci dalam urutan yang sama**, misalnya urut berdasarkan id:

```go
first, second := min(from, to), max(from, to)
// SELECT ... FOR UPDATE untuk first, lalu second
```

Kapan memakai pessimistic locking: konflik **sering** terjadi (baris "panas" seperti saldo dompet populer atau stok flash sale), dan transaksinya pendek.

---

## 5. Optimistic locking: kolom version

Tidak mengunci apa pun saat membaca. Setiap baris punya kolom `version` yang naik setiap kali diubah. Saat menulis, syaratkan versinya masih sama dengan yang dibaca:

```sql
UPDATE accounts
SET balance = ?, version = version + 1
WHERE id = ? AND version = ?
```

Jika baris sudah diubah orang lain, `version` sudah berbeda, `WHERE` tidak cocok, dan `RowsAffected()` = 0. Simulasi dua request yang sama dengan contoh lost update:

```go
db.QueryRow("SELECT balance, version FROM accounts WHERE id = 1").Scan(&balA, &verA) // A: 100, v1
db.QueryRow("SELECT balance, version FROM accounts WHERE id = 1").Scan(&balB, &verB) // B: 100, v1
res, _ := db.Exec("UPDATE accounts SET balance = ?, version = version + 1 WHERE id = 1 AND version = ?", balA-30, verA)
nA, _ := res.RowsAffected()
res, _ = db.Exec("UPDATE accounts SET balance = ?, version = version + 1 WHERE id = 1 AND version = ?", balB-50, verB)
nB, _ := res.RowsAffected()
fmt.Println("optimistic: A =", nA, "B =", nB, "balance =", final)
```

Output:

```
optimistic: A = 1 B = 0 balance = 70
```

B tahu bahwa datanya basi. Ia bisa membaca ulang dan mencoba lagi (dengan batas percobaan), atau mengembalikan error `409 Conflict` ke klien.

Optimistic locking sangat cocok untuk:

- **Edit lewat UI/API** yang memakan waktu lama (user membuka form 5 menit). Mengunci baris selama itu mustahil. Kirim `version` ke klien (atau header `ETag`/`If-Match`) dan tolak update dengan versi lama.
- **Konflik jarang**. Jika konflik sering, retry terus-menerus memboroskan kerja, dan pessimistic locking lebih efisien.
- **Database apa pun**, termasuk yang tidak punya `FOR UPDATE`, dan tanpa transaksi panjang.

| | Pessimistic | Optimistic |
|---|---|---|
| Cara | kunci saat baca | periksa versi saat tulis |
| Konflik | menunggu | gagal, lalu retry/409 |
| Cocok untuk | konflik sering, transaksi pendek | konflik jarang, "think time" panjang |
| Risiko | deadlock, antrean lock | retry storm saat konflik tinggi |

---

## 6. Retry pada serialization failure dan deadlock

Di level Serializable (dan Repeatable Read di Postgres), database **sengaja** membatalkan transaksi yang berkonflik. Aplikasi wajib siap mengulang. Error yang aman diulang:

| SQLSTATE | Nama | Kapan |
|---|---|---|
| `40001` | serialization_failure | konflik SSI / concurrent update |
| `40P01` | deadlock_detected | Postgres memilih korban deadlock |

MySQL memakai nomor error sendiri: 1213 (deadlock) dan 1205 (lock wait timeout). SQLite: `SQLITE_BUSY`.

Mendeteksinya di Go tanpa bergantung langsung ke tipe driver: error pgx (`*pgconn.PgError`) punya method `SQLState() string`, jadi cukup interface kecil:

```go
func IsRetryable(err error) bool {
    var se interface{ SQLState() string }
    if errors.As(err, &se) {
        switch se.SQLState() {
        case "40001", "40P01":
            return true
        }
    }
    return false
}
```

Lalu bungkus transaksi dengan retry:

```go
func RunTxWithRetry(ctx context.Context, db *sql.DB, attempts int, fn func(*sql.Tx) error) error {
    var err error
    for i := 1; i <= attempts; i++ {
        err = WithTx(ctx, db, fn)
        if err == nil || !IsRetryable(err) {
            return err
        }
        // backoff kecil + jitter, menghormati ctx
        select {
        case <-ctx.Done():
            return ctx.Err()
        case <-time.After(time.Duration(i*10+rand.IntN(10)) * time.Millisecond):
        }
    }
    return err
}
```

Aturan penting:

1. **Ulangi seluruh transaksi, bukan statement terakhir.** Data yang dibaca di percobaan sebelumnya sudah basi. Karena itu `fn` harus bisa dipanggil berkali-kali: jangan ada efek samping di luar database (kirim email, publish event) di dalam `fn`.
2. **Batasi percobaan** dan pakai backoff dengan jitter, supaya transaksi yang berkonflik tidak bertabrakan lagi di milidetik yang sama.
3. **Jangan retry error lain**: unique violation (`23505`), check violation, atau error validasi tidak akan berubah dengan mencoba lagi.
4. **Error saat commit juga bisa retryable.** Di Postgres Serializable, `40001` sering muncul saat `COMMIT`. Helper di atas menanganinya karena `WithTx` mengembalikan error commit.

---

## 7. Idempotent: aman dijalankan dua kali

Jaringan tidak bisa diandalkan. Klien mengirim "bayar 50.000", koneksi putus sebelum respons sampai, dan klien mengirim ulang. Atau commit sukses di server tapi koneksi putus sebelum Go menerima konfirmasinya, lalu job retry menjalankannya lagi. Tanpa perlindungan, saldo bertambah dua kali.

Solusinya: **idempotency key**. Klien membuat ID unik untuk setiap *niat* (bukan setiap percobaan) dan mengirimkannya, misalnya lewat header `Idempotency-Key`. Server mencatat key tersebut **di transaksi yang sama** dengan efeknya:

```sql
CREATE TABLE idempotency_keys(
    key        TEXT PRIMARY KEY,
    account_id INTEGER NOT NULL,
    amount     INTEGER NOT NULL
);
```

```go
err := WithTx(ctx, db, func(tx *sql.Tx) error {
    res, err := tx.ExecContext(ctx,
        `INSERT INTO idempotency_keys(key, account_id, amount) VALUES (?, ?, ?)
         ON CONFLICT(key) DO NOTHING`, key, accountID, amount)
    if err != nil {
        return err
    }
    if n, _ := res.RowsAffected(); n == 0 {
        return nil // sudah pernah diproses: tidak ada efek lagi
    }
    _, err = tx.ExecContext(ctx,
        "UPDATE accounts SET balance = balance + ? WHERE id = ?", amount, accountID)
    return err
})
```

Kenapa harus satu transaksi? Jika key disimpan di transaksi terpisah (atau di Redis) lalu efeknya gagal, key sudah tercatat dan retry yang sah akan ditolak. Sebaliknya, jika efek sukses tapi key gagal disimpan, retry akan menggandakan efek. Satu transaksi membuat keduanya atomik.

Hal yang perlu diputuskan:

- **Key sama, isi berbeda** (amount lain): ini bug di klien. Tolak dengan error (API pembayaran seperti Stripe melakukannya), jangan diam-diam mengembalikan hasil lama.
- **Respons ulang**: idealnya simpan juga respons pertama (status, body) agar retry mendapat jawaban yang sama persis.
- **Kedaluwarsa**: key bisa dihapus setelah beberapa hari.
- **Unique constraint adalah kuncinya.** Pola "SELECT dulu, kalau belum ada INSERT" tidak aman di bawah concurrency, karena dua request bisa sama-sama tidak menemukan key. `PRIMARY KEY` + `ON CONFLICT DO NOTHING` (Postgres/SQLite) atau `INSERT IGNORE` (MySQL) membuat database yang menjamin hanya satu yang menang.

Idempotency juga yang membuat retry di bagian 6 aman: transaksi yang di-retry setelah koneksi putus saat commit tidak akan menggandakan efek.

---

## 8. Placeholder dan perbedaan dialek

Query dengan argumen ditulis berbeda per database:

| Database | Placeholder | Upsert |
|---|---|---|
| Postgres (pgx) | `$1, $2` | `INSERT ... ON CONFLICT (k) DO NOTHING/UPDATE` |
| MySQL | `?` | `INSERT IGNORE`, `ON DUPLICATE KEY UPDATE` |
| SQLite | `?`, `?1`, `$1`, `:nama` (semua didukung) | `INSERT ... ON CONFLICT (k) DO NOTHING/UPDATE` |

`RowsAffected` juga punya perbedaan halus: MySQL secara default mengembalikan jumlah baris yang **berubah**, bukan yang **cocok** dengan `WHERE`. `UPDATE ... SET balance = 70 WHERE id = 1` pada baris yang balance-nya sudah 70 mengembalikan 0 di MySQL (kecuali DSN memakai `clientFoundRows=true`). Optimistic locking dengan `version = version + 1` aman karena nilai selalu berubah.

---

## 9. Checklist best practice

1. **`defer tx.Rollback()` tepat setelah `BeginTx` berhasil**, atau pakai helper `WithTx`.
2. **Semua query di dalam transaksi lewat `tx`**, tidak pernah lewat `db`. Pakai interface `DBTX` di repository.
3. **Periksa error `Commit`.**
4. **Transaksi sependek mungkin**: tanpa HTTP call, tanpa menunggu input, tanpa sleep.
5. **Context `BeginTx` = umur transaksi.** Pembatalan otomatis me-rollback.
6. **Hindari baca-hitung-tulis.** Utamakan update atomik (`SET x = x - ?`) dengan syarat di `WHERE` dan cek `RowsAffected`.
7. **Konflik sering → `FOR UPDATE`** dengan urutan lock yang konsisten. **Konflik jarang / think time panjang → kolom `version`.**
8. **Ketahui default isolation database production-mu** dan anomali yang masih mungkin terjadi.
9. **Retry `40001`/`40P01` untuk seluruh transaksi**, dengan batas dan backoff, dan pastikan `fn` bebas efek samping eksternal.
10. **Operasi yang bisa diulang klien harus idempotent**, dengan key yang disimpan dalam transaksi yang sama dan dijaga unique constraint.

---

## Ringkasan

- Transaksi = satu koneksi yang dipinjam + BEGIN/COMMIT/ROLLBACK. Pola Go: `defer tx.Rollback()` lalu `return tx.Commit()`, atau helper `WithTx`.
- Memakai `db` di dalam transaksi meminjam koneksi kedua dan bisa membuat pool deadlock.
- Context di `BeginTx` mengikat umur transaksi; pembatalan berarti rollback otomatis.
- Isolation level menentukan anomali yang mungkin: dirty read, non-repeatable read, phantom, lost update, write skew. Default Postgres Read Committed, MySQL Repeatable Read, SQLite Serializable.
- Lost update dicegah dengan update atomik, `SELECT ... FOR UPDATE` (pessimistic), atau kolom `version` (optimistic).
- Serializable dan deadlock detection membatalkan transaksi dengan SQLSTATE `40001`/`40P01`; aplikasi harus mengulang seluruh transaksi dengan batas dan backoff.
- Idempotency key dalam transaksi yang sama dengan efeknya, dijaga unique constraint, membuat retry dan request ganda aman.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
