# Interview: Testing dengan Database Asli

Pertanyaan tentang testing kode database menguji dua hal sekaligus: pemahaman testing di Go (`t.Cleanup`, `t.Parallel`, helper) dan pengalaman nyata dengan database (constraint, transaksi, migrasi). Interviewer sering memulai dengan "bagaimana kamu mengetes repository ini?" dan menilai apakah jawabanmu berhenti di "pakai mock" atau sampai ke isolasi, kecepatan, dan CI. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa mock SQL (misalnya sqlmock) sering dianggap rapuh?

<details><summary>Lihat jawaban</summary>

Mock mencocokkan **teks query** dan mengembalikan hasil yang ditulis sendiri di test. Akibatnya:

- Refactor kecil pada teks SQL (spasi, alias, urutan kolom) mematahkan test walau perilaku sama.
- Bug nyata lolos: typo kolom yang juga ditulis di mock, constraint (`UNIQUE`, `NOT NULL`, FK), tipe dan `NULL`, transaksi, lock.
- Test pada akhirnya hanya membuktikan "kode mengirim string yang saya tulis di test".

Mock masih berguna untuk kasus sempit, misalnya mensimulasikan error koneksi yang sulit dibuat. Tapi untuk memverifikasi SQL, pakai database asli.

</details>

### Bagaimana kamu membagi test untuk service yang memakai repository?

<details><summary>Lihat jawaban</summary>

- **Repository**: test dengan database asli, skema dari migrasi yang sama dengan production. Setiap method, termasuk jalur error (duplikat, not found, FK).
- **Service/logika bisnis**: test dengan fake kecil lewat interface yang didefinisikan di sisi konsumen (hanya method yang dipakai). Cepat dan fokus pada keputusan.
- **Sedikit test end-to-end**: HTTP → service → repository → DB asli untuk alur penting.

Kuncinya: setiap baris SQL pernah dijalankan di database sungguhan, dan logika bisnis tidak perlu menunggu I/O.

</details>

### Kenapa interface sebaiknya didefinisikan di sisi konsumen?

<details><summary>Lihat jawaban</summary>

Karena konsumen tahu persis method apa yang ia butuhkan. Interface kecil (1–3 method) membuat fake mudah ditulis, mengurangi coupling, dan perubahan di repository (method baru) tidak memaksa semua fake berubah. Go memenuhi interface secara implisit, jadi repository tidak perlu tahu interface itu ada. Ini sesuai proverb Go: *"accept interfaces, return structs"*. Interface raksasa di package repository adalah tanda desain yang mengikuti kebiasaan bahasa lain.

</details>

### Bandingkan isolasi test dengan database per test, transaksi per test, dan truncate.

<details><summary>Lihat jawaban</summary>

- **Database per test**: isolasi total, kode berjalan persis seperti production (termasuk commit), aman paralel. Biaya pembuatan DB; di Postgres diatasi dengan `CREATE DATABASE ... TEMPLATE`.
- **Transaksi per test** (rollback di cleanup): sangat cepat. Tidak cocok untuk kode yang membuka/commit transaksi sendiri, tidak bisa mengetes concurrency/isolation, `now()` Postgres konstan dalam transaksi, deferred constraint tidak pernah diperiksa.
- **Truncate**: sederhana, tapi lambat untuk banyak tabel dan tidak aman untuk test paralel di DB yang sama.

Pilihan umum: transaksi per test untuk repository sederhana, database per test untuk alur yang melibatkan transaksi atau concurrency.

</details>

### Apa gunanya `t.Cleanup` dibanding `defer`, dan bagaimana urutannya?

<details><summary>Lihat jawaban</summary>

`defer` hanya berlaku di fungsi tempat ia ditulis, jadi helper yang membuat resource tidak bisa membersihkannya dengan `defer` (resource sudah ditutup saat helper return). `t.Cleanup` mendaftarkan pembersihan ke **test**, dijalankan setelah test dan semua subtest-nya selesai, termasuk saat gagal atau `t.Fatal`. Urutannya LIFO: yang didaftarkan terakhir jalan pertama, sehingga helper bisa disusun (rollback tx sebelum close db, close db sebelum drop database).

</details>

### Bagaimana menjalankan test database secara paralel dengan aman?

<details><summary>Lihat jawaban</summary>

Setiap test paralel butuh datanya sendiri: database terpisah (paling mudah), schema terpisah, atau data yang di-scope dengan ID unik (tenant per test) dan query yang selalu memfilter berdasarkan ID itu. Helper dan factory harus bebas data race (counter `atomic`), jalankan dengan `-race`, dan hindari `t.Setenv` di test paralel. Untuk SQLite, perhatikan bahwa satu file hanya punya satu penulis. `-shuffle=on` membantu menemukan ketergantungan urutan.

</details>

### Bagaimana menyiapkan Postgres untuk test di laptop dan CI?

<details><summary>Lihat jawaban</summary>

Pilihan umum:

1. **testcontainers-go** di `TestMain`: satu container per package, migrasi sekali ke database template, setiap test `CREATE DATABASE t_xxx TEMPLATE app_template`, di-`DROP` di cleanup.
2. **Service container di CI** (GitHub Actions `services:`), dengan DSN dari environment variable.
3. Konfigurasi cepat untuk DB sekali pakai: `fsync=off`, `synchronous_commit=off`.

Test yang butuh Docker diberi build tag `integration` atau dilewati dengan `testing.Short()` di laptop, tapi **selalu** dijalankan di CI. Menyebut bahwa SQLite di test tidak membuktikan perilaku Postgres adalah poin plus.

</details>

### Apa itu factory fixture dan kenapa lebih baik dari fixture statis?

<details><summary>Lihat jawaban</summary>

Factory adalah fungsi pembuat data uji dengan default yang valid dan unik (`MakeUser(t, db, opts...)`), dan test hanya menimpa field yang relevan. Kelebihannya: setiap test menyatakan sendiri data yang ia butuhkan (mudah dibaca), kolom baru `NOT NULL` cukup ditambahkan default-nya di satu tempat, dan tidak ada ketergantungan tersembunyi pada baris tertentu di file fixture raksasa. Default unik (counter) mencegah bentrok `UNIQUE` antar panggilan dan antar test paralel.

</details>

### Bagaimana migrasi dijalankan di test, dan kenapa penting?

<details><summary>Lihat jawaban</summary>

Test memakai **file migrasi yang sama** dengan production (sering di-`go:embed`), sehingga skema test tidak pernah melenceng. Migrasi berversi dicatat di `schema_migrations`, setiap migrasi dan pencatatannya dalam satu transaksi (Postgres/SQLite; MySQL tidak mendukung DDL transaksional). Untuk kecepatan, migrasi dijalankan sekali ke template lalu disalin per test. Test juga bisa memverifikasi bahwa semua migrasi bisa dijalankan dari nol, sebuah regresi yang sering lolos jika test memakai skema tulisan tangan.

</details>

### Apa itu golden file test, dan apa syaratnya agar tidak flaky?

<details><summary>Lihat jawaban</summary>

Output yang diharapkan disimpan di `testdata/*.golden`; test membandingkan output dengan isi file, dan flag `-update` menulis ulang file saat perubahan memang disengaja. Perubahan output terlihat sebagai diff di code review. Syarat: output deterministik (`ORDER BY`, tanpa waktu sekarang/ID acak atau dinormalisasi dulu, iterasi map diurutkan, format NULL eksplisit), dan diff golden selalu direview, karena `-update` bisa "mengesahkan" output yang salah.

</details>

---

## Tebak Output

### Soal 1

```go
func TestCleanupOrder(t *testing.T) {
    t.Cleanup(func() { fmt.Println("cleanup 1: tutup db") })
    t.Cleanup(func() { fmt.Println("cleanup 2: rollback tx") })
    fmt.Println("isi test")
}
```

<details><summary>Lihat jawaban</summary>

```
isi test
cleanup 2: rollback tx
cleanup 1: tutup db
```

`t.Cleanup` berjalan LIFO setelah fungsi test selesai, seperti `defer`.

</details>

### Soal 2

```go
db, _ := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
db.Exec("CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE)")

t.Run("A", func(t *testing.T) {
    tx, _ := db.Begin()
    t.Cleanup(func() { tx.Rollback() })
    tx.Exec("INSERT INTO users(email) VALUES ('andi@contoh.id')")
    var n int
    tx.QueryRow("SELECT count(*) FROM users").Scan(&n)
    fmt.Println("di dalam A:", n)
})
var n int
db.QueryRow("SELECT count(*) FROM users").Scan(&n)
fmt.Println("setelah A:", n)
```

<details><summary>Lihat jawaban</summary>

```
di dalam A: 1
setelah A: 0
```

Cleanup subtest `A` dijalankan saat `t.Run("A")` selesai, sebelum baris berikutnya di test induk. Rollback membuang insert-nya.

</details>

### Soal 3

```go
fake := &fakeStore{users: map[int64]string{}} // Create hanya menyimpan ke map
_, err1 := fake.Create(ctx, "andi@contoh.id")
_, err2 := fake.Create(ctx, "andi@contoh.id")
fmt.Println("fake:", err1, err2)

real := &sqlStore{db: db} // tabel users dengan email UNIQUE
_, err1 = real.Create(ctx, "andi@contoh.id")
_, err2 = real.Create(ctx, "andi@contoh.id")
fmt.Println("real:", err1, err2)
```

<details><summary>Lihat jawaban</summary>

```
fake: <nil> <nil>
real: <nil> constraint failed: UNIQUE constraint failed: users.email (2067)
```

Fake tidak tahu constraint. Kode yang bergantung pada error duplikat tidak pernah teruji jika repository-nya di-fake.

</details>

### Soal 4

```go
a, _ := sql.Open("sqlite", "file:testA?mode=memory&cache=shared")
b, _ := sql.Open("sqlite", "file:testB?mode=memory&cache=shared")
a.Exec("CREATE TABLE t(x)")
c1, _ := a.Conn(ctx)
c2, _ := a.Conn(ctx)
_, e1 := c1.ExecContext(ctx, "INSERT INTO t VALUES (1)")
_, e2 := c2.ExecContext(ctx, "INSERT INTO t VALUES (2)")
fmt.Println("A conn1:", e1, "A conn2:", e2)
c1.Close(); c2.Close()
_, e3 := b.Exec("INSERT INTO t VALUES (3)")
fmt.Println("B:", e3)
```

<details><summary>Lihat jawaban</summary>

```
A conn1: <nil> A conn2: <nil>
B: SQL logic error: no such table: t (1)
```

Dengan `cache=shared`, semua koneksi ke nama yang sama (`testA`) melihat database memori yang sama, berbeda dengan `:memory:` biasa yang per koneksi. Nama berbeda (`testB`) adalah database lain. Ini cara membuat database memori per test: beri nama unik per test. Database memori bernama ini hilang setelah koneksi terakhirnya ditutup.

</details>

---

## Live Coding

### Tulis helper `OpenTestDB(t)` dan satu test repository yang memakainya, termasuk kasus error.

<details><summary>Lihat jawaban</summary>

```go
func OpenTestDB(t testing.TB) *sql.DB {
    t.Helper()
    db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
    if err != nil {
        t.Fatal(err)
    }
    t.Cleanup(func() { db.Close() })
    if _, err := Migrate(context.Background(), db, Migrations); err != nil {
        t.Fatalf("migrate: %v", err)
    }
    return db
}

func TestUserStore_Create(t *testing.T) {
    t.Parallel()
    ctx := t.Context() // Go 1.24+
    store := NewUserStore(OpenTestDB(t))

    u, err := store.Create(ctx, "andi@example.test", "Andi")
    if err != nil {
        t.Fatalf("Create: %v", err)
    }
    got, err := store.ByEmail(ctx, "andi@example.test")
    if err != nil || got != u {
        t.Fatalf("ByEmail = %+v, %v; mau %+v", got, err, u)
    }

    _, err = store.Create(ctx, "andi@example.test", "Andi Lagi")
    if !errors.Is(err, ErrDuplicateEmail) {
        t.Errorf("duplikat: error = %v; mau ErrDuplicateEmail", err)
    }
}
```

Yang dicari interviewer:

- `t.Helper`, `testing.TB`, `t.TempDir`, `t.Cleanup`; migrasi yang sama dengan production.
- `t.Parallel()` aman karena database per test.
- Jalur error (duplikat) dites, bukan hanya happy path.
- Pesan error test yang informatif (dapat vs mau).

</details>

### Service `TransferService` memanggil `accounts.Debit`, `accounts.Credit`, dan `notifier.Send`. Bagaimana kamu mengetesnya?

<details><summary>Lihat jawaban</summary>

```go
// interface di sisi konsumen
type Accounts interface {
    WithTx(ctx context.Context, fn func(AccountsTx) error) error
}
type AccountsTx interface {
    Debit(ctx context.Context, id, amount int64) error
    Credit(ctx context.Context, id, amount int64) error
}
type Notifier interface {
    Send(ctx context.Context, userID int64, msg string) error
}
```

Rencana test:

1. **Unit test service** dengan fake `Accounts` dan fake `Notifier`: saldo kurang → tidak ada `Credit` dan tidak ada notifikasi; `Credit` gagal → error diteruskan dan notifikasi tidak terkirim; sukses → notifikasi terkirim **setelah** commit (bukan di dalam transaksi).
2. **Repository test** `Debit`/`Credit`/`WithTx` dengan database asli: saldo berkurang/bertambah, rollback saat error, saldo tidak bisa negatif (constraint), dan test concurrency (beberapa goroutine transfer bersamaan, total saldo tetap) dengan database per test, bukan transaksi per test.
3. **Satu test integrasi** service + repository asli + fake notifier untuk memastikan sambungannya benar.

Poin diskusi: notifikasi gagal setelah commit tidak boleh membatalkan transfer; solusi production biasanya outbox table yang diproses worker, dan itu juga dites dengan database asli.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Strategi, bukan alat.** "Repository dengan DB asli, logika dengan fake, sedikit E2E" lebih meyakinkan daripada menyebut nama library.
- **Kepedulian pada kecepatan dan keandalan suite.** Database per test dengan template, test paralel, tidak ada test flaky karena urutan.
- **Pengalaman dengan jebakan nyata**: `:memory:` per koneksi, `now()` dalam transaksi, kode yang commit sendiri di transaksi test, golden file yang di-`-update` tanpa review.

**Red flag yang harus dihindari:**

- "Semua dependency saya mock" sebagai jawaban default untuk database.
- Test yang memakai database development bersama, atau bergantung pada data yang dibuat test lain.
- Skema test yang ditulis terpisah dari migrasi.
- Mengabaikan jalur error karena "susah dites".
- Menonaktifkan test integrasi di CI karena lambat.

**Cara menjelaskan dengan meyakinkan:**

1. Gambar piramida: unit (fake) → repository (DB asli) → E2E.
2. Jelaskan isolasi yang kamu pilih beserta trade-off-nya.
3. Tunjukkan helper kecil (`OpenTestDB`, `MakeUser`) dan bagaimana `t.Cleanup` menyusunnya.
4. Tutup dengan CI: "Di CI, Postgres jalan lewat testcontainers, migrasi sekali ke template, test paralel per database."

**Pertanyaan balik yang bagus:** "Berapa lama test suite kalian berjalan di CI, dan apakah test repository memakai database asli? Apa yang paling sering membuat test flaky?" Pertanyaan ini menunjukkan kamu peduli pada produktivitas tim, bukan sekadar cakupan test.
