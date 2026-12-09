# Latihan: Testing dengan Database Asli

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/08-database/04-testing/`.

**Yang berbeda di topik ini:** sebagian fungsi yang kamu tulis adalah **helper test** (menerima `testing.TB`), persis seperti yang biasanya kamu taruh di package `internal/testutil`. Test di `soal_test.go` memakai database SQLite miliknya sendiri (`rawDB`) supaya setiap soal bisa dikerjakan terpisah, kecuali Soal 4 bagian "database asli" yang memakai `UserStore` dari Soal 2.

**Skema:** variabel `Migrations` di `soal.go` berisi tiga migrasi: tabel `users(id, email UNIQUE, name)`, tabel `posts(id, user_id, title)`, dan index `posts_user_id`. Interface `DBTX` (dipenuhi `*sql.DB` dan `*sql.Tx`) juga sudah tersedia.

**File pendukung:** `testdata/notes.golden` adalah golden file untuk Soal 5. Jangan diubah manual.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (helper DB per test, factory). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — OpenTestDB ⭐

**Test:** `TestPemanasan01OpenTestDB`

Helper yang membuat database baru untuk satu test:

- file SQLite di `t.TempDir()`,
- jalankan semua `Migrations` berurutan,
- daftarkan `db.Close` lewat `t.Cleanup`,
- error apa pun → `t.Fatal`.

```go
func TestSesuatu(t *testing.T) {
    db := OpenTestDB(t) // tabel users dan posts siap, ditutup otomatis
}
```

Test memeriksa: tabel dan index ada, database **sudah tertutup** setelah subtest selesai (`Ping` gagal), dan empat subtest `t.Parallel()` masing-masing bisa menyisipkan email yang **sama** tanpa bentrok (bukti database-nya terpisah).

<details><summary>Petunjuk</summary>

`t.Helper()` di baris pertama. `sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))`, lalu `t.Cleanup(func() { db.Close() })`, lalu loop `db.Exec(m)`. Jangan pakai `:memory:` (database per koneksi) atau nama file tetap di luar `TempDir` (dipakai bersama antar test).

</details>

---

## Pemanasan 2 — MakeUser (factory) ⭐

**Test:** `TestPemanasan02MakeUser`

Factory fixture: simpan user dengan default valid dan **unik**, terapkan `opts` sebelum menyimpan, kembalikan user dengan `ID` terisi.

```go
a := MakeUser(t, db)                                      // {ID:1 Email:"user1@example.test" Name:"User 1"}
b := MakeUser(t, db)                                      // email berbeda dari a
c := MakeUser(t, db, func(u *User) { u.Name = "Citra" })  // name ditimpa, tersimpan sebagai "Citra"
```

Angka `n` tidak harus mulai dari 1, yang penting berbeda di setiap panggilan. Test memanggil `MakeUser` dari 20 goroutine sekaligus dan memeriksa semuanya tersimpan (tidak ada bentrok `UNIQUE`). Jalankan dengan `-race`.

<details><summary>Petunjuk</summary>

Counter global `var userSeq atomic.Int64` dan `n := userSeq.Add(1)`. Bangun `User` default, jalankan semua `opts` dengan `&u`, baru INSERT. `res.LastInsertId()` untuk ID.

</details>

---

## Soal 1 — Migrate berversi ⭐⭐

**Test:** `TestSoal01Migrate`

Jalankan migrasi yang belum pernah dijalankan, catat versinya di `schema_migrations(version INTEGER PRIMARY KEY)`.

```go
Migrate(ctx, db, Migrations)       // 3, nil   → schema_migrations: 1,2,3
Migrate(ctx, db, Migrations)       // 0, nil   → tidak ada yang dijalankan ulang
Migrate(ctx, db, append(Migrations, "ALTER TABLE users ADD COLUMN bio TEXT")) // 1, nil
```

Kasus gagal:

```go
broken := []string{
    `CREATE TABLE a(x INTEGER)`,
    `CREATE TABLE b(y INTEGER); CREATE TABLE rusak(`, // b dibuat, lalu syntax error
    `CREATE TABLE c(z INTEGER)`,
}
Migrate(ctx, db, broken) // 1, error → hanya versi 1 tercatat, tabel b dan c TIDAK ada
```

Tabel `b` hanya bisa hilang jika migrasi 2 dijalankan **di dalam transaksi** bersama pencatatan versinya, lalu di-rollback. Setelah `broken[1]` diperbaiki, `Migrate` berikutnya harus mengembalikan `2`.

<details><summary>Petunjuk</summary>

`CREATE TABLE IF NOT EXISTS schema_migrations(...)` dulu. Untuk setiap migrasi: cek `SELECT count(*) FROM schema_migrations WHERE version = ?`; jika belum, buat fungsi kecil `applyMigration` yang `BeginTx`, `defer tx.Rollback()`, `tx.Exec(m)`, `tx.Exec("INSERT INTO schema_migrations ...")`, `tx.Commit()`. Bungkus error dengan nomor versinya.

</details>

---

## Soal 2 — UserStore dan pemetaan error ⭐⭐

**Test:** `TestSoal02UserStore`

Repository di atas `DBTX`:

```go
s := NewUserStore(db)
s.Create(ctx, "andi@example.test", "Andi") // User{ID:1, ...}, nil
s.Create(ctx, "andi@example.test", "Lagi") // error yang membungkus ErrDuplicateEmail
s.ByEmail(ctx, "andi@example.test")        // User{ID:1, ...}, nil
s.ByEmail(ctx, "tidak@ada.test")           // ErrNotFound
```

Yang diuji dengan database asli:

- Pelanggaran `UNIQUE` dikenali dari **kode error SQLite** (`2067`, konstanta `sqliteConstraintUnique` sudah tersedia), bukan dari teks pesan.
- Error lain (test menghapus tabel `users`, lalu memanggil `Create`) **tidak boleh** dipetakan ke `ErrDuplicateEmail`.
- Store yang dibuat dengan `*sql.Tx` benar-benar menulis lewat transaksi itu (setelah rollback, tabel kosong).

<details><summary>Petunjuk</summary>

Error dari modernc sqlite bertipe `*sqlite.Error` dengan method `Code() int`. Tanpa perlu import package-nya: `var ce interface{ Code() int }; errors.As(err, &ce) && ce.Code() == sqliteConstraintUnique`. Semua query lewat `s.q`, jangan menyimpan `*sql.DB` terpisah.

</details>

---

## Soal 3 — TxForTest ⭐⭐

**Test:** `TestSoal03TxForTest`

Helper "transaksi per test": mulai transaksi, daftarkan `Rollback` lewat `t.Cleanup`, kembalikan `*sql.Tx`.

```go
t.Run("menulis", func(t *testing.T) {
    tx := TxForTest(t, db)
    tx.Exec("INSERT INTO users ...") // 3 baris
})
// di sini: users kosong lagi
```

Test memakai pool **satu koneksi**. Jika rollback tidak didaftarkan, transaksi terus memegang koneksi dan query setelah subtest gagal dengan `context deadline exceeded`, gejala yang sama dengan kebocoran transaksi di production.

<details><summary>Petunjuk</summary>

Empat baris: `t.Helper()`, `tx, err := db.BeginTx(context.Background(), nil)`, cek err dengan `t.Fatal`, `t.Cleanup(func() { tx.Rollback() })`. Transaksi ini hidup sepanjang test, jadi jangan beri `BeginTx` context yang umurnya lebih pendek (misalnya context dengan timeout beberapa ratus milidetik): saat context selesai, `database/sql` me-rollback transaksi otomatis di tengah test.

</details>

---

## Soal 4 — Signup dengan interface di sisi konsumen ⭐⭐

**Test:** `TestSoal04Signup`

`Signup` hanya bergantung pada `UserCreator` (satu method). Aturannya:

- email: buang spasi di tepi, huruf kecil semua; name: buang spasi di tepi.
- email tanpa `@` atau name kosong → `ErrInvalidInput`, dan `Create` **tidak dipanggil**.
- `Create` mengembalikan error yang membungkus `ErrDuplicateEmail` → error yang membungkus `ErrEmailTaken`. Error lain diteruskan apa adanya.

```go
Signup(ctx, store, "  Andi@Example.TEST ", "  Andi ") // Create("andi@example.test", "Andi")
Signup(ctx, store, "BUDI@example.test", "Budi 2")     // ErrEmailTaken jika budi@example.test sudah ada
```

Test bagian `fake` memakai fake satu method yang mencatat argumen. Test bagian `database asli` memakai `*UserStore` dari Soal 2. Perhatikan bagaimana kedua jenis test saling melengkapi: fake memverifikasi normalisasi dan validasi, database asli memverifikasi bahwa normalisasi itu benar-benar mencegah duplikat beda huruf.

<details><summary>Petunjuk</summary>

`strings.ToLower(strings.TrimSpace(email))`. Validasi sebelum memanggil `users.Create`. Untuk pemetaan: `if errors.Is(err, ErrDuplicateEmail) { return User{}, fmt.Errorf("%w: %s", ErrEmailTaken, email) }`.

</details>

---

## Soal 5 — DumpTable untuk golden test ⭐⭐⭐

**Test:** `TestSoal05DumpTable`

Hasilkan snapshot teks deterministik dari isi tabel:

```
id	body	score
1	halo dunia	10
2	NULL	-3
3		NULL
```

- Baris pertama: nama kolom, dipisah TAB. Baris berikutnya: nilai dipisah TAB, urut berdasarkan `orderBy`. Setiap baris diakhiri `\n`.
- `NULL` → `NULL`; `int64` → desimal; `string`/`[]byte` → apa adanya (string kosong tetap kosong, perhatikan baris 3).
- `table` dan `orderBy` tidak bisa dikirim sebagai placeholder, jadi **wajib divalidasi**: hanya `a-z`, `0-9`, `_`, tidak diawali angka, tidak kosong. Selain itu → `ErrBadIdentifier`. Test mencoba `"notes; DROP TABLE notes"`, `"Notes"`, `"1notes"`, dan string kosong.
- Tabel yang tidak ada → error dari database (bukan `ErrBadIdentifier`).

Test membandingkan hasil `DumpTable(ctx, db, "notes", "id")` dengan `testdata/notes.golden`. Flag `-update` menulis ulang golden file dari hasil fungsimu:

```
go test ./curriculum/08-database/04-testing/ -run DumpTable -update
```

**Jangan** jalankan `-update` sebelum yakin implementasimu benar, karena golden file akan berisi output yang salah dan test berikutnya ikut "lolos". Itu sebabnya perubahan golden file selalu direview di diff.

<details><summary>Petunjuk</summary>

1. Validasi dengan `regexp.MustCompile("^[a-z_][a-z0-9_]*$")`.
2. `"SELECT * FROM " + table + " ORDER BY " + orderBy` (aman setelah validasi).
3. `rows.Columns()` untuk header. Scan ke `[]any`: siapkan `vals := make([]any, n)` dan `ptrs[i] = &vals[i]`.
4. `switch v := v.(type)` untuk `nil`, `[]byte`, dan default `fmt.Fprint`. Pakai `strings.Builder`.
5. `defer rows.Close()` dan `rows.Err()`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `OpenTestDB` agar migrasi dijalankan **sekali** ke file template, lalu setiap test menyalin file itu ke `t.TempDir()`. Ukur selisih waktunya dengan 100 test.
2. Tulis `TestMain` yang melewati semua test database jika environment variable `SKIP_DB_TESTS=1`, dan pikirkan kenapa pola ini berbahaya jika dipakai di CI.
3. Jika kamu punya Docker, tulis `NewPostgresDB(t)` dengan testcontainers dan `CREATE DATABASE ... TEMPLATE`, lalu jalankan `UserStore` di Postgres. Apa yang harus diubah di pemetaan error duplikat?
