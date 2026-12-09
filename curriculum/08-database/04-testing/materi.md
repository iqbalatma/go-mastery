# Testing dengan Database Asli

Kode yang berbicara dengan database adalah tempat bug paling mahal bersembunyi: query yang salah kolom, constraint yang tidak diperhitungkan, transaksi yang tidak di-rollback, `NULL` yang tidak diduga. Banyak tim mencoba mengetesnya dengan mock, lalu kaget ketika test hijau tapi production merah. Topik ini membahas cara mengetes kode database dengan **database sungguhan** tanpa membuat test lambat, rapuh, atau saling mengganggu: helper test, migrasi, isolasi per test, fixture, test paralel, dan golden file.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa mock SQL rapuh dan apa yang tidak bisa ditangkapnya.
- **(Dasar)** Menulis helper `OpenTestDB(t)` yang membuat database baru per test dan membersihkannya dengan `t.Cleanup`.
- **(Dasar)** Membuat data uji dengan factory yang punya default unik.
- Menjalankan migrasi skema yang sama di test dan production.
- Memilih strategi isolasi: database per test, transaksi per test yang di-rollback, atau truncate.
- Menjalankan test database secara paralel dengan aman.
- Mendesain repository dengan interface di sisi konsumen, sehingga logika bisnis bisa dites dengan fake dan repository dites dengan database asli.
- Memakai golden file untuk membandingkan hasil yang besar.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Contoh dengan output dijalankan di SQLite (`modernc.org/sqlite`). Contoh Postgres/testcontainers adalah ilustrasi tanpa output.

---

## 🌱 Dasar

### Analogi: simulasi penerbangan vs pesawat sungguhan

Mock database itu seperti pilot yang berlatih dengan **gambar kokpit**: tombolnya ada, tapi tidak ada yang terjadi saat ditekan kecuali yang sudah kamu tuliskan sendiri. Test dengan database asli seperti **simulator penerbangan**: fisikanya nyata (constraint, tipe kolom, transaksi, NULL), tapi jika jatuh, tidak ada yang terluka karena semuanya dibuang setelah latihan.

Tujuan topik ini: membuat "simulator" yang murah, cepat, dan bersih untuk setiap test.

### Kenapa mock SQL rapuh

Mock (misalnya `sqlmock`) bekerja dengan mencocokkan **teks query** dan mengembalikan hasil yang kamu tentukan:

```go
// ilustrasi gaya sqlmock, tanpa output
mock.ExpectExec("INSERT INTO users\\(email\\) VALUES \\(\\?\\)").
    WithArgs("andi@contoh.id").
    WillReturnResult(sqlmock.NewResult(1, 1))
```

Masalahnya:

1. **Mengetes teks, bukan perilaku.** Ubah `INSERT INTO users(email)` menjadi `INSERT INTO users (email)` (tambah spasi) dan test gagal, walaupun query-nya sama. Sebaliknya, typo nama kolom yang juga ditulis di mock akan lolos.
2. **Tidak tahu constraint.** `UNIQUE`, `NOT NULL`, foreign key, `CHECK`: semuanya hanya ada di database sungguhan.
3. **Tidak tahu tipe dan NULL.** Mock mengembalikan apa pun yang kamu tulis, termasuk nilai yang tidak mungkin keluar dari kolom tersebut.
4. **Tidak tahu transaksi dan isolasi.** Lock, rollback, deadlock pool tidak ikut tersimulasi.

Hal yang sama berlaku untuk **fake** buatan sendiri (struct berisi map) jika dipakai menggantikan repository dalam test repository. Contoh: fake store yang terlihat benar, dibandingkan dengan tabel sungguhan yang punya `email UNIQUE`:

```go
fake := &fakeStore{users: map[int64]string{}}
_, err1 := fake.Create(ctx, "andi@contoh.id")
_, err2 := fake.Create(ctx, "andi@contoh.id")
fmt.Println("fake:", err1, err2)

real := &sqlStore{db: db} // CREATE TABLE users(id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE)
_, err1 = real.Create(ctx, "andi@contoh.id")
_, err2 = real.Create(ctx, "andi@contoh.id")
fmt.Println("real:", err1, err2)
```

Output:

```
fake: <nil> <nil>
real: <nil> constraint failed: UNIQUE constraint failed: users.email (2067)
```

Test yang memakai fake akan "membuktikan" bahwa mendaftar dua kali dengan email sama itu sukses. Kode penanganan error duplikat tidak pernah dites.

**Aturan praktis:**

- **Repository (kode yang menulis SQL) dites dengan database asli.** Selalu.
- **Logika bisnis di atas repository** boleh dites dengan fake kecil, karena yang dites adalah keputusannya, bukan SQL-nya.

### Helper: satu database baru per test

Dengan SQLite, membuat database baru hanya butuh membuka file baru. `t.TempDir()` memberi folder yang otomatis dihapus setelah test:

```go
func OpenTestDB(t testing.TB) *sql.DB {
    t.Helper()
    db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
    if err != nil {
        t.Fatal(err)
    }
    t.Cleanup(func() { db.Close() })
    for _, m := range Migrations { // skema yang SAMA dengan production
        if _, err := db.Exec(m); err != nil {
            t.Fatalf("migrasi: %v", err)
        }
    }
    return db
}

func TestUserStore_Create(t *testing.T) {
    db := OpenTestDB(t)
    store := NewUserStore(db)
    // ...
}
```

Hal-hal kecil yang penting:

- **`t.Helper()`** membuat pesan error menunjuk ke baris di test yang memanggil helper, bukan ke dalam helper.
- **`testing.TB`** (bukan `*testing.T`) agar helper juga bisa dipakai di benchmark (`*testing.B`).
- **`t.Cleanup`** dijalankan setelah test (dan semua subtest-nya) selesai, bahkan jika test gagal atau memanggil `t.Fatal`.
- **File, bukan `:memory:`.** Seperti dibahas di topik pool, `:memory:` adalah database per koneksi. Jika pool membuka koneksi kedua, test melihat database kosong. File di `t.TempDir()` menghindari masalah itu, dan tetap cepat.

### Urutan t.Cleanup

`t.Cleanup` berjalan **terbalik** (LIFO), seperti `defer`:

```go
func TestCleanupOrder(t *testing.T) {
    t.Cleanup(func() { fmt.Println("cleanup 1: tutup db") })
    t.Cleanup(func() { fmt.Println("cleanup 2: rollback tx") })
    fmt.Println("isi test")
}
```

Output (`go test -v`):

```
=== RUN   TestCleanupOrder
isi test
cleanup 2: rollback tx
cleanup 1: tutup db
--- PASS: TestCleanupOrder (0.00s)
```

Ini yang membuat helper bisa disusun: `OpenTestDB` mendaftarkan `db.Close` lebih dulu, lalu helper transaksi mendaftarkan `tx.Rollback` setelahnya, sehingga rollback terjadi **sebelum** database ditutup.

### Fixture dengan factory

Test butuh data. Menulis `INSERT` lengkap di setiap test membuat test panjang dan rapuh: tambah satu kolom `NOT NULL`, dan ratusan test harus diubah. Pola **factory** memberi default yang valid, lalu test hanya menimpa yang relevan:

```go
var userSeq atomic.Int64

func MakeUser(t testing.TB, q DBTX, opts ...func(*User)) User {
    t.Helper()
    n := userSeq.Add(1)
    u := User{
        Name:  fmt.Sprintf("User %d", n),
        Email: fmt.Sprintf("user%d@example.test", n), // unik, aman untuk UNIQUE
    }
    for _, o := range opts {
        o(&u)
    }
    res, err := q.ExecContext(context.Background(),
        "INSERT INTO users(email, name) VALUES (?, ?)", u.Email, u.Name)
    if err != nil {
        t.Fatalf("MakeUser: %v", err)
    }
    u.ID, _ = res.LastInsertId()
    return u
}

// di test: hanya yang penting bagi test ini yang terlihat
admin := MakeUser(t, db, func(u *User) { u.Name = "Admin" })
other := MakeUser(t, db)
```

Bandingkan dengan **fixture statis** (file SQL/YAML besar yang dimuat di awal semua test): mudah dimulai, tapi lama-lama setiap test bergantung pada baris tertentu di file itu, dan mengubah satu baris merusak test yang tidak berhubungan. Factory membuat setiap test menyatakan sendiri data apa yang ia butuhkan.

### Isolasi: setiap test mulai dari keadaan bersih

Test yang saling bergantung (test B lolos hanya jika test A dijalankan lebih dulu) adalah sumber test *flaky*. Tiga strategi umum:

| Strategi | Cara | Kelebihan | Kekurangan |
|---|---|---|---|
| **Database per test** | `OpenTestDB(t)` membuat DB baru | Isolasi total, aman paralel | Bisa mahal untuk Postgres (lihat Pendalaman) |
| **Transaksi per test** | `BEGIN` di awal, `ROLLBACK` di `t.Cleanup` | Sangat cepat, satu DB | Kode yang diuji tidak boleh commit/begin sendiri |
| **Truncate** | Kosongkan tabel sebelum/sesudah test | Sederhana | Tidak aman paralel, lambat untuk banyak tabel |

Contoh transaksi per test:

```go
func TestTxPerTest(t *testing.T) {
    db, _ := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
    t.Cleanup(func() { db.Close() })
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
}
```

Output:

```
di dalam A: 1
setelah A: 0
```

Supaya ini bisa dipakai, repository harus menerima interface yang dipenuhi `*sql.DB` **dan** `*sql.Tx` (`DBTX`, dibahas di topik transaksi).

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Mock** | Objek pengganti yang memverifikasi interaksi (query apa, argumen apa) dan mengembalikan respons yang sudah ditentukan. |
| **Fake** | Implementasi sederhana yang berfungsi (mis. map di memori) tapi bukan versi production. |
| **Integration test** | Test yang melibatkan komponen sungguhan, di sini database. |
| **Fixture** | Data yang disiapkan sebelum test berjalan. |
| **Factory** | Fungsi pembuat fixture dengan nilai default yang valid dan bisa ditimpa. |
| **Migrasi** | Perubahan skema yang berurutan dan berversi (`001_create_users.sql`, ...). |
| **Isolasi test** | Setiap test tidak dipengaruhi data atau efek test lain. |
| **Flaky test** | Test yang kadang lolos kadang gagal tanpa perubahan kode. |
| **`t.Cleanup`** | Mendaftarkan fungsi yang dijalankan setelah test selesai (LIFO). |
| **`t.Parallel`** | Menandai test agar berjalan bersamaan dengan test paralel lain. |
| **Golden file** | File berisi output yang diharapkan; test membandingkan output dengan isinya. |
| **Testcontainers** | Library untuk menjalankan container (mis. Postgres) dari dalam test. |

### Cek pemahaman

**1.** Test repository memakai `sqlmock` dan lolos. Setelah deploy, insert gagal karena kolom `created_at` ternyata `NOT NULL` tanpa default. Kenapa test tidak menangkapnya?

<details><summary>Jawaban</summary>

Mock tidak mengenal skema. Ia hanya mencocokkan teks query dan mengembalikan hasil yang ditulis di test. Constraint `NOT NULL` hanya ditegakkan database sungguhan. Test repository dengan database asli yang skemanya dibuat dari migrasi yang sama akan langsung gagal.

</details>

**2.** Kenapa helper test sebaiknya memanggil `t.Helper()` dan menerima `testing.TB`?

<details><summary>Jawaban</summary>

`t.Helper()` membuat lokasi error di output menunjuk ke baris pemanggil (di test), bukan ke dalam helper, sehingga lebih mudah mencari test yang gagal. `testing.TB` adalah interface yang dipenuhi `*testing.T` dan `*testing.B` (dan `*testing.F`), sehingga helper yang sama bisa dipakai di test dan benchmark.

</details>

**3.** Dua test memanggil `MakeUser` tanpa opsi, dan tabel punya `email UNIQUE`. Kenapa default email harus berbeda di setiap panggilan?

<details><summary>Jawaban</summary>

Jika default-nya tetap (misalnya `test@example.com`), panggilan kedua di database yang sama melanggar `UNIQUE`, sehingga test gagal karena fixture, bukan karena kode. Counter (`atomic.Int64` agar aman dari test paralel) membuat setiap user unik secara otomatis.

</details>

**4.** Strategi "transaksi per test" gagal untuk fungsi yang memanggil `db.BeginTx` sendiri. Kenapa?

<details><summary>Jawaban</summary>

Fungsi itu memulai transaksi baru di koneksi lain (lewat `db`), di luar transaksi test. Datanya di-commit sungguhan dan tidak ikut di-rollback, atau tidak melihat data fixture yang dibuat di transaksi test yang belum di-commit. Untuk fungsi seperti itu, pakai database per test, atau desain fungsi agar menerima `DBTX` / unit of work dari luar.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Piramida test untuk kode database

```
                 ┌──────────────────┐
                 │  E2E / API test  │  sedikit: HTTP → handler → DB asli
                 └──────────────────┘
            ┌────────────────────────────┐
            │  Repository test (DB asli) │  setiap query/method repository
            └────────────────────────────┘
     ┌──────────────────────────────────────────┐
     │  Unit test logika bisnis (fake/stub repo) │  banyak, sangat cepat
     └──────────────────────────────────────────┘
```

- **Unit test** untuk keputusan: validasi, perhitungan, pemetaan error. Dependensi ke database diganti fake kecil lewat interface.
- **Repository test** untuk setiap method yang menulis SQL, dengan database asli dan skema dari migrasi. Inilah lapisan yang mock tidak bisa gantikan.
- **E2E** untuk alur penting (signup, checkout) melewati HTTP sampai database.

Kombinasi ini memberi kecepatan (sebagian besar test tanpa I/O) dan kepercayaan (setiap baris SQL pernah dijalankan di database sungguhan).

---

## 2. Interface di sisi konsumen

Kesalahan umum: membuat interface raksasa di package repository, berisi 30 method, lalu semua service bergantung padanya.

```go
// ❌ di package repository
type UserRepository interface {
    Create(...); ByID(...); ByEmail(...); Update(...); Delete(...); List(...); ... // 30 method
}
```

Akibatnya, fake untuk test harus mengimplementasikan 30 method, dan setiap method baru memaksa semua fake diubah.

Idiom Go: **interface didefinisikan oleh yang memakainya**, berisi hanya method yang ia butuhkan. Repository cukup berupa struct konkret.

```go
// package store: tipe konkret, tanpa interface
type UserStore struct{ q DBTX }
func (s *UserStore) Create(ctx context.Context, email, name string) (User, error) { ... }
func (s *UserStore) ByEmail(ctx context.Context, email string) (User, error) { ... }

// package signup: interface kecil milik konsumen
type UserCreator interface {
    Create(ctx context.Context, email, name string) (User, error)
}

func Signup(ctx context.Context, users UserCreator, email, name string) (User, error) {
    email = strings.ToLower(strings.TrimSpace(email))
    // validasi, lalu users.Create, lalu petakan ErrDuplicateEmail → ErrEmailTaken
}
```

Keuntungannya:

- Fake untuk test `Signup` hanya satu method, ditulis dalam lima baris.
- `*UserStore` memenuhi `UserCreator` secara implisit, tanpa deklarasi.
- Test `Signup` dengan fake memverifikasi **logika** (normalisasi, validasi, pemetaan error). Test `UserStore` dengan database asli memverifikasi **SQL**. Satu test integrasi kecil yang memakai keduanya memastikan sambungannya benar.

Tambahkan assertion compile-time di test agar perubahan signature ketahuan:

```go
var _ signup.UserCreator = (*store.UserStore)(nil)
```

### Memetakan error database di repository

Repository adalah tempat yang tepat untuk menerjemahkan error spesifik database menjadi error domain, supaya lapisan di atasnya tidak bergantung pada driver:

```go
res, err := s.q.ExecContext(ctx, "INSERT INTO users(email, name) VALUES (?, ?)", email, name)
if err != nil {
    var ce interface{ Code() int } // modernc sqlite: *sqlite.Error
    if errors.As(err, &ce) && ce.Code() == 2067 { // SQLITE_CONSTRAINT_UNIQUE
        return User{}, fmt.Errorf("%w: %s", ErrDuplicateEmail, email)
    }
    return User{}, err
}
```

Padanannya di Postgres (ilustrasi): `errors.As(err, &pgErr) && pgErr.Code == "23505"` (unique_violation), dan di MySQL error number 1062. **Test pemetaan ini wajib memakai database asli**, karena hanya database asli yang menghasilkan error tersebut.

---

## 3. Migrasi: skema yang sama di test dan production

Skema test yang ditulis terpisah (`CREATE TABLE` di file test) cepat atau lambat berbeda dari production. Jalankan **migrasi yang sama** di test.

Tool populer: `golang-migrate/migrate`, `pressly/goose`, `ariga/atlas`. Semuanya mengikuti ide yang sama:

```
migrations/
  0001_create_users.up.sql
  0002_create_posts.up.sql
  0003_add_posts_user_index.up.sql

schema_migrations
 ┌─────────┐
 │ version │   ← versi yang sudah diterapkan
 ├─────────┤
 │    1    │
 │    2    │
 └─────────┘
 → saat migrate: jalankan 3 saja
```

Inti implementasinya:

```go
func Migrate(ctx context.Context, db *sql.DB, migrations []string) (int, error) {
    db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY)")
    applied := 0
    for i, m := range migrations {
        version := i + 1
        // lewati jika sudah ada di schema_migrations
        // jika belum: BEGIN; jalankan m; INSERT version; COMMIT
    }
    return applied, nil
}
```

Detail penting:

- **Migrasi dan pencatatan versi dalam satu transaksi.** Jika migrasi gagal di tengah, tidak ada yang tercatat dan tidak ada sisa setengah jadi. Ini berlaku di Postgres dan SQLite yang mendukung DDL transaksional. **MySQL tidak**: setiap `CREATE/ALTER` melakukan implicit commit, sehingga migrasi yang gagal di tengah bisa meninggalkan skema setengah jadi. Tool MySQL biasanya menandai versi "dirty" untuk diperbaiki manual.
- **Migrasi tidak pernah diubah setelah di-deploy.** Perbaikan selalu migrasi baru.
- **Concurrent migrate**: beberapa pod yang start bersamaan bisa menjalankan migrasi yang sama. Tool production memakai lock (Postgres advisory lock) atau menjalankan migrasi sebagai langkah deploy terpisah.
- **Embed** file migrasi ke binary dengan `//go:embed migrations/*.sql` supaya test dan production membaca file yang sama.

Mempercepat test: menjalankan puluhan migrasi untuk setiap test bisa lambat. Strategi umum adalah migrasi **sekali** ke database template, lalu setiap test menyalinnya (bagian 5).

---

## 4. Database per test vs transaksi per test, lebih dalam

### Transaksi per test: jebakan yang sering ditemui

Cepat, tapi beberapa perilaku berbeda dari production:

1. **Kode yang memulai transaksi sendiri.** `db.BeginTx` di dalam kode yang diuji berjalan di luar transaksi test. Solusi: kode menerima `DBTX`, atau test fungsi seperti itu dengan database per test.
2. **Kode yang memanggil `Commit`.** Commit di transaksi test mengakhiri isolasi. Beberapa library memakai `SAVEPOINT` untuk "transaksi bersarang" di dalam transaksi test, menambah kompleksitas.
3. **Waktu di dalam transaksi.** Di Postgres, `now()` dan `CURRENT_TIMESTAMP` mengembalikan **waktu awal transaksi**, tetap sama sepanjang transaksi. Test yang membuat dua baris lalu mengecek urutan `created_at` bisa mendapat waktu identik.
4. **Isolasi dan concurrency tidak bisa dites.** Lock dan anomali antar-transaksi tidak muncul jika semuanya di satu transaksi. Test concurrency butuh database per test dan beberapa koneksi.
5. **Deferred constraint** (`DEFERRABLE INITIALLY DEFERRED`) baru diperiksa saat commit, yang tidak pernah terjadi di test.
6. **Pool**: transaksi memegang satu koneksi. Kode yang (salah) memakai `db` di dalam transaksi akan macet di test dengan pool kecil. Ini sebenarnya bagus: bug itu ketahuan lebih awal.

### Database per test

Paling jujur: setiap test punya database sendiri, kode berjalan persis seperti production, termasuk commit. Biaya per database:

| Database | Cara membuat DB baru | Biaya kira-kira |
|---|---|---|
| SQLite | file baru di `t.TempDir()` | sangat murah |
| Postgres | `CREATE DATABASE test_x TEMPLATE app_template` | murah (salin file), puluhan ms |
| Postgres | schema per test (`CREATE SCHEMA` + `search_path`) | murah, perlu hati-hati dengan state sesi |
| MySQL | `CREATE DATABASE` + migrasi | lebih mahal; sering pakai truncate |

---

## 5. Postgres di test: testcontainers (ilustrasi)

SQLite bagus untuk belajar dan untuk aplikasi yang memang memakai SQLite. Untuk aplikasi Postgres, **test repository harus di Postgres**: SQL dialek, tipe (`jsonb`, `timestamptz`, array), isolation level, dan error code berbeda (topik-topik sebelumnya menunjukkan beberapa perbedaannya).

`testcontainers-go` menjalankan container Docker dari dalam test. Pola yang efisien: **satu container per package** lewat `TestMain`, migrasi sekali ke database template, lalu setiap test mendapat database salinan.

```go
// ilustrasi, tanpa output: butuh Docker dan modul testcontainers-go
var adminDSN string

func TestMain(m *testing.M) {
    ctx := context.Background()
    pg, err := postgres.Run(ctx, "postgres:17-alpine",
        postgres.WithDatabase("app_template"),
        postgres.WithUsername("test"), postgres.WithPassword("test"),
        postgres.BasicWaitStrategies(),
    )
    if err != nil {
        log.Fatal(err)
    }
    adminDSN, _ = pg.ConnectionString(ctx, "sslmode=disable")
    runMigrations(adminDSN) // sekali, ke app_template

    code := m.Run()
    _ = pg.Terminate(ctx)
    os.Exit(code)
}

func NewPostgresDB(t testing.TB) *sql.DB {
    t.Helper()
    admin := mustOpen(t, adminDSNFor("postgres")) // koneksi ke DB maintenance
    name := "t_" + strings.ToLower(rand.Text()[:12])
    // template tidak boleh punya koneksi aktif saat disalin
    mustExec(t, admin, "CREATE DATABASE "+name+" TEMPLATE app_template")
    t.Cleanup(func() { admin.Exec("DROP DATABASE " + name + " WITH (FORCE)") })

    db := mustOpen(t, adminDSNFor(name))
    t.Cleanup(func() { db.Close() }) // LIFO: ditutup sebelum DROP DATABASE
    return db
}
```

Catatan praktis:

- **Lewati saat Docker tidak ada**: `if testing.Short() { t.Skip("butuh Docker") }`, atau build tag `//go:build integration` dan jalankan dengan `go test -tags=integration ./...` di CI.
- **Paralel antar package**: `go test ./...` menjalankan beberapa package bersamaan (`-p`), masing-masing dengan `TestMain` dan container sendiri. Batasi jika mesin CI kecil.
- **Kecepatan Postgres untuk test**: opsi `fsync=off`, `synchronous_commit=off`, `full_page_writes=off` aman untuk database yang dibuang, dan mempercepat banyak.
- **Alternatif tanpa Docker**: service container di CI (GitHub Actions `services: postgres`), atau `embedded-postgres`.

---

## 6. Test paralel dengan database terpisah

`t.Parallel()` membuat test berjalan bersamaan. Untuk test database, ini aman **hanya jika** setiap test punya datanya sendiri:

```go
func TestUserStore(t *testing.T) {
    t.Run("create", func(t *testing.T) {
        t.Parallel()
        db := OpenTestDB(t) // DB sendiri
        ...
    })
    t.Run("duplicate", func(t *testing.T) {
        t.Parallel()
        db := OpenTestDB(t) // DB sendiri
        ...
    })
}
```

Sumber konflik yang sering terlupa:

- **Variabel global di helper** (counter fixture tanpa `atomic`, cache, `time.Now` yang di-override). Jalankan dengan `-race`.
- **Data bersama** di satu database: dua test paralel yang menghitung `SELECT count(*) FROM users` saling mengganggu. Jika memakai satu DB bersama, filter berdasarkan data milik test itu sendiri (misalnya tenant ID unik per test).
- **`t.Setenv` dan `t.Chdir`** tidak bisa dipakai bersama `t.Parallel()`.
- **SQLite file yang sama** dari beberapa goroutine: SQLite hanya punya satu penulis, sehingga penulisan bersamaan bisa mendapat `SQLITE_BUSY`. Database per test, atau `SetMaxOpenConns(1)`, atau `busy_timeout` menghindarinya.

`go test -shuffle=on` mengacak urutan test dan membantu menemukan test yang diam-diam bergantung pada urutan.

---

## 7. Golden file

Beberapa hasil terlalu besar untuk ditulis sebagai string di test: laporan, export CSV, isi tabel setelah migrasi data, JSON response besar. **Golden file** menyimpan output yang diharapkan di `testdata/`:

```go
var update = flag.Bool("update", false, "tulis ulang file golden")

func TestDumpNotes(t *testing.T) {
    db := OpenTestDB(t)
    seedNotes(t, db)
    got, err := DumpTable(ctx, db, "notes", "id")
    if err != nil {
        t.Fatal(err)
    }
    golden := filepath.Join("testdata", "notes.golden")
    if *update {
        os.WriteFile(golden, []byte(got), 0o644)
    }
    want, _ := os.ReadFile(golden)
    if got != string(want) {
        t.Errorf("hasil berbeda dari %s:\n%s", golden, got)
    }
}
```

Alur kerja:

1. Pertama kali (atau setelah perubahan yang disengaja): `go test -run TestDumpNotes -update`.
2. **Review diff file golden** di git sebelum commit. Ini langkah yang membuat golden test bernilai: perubahan output terlihat sebagai diff yang bisa dibaca reviewer.
3. Selanjutnya test biasa membandingkan.

Syarat agar golden test tidak flaky: **output harus deterministik**. Selalu `ORDER BY` (urutan baris tanpa `ORDER BY` tidak dijamin), format NULL yang eksplisit, tidak ada waktu sekarang atau ID acak di output (atau normalisasi dulu), dan iterasi map yang diurutkan. `testdata/` diabaikan oleh `go build` dan aman untuk file apa pun.

### Identifier di SQL dinamis

Fungsi seperti `DumpTable(table, orderBy)` harus menyusun SQL dari string, karena **nama tabel dan kolom tidak bisa dikirim sebagai placeholder** (`SELECT * FROM ?` tidak valid). Ini celah SQL injection klasik:

```go
db.Query("SELECT * FROM " + table) // table = "users; DROP TABLE users"
```

Pertahanannya: **whitelist** (cocokkan dengan daftar tabel yang diizinkan, atau regex ketat seperti `^[a-z_][a-z0-9_]*$`), lalu quote dengan aturan database (`"nama"` di Postgres/SQLite, `` `nama` `` di MySQL). Ini berlaku juga untuk `ORDER BY` dari query string API (`?sort=name`), salah satu sumber injection yang paling sering ditemukan di aplikasi web.

---

## 8. Checklist best practice

1. **Repository dites dengan database asli**, dengan skema dari migrasi yang sama dengan production.
2. **Logika bisnis dites dengan fake kecil** lewat interface yang didefinisikan di sisi konsumen.
3. **Helper test** memakai `t.Helper()`, `testing.TB`, `t.TempDir()`, dan `t.Cleanup`.
4. **Satu sumber data per test**: database per test (paling jujur) atau transaksi per test (paling cepat, perhatikan jebakannya).
5. **Factory dengan default unik**, bukan fixture statis raksasa.
6. **Test paralel hanya dengan data terpisah**, dan selalu `-race`.
7. **Test error path dengan database asli**: duplikat, foreign key, NOT NULL, rollback.
8. **Golden file untuk output besar**, dengan output deterministik dan diff yang direview.
9. **Postgres/MySQL di CI** dengan testcontainers atau service container; SQLite tidak membuktikan perilaku database lain.
10. **Pisahkan test lambat** dengan build tag atau `testing.Short()`, tapi pastikan CI selalu menjalankannya.

---

## Ringkasan

- Mock SQL mengetes teks query, bukan perilaku; ia tidak tahu constraint, tipe, NULL, maupun transaksi. Fake yang menggantikan repository punya masalah yang sama.
- Repository dites dengan database asli; logika bisnis dites dengan fake lewat interface kecil di sisi konsumen.
- Helper `OpenTestDB(t)` membuat database baru per test dari migrasi, dibersihkan otomatis dengan `t.Cleanup` (LIFO) dan `t.TempDir`.
- Factory fixture memberi default valid dan unik, test hanya menimpa yang relevan.
- Isolasi: database per test (jujur, aman paralel), transaksi per test (cepat, tidak cocok untuk kode yang commit sendiri), atau truncate.
- Migrasi berversi dijalankan di test dan production; migrasi dan pencatatan versi dalam satu transaksi (kecuali MySQL).
- Postgres di test lewat testcontainers + database template; test paralel hanya dengan data terpisah.
- Golden file untuk output besar yang deterministik; identifier dinamis di SQL wajib di-whitelist.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
