# Latihan: Transaction Pattern & Isolation Level

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/08-database/02-tx/`.

**Database:** SQLite (`modernc.org/sqlite`, driver `"sqlite"`, placeholder `?`). Setiap test membuat file database baru dengan skema berikut (juga tertulis di doc comment `soal.go`):

```sql
CREATE TABLE accounts(id INTEGER PRIMARY KEY, balance INTEGER NOT NULL, version INTEGER NOT NULL DEFAULT 1);
CREATE TABLE orders(id INTEGER PRIMARY KEY AUTOINCREMENT, customer TEXT NOT NULL);
CREATE TABLE order_items(order_id INTEGER NOT NULL, sku TEXT NOT NULL, qty INTEGER NOT NULL);
CREATE TABLE idempotency_keys(key TEXT PRIMARY KEY, account_id INTEGER NOT NULL, amount INTEGER NOT NULL);
-- accounts: (1, 100), (2, 50), (3, 1000), semuanya version 1
```

**Penting:** pool di test berukuran **satu koneksi** (`SetMaxOpenConns(1)`), karena SQLite hanya mengizinkan satu penulis. Akibatnya, memakai `db` di dalam transaksi langsung deadlock. Test memakai context dengan timeout 5 detik, jadi kesalahan ini akan muncul sebagai `context deadline exceeded`, bukan hang. Setiap test juga memeriksa `InUse == 0` di akhir.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (BeginTx/Commit/Rollback, helper WithTx). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman. Soal-soal berikutnya boleh (dan sebaiknya) memakai `WithTx` milikmu.

---

## Pemanasan 1 — CreateOrder ⭐

**Test:** `TestPemanasan01CreateOrder`

Simpan satu order dan semua item-nya dalam satu transaksi, lalu kembalikan id order.

```go
id, err := CreateOrder(ctx, db, "andi", []Item{{"KOPI", 2}, {"ROTI", 1}}) // id > 0
CreateOrder(ctx, db, "budi", []Item{{"KOPI", 1}, {"ROTI", 0}})            // ErrInvalidItem, tidak ada yang tersimpan
CreateOrder(ctx, db, "budi", nil)                                         // ErrInvalidItem
```

Item pertama di contoh kedua valid dan sudah sempat di-INSERT sebelum item kedua ketahuan tidak valid. Test memeriksa bahwa order **dan** item pertamanya ikut dibatalkan.

<details><summary>Petunjuk</summary>

`tx, err := db.BeginTx(ctx, nil)`, lalu `defer tx.Rollback()`. `res.LastInsertId()` dari INSERT orders memberi id order. Validasi item bisa dilakukan di dalam loop (setelah INSERT order) supaya kamu melihat rollback bekerja. Akhiri dengan `return id, tx.Commit()` (perhatikan: jika Commit gagal, kembalikan error).

</details>

---

## Pemanasan 2 — WithTx ⭐

**Test:** `TestPemanasan02WithTx`

Helper transaksi yang dipakai di soal-soal berikutnya:

- `fn` mengembalikan `nil` → Commit.
- `fn` mengembalikan error → Rollback, kembalikan error itu (test memakai `errors.Is`).
- `fn` panic → Rollback, lalu panic diteruskan dengan nilai yang sama.

```go
err := WithTx(ctx, db, func(tx *sql.Tx) error {
    _, err := tx.ExecContext(ctx, "INSERT INTO orders(customer) VALUES ('x')")
    return err
})
```

<details><summary>Petunjuk</summary>

Lima baris inti: `BeginTx`, `defer tx.Rollback()`, `if err := fn(tx); err != nil { return err }`, `return tx.Commit()`. `defer` tetap berjalan saat panic, dan kalau kamu tidak memanggil `recover`, panic otomatis diteruskan.

</details>

---

## Soal 1 — Transfer ⭐⭐

**Test:** `TestSoal01Transfer`

Pindahkan saldo secara atomik.

```go
Transfer(ctx, db, 1, 2, 30)  // nil; saldo 70 dan 80
Transfer(ctx, db, 1, 2, 71)  // ErrInsufficientFunds
Transfer(ctx, db, 1, 1, 10)  // ErrInvalidAmount
Transfer(ctx, db, 1, 2, 0)   // ErrInvalidAmount
Transfer(ctx, db, 1, 99, 10) // ErrNotFound, saldo akun 1 TIDAK berkurang
Transfer(ctx, db, 99, 1, 10) // ErrNotFound
```

Test juga menjalankan 20 transfer bolak-balik secara bersamaan dan memeriksa total saldo tetap 150 dan tidak ada yang negatif.

Jebakan: kasus `1 → 99`. Jika kamu mengurangi saldo akun 1 dulu lalu baru tahu akun 99 tidak ada, rollback-lah yang menyelamatkan. Dan ingat, pool hanya punya satu koneksi: satu `db.QueryRowContext` di dalam transaksi akan membuat test timeout.

<details><summary>Petunjuk</summary>

Validasi argumen dulu. Di dalam `WithTx`: baca saldo `from` lewat `tx` (`sql.ErrNoRows` → `ErrNotFound`), cek cukup, kurangi, tambahkan ke `to`, dan periksa `RowsAffected()` dari UPDATE `to` (0 → `ErrNotFound`). Karena error dikembalikan dari `fn`, semua perubahan di-rollback.

</details>

---

## Soal 2 — Optimistic locking ⭐⭐

**Test:** `TestSoal02OptimisticLocking`

Dua fungsi:

**`UpdateBalanceIfVersion(ctx, db, id, newBalance, expectedVersion)`** mengubah balance dan menaikkan version, hanya jika version saat ini sama dengan `expectedVersion`. Jika tidak ada baris yang berubah → `ErrConflict`.

**`Withdraw(ctx, db, id, amount)`** membaca `(balance, version)`, memeriksa saldo, lalu memanggil `UpdateBalanceIfVersion`. Jika konflik, ulangi dari membaca, maksimal `MaxOptimisticAttempts` (5) kali total, lalu menyerah dengan error yang membungkus `ErrConflict`.

```go
UpdateBalanceIfVersion(ctx, db, 1, 90, 1) // nil; balance 90, version 2
UpdateBalanceIfVersion(ctx, db, 1, 10, 1) // ErrConflict (version sudah 2)
Withdraw(ctx, db, 2, 20)                   // nil
Withdraw(ctx, db, 2, 31)                   // ErrInsufficientFunds (tanpa retry)
Withdraw(ctx, db, 99, 1)                   // ErrNotFound
```

Test utama: 20 goroutine masing-masing `Withdraw(3, 10)` bersamaan. Sebagian mungkin gagal dengan `ErrConflict` setelah 5 percobaan, dan itu wajar. Yang **tidak boleh**: saldo akhir berbeda dari `1000 - 10 × jumlah yang berhasil` (lost update), atau version tidak naik sebanyak jumlah yang berhasil.

Sengaja tanpa transaksi dan tanpa `balance = balance - ?`: tujuan soal ini adalah mendeteksi konflik lewat version.

<details><summary>Petunjuk</summary>

`UPDATE accounts SET balance = ?, version = version + 1 WHERE id = ? AND version = ?`, lalu `res.RowsAffected()`. Di `Withdraw`, loop `for range MaxOptimisticAttempts`, lanjutkan loop hanya jika `errors.Is(err, ErrConflict)`, kembalikan error lain (termasuk nil) langsung.

</details>

---

## Soal 3 — IsRetryable ⭐

**Test:** `TestSoal03IsRetryable`

Fungsi murni: apakah error ini kegagalan transaksi yang aman diulang? Error dari pgx (`*pgconn.PgError`) punya method `SQLState() string`. Test memakai tipe tiruan dengan method yang sama, jadi kamu tidak perlu dependency pgx.

| Error | Hasil |
|---|---|
| SQLSTATE `40001` (serialization_failure) | `true` |
| SQLSTATE `40P01` (deadlock_detected) | `true` |
| SQLSTATE `23505` (unique_violation) | `false` |
| dibungkus `fmt.Errorf("...: %w", ...)` berlapis, atau di dalam `errors.Join` | sama seperti error aslinya |
| `nil`, `context.DeadlineExceeded`, `sql.ErrNoRows`, error biasa | `false` |

<details><summary>Petunjuk</summary>

`errors.As` bisa menerima pointer ke **interface**: `var se interface{ SQLState() string }; errors.As(err, &se)`. Ia menelusuri rantai `Unwrap`, termasuk `errors.Join`.

</details>

---

## Soal 4 — RunTxWithRetry ⭐⭐

**Test:** `TestSoal04RunTxWithRetry`

Jalankan `fn` di dalam transaksi (pakai `WithTx`) dan ulangi dengan **transaksi baru** selama errornya `IsRetryable`, maksimal `maxAttempts` kali (`< 1` dianggap 1).

```go
calls := 0
RunTxWithRetry(ctx, db, 5, func(tx *sql.Tx) error {
    calls++
    tx.ExecContext(ctx, "INSERT INTO orders(customer) VALUES (?)", fmt.Sprint("try", calls))
    if calls < 3 {
        return &pgError{"40001"}
    }
    return nil
})
// calls == 3, dan HANYA order "try3" yang tersimpan
```

Ketentuan lain yang diuji:

- Error tidak retryable → dikembalikan langsung, `fn` dipanggil sekali.
- Percobaan habis → kembalikan error terakhir.
- `ctx` dibatalkan → berhenti sebelum percobaan berikutnya dan kembalikan error yang membungkus `context.Canceled`.

<details><summary>Petunjuk</summary>

Loop dengan nomor percobaan. Setelah `WithTx` gagal dengan error retryable dan masih ada sisa percobaan, tunggu sebentar dengan `select { case <-ctx.Done(): return ctx.Err(); case <-time.After(...): }`. Backoff 1–10 ms cukup untuk test. `max(maxAttempts, 1)` menangani nilai < 1.

</details>

---

## Soal 5 — ApplyPayment idempotent ⭐⭐⭐

**Test:** `TestSoal05ApplyPayment`

Tambahkan `amount` ke saldo akun **sekali saja per key**:

```go
ApplyPayment(ctx, db, "pay-1", 2, 25)  // true, nil   → saldo 50 + 25
ApplyPayment(ctx, db, "pay-1", 2, 25)  // false, nil  → tidak ada efek
ApplyPayment(ctx, db, "pay-1", 2, 999) // false, ErrIdempotencyMismatch
ApplyPayment(ctx, db, "pay-2", 99, 10) // false, ErrNotFound → key "pay-2" TIDAK tersimpan
ApplyPayment(ctx, db, "pay-2", 1, 10)  // true, nil   → key yang tadi gagal boleh dipakai
```

Test juga menjalankan 10 goroutine dengan key yang sama secara bersamaan: tepat **satu** yang mendapat `applied = true`, dan saldo bertambah tepat satu kali.

<details><summary>Petunjuk</summary>

Semua di dalam satu `WithTx`. `INSERT INTO idempotency_keys(...) VALUES (?, ?, ?) ON CONFLICT(key) DO NOTHING`, lalu `RowsAffected()`:

- `0` → key sudah ada. Baca `account_id, amount` milik key itu (lewat `tx`) dan bandingkan.
- `1` → UPDATE saldo. Jika `RowsAffected` UPDATE = 0, kembalikan `ErrNotFound`, dan rollback membuang key yang baru di-INSERT.

Jangan pakai pola "SELECT dulu, kalau belum ada baru INSERT" sebagai penjaga utama: unique constraint-lah yang menjamin hanya satu yang menang.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Definisikan interface `DBTX` (dipenuhi `*sql.DB` dan `*sql.Tx`), lalu ubah `Transfer` agar memanggil fungsi repository `debit(ctx, q DBTX, ...)` dan `credit(ctx, q DBTX, ...)`.
2. Jika kamu punya Postgres (Docker), tulis ulang `Transfer` dengan `SELECT ... FOR UPDATE` yang mengunci kedua akun dalam urutan id, lalu buktikan dua transfer berlawanan arah tidak deadlock.
3. Simpan juga "respons" pertama di `idempotency_keys` (misalnya saldo setelah pembayaran), dan kembalikan respons yang sama untuk panggilan ulang.
