# Interview: Transaction Pattern & Isolation Level

Transaksi adalah topik favorit interview backend karena menyentuh uang, concurrency, dan desain API sekaligus. Junior diharapkan bisa menulis `BeginTx`/`Commit`/`Rollback` yang benar. Mid-level diharapkan tahu lost update dan cara mencegahnya. Senior diharapkan bisa membandingkan isolation level, pessimistic vs optimistic locking, dan menjelaskan retry serta idempotency. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan ACID secara singkat dengan contoh transfer saldo.

<details><summary>Lihat jawaban</summary>

- **Atomicity**: debit dan kredit terjadi bersama atau tidak sama sekali.
- **Consistency**: constraint (saldo tidak negatif, foreign key) tetap terjaga setelah transaksi.
- **Isolation**: transfer lain yang berjalan bersamaan tidak melihat atau merusak keadaan setengah jadi. Seberapa kuat perlindungannya tergantung isolation level.
- **Durability**: setelah commit sukses, data tetap ada walau server crash (WAL di-fsync).

Poin plus: "C" sebagian besar tanggung jawab aplikasi dan constraint, dan "I" tidak otomatis penuh: default kebanyakan database bukan Serializable.

</details>

### Bagaimana pola transaksi yang benar di Go, dan kenapa `defer tx.Rollback()` aman?

<details><summary>Lihat jawaban</summary>

```go
tx, err := db.BeginTx(ctx, nil)
if err != nil {
    return err
}
defer tx.Rollback()
// ... semua query lewat tx ...
return tx.Commit()
```

`Rollback` setelah `Commit` hanya mengembalikan `sql.ErrTxDone`, tidak mengubah apa pun. `defer` menjamin rollback di semua jalur keluar lebih awal: error, `return`, dan panic, sehingga koneksi selalu kembali ke pool. Error `Commit` wajib dikembalikan, karena commit bisa gagal (serialization failure, deferred constraint, koneksi putus).

</details>

### Apa yang terjadi jika di dalam transaksi kamu memakai `db.QueryRowContext` alih-alih `tx.QueryRowContext`?

<details><summary>Lihat jawaban</summary>

Dua masalah:

1. **Semantik**: query berjalan di koneksi lain, di luar transaksi. Ia tidak melihat perubahan transaksi yang belum di-commit, tidak ikut lock, dan tidak ikut rollback.
2. **Deadlock pool**: transaksi memegang satu koneksi, query lewat `db` butuh koneksi kedua. Jika pool penuh oleh transaksi yang sama-sama menunggu koneksi kedua, semuanya macet. Dengan pool kecil atau beban tinggi, aplikasi hang.

Pencegahan: repository menerima interface `DBTX` (dipenuhi `*sql.DB` dan `*sql.Tx`), sehingga di dalam transaksi tidak ada akses ke `db`.

</details>

### Jelaskan perbedaan Read Committed, Repeatable Read, dan Serializable.

<details><summary>Lihat jawaban</summary>

- **Read Committed**: setiap statement melihat data yang sudah di-commit pada saat statement dimulai. Dua SELECT dalam satu transaksi bisa melihat nilai berbeda (non-repeatable read). Default Postgres.
- **Repeatable Read**: satu snapshot untuk seluruh transaksi (Postgres, MySQL untuk SELECT biasa). Mencegah non-repeatable read. Di Postgres juga mencegah phantom dan melempar `40001` jika baris yang sama diubah bersamaan; tetap mengizinkan write skew. Default MySQL.
- **Serializable**: hasil setara dengan menjalankan transaksi satu per satu. Postgres memakai SSI yang membatalkan transaksi berkonflik dengan `40001`. Paling aman, tapi aplikasi wajib siap retry.

</details>

### Apa itu lost update, dan tiga cara mencegahnya?

<details><summary>Lihat jawaban</summary>

Dua transaksi membaca nilai yang sama, menghitung nilai baru di aplikasi, lalu menulis. Tulisan yang terakhir menimpa yang pertama.

Pencegahan:

1. **Update atomik**: `UPDATE ... SET balance = balance - ? WHERE id = ? AND balance >= ?` lalu cek `RowsAffected`. Paling sederhana dan cepat jika logikanya bisa dinyatakan dalam SQL.
2. **Pessimistic**: `SELECT ... FOR UPDATE` di dalam transaksi, transaksi lain menunggu.
3. **Optimistic**: kolom `version`, `UPDATE ... WHERE id = ? AND version = ?`; `RowsAffected = 0` berarti konflik.

(Atau naikkan isolation level ke tingkat yang mendeteksinya, lalu retry.)

</details>

### Apa itu write skew? Beri contoh.

<details><summary>Lihat jawaban</summary>

Dua transaksi membaca kondisi bersama, lalu masing-masing menulis baris **berbeda** berdasarkan kondisi itu, sehingga invariant gabungan dilanggar. Contoh: aturan minimal satu dokter jaga; dua dokter yang sedang jaga sama-sama mengecek "ada 2 yang jaga" lalu masing-masing mengubah status dirinya sendiri menjadi tidak jaga. Karena barisnya berbeda, tidak ada konflik write-write, dan Repeatable Read/snapshot isolation mengizinkannya. Pencegahan: Serializable, kunci baris yang dibaca dengan `FOR UPDATE`, atau materialisasi konflik (baris/constraint yang ditulis kedua transaksi).

</details>

### Kapan memilih pessimistic locking dan kapan optimistic locking?

<details><summary>Lihat jawaban</summary>

- **Pessimistic (`FOR UPDATE`)**: konflik sering (baris panas), transaksi pendek, dan menunggu lebih murah daripada gagal lalu mengulang. Risiko: antrean lock dan deadlock; harus mengunci dalam urutan konsisten.
- **Optimistic (version)**: konflik jarang, atau ada "think time" panjang (user mengedit form beberapa menit; mengunci selama itu mustahil). Konflik dilaporkan sebagai `409 Conflict` atau di-retry. Cocok dengan HTTP `ETag`/`If-Match`.

</details>

### Bagaimana menangani serialization failure dan deadlock di aplikasi Go?

<details><summary>Lihat jawaban</summary>

Kenali errornya (Postgres SQLSTATE `40001` dan `40P01`, lewat `errors.As` ke interface `SQLState() string`; MySQL 1213/1205), lalu **ulangi seluruh transaksi** dari awal dengan transaksi baru, dibatasi jumlah percobaan, dengan backoff + jitter dan menghormati context. Syaratnya, fungsi transaksi harus bebas efek samping eksternal (email, publish event) karena bisa dijalankan berkali-kali. Error lain (unique violation, validasi) tidak di-retry.

</details>

### Apa itu operasi idempotent, dan bagaimana membuat endpoint pembayaran idempotent?

<details><summary>Lihat jawaban</summary>

Operasi yang jika dijalankan berkali-kali efeknya sama dengan sekali. Untuk pembayaran: klien mengirim `Idempotency-Key` unik per niat. Server, **di transaksi yang sama** dengan efeknya, menyimpan key di tabel dengan unique constraint (`INSERT ... ON CONFLICT DO NOTHING`). Jika key sudah ada, jangan jalankan efek lagi; kembalikan hasil sebelumnya. Jika key sama tapi isi request berbeda, tolak. Unique constraint yang menjamin keamanan di bawah concurrency, bukan "SELECT dulu lalu INSERT".

</details>

### Apa yang terjadi pada transaksi ketika context request dibatalkan?

<details><summary>Lihat jawaban</summary>

`database/sql` memantau context yang diberikan ke `BeginTx`. Saat context selesai, transaksi otomatis di-rollback dan koneksinya dikembalikan ke pool. `Commit` sesudahnya mengembalikan `sql.ErrTxDone`. Ini mencegah transaksi yatim memegang lock, tapi juga berarti pekerjaan yang harus selesai walau klien pergi memerlukan context tersendiri (misalnya `context.WithoutCancel` + timeout).

</details>

---

## Tebak Output

### Soal 1

```go
tx, _ := db.BeginTx(ctx, nil)
tx.ExecContext(ctx, "UPDATE accounts SET balance = balance - 30 WHERE id = 1")
tx.ExecContext(ctx, "UPDATE accounts SET balance = balance + 30 WHERE id = 2")
fmt.Println("commit:", tx.Commit())
err := tx.Rollback()
fmt.Println("rollback:", err, errors.Is(err, sql.ErrTxDone))
```

<details><summary>Lihat jawaban</summary>

```
commit: <nil>
rollback: sql: transaction has already been committed or rolled back true
```

Rollback setelah Commit tidak membatalkan apa pun. Itu sebabnya `defer tx.Rollback()` aman.

</details>

### Soal 2

```go
db.SetMaxOpenConns(1)
tx, _ := db.BeginTx(ctx, nil)
tx.Exec("UPDATE accounts SET balance = balance - 10 WHERE id = 1") // saldo awal 100

tctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
defer cancel()
var b int
err := db.QueryRowContext(tctx, "SELECT balance FROM accounts WHERE id = 1").Scan(&b)
fmt.Println(err)
err = tx.QueryRowContext(ctx, "SELECT balance FROM accounts WHERE id = 1").Scan(&b)
fmt.Println(b, err)
```

<details><summary>Lihat jawaban</summary>

```
context deadline exceeded
90 <nil>
```

Query lewat `db` menunggu satu-satunya koneksi, yang sedang dipegang transaksi: deadlock sampai timeout. Query lewat `tx` berjalan di koneksi transaksi dan melihat perubahan sendiri yang belum di-commit.

</details>

### Soal 3

Saldo awal 100. Dua "request" dijalankan dalam urutan ini:

```go
var a, b int
db.QueryRow("SELECT balance FROM accounts WHERE id = 1").Scan(&a)
db.QueryRow("SELECT balance FROM accounts WHERE id = 1").Scan(&b)
db.Exec("UPDATE accounts SET balance = ? WHERE id = 1", a-30)
db.Exec("UPDATE accounts SET balance = ? WHERE id = 1", b-50)
// saldo akhir?
```

<details><summary>Lihat jawaban</summary>

`50`

Lost update. Penarikan 30 hilang karena request kedua menulis nilai yang dihitung dari bacaan lama. Dengan `UPDATE accounts SET balance = balance - ?` hasilnya 20.

</details>

### Soal 4

Saldo awal 100, version 1. Dua request membaca `(balance, version)` lebih dulu, lalu:

```go
res, _ := db.Exec("UPDATE accounts SET balance = ?, version = version + 1 WHERE id = 1 AND version = ?", balA-30, verA)
nA, _ := res.RowsAffected()
res, _ = db.Exec("UPDATE accounts SET balance = ?, version = version + 1 WHERE id = 1 AND version = ?", balB-50, verB)
nB, _ := res.RowsAffected()
fmt.Println(nA, nB) // dan saldo akhir?
```

<details><summary>Lihat jawaban</summary>

`1 0`, saldo akhir `70`.

Update pertama mengubah version menjadi 2. Update kedua mensyaratkan version 1, jadi tidak ada baris yang cocok. Request B tahu datanya basi dan bisa retry atau mengembalikan 409.

</details>

### Soal 5

```go
cctx, cancel := context.WithCancel(ctx)
tx, _ := db.BeginTx(cctx, nil)
tx.Exec("UPDATE accounts SET balance = 0 WHERE id = 1") // saldo awal 100
cancel()
time.Sleep(10 * time.Millisecond)
fmt.Println(tx.Commit())
// saldo akun 1?
```

<details><summary>Lihat jawaban</summary>

```
sql: transaction has already been committed or rolled back
```

Saldo tetap `100`. Pembatalan context membuat `database/sql` me-rollback transaksi secara otomatis, sehingga Commit gagal dengan `ErrTxDone`.

</details>

---

## Live Coding

### Tulis fungsi `Transfer` yang aman dari lost update dan deadlock di Postgres.

<details><summary>Lihat jawaban</summary>

```go
func Transfer(ctx context.Context, db *sql.DB, from, to, amount int64) error {
    if amount <= 0 || from == to {
        return ErrInvalidAmount
    }
    return RunTxWithRetry(ctx, db, 3, func(tx *sql.Tx) error {
        // kunci kedua baris dalam urutan id → tidak ada siklus deadlock
        rows, err := tx.QueryContext(ctx,
            `SELECT id, balance FROM accounts WHERE id IN ($1, $2) ORDER BY id FOR UPDATE`,
            from, to)
        if err != nil {
            return err
        }
        balances := map[int64]int64{}
        for rows.Next() {
            var id, bal int64
            if err := rows.Scan(&id, &bal); err != nil {
                rows.Close()
                return err
            }
            balances[id] = bal
        }
        rows.Close()
        if err := rows.Err(); err != nil {
            return err
        }
        if len(balances) != 2 {
            return ErrNotFound
        }
        if balances[from] < amount {
            return ErrInsufficientFunds
        }
        if _, err := tx.ExecContext(ctx, `UPDATE accounts SET balance = balance - $1 WHERE id = $2`, amount, from); err != nil {
            return err
        }
        _, err = tx.ExecContext(ctx, `UPDATE accounts SET balance = balance + $1 WHERE id = $2`, amount, to)
        return err
    })
}
```

Yang dicari interviewer:

- Validasi di luar transaksi, semua query lewat `tx`.
- Lock dengan urutan konsisten (`ORDER BY id FOR UPDATE`) untuk mencegah deadlock.
- Rows ditutup sebelum `Exec` berikutnya di koneksi yang sama.
- Retry untuk `40001`/`40P01`, error domain (`ErrInsufficientFunds`) tidak di-retry.
- Bonus: menyebut constraint `CHECK (balance >= 0)` sebagai jaring pengaman terakhir, dan tabel ledger (catatan setiap mutasi) untuk audit.

</details>

### Rancang endpoint `PUT /articles/{id}` yang mencegah dua editor saling menimpa.

<details><summary>Lihat jawaban</summary>

```go
// GET mengembalikan ETag: "v{version}"
// PUT wajib membawa If-Match: "v{version}"
func (h *Handler) UpdateArticle(w http.ResponseWriter, r *http.Request) {
    id := r.PathValue("id")
    ver, ok := parseETag(r.Header.Get("If-Match"))
    if !ok {
        http.Error(w, "If-Match wajib", http.StatusPreconditionRequired) // 428
        return
    }
    var in ArticleInput
    if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
        http.Error(w, "body tidak valid", http.StatusBadRequest)
        return
    }
    res, err := h.db.ExecContext(r.Context(),
        `UPDATE articles SET title = $1, body = $2, version = version + 1
         WHERE id = $3 AND version = $4`, in.Title, in.Body, id, ver)
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    if n, _ := res.RowsAffected(); n == 0 {
        // bisa karena versi basi atau artikel tidak ada: bedakan dengan SELECT jika perlu
        http.Error(w, "artikel sudah diubah orang lain", http.StatusPreconditionFailed) // 412
        return
    }
    w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, ver+1))
    w.WriteHeader(http.StatusNoContent)
}
```

Diskusi yang diharapkan:

- Optimistic locking karena ada think time panjang; mengunci baris selama user mengedit tidak mungkin.
- Satu statement atomik, tanpa transaksi eksplisit.
- Status HTTP yang tepat: 428 tanpa `If-Match`, 412 saat versi tidak cocok (atau 409 jika tidak memakai header kondisional).
- UX: klien menampilkan perbedaan dan meminta user menggabungkan perubahan.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Refleks pola yang benar**: `defer tx.Rollback()`, semua query lewat `tx`, error `Commit` dicek. Ini terlihat dalam 30 detik pertama live coding.
- **Kesadaran concurrency**: begitu ada "baca lalu tulis", kandidat yang baik langsung bertanya "bagaimana kalau dua request bersamaan?".
- **Bisa memilih**, bukan hanya menyebut. "Untuk saldo dompet dengan konflik tinggi saya pakai update atomik atau `FOR UPDATE`; untuk edit artikel saya pakai version + ETag."

**Red flag yang harus dihindari:**

- Menganggap "pakai transaksi" otomatis mencegah semua race condition.
- Tidak tahu default isolation level database yang dipakai sehari-hari.
- Melakukan panggilan HTTP eksternal di dalam transaksi.
- Retry tanpa batas, atau retry error yang tidak akan berubah (unique violation).
- Menjaga idempotency dengan "SELECT dulu, kalau belum ada INSERT" tanpa unique constraint.

**Cara menjelaskan dengan meyakinkan:**

1. Gambar timeline dua transaksi berdampingan (T1 di kiri, T2 di kanan) untuk menjelaskan anomali. Interviewer akan langsung melihat kamu paham.
2. Sebutkan SQLSTATE yang relevan (`40001`, `40P01`, `23505`). Detail kecil ini menunjukkan pengalaman nyata.
3. Tutup dengan trade-off: konsistensi lebih kuat = lebih banyak retry atau menunggu; pilih level sesuai risiko bisnis.

**Pertanyaan balik yang bagus:** "Isolation level apa yang kalian pakai di production, dan bagaimana kalian menangani retry serialization failure? Apakah ada library/helper bersama untuk transaksi?" Jawabannya memberi gambaran kematangan tim dalam menangani konsistensi data.
