# Connection Pool & Tuning

Setiap aplikasi web Go yang memakai database punya baris `db, err := sql.Open(...)`. Banyak yang mengira `db` itu "sebuah koneksi". Padahal `*sql.DB` adalah **pool**: pengelola banyak koneksi yang dibuka, dipinjamkan, dikembalikan, dan ditutup secara otomatis. Hampir semua insiden database di production yang berbunyi "request tiba-tiba hang", "too many connections", atau "latency naik padahal query cepat" berasal dari salah paham terhadap pool ini.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa `sql.Open` tidak membuka koneksi, dan memakai `PingContext` untuk memastikan database hidup.
- **(Dasar)** Mengatur empat knob pool (`SetMaxOpenConns`, `SetMaxIdleConns`, `SetConnMaxLifetime`, `SetConnMaxIdleTime`).
- **(Dasar)** Membaca `db.Stats()` dan tahu arti `InUse`, `Idle`, `WaitCount`, `WaitDuration`.
- **(Dasar)** Menulis loop `rows` yang tidak pernah membocorkan koneksi.
- Menggambar perjalanan sebuah query: dari pool, ke koneksi, kembali ke pool.
- Memakai `db.Conn` untuk state per-sesi (temp table, `SET`, advisory lock) dengan aman.
- Memahami hubungan prepared statement dengan pool.
- Menghitung ukuran pool yang masuk akal terhadap `max_connections` database dan jumlah instance aplikasi.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Semua contoh dijalankan dengan SQLite (`modernc.org/sqlite`, driver `"sqlite"`), tapi konsepnya berlaku sama untuk Postgres dan MySQL.

---

## 🌱 Dasar

### Analogi: loket bank dan nomor antrean

Bayangkan sebuah bank dengan beberapa **loket**. Setiap loket adalah satu **koneksi** ke database: membukanya mahal (perlu petugas, meja, komputer), jadi bank tidak membuka loket baru untuk setiap nasabah.

`*sql.DB` adalah **manajer bank**. Saat sebuah goroutine butuh database, manajer:

1. Memberikan loket yang sedang kosong (**idle**), kalau ada.
2. Kalau tidak ada yang kosong dan jumlah loket belum mencapai batas, membuka loket baru.
3. Kalau sudah mencapai batas, menyuruh nasabah **menunggu** di antrean sampai ada loket yang dikembalikan.

Setelah urusan selesai, loket **dikembalikan** ke manajer, bukan ditutup. Nasabah berikutnya bisa langsung memakainya.

```
goroutine A ─┐                 ┌──► [koneksi 1]  dipakai A
goroutine B ─┼──► *sql.DB ─────┼──► [koneksi 2]  dipakai B
goroutine C ─┘    (manajer)    └──► [koneksi 3]  idle, menunggu
     ▲
     └── kalau semua penuh: C menunggu di antrean
```

Dari analogi ini muncul tiga aturan yang akan terus kita pakai:

- **Buat `*sql.DB` sekali** saat aplikasi start, lalu bagikan ke semua handler. Jangan `sql.Open` per request.
- **Setiap koneksi yang dipinjam harus dikembalikan.** Lupa mengembalikan = loket hilang selamanya.
- **Batas loket menentukan berapa banyak query yang bisa berjalan bersamaan.** Sisanya mengantre.

### sql.Open itu malas (lazy)

```go
db, err := sql.Open("sqlite", "/tidak/ada/folder/app.db")
fmt.Println("open err:", err)
fmt.Println("ping err:", db.PingContext(ctx))
```

Output:

```
open err: <nil>
ping err: unable to open database file (14)
```

`sql.Open` hanya memvalidasi nama driver dan menyimpan DSN. **Tidak ada koneksi yang dibuka.** Kesalahan path, password, atau host baru ketahuan saat koneksi pertama benar-benar dibuat. Karena itu, saat startup selalu panggil `PingContext`:

```go
func OpenDB(ctx context.Context, dsn string) (*sql.DB, error) {
    db, err := sql.Open("sqlite", dsn)
    if err != nil {
        return nil, err
    }
    if err := db.PingContext(ctx); err != nil {
        db.Close() // jangan tinggalkan pool setengah jadi
        return nil, fmt.Errorf("ping database: %w", err)
    }
    return db, nil
}
```

Dengan begitu aplikasi **gagal cepat** saat deploy (konfigurasi salah langsung terlihat), bukan saat request pertama datang.

### Melihat isi pool: db.Stats()

```go
db, _ := sql.Open("sqlite", path)
s := db.Stats()
fmt.Println("setelah Open: open =", s.OpenConnections, "idle =", s.Idle)
db.PingContext(ctx)
s = db.Stats()
fmt.Println("setelah Ping: open =", s.OpenConnections, "idle =", s.Idle)
```

Output:

```
setelah Open: open = 0 idle = 0
setelah Ping: open = 1 idle = 1
```

Ping meminjam satu koneksi (membukanya karena belum ada), lalu mengembalikannya. Koneksi itu sekarang **idle**: terbuka, tidak dipakai, siap dipinjam berikutnya.

### Empat knob pool

| Method | Arti | Default |
|---|---|---|
| `SetMaxOpenConns(n)` | Batas total koneksi terbuka (dipakai + idle). | `0` = tanpa batas |
| `SetMaxIdleConns(n)` | Berapa koneksi idle yang boleh disimpan. Sisanya ditutup saat dikembalikan. | `2` |
| `SetConnMaxLifetime(d)` | Umur maksimum sebuah koneksi sejak dibuka. | `0` = selamanya |
| `SetConnMaxIdleTime(d)` | Lama maksimum koneksi boleh menganggur. | `0` = selamanya |

Contoh nyata efek `MaxIdleConns`:

```go
db.SetMaxOpenConns(5)
db.SetMaxIdleConns(1)
var cs []*sql.Conn
for range 4 { // pinjam 4 koneksi bersamaan
    c, _ := db.Conn(ctx)
    cs = append(cs, c)
}
s := db.Stats()
fmt.Println("pegang 4: open =", s.OpenConnections, "inUse =", s.InUse, "idle =", s.Idle)
for _, c := range cs {
    c.Close() // kembalikan ke pool
}
s = db.Stats()
fmt.Println("lepas 4: open =", s.OpenConnections, "idle =", s.Idle, "maxIdleClosed =", s.MaxIdleClosed)
```

Output:

```
pegang 4: open = 4 inUse = 4 idle = 0
lepas 4: open = 1 idle = 1 maxIdleClosed = 3
```

Hanya 1 koneksi boleh disimpan sebagai idle, jadi 3 lainnya **ditutup** saat dikembalikan. Kalau beban datang lagi, 3 koneksi itu harus dibuka ulang (mahal). `MaxIdleClosed` mencatat berapa kali ini terjadi.

> `c.Close()` pada `*sql.Conn` **tidak** menutup koneksi fisik. Ia mengembalikan koneksi ke pool. Pool yang memutuskan apakah koneksi itu disimpan atau ditutup.

### Pool penuh: menunggu

```go
db.SetMaxOpenConns(1)
conn, _ := db.Conn(ctx) // satu-satunya koneksi dipegang
go func() {
    time.Sleep(50 * time.Millisecond)
    conn.Close() // dikembalikan setelah 50ms
}()
var n int
db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n) // harus menunggu
s := db.Stats()
fmt.Println("count:", n, "WaitCount:", s.WaitCount, "WaitDuration>=50ms:", s.WaitDuration >= 50*time.Millisecond)
```

Output:

```
count: 3 WaitCount: 1 WaitDuration>=50ms: true
```

Query-nya sendiri hanya butuh mikrodetik, tapi request ini lambat 50ms karena **menunggu loket**. Inilah kenapa latency bisa naik padahal "query-nya cepat": `WaitCount` dan `WaitDuration` adalah angka pertama yang harus kamu lihat.

### Mengembalikan koneksi: rows.Close dan rows.Err

Saat kamu memanggil `db.QueryContext`, koneksi **dipinjam oleh `rows`** sampai rows ditutup. Inilah bentuk aman yang harus jadi refleks:

```go
rows, err := db.QueryContext(ctx, "SELECT name FROM users")
if err != nil {
    return nil, err
}
defer rows.Close() // (1) koneksi PASTI kembali, apa pun jalurnya

var names []string
for rows.Next() {
    var n string
    if err := rows.Scan(&n); err != nil {
        return nil, err // aman karena ada defer
    }
    names = append(names, n)
}
return names, rows.Err() // (2) error di tengah iterasi
```

Apa yang terjadi kalau `rows.Close()` dilupakan? Dengan pool berukuran 1:

```go
rows, _ := db.QueryContext(ctx, "SELECT name FROM users")
rows.Next() // baca satu baris, lalu "lupa"

tctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
err = db.QueryRowContext(tctx, "SELECT count(*) FROM users").Scan(&n)
cancel()
fmt.Println("query setelah bocor:", err, "InUse:", db.Stats().InUse)
rows.Close()
fmt.Println("setelah Close InUse:", db.Stats().InUse)
```

Output:

```
query setelah bocor: context deadline exceeded InUse: 1
setelah Close InUse: 0
```

Tanpa timeout, query kedua akan **menunggu selamanya**. Di production, ini terlihat sebagai semua request hang setelah beberapa menit, sampai aplikasi di-restart.

Lalu kenapa `rows.Err()`? Karena `rows.Next()` mengembalikan `false` untuk dua alasan berbeda: **data habis** atau **terjadi error**. Contoh: kolom `v` baris kedua berisi nilai yang membuat `abs()` overflow di SQLite.

```go
rows, _ := db.QueryContext(ctx, "SELECT name, abs(v) FROM users ORDER BY id")
var names []string
for rows.Next() {
    var nm string
    var a int64
    rows.Scan(&nm, &a)
    names = append(names, nm)
}
fmt.Println("names:", names, "rows.Err:", rows.Err())
```

Output:

```
names: [andi] rows.Err: SQL logic error: integer overflow (1)
```

Tanpa mengecek `rows.Err()`, fungsi ini akan mengembalikan **satu** nama dengan error `nil`, dan pemanggil mengira tabelnya memang hanya berisi satu user. Di Postgres/MySQL, hal serupa terjadi saat koneksi putus di tengah hasil yang besar atau context dibatalkan.

> `QueryRow(...).Scan(...)` dan `Exec(...)` mengembalikan koneksi secara otomatis. Yang perlu kamu tutup manual adalah `*sql.Rows`, `*sql.Conn`, `*sql.Tx` (lewat Commit/Rollback), dan `*sql.Stmt`.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Koneksi** | Satu sesi jaringan (atau file, untuk SQLite) ke server database. Mahal dibuka. |
| **Pool** | Kumpulan koneksi yang dipakai ulang. `*sql.DB` adalah pool. |
| **Idle** | Koneksi terbuka yang sedang tidak dipakai, menunggu dipinjam. |
| **In use** | Koneksi yang sedang dipinjam oleh query, `rows`, `Tx`, atau `Conn`. |
| **DSN** | *Data Source Name*: string konfigurasi koneksi (host, user, nama DB, opsi). |
| **Lazy** | Ditunda sampai benar-benar dibutuhkan. |
| **Ping** | Permintaan ringan untuk memastikan database bisa dihubungi. |
| **Connection leak** | Koneksi dipinjam tapi tidak pernah dikembalikan. |
| **Session state** | Pengaturan yang melekat ke satu koneksi: `SET`, temp table, variabel sesi, advisory lock. |
| **Prepared statement** | Query yang di-parse/rencanakan sekali di server, lalu dieksekusi berkali-kali dengan argumen berbeda. |
| **max_connections** | Batas koneksi di sisi server database (Postgres default 100, MySQL default 151). |
| **Placeholder** | Penanda argumen di query: `?` di SQLite/MySQL, `$1, $2` di Postgres. |

### Cek pemahaman

**1.** `sql.Open` dengan password yang salah mengembalikan error `nil`. Kenapa, dan bagaimana mendeteksi kesalahan itu saat startup?

<details><summary>Jawaban</summary>

`sql.Open` tidak membuka koneksi, ia hanya menyimpan konfigurasi (lazy). Password baru diperiksa saat koneksi pertama dibuat. Panggil `db.PingContext(ctx)` setelah `sql.Open` dan hentikan startup jika gagal.

</details>

**2.** Pool punya `MaxOpenConns = 10`. Ada 10 request yang masing-masing sedang memegang `rows` tanpa menutupnya. Apa yang terjadi dengan request ke-11?

<details><summary>Jawaban</summary>

Ia menunggu koneksi kosong. Karena tidak ada yang mengembalikan koneksi, ia menunggu sampai context-nya habis (atau selamanya jika context tanpa batas waktu). `WaitCount` naik dan `InUse` tertahan di 10.

</details>

**3.** Kenapa kode ini berbahaya walaupun tidak ada error yang terlihat?

```go
for rows.Next() {
    rows.Scan(&u.ID, &u.Name)
    users = append(users, u)
}
return users, nil
```

<details><summary>Jawaban</summary>

Dua hal: error `Scan` diabaikan, dan `rows.Err()` tidak dicek. Jika iterasi berhenti karena error (koneksi putus, context dibatalkan), fungsi mengembalikan data setengah jadi dengan error `nil`. Selain itu, tanpa `defer rows.Close()`, jalur `return` lebih awal (yang mungkin ditambahkan nanti) akan membocorkan koneksi.

</details>

**4.** `MaxIdleConns` = 2 (default) dan beban rutin memakai 20 koneksi bersamaan. Apa efeknya?

<details><summary>Jawaban</summary>

Setiap kali beban turun sebentar, 18 koneksi ditutup karena hanya 2 yang boleh idle, lalu dibuka lagi saat beban naik. Ini *connection churn*: boros CPU di DB, menambah latency (handshake TCP/TLS/auth), dan terlihat dari `MaxIdleClosed` yang terus naik. Naikkan `MaxIdleConns` mendekati `MaxOpenConns`.

</details>

**5.** Apakah `QueryRowContext(...).Scan(...)` perlu di-Close?

<details><summary>Jawaban</summary>

Tidak. `Scan` pada `*sql.Row` selalu menutup rows di dalamnya dan mengembalikan koneksi, baik berhasil maupun error (termasuk `sql.ErrNoRows`).

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa harus pool?

Membuka koneksi ke Postgres yang berjalan di server lain melibatkan:

1. TCP handshake (1 round trip).
2. TLS handshake (1–2 round trip).
3. Startup message dan autentikasi (SCRAM butuh beberapa round trip).
4. Di sisi server, Postgres melakukan **fork satu proses** per koneksi (sekitar beberapa MB memori).

Di jaringan dengan RTT 1ms, ini mudah memakan 5–20ms, jauh lebih lama dari `SELECT ... WHERE id = $1` yang hanya 0,2ms. Membuka koneksi per request berarti sebagian besar waktu habis untuk "membuka pintu".

Pool menyelesaikan dua masalah sekaligus:

- **Latency**: koneksi dipakai ulang, biaya handshake dibayar sekali.
- **Perlindungan server**: jumlah koneksi dibatasi, jadi lonjakan traffic tidak membuat database kebanjiran ribuan proses.

Go memilih menaruh pool **di dalam `database/sql`**, bukan di driver. Konsekuensinya, semua driver (pgx stdlib, go-sql-driver/mysql, modernc sqlite) mendapat perilaku pool yang sama, dan driver cukup mengimplementasikan satu koneksi (`driver.Conn`).

---

## 2. Anatomi sql.DB

Disederhanakan dari `database/sql/sql.go`:

```go
type DB struct {
    connector driver.Connector // cara membuka koneksi baru

    mu           sync.Mutex
    freeConn     []*driverConn                 // koneksi idle
    connRequests connRequestSet                // goroutine yang menunggu
    numOpen      int                           // dipakai + idle
    maxIdleCount int                           // SetMaxIdleConns
    maxOpen      int                           // SetMaxOpenConns
    maxLifetime  time.Duration                 // SetConnMaxLifetime
    maxIdleTime  time.Duration                 // SetConnMaxIdleTime
    cleanerCh    chan struct{}                 // membangunkan goroutine cleaner

    waitCount, waitDuration ...                // untuk Stats()
    maxIdleClosed, maxIdleTimeClosed, maxLifetimeClosed ...
}
```

Gambaran besarnya:

```
                       ┌──────────────────── *sql.DB ───────────────────────┐
  QueryContext ──────► │  conn(ctx):                                        │
                       │   1. ada freeConn?  ──ya──► ambil yang TERAKHIR    │
                       │   2. numOpen < maxOpen? ──ya──► buka koneksi baru  │
                       │   3. tidak? daftar ke connRequests, tunggu:        │
                       │        select { case c := <-req: ...               │
                       │                 case <-ctx.Done(): return err }    │
                       │                                                    │
  rows.Close ────────► │  putConn(dc):                                      │
                       │   1. ada yang menunggu? ──ya──► serahkan langsung  │
                       │   2. idle < maxIdle?    ──ya──► simpan ke freeConn │
                       │   3. tidak? tutup koneksi (maxIdleClosed++)        │
                       │                                                    │
                       │  connectionCleaner (goroutine, tiap ≥ 1 detik):    │
                       │   tutup koneksi idle yang melewati                 │
                       │   maxIdleTime / maxLifetime                        │
                       └────────────────────────────────────────────────────┘
```

Beberapa detail penting:

- **Antrean menghormati context.** Goroutine yang menunggu koneksi memakai `select` dengan `ctx.Done()`. Inilah kenapa timeout pada context adalah satu-satunya pertahanan dari pool yang macet. Dengan `context.Background()`, menunggu bisa selamanya.
- **Koneksi idle diambil dari belakang (LIFO).** Koneksi yang baru dikembalikan dipakai lagi lebih dulu, sehingga koneksi yang jarang dipakai bisa "menua" dan dibersihkan cleaner.
- **Cleaner minimal tiap 1 detik.** Mengatur `SetConnMaxIdleTime(50 * time.Millisecond)` tidak membuat koneksi ditutup setelah 50ms tepat; ia ditutup pada putaran cleaner berikutnya.
- **Koneksi dicek saat diambil.** Koneksi yang sudah melewati `maxLifetime` dibuang saat akan dipinjam, dan driver bisa menandai koneksi rusak (`driver.ErrBadConn`) sehingga `database/sql` mencoba ulang dengan koneksi lain.

Bukti cleaner bekerja (lanjutan contoh "lepas 4" di bagian Dasar, dengan 1 koneksi idle):

```go
db.SetConnMaxIdleTime(200 * time.Millisecond)
time.Sleep(1500 * time.Millisecond)
s := db.Stats()
fmt.Println("idle time: open =", s.OpenConnections, "idle =", s.Idle, "maxIdleTimeClosed =", s.MaxIdleTimeClosed)
```

Output:

```
idle time: open = 0 idle = 0 maxIdleTimeClosed = 1
```

---

## 3. Perjalanan satu query

Siapa yang memegang koneksi, dan kapan dikembalikan:

| Operasi | Koneksi dipinjam | Dikembalikan saat |
|---|---|---|
| `db.ExecContext` | selama eksekusi | fungsi selesai |
| `db.QueryRowContext(...).Scan` | selama query | `Scan` selesai (berhasil atau error) |
| `db.QueryContext` → `*Rows` | sampai rows selesai | `rows.Close()`, atau `rows.Next()` mengembalikan false |
| `db.BeginTx` → `*Tx` | seluruh transaksi | `Commit()` / `Rollback()` |
| `db.Conn` → `*Conn` | sampai dikembalikan | `conn.Close()` |
| `db.PrepareContext` → `*Stmt` | tidak memegang | (lihat bagian 7) |

Perhatikan baris `*Rows`: ketika `rows.Next()` mengembalikan `false`, `database/sql` **otomatis menutup** rows. Jadi loop yang berjalan sampai habis tidak bocor walaupun lupa `Close`. Kebocoran terjadi di jalur yang **tidak** sampai habis: `return` lebih awal, `break`, panic, atau hanya membaca baris pertama. Karena itu `defer rows.Close()` tetap wajib. Memanggil `Close` dua kali aman.

### Context dan pembatalan

Kalau context dibatalkan **saat** query berjalan, `database/sql` meminta driver membatalkan query (Postgres: kirim cancel request; MySQL: tutup koneksi) dan mengembalikan error `context.Canceled` / `context.DeadlineExceeded`. Saat iterasi `rows`, error itu muncul lewat `rows.Err()`.

Pola untuk query dengan batas waktu sendiri:

```go
func GetName(ctx context.Context, db *sql.DB, id int64) (string, error) {
    ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
    defer cancel()
    var name string
    err := db.QueryRowContext(ctx, "SELECT name FROM users WHERE id = ?", id).Scan(&name)
    if errors.Is(err, sql.ErrNoRows) {
        return "", ErrNotFound
    }
    return name, err
}
```

Batas waktu ini mencakup **waktu menunggu pool** dan waktu query. Saat pool macet, request gagal dalam 200ms dengan error yang jelas, bukan menumpuk goroutine tanpa batas.

---

## 4. Empat knob, dan cara memilih nilainya

### SetMaxOpenConns

Default `0` berarti **tanpa batas**. Saat traffic melonjak, setiap goroutine yang tidak menemukan koneksi idle akan membuka koneksi baru. 2.000 request bersamaan = 2.000 koneksi ke Postgres yang `max_connections`-nya 100. Hasilnya: error `FATAL: sorry, too many clients already` (Postgres) atau `Error 1040: Too many connections` (MySQL), dan **semua** aplikasi lain yang memakai database itu ikut gagal.

**Selalu set `MaxOpenConns`** di production. Lebih baik request mengantre sebentar di aplikasi daripada database tumbang.

### SetMaxIdleConns

Default `2` hampir selalu terlalu kecil untuk server web. Aturan praktis: **sama dengan `MaxOpenConns`**, atau sedikit di bawahnya. Kalau idle terlalu kecil, kamu membayar handshake berulang (`MaxIdleClosed` naik terus).

Interaksi yang sering mengejutkan:

- `SetMaxOpenConns(n)` dengan `n < maxIdle` **ikut menurunkan** `maxIdle` menjadi `n`.
- `SetMaxIdleConns(n)` dengan `n > maxOpen` dipotong menjadi `maxOpen`.
- `SetMaxIdleConns(0)` (atau negatif) berarti **tidak ada koneksi idle**: setiap koneksi ditutup begitu dikembalikan. Berguna di test untuk memaksa setiap operasi memakai koneksi baru.

### SetConnMaxLifetime

Koneksi yang hidup selamanya bermasalah karena:

- **Load balancer / proxy** (AWS NLB, HAProxy, PgBouncer) memutus koneksi TCP yang idle terlalu lama, sering tanpa memberi tahu klien.
- **MySQL `wait_timeout`** (default 8 jam) menutup koneksi idle dari sisi server.
- **Failover**: setelah primary pindah (DNS berubah), koneksi lama masih menunjuk ke node lama.
- **Rebalancing**: koneksi yang dibuka sebelum replica baru ditambahkan tidak pernah pindah ke replica baru.

Pilih nilai **lebih kecil** dari timeout terkecil di jalur jaringan. Nilai umum: 5–30 menit. Kombinasikan dengan sedikit variasi antar instance supaya tidak semua koneksi diperbarui bersamaan (driver tidak melakukannya untukmu; `database/sql` tidak menambahkan jitter).

### SetConnMaxIdleTime

Menutup koneksi yang menganggur terlalu lama, sehingga pool "mengempis" di luar jam sibuk dan tidak memegang koneksi database tanpa guna. Nilai umum: 1–5 menit. Bedanya dengan lifetime: lifetime menghitung sejak koneksi **dibuka**, idle time sejak koneksi terakhir **dikembalikan**.

### Konfigurasi awal yang masuk akal

```go
db.SetMaxOpenConns(25)
db.SetMaxIdleConns(25)
db.SetConnMaxLifetime(15 * time.Minute)
db.SetConnMaxIdleTime(5 * time.Minute)
```

Angka 25 di sini bukan sakti. Bagian 8 membahas cara menghitungnya.

---

## 5. Membaca db.Stats()

```go
type DBStats struct {
    MaxOpenConnections int // batas yang dikonfigurasi

    // Saat ini (gauge)
    OpenConnections int // InUse + Idle
    InUse           int
    Idle            int

    // Kumulatif sejak pool dibuat (counter)
    WaitCount         int64         // berapa kali harus menunggu koneksi
    WaitDuration      time.Duration // total waktu menunggu
    MaxIdleClosed     int64         // ditutup karena MaxIdleConns penuh
    MaxIdleTimeClosed int64         // ditutup oleh SetConnMaxIdleTime
    MaxLifetimeClosed int64         // ditutup oleh SetConnMaxLifetime
}
```

Ada dua jenis angka:

- **Gauge** (`InUse`, `Idle`, `OpenConnections`): keadaan *saat ini*.
- **Counter** (`WaitCount`, `WaitDuration`, `*Closed`): **kumulatif**, hanya naik. Nilai mentahnya hampir tidak berarti. Yang berarti adalah **selisih** antar dua pengamatan.

```go
prev := db.Stats()
time.Sleep(10 * time.Second)
cur := db.Stats()

waits := cur.WaitCount - prev.WaitCount
if waits > 0 {
    avg := (cur.WaitDuration - prev.WaitDuration) / time.Duration(waits)
    log.Printf("10 detik terakhir: %d kali menunggu, rata-rata %v", waits, avg)
}
```

Cara membaca gejala:

| Gejala | Kemungkinan penyebab |
|---|---|
| `InUse == MaxOpenConnections` terus-menerus, `WaitCount` naik cepat | Pool terlalu kecil, **atau** query lambat, **atau** koneksi bocor |
| `InUse` naik perlahan dan tidak pernah turun walau traffic turun | Kebocoran: `rows`/`Tx`/`Conn` tidak dikembalikan |
| `MaxIdleClosed` naik terus | `MaxIdleConns` terlalu kecil, terjadi churn |
| `MaxLifetimeClosed` naik sangat cepat | Lifetime terlalu pendek |
| `WaitCount` naik tapi rata-rata tunggu < 1ms | Normal di bawah lonjakan singkat |

Di production, ekspor angka ini sebagai metrik. Contoh ilustrasi dengan Prometheus (tanpa output):

```go
// ilustrasi: registry Prometheus, dijalankan berkala atau lewat Collector
go func() {
    for range time.Tick(15 * time.Second) {
        s := db.Stats()
        inUseGauge.Set(float64(s.InUse))
        idleGauge.Set(float64(s.Idle))
        waitCountGauge.Set(float64(s.WaitCount))        // biarkan Prometheus menghitung rate()
        waitSecondsGauge.Set(s.WaitDuration.Seconds())
    }
}()
```

Library seperti `github.com/prometheus/client_golang/prometheus/collectors.NewDBStatsCollector` sudah menyediakannya. OpenTelemetry juga punya instrumentasi serupa.

---

## 6. Kebocoran koneksi: pola dan pencegahan

Lima sumber kebocoran yang paling sering ditemui:

**1. Lupa `defer rows.Close()` lalu `return` lebih awal**

```go
rows, err := db.QueryContext(ctx, q)
if err != nil { return err }
for rows.Next() {
    if err := rows.Scan(&x); err != nil {
        return err // BOCOR: rows tidak ditutup
    }
}
```

**2. Hanya membaca baris pertama dengan `Query`**

```go
rows, _ := db.QueryContext(ctx, "SELECT id FROM users WHERE email = ?", email)
if rows.Next() {
    rows.Scan(&id)
}
return id // BOCOR: rows masih terbuka (masih ada "sisa" hasil)
```

Pakai `QueryRowContext` untuk satu baris.

**3. Transaksi yang tidak pernah di-Commit/Rollback**

```go
tx, _ := db.BeginTx(ctx, nil)
if err := doSomething(tx); err != nil {
    return err // BOCOR: tx memegang koneksi
}
tx.Commit()
```

Topik berikutnya membahas pola `defer tx.Rollback()`.

**4. `db.Conn` tanpa `Close`.** Sama seperti rows.

**5. Rows dikembalikan ke pemanggil tanpa kontrak jelas.** Fungsi yang mengembalikan `*sql.Rows` memindahkan tanggung jawab `Close` ke pemanggil, dan pemanggil sering lupa. Lebih aman mengembalikan `[]T` yang sudah dikumpulkan, atau iterator (`iter.Seq2[T, error]`) yang menutup rows sendiri.

Cara mendeteksi kebocoran:

- Metrik `InUse` yang naik tanpa turun.
- Test dengan `SetMaxOpenConns(1)`: operasi kedua akan macet jika operasi pertama bocor. Pakai context dengan timeout supaya test gagal, bukan hang.
- Assertion di test: `db.Stats().InUse == 0` setelah fungsi selesai.
- Linter `sqlclosecheck` dan `rowserrcheck` (keduanya tersedia di golangci-lint) menangkap dua kesalahan paling umum: rows tidak ditutup dan `rows.Err()` tidak dicek. `go vet` sendiri tidak memeriksanya.

---

## 7. Conn pinning: ketika butuh koneksi yang sama

Setiap panggilan `db.ExecContext`/`db.QueryContext` boleh mendapat koneksi **berbeda**. Biasanya ini tidak masalah. Tapi beberapa hal melekat ke **satu koneksi** (session state):

| Database | Contoh session state |
|---|---|
| Postgres | `SET search_path`, `SET statement_timeout`, temp table, `pg_advisory_lock`, `LISTEN` |
| MySQL | `SET @var`, `LAST_INSERT_ID()`, `GET_LOCK()`, temp table |
| SQLite | temp table, `PRAGMA` per koneksi, database `:memory:` |

Contoh paling ekstrem ada di SQLite: `:memory:` adalah database **per koneksi**.

```go
mem, _ := sql.Open("sqlite", ":memory:")
c1, _ := mem.Conn(ctx)
c2, _ := mem.Conn(ctx)
_, err := c1.ExecContext(ctx, "CREATE TABLE t(x)")
fmt.Println("create di c1:", err)
_, err = c2.ExecContext(ctx, "SELECT * FROM t")
fmt.Println("select di c2:", err)
```

Output:

```
create di c1: <nil>
select di c2: SQL logic error: no such table: t (1)
```

Ini sebabnya test yang memakai `:memory:` kadang gagal acak "no such table": pool membuka koneksi kedua, dan koneksi itu melihat database kosong. Solusinya `file::memory:?cache=shared`, `SetMaxOpenConns(1)`, atau file di `t.TempDir()` (dibahas di topik testing).

Untuk menjalankan beberapa perintah di koneksi yang sama, pinjam koneksi secara eksplisit dengan `db.Conn`:

```go
db.SetMaxIdleConns(0) // memaksa setiap operasi db.* memakai koneksi baru

db.ExecContext(ctx, "CREATE TEMP TABLE tmp(x)")
_, err := db.ExecContext(ctx, "INSERT INTO tmp VALUES (1)")
fmt.Println("lewat db:", err)

conn, _ := db.Conn(ctx)
defer conn.Close()
conn.ExecContext(ctx, "CREATE TEMP TABLE tmp2(x)")
_, err = conn.ExecContext(ctx, "INSERT INTO tmp2 VALUES (1)")
fmt.Println("lewat conn:", err)
```

Output:

```
lewat db: SQL logic error: no such table: tmp (1)
lewat conn: <nil>
```

Dengan `MaxIdleConns` normal, versi "lewat db" **sering kebetulan berhasil** karena koneksi idle yang sama dipakai ulang. Itu yang membuat bug session state berbahaya: lolos di laptop, gagal di production saat beban tinggi.

### Bersihkan state sebelum mengembalikan koneksi

`conn.Close()` mengembalikan koneksi ke pool **beserta state-nya**. Kalau kamu menjalankan `SET search_path = tenant_42` lalu mengembalikan koneksi, request berikutnya (tenant lain!) bisa membaca data tenant 42. Ini bug keamanan nyata di aplikasi multi-tenant.

Aturan:

- Kembalikan state seperti semula (`RESET search_path`, `DROP TABLE tmp`, `pg_advisory_unlock`) di `defer`, sebelum `conn.Close()`.
- Lebih baik lagi, pakai state yang otomatis hilang: `SET LOCAL` di Postgres hanya berlaku sampai akhir transaksi.
- Jika pembersihan gagal, buang koneksinya. `conn.Raw` memberi akses ke koneksi driver; mengembalikan `driver.ErrBadConn` dari fungsi `Raw` membuat `database/sql` menutup koneksi tersebut alih-alih mengembalikannya ke pool.

`*sql.Tx` juga mem-pin koneksi: semua query lewat `tx` berjalan di koneksi yang sama. Untuk state yang hanya perlu bertahan selama satu unit kerja, transaksi biasanya lebih tepat daripada `db.Conn`.

---

## 8. Prepared statement dan pool

`db.PrepareContext(ctx, q)` mengembalikan `*sql.Stmt` yang **bukan milik satu koneksi**. Di dalamnya, `database/sql` mencatat di koneksi mana saja statement itu sudah di-prepare:

```
*sql.Stmt "SELECT name FROM users WHERE id = ?"
   css: [ {conn#1, driverStmt A}, {conn#3, driverStmt B} ]

stmt.QueryRow(...) → pinjam koneksi dari pool
   dapat conn#1? pakai driverStmt A
   dapat conn#2? PREPARE ulang di conn#2, simpan, lalu jalankan
```

Konsekuensi:

- Statement di-prepare ulang **secara lazy** di setiap koneksi yang kebetulan dipakai. Dengan pool 50 koneksi, satu `*sql.Stmt` bisa menjadi 50 prepared statement di server.
- Koneksi yang ditutup (lifetime/idle) membuat prepared statement-nya hilang; `database/sql` akan prepare ulang.
- **Statement harus di-Close** (`stmt.Close()`) jika tidak dipakai lagi, kalau tidak, prepared statement menumpuk di server. Di Postgres ada batas memori per sesi; di MySQL ada `max_prepared_stmt_count` (default 16382) yang **global** untuk server.
- Untuk transaksi, pakai `tx.StmtContext(ctx, stmt)` agar statement yang sudah ada dipakai di koneksi transaksi.

Apakah perlu prepare manual? Sering tidak:

- `db.QueryContext(ctx, q, args...)` dengan argumen sudah aman dari SQL injection. Driver bisa memakai *unnamed prepared statement* (Postgres) atau interpolasi di sisi klien (MySQL dengan `interpolateParams=true`).
- **pgx** punya cache prepared statement otomatis per koneksi (`QueryExecModeCacheStatement`), jadi query yang sering dipanggil sudah di-prepare sekali per koneksi tanpa kamu mengelolanya.
- **PgBouncer mode transaction** (sebelum versi 1.21) tidak mendukung prepared statement bernama, karena transaksi berikutnya bisa mendarat di koneksi server lain. Gejalanya error `prepared statement "stmtcache_..." does not exist`. Solusinya: mode `QueryExecModeExec`/`SimpleProtocol` di pgx, atau PgBouncer ≥ 1.21 dengan `max_prepared_statements`.

Kalau kamu memang menyimpan `*sql.Stmt` untuk dipakai ulang (hot path), kelola dalam satu tempat yang jelas pemiliknya, siapkan sekali, dan tutup saat aplikasi berhenti. Soal 5 di Latihan membangun cache seperti ini.

---

## 9. Sizing: berapa MaxOpenConns yang tepat?

### Mulai dari batas server

Total koneksi dari **semua** klien harus muat di `max_connections`:

```
max_connections DB = 100   (Postgres default)
cadangan admin/migrasi/monitoring/superuser_reserved = 10
instance aplikasi = 6 pod (saat rolling deploy bisa 9!)
job/worker lain = 15

MaxOpenConns per pod ≤ (100 - 10 - 15) / 9 ≈ 8
```

Hal yang sering dilupakan:

- **Rolling deploy** menjalankan pod lama dan baru bersamaan. Hitung dengan jumlah pod maksimum, bukan normal.
- **Autoscaling**: HPA yang menambah pod dari 6 ke 20 akan melipatgandakan koneksi. Kalau angka ini tidak muat, butuh **PgBouncer/RDS Proxy** di depan database.
- **Cron job, worker, dan migrasi** juga membuka pool sendiri.

### Lalu dari kebutuhan beban (Little's Law)

Koneksi yang dibutuhkan ≈ **throughput query × rata-rata durasi query**:

```
800 query/detik × 5ms = 4 koneksi sibuk rata-rata
```

Beri ruang untuk lonjakan (×2 sampai ×3): sekitar 10. Kalau `WaitCount` masih tinggi pada angka ini, masalahnya hampir pasti **query yang lambat**, bukan pool yang kecil.

### Lebih banyak koneksi tidak berarti lebih cepat

Database punya CPU dan disk terbatas. 200 koneksi aktif di server 8 core berarti 200 proses berebut 8 core, ditambah lock contention dan context switch. Throughput sering **turun** setelah titik tertentu. Rumus awal yang populer dari tim HikariCP (pool Java) untuk ukuran pool total di sisi DB: `core × 2 + jumlah disk efektif`. Itu titik awal untuk diukur, bukan hukum.

Kesimpulannya: pool yang **kecil dan sibuk** hampir selalu lebih baik daripada pool besar yang membuat database kewalahan. Antrean di sisi aplikasi (dengan timeout) lebih mudah dikendalikan daripada antrean di dalam database.

### Catatan per database

| | Postgres (pgx) | MySQL (go-sql-driver) | SQLite (modernc) |
|---|---|---|---|
| Placeholder | `$1, $2` | `?` | `?` (juga `$1`, `:nama`) |
| Biaya koneksi | proses per koneksi, mahal | thread per koneksi | buka file, murah |
| Batas server | `max_connections` (100) | `max_connections` (151) | tidak ada, tapi **satu penulis** sekaligus |
| Timeout dari server | `idle_session_timeout` (off) | `wait_timeout` (8 jam) | - |

Untuk SQLite, penulisan bersifat serial di level file. Banyak aplikasi SQLite memakai `SetMaxOpenConns(1)` untuk koneksi tulis (menghindari `SQLITE_BUSY`) dan pool terpisah untuk baca dengan mode WAL.

pgx juga punya pool sendiri (`pgxpool`) yang tidak memakai `database/sql`. Konsepnya sama (`MaxConns`, `MinConns`, `MaxConnLifetime`, `MaxConnIdleTime`, `pool.Stat()`), tapi API-nya berbeda.

---

## 10. Checklist best practice

1. **Satu `*sql.DB` per database** untuk seluruh aplikasi, dibuat saat startup, ditutup saat shutdown.
2. **`PingContext` saat startup** dengan timeout, gagal cepat jika konfigurasi salah.
3. **Selalu set `MaxOpenConns`**, dihitung dari `max_connections` dan jumlah instance maksimum.
4. **`MaxIdleConns` ≈ `MaxOpenConns`** untuk server dengan beban stabil.
5. **`ConnMaxLifetime` lebih kecil dari timeout LB/proxy/server**, dan `ConnMaxIdleTime` beberapa menit.
6. **`defer rows.Close()` tepat setelah cek error `Query`**, dan **`return rows.Err()`** di akhir.
7. **Pakai `QueryRowContext` untuk satu baris.**
8. **Semua query memakai context dengan batas waktu**, supaya pool yang macet menghasilkan error, bukan hang.
9. **Session state hanya lewat `db.Conn` atau `Tx`**, dan dibersihkan sebelum dikembalikan.
10. **Ekspor `db.Stats()` sebagai metrik**, alert pada `InUse == MaxOpen` yang bertahan dan rata-rata wait yang naik.
11. **Tutup `*sql.Stmt`** yang dibuat manual, atau serahkan caching ke driver.

---

## Ringkasan

- `*sql.DB` adalah pool, bukan koneksi. `sql.Open` itu lazy, `PingContext` memaksa koneksi pertama.
- Pool meminjamkan koneksi idle (LIFO), membuka yang baru sampai `MaxOpenConns`, lalu membuat goroutine menunggu dengan menghormati context.
- Empat knob: `MaxOpenConns` (wajib diset), `MaxIdleConns` (default 2, terlalu kecil), `ConnMaxLifetime`, dan `ConnMaxIdleTime`. Cleaner berjalan minimal tiap 1 detik.
- `db.Stats()` berisi gauge (`InUse`, `Idle`) dan counter kumulatif (`WaitCount`, `WaitDuration`, `*Closed`). Analisis memakai selisih.
- Koneksi bocor lewat `rows` yang tidak ditutup, `Tx` yang tidak selesai, dan `Conn` yang tidak dikembalikan. `rows.Err()` wajib dicek.
- Session state butuh `db.Conn` atau `Tx`, dan harus dibersihkan sebelum koneksi kembali ke pool.
- `*sql.Stmt` di-prepare ulang per koneksi secara lazy dan harus ditutup. pgx punya cache otomatis, PgBouncer mode transaction perlu perhatian.
- Ukuran pool dibatasi `max_connections` dibagi jumlah instance (termasuk saat deploy), dan sebaiknya kecil. Wait tinggi biasanya berarti query lambat, bukan pool kecil.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
