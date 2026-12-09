# Interview: Connection Pool & Tuning

Pertanyaan tentang pool database adalah pembeda klasik antara developer yang "pernah pakai database" dan yang "pernah mengoperasikan aplikasi di production". Junior cukup tahu bahwa `sql.DB` itu pool dan rows harus ditutup. Senior diharapkan bisa membaca `db.Stats()`, menjelaskan kenapa request hang, dan menghitung ukuran pool terhadap `max_connections`. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu `*sql.DB`? Apakah ia sebuah koneksi?

<details><summary>Lihat jawaban</summary>

Bukan. `*sql.DB` adalah **pool** koneksi yang aman dipakai banyak goroutine. Ia membuka koneksi saat dibutuhkan, menyimpan koneksi idle untuk dipakai ulang, membatasi jumlahnya, dan membuat goroutine menunggu jika batas tercapai. Karena itu `*sql.DB` dibuat sekali saat startup dan dibagikan, bukan dibuat per request.

Poin plus: sebutkan bahwa pool ada di `database/sql`, bukan di driver, sehingga perilakunya sama untuk semua driver; dan bahwa pgx punya pool sendiri (`pgxpool`) jika tidak lewat `database/sql`.

</details>

### Kenapa `sql.Open` tidak mengembalikan error saat password salah?

<details><summary>Lihat jawaban</summary>

`sql.Open` hanya memvalidasi nama driver dan menyimpan DSN (lazy). Koneksi pertama baru dibuat saat query pertama atau `Ping`. Praktik yang benar: panggil `db.PingContext(ctx)` dengan timeout saat startup, dan hentikan aplikasi jika gagal, supaya konfigurasi salah ketahuan saat deploy, bukan saat request pertama.

</details>

### Jelaskan keempat pengaturan pool dan default-nya.

<details><summary>Lihat jawaban</summary>

- `SetMaxOpenConns`: batas total koneksi (dipakai + idle). Default 0 = **tanpa batas**, berbahaya di production.
- `SetMaxIdleConns`: berapa koneksi idle disimpan. Default **2**, biasanya terlalu kecil sehingga terjadi churn.
- `SetConnMaxLifetime`: umur maksimum koneksi sejak dibuka. Default 0 = selamanya. Diset di bawah timeout LB/proxy/`wait_timeout`, dan berguna setelah failover.
- `SetConnMaxIdleTime`: lama maksimum menganggur. Default 0. Membuat pool mengempis di luar jam sibuk.

Detail yang menunjukkan pengalaman: `SetMaxOpenConns` ikut menurunkan `maxIdle` jika lebih kecil, dan pembersihan oleh cleaner berjalan paling cepat tiap 1 detik.

</details>

### Semua request tiba-tiba hang setelah aplikasi berjalan beberapa jam, CPU rendah. Apa dugaan pertamamu dan bagaimana membuktikannya?

<details><summary>Lihat jawaban</summary>

Dugaan pertama: **connection leak**. Ada jalur kode yang meminjam koneksi (`rows` tidak ditutup, `Tx` tidak di-commit/rollback, `Conn` tidak dikembalikan), sehingga lama-lama `InUse` mencapai `MaxOpenConns` dan semua request mengantre tanpa batas (karena context tidak punya timeout).

Bukti:

1. `db.Stats()`: `InUse == MaxOpenConnections` dan tidak turun walau traffic turun; `WaitCount` naik.
2. Di sisi DB: `pg_stat_activity` menunjukkan banyak koneksi berstatus `idle in transaction` (Tx bocor) atau `idle` dengan query terakhir yang sama.
3. Goroutine dump (`/debug/pprof/goroutine?debug=2`): banyak goroutine tertahan di `database/sql.(*DB).conn`.

Perbaikan: cari jalur tanpa `defer rows.Close()`/`defer tx.Rollback()`, tambahkan linter `sqlclosecheck`/`rowserrcheck`, dan pastikan semua query memakai context dengan batas waktu.

</details>

### Kenapa `rows.Err()` harus dicek setelah loop?

<details><summary>Lihat jawaban</summary>

`rows.Next()` mengembalikan `false` baik saat data habis maupun saat terjadi error (koneksi putus, context dibatalkan, error eksekusi di baris tertentu). Hanya `rows.Err()` yang membedakannya. Tanpa itu, fungsi bisa mengembalikan hasil setengah jadi dengan error `nil`, dan pemanggil mengambil keputusan dari data yang salah. Ini bug sunyi: tidak ada log, tidak ada panic.

</details>

### Apa itu WaitCount dan WaitDuration, dan bagaimana memakainya?

<details><summary>Lihat jawaban</summary>

`WaitCount` adalah jumlah kali sebuah goroutine harus menunggu karena tidak ada koneksi kosong dan batas sudah tercapai. `WaitDuration` adalah total waktu menunggu. Keduanya **kumulatif** sejak pool dibuat, jadi yang dianalisis adalah selisih per interval: `rata-rata tunggu = ΔWaitDuration / ΔWaitCount`. Diekspor sebagai metrik (Prometheus `rate()`), keduanya langsung menunjukkan apakah latency berasal dari antre pool atau dari query itu sendiri.

</details>

### Kapan kamu butuh `db.Conn`?

<details><summary>Lihat jawaban</summary>

Saat beberapa perintah harus berjalan di **koneksi yang sama** karena ada session state: `SET search_path`/`SET statement_timeout`, temp table, advisory lock (`pg_advisory_lock`, `GET_LOCK`), `LAST_INSERT_ID()` di MySQL, atau `LISTEN`. Lewat `db.*` biasa, setiap perintah boleh mendapat koneksi berbeda.

Hal penting: koneksi dikembalikan ke pool **beserta state-nya**, jadi bersihkan dulu (`RESET`, `DROP`, unlock) di `defer`. Kalau state hanya perlu selama satu unit kerja, transaksi dengan `SET LOCAL` lebih aman. Contoh bug nyata: `SET search_path` per tenant yang bocor ke request tenant lain.

</details>

### Bagaimana prepared statement bekerja dengan pool di `database/sql`?

<details><summary>Lihat jawaban</summary>

`*sql.Stmt` tidak terikat ke satu koneksi. Ia menyimpan daftar koneksi tempat statement sudah di-prepare. Saat dieksekusi, ia meminjam koneksi dari pool; jika koneksi itu belum punya statement-nya, ia di-prepare ulang di sana (lazy). Jadi satu `Stmt` bisa menjadi N prepared statement di server, dan semuanya harus dilepas dengan `stmt.Close()`.

Konteks production: pgx menyimpan cache prepared statement otomatis per koneksi; PgBouncer mode transaction (sebelum 1.21) tidak cocok dengan prepared statement bernama; MySQL punya batas global `max_prepared_stmt_count`.

</details>

### Bagaimana menentukan `MaxOpenConns`?

<details><summary>Lihat jawaban</summary>

Dua batasan:

1. **Atas, dari server:** `jumlah instance maksimum × MaxOpenConns + klien lain + cadangan ≤ max_connections`. Hitung instance saat rolling deploy dan autoscaling maksimum, bukan jumlah normal.
2. **Bawah, dari beban:** Little's Law, `koneksi ≈ throughput × durasi rata-rata query`, ditambah ruang lonjakan.

Lalu ukur: jika `WaitCount` tinggi pada ukuran yang sudah wajar, perbaiki query yang lambat. Menambah koneksi di atas kapasitas CPU database justru menurunkan throughput. Jika jumlah instance terlalu banyak untuk `max_connections`, pakai pooler di depan DB (PgBouncer, RDS Proxy).

</details>

### Kenapa test dengan SQLite `:memory:` kadang gagal "no such table" secara acak?

<details><summary>Lihat jawaban</summary>

Di SQLite, `:memory:` adalah database **per koneksi**. Pool `database/sql` bisa membuka koneksi kedua (misalnya saat dua query berjalan bersamaan, atau koneksi idle ditutup), dan koneksi baru itu melihat database kosong. Solusi: `file::memory:?cache=shared` (dengan nama unik per test), `SetMaxOpenConns(1)`, atau file di `t.TempDir()`.

</details>

---

## Tebak Output

### Soal 1

```go
db, _ := sql.Open("sqlite", path) // path valid
db.SetMaxIdleConns(10)
db.SetMaxOpenConns(3)
var cs []*sql.Conn
for range 3 {
    c, _ := db.Conn(ctx)
    cs = append(cs, c)
}
for _, c := range cs {
    c.Close()
}
fmt.Println(db.Stats().Idle)
db.SetMaxOpenConns(1)
s := db.Stats()
fmt.Println(s.Idle, s.MaxIdleClosed)
```

<details><summary>Lihat jawaban</summary>

```
3
1 2
```

Setelah 3 koneksi dikembalikan, semuanya disimpan sebagai idle (maxIdle 10 dipotong menjadi 3 oleh `SetMaxOpenConns(3)`). `SetMaxOpenConns(1)` menurunkan maxIdle menjadi 1 dan langsung menutup 2 koneksi idle yang berlebih, tercatat di `MaxIdleClosed`.

</details>

### Soal 2

Tabel `users` berisi 3 baris, pool default.

```go
rows, _ := db.QueryContext(ctx, "SELECT name FROM users")
n := 0
for rows.Next() {
    n++
}
fmt.Println(n, db.Stats().InUse)

rows, _ = db.QueryContext(ctx, "SELECT name FROM users")
for rows.Next() {
    break
}
fmt.Println(db.Stats().InUse)
```

<details><summary>Lihat jawaban</summary>

```
3 0
1
```

Loop pertama berjalan sampai `Next()` mengembalikan false, dan `database/sql` menutup rows otomatis, jadi koneksi kembali walau tanpa `Close`. Loop kedua berhenti dengan `break`, rows masih terbuka, koneksi masih dipinjam. Ini sebabnya kebocoran sering lolos test: jalur "baca semua" tidak bocor, jalur "keluar lebih awal" bocor. Tetap tulis `defer rows.Close()`.

</details>

### Soal 3

```go
var name string
err := db.QueryRowContext(ctx, "SELECT name FROM users WHERE id = 42").Scan(&name)
fmt.Println(err, db.Stats().InUse)
```

<details><summary>Lihat jawaban</summary>

```
sql: no rows in result set 0
```

`Row.Scan` selalu menutup rows di dalamnya, termasuk saat `sql.ErrNoRows`. Tidak ada kebocoran.

</details>

### Soal 4

```go
mem, _ := sql.Open("sqlite", ":memory:")
mem.Exec("CREATE TABLE t(x)")
c1, _ := mem.Conn(ctx)
c2, _ := mem.Conn(ctx)
_, err1 := c1.ExecContext(ctx, "INSERT INTO t VALUES (1)")
_, err2 := c2.ExecContext(ctx, "INSERT INTO t VALUES (1)")
fmt.Println(err1)
fmt.Println(err2)
```

<details><summary>Lihat jawaban</summary>

```
<nil>
SQL logic error: no such table: t (1)
```

`CREATE TABLE` berjalan di koneksi pertama, yang lalu dikembalikan sebagai idle. `c1` mendapat koneksi idle itu (ada tabel `t`). `c2` memaksa pool membuka koneksi baru, dan untuk `:memory:` itu berarti database baru yang kosong.

</details>

---

## Live Coding

### Tulis fungsi yang mengambil semua user aktif sebagai `[]User` dengan penanganan error dan koneksi yang benar.

<details><summary>Lihat jawaban</summary>

```go
type User struct {
    ID   int64
    Name string
}

func ActiveUsers(ctx context.Context, db *sql.DB) ([]User, error) {
    ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
    defer cancel()

    rows, err := db.QueryContext(ctx, "SELECT id, name FROM users WHERE active = ?", true)
    if err != nil {
        return nil, fmt.Errorf("query active users: %w", err)
    }
    defer rows.Close()

    users := []User{} // [] bukan null di JSON
    for rows.Next() {
        var u User
        if err := rows.Scan(&u.ID, &u.Name); err != nil {
            return nil, fmt.Errorf("scan user: %w", err)
        }
        users = append(users, u)
    }
    if err := rows.Err(); err != nil {
        return nil, fmt.Errorf("iterate users: %w", err)
    }
    return users, nil
}
```

Yang dicari interviewer:

- Context dengan batas waktu (mencakup waktu antre pool).
- `defer rows.Close()` tepat setelah cek error, error `Scan` dicek, `rows.Err()` dicek.
- Error dibungkus dengan konteks (`%w`), bukan dikembalikan polos.
- Bonus: menyebut `QueryRowContext` untuk satu baris, dan pagination (`LIMIT`) untuk tabel besar.

</details>

### Tulis middleware/health check yang melaporkan kesehatan pool.

<details><summary>Lihat jawaban</summary>

```go
func HealthHandler(db *sql.DB) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        ctx, cancel := context.WithTimeout(r.Context(), time.Second)
        defer cancel()
        s := db.Stats()
        status := http.StatusOK
        if err := db.PingContext(ctx); err != nil {
            status = http.StatusServiceUnavailable
        }
        w.Header().Set("Content-Type", "application/json")
        w.WriteHeader(status)
        json.NewEncoder(w).Encode(map[string]any{
            "open":       s.OpenConnections,
            "in_use":     s.InUse,
            "idle":       s.Idle,
            "max_open":   s.MaxOpenConnections,
            "wait_count": s.WaitCount,
            "wait_ms":    s.WaitDuration.Milliseconds(),
        })
    }
}
```

Diskusi yang diharapkan:

- Ping dengan timeout pendek, karena saat pool penuh Ping ikut mengantre. Health check yang hang lebih buruk daripada yang gagal.
- **Liveness vs readiness**: jangan memasang Ping DB di liveness probe Kubernetes. Saat DB sebentar bermasalah, semua pod akan di-restart bersamaan dan memperparah keadaan. Ping DB cocok untuk readiness.
- Angka kumulatif lebih berguna sebagai metrik (rate) daripada di health check.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kamu tahu pool itu ada dan perilakunya bisa diamati.** Menyebut `db.Stats()`, `InUse`, `WaitCount` secara spontan menunjukkan kamu pernah men-debug masalah nyata.
- **Kaitan sebab-akibat.** "Rows tidak ditutup → koneksi tidak kembali → InUse mentok di MaxOpen → request mengantre → tanpa timeout, hang." Rantai ini lebih meyakinkan daripada daftar fakta.
- **Kesadaran sistem.** Pool di aplikasi hanyalah satu sisi; ada `max_connections`, jumlah pod, LB timeout, dan PgBouncer. Senior memikirkan semuanya bersama.

**Red flag yang harus dihindari:**

- Membuat `sql.Open` per request, atau menyebut `*sql.DB` sebagai "koneksi".
- Menjawab "naikkan MaxOpenConns" untuk setiap masalah latency, tanpa melihat apakah query-nya yang lambat.
- Tidak tahu bahwa default `MaxOpenConns` tanpa batas dan `MaxIdleConns` hanya 2.
- Memakai `context.Background()` di semua query tanpa batas waktu.
- Mengira `conn.Close()` pada `*sql.Conn` menutup koneksi fisik.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari model: "`sql.DB` itu pool: koneksi idle, koneksi dipakai, dan antrean."
2. Jelaskan siapa yang memegang koneksi: rows, Tx, Conn; dan kapan dikembalikan.
3. Tunjukkan observabilitas: "Saya lihat `InUse` dan rata-rata wait dari selisih `WaitDuration/WaitCount`."
4. Tutup dengan angka: "Dengan 6 pod dan `max_connections` 100, saya set 10 per pod, sisakan cadangan untuk migrasi dan admin."

**Pertanyaan balik yang bagus:** "Apakah kalian memakai pooler seperti PgBouncer di depan database, dan dalam mode apa?" Jawabannya menentukan apakah prepared statement dan session state aman dipakai, dan menunjukkan kamu memikirkan arsitektur, bukan hanya kode.
