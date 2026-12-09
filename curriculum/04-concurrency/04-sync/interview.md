# Interview: sync: Mutex, RWMutex, Once, Cond, Pool & atomic

Pertanyaan tentang paket `sync` menguji dua hal: apakah kamu bisa menulis kode concurrent yang **benar** (tidak ada race, tidak ada deadlock), dan apakah kamu bisa memilih alat yang **tepat** dengan alasan yang terukur. Kandidat senior diharapkan tahu internal secukupnya (mode starvation, prioritas penulis di RWMutex, victim cache di Pool) dan mengaitkannya ke insiden production. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda data race dan race condition?

<details><summary>Lihat jawaban</summary>

- **Data race**: dua goroutine mengakses lokasi memori yang sama bersamaan, minimal satu menulis, tanpa sinkronisasi. Perilakunya undefined menurut memory model. Bisa dideteksi dengan `-race`.
- **Race condition**: kebenaran program bergantung pada urutan kejadian. Bisa terjadi **tanpa** data race, misalnya check-then-act dengan dua lock terpisah: `if s.Nilai() >= n { s.Kurangi(n) }`. Setiap akses aman, tapi kombinasinya tidak.

Solusi race condition: jadikan operasi gabungan atomik di dalam satu critical section (`Tarik(n) bool`), atau pakai operasi seperti `CompareAndSwap`/`LoadOrStore`.

</details>

### Bagaimana `sync.Mutex` bekerja? Apa itu mode starvation?

<details><summary>Lihat jawaban</summary>

Mutex adalah 8 byte: `state` (bit locked, woken, starving, dan jumlah waiter) dan `sema`.

- **Fast path**: satu CAS `0 → locked`.
- **Slow path**: spin sebentar jika masuk akal (multi-core, ada P lain yang aktif), lalu parkir di semaphore runtime.

**Mode normal**: waiter yang dibangunkan bersaing dengan goroutine baru yang sedang di CPU, dan sering kalah. Throughput tinggi, tapi tidak adil.

**Mode starvation** (Go 1.9+): jika waiter menunggu > 1ms, kepemilikan diserahkan langsung dari `Unlock` ke waiter terdepan, dan pendatang baru langsung antre tanpa spin. Kembali normal saat waiter terakhir mendapat lock atau menunggu < 1ms. Mengutamakan keadilan dan tail latency.

Poin plus: mutex Go tidak reentrant, tidak terikat ke goroutine, dan `Unlock` pada mutex yang tidak terkunci adalah fatal error yang tidak bisa di-recover.

</details>

### Kapan `RWMutex` lebih baik dari `Mutex`, dan kapan justru tidak?

<details><summary>Lihat jawaban</summary>

Menang jika **dominan baca** dan **critical section cukup panjang**, karena pembaca berjalan paralel. Pengukuran 8 core, 100% baca: critical section panjang (menjumlah 1.000 int) RWMutex ~90 ns vs Mutex ~355 ns.

Untuk critical section **pendek**, bedanya kecil (~55 vs ~66 ns), dan keduanya jauh lebih lambat dari kondisi tanpa contention. Setiap `RLock` tetap menulis atomik ke penghitung pembaca bersama, sehingga cache line-nya diperebutkan antar core. RWMutex juga punya overhead lebih besar dan logika lebih rumit.

Jawaban senior: mulai dengan Mutex, ukur dengan benchmark `-cpu`, dan untuk data yang dibaca setiap request tapi jarang berubah, pertimbangkan copy-on-write dengan `atomic.Pointer`, yang membuat pembaca sama sekali tanpa lock.

</details>

### Kenapa RLock rekursif bisa menyebabkan deadlock?

<details><summary>Lihat jawaban</summary>

RWMutex Go memprioritaskan penulis: begitu ada penulis yang menunggu `Lock`, `RLock` baru ikut menunggu (supaya penulis tidak kelaparan). Skenario:

1. Goroutine A memegang `RLock`.
2. Goroutine B memanggil `Lock` dan menunggu A.
3. A (masih memegang RLock) memanggil fungsi lain yang `RLock` lagi, dan harus menunggu B.

A menunggu B, B menunggu A. Deadlock ini hanya muncul saat ada penulis di saat yang tepat, jadi lolos di test dan meledak di production. Dokumentasi `sync.RWMutex` melarang RLock rekursif secara eksplisit.

</details>

### Apa yang terjadi jika fungsi di `sync.Once.Do` panic? Bagaimana dengan `sync.OnceValue`?

<details><summary>Lihat jawaban</summary>

- `Once.Do`: panic diteruskan ke pemanggil pertama, dan Once dianggap **selesai**. Pemanggilan berikutnya tidak menjalankan apa pun, dan nilai yang seharusnya diinisialisasi tetap kosong. Bahaya: service "hidup" tapi tanpa dependensi.
- `OnceFunc`/`OnceValue`/`OnceValues` (Go 1.21): fungsinya tetap hanya dijalankan sekali, tapi **setiap** pemanggilan berikutnya panic dengan nilai yang sama. Kegagalannya tidak tersembunyi.

Keduanya tidak punya retry. Untuk inisialisasi yang bisa gagal sementara (koneksi saat startup), pakai mekanisme eksplisit: mutex + flag, atau cache yang tidak menyimpan error.

</details>

### Kenapa `sync.Cond` jarang dipakai di Go?

<details><summary>Lihat jawaban</summary>

- `Wait` tidak bisa digabung dengan `select`, jadi tidak bisa dibatalkan dengan `context` atau diberi timeout tanpa mekanisme tambahan.
- Mudah salah pakai: `Wait` harus di dalam `for` (bukan `if`), kondisi harus diperiksa sambil memegang `L`, dan pemilihan `Signal` vs `Broadcast` sering keliru.
- Sebagian besar kasusnya lebih jelas dengan channel: antrian berbatas = buffered channel, broadcast sekali = `close`.

Masih berguna untuk kondisi kompleks atas banyak field state dengan banyak penunggu. Ada proposal yang pernah mengusulkan untuk men-deprecate Cond. Pemakaiannya di standard library pun sedikit.

</details>

### Bagaimana `sync.Pool` bekerja dan apa jebakannya?

<details><summary>Lihat jawaban</summary>

Pool menyimpan objek sementara untuk dipakai ulang, mengurangi alokasi dan beban GC. Di dalamnya ada cache **per-P** (hampir tanpa lock) dan, sejak Go 1.13, **victim cache**: saat GC, isi pool dipindah ke victim dan baru dibuang pada GC berikutnya. Jadi objek *bisa* bertahan satu siklus GC, tapi tidak dijamin.

Jebakan:

- Pool **bukan cache**. Isinya bisa hilang kapan saja.
- **Lupa Reset**: data request sebelumnya bocor ke request berikutnya. Ini bisa menjadi masalah keamanan.
- **Ukuran bervariasi**: satu buffer 50 MB yang dikembalikan ke pool menahan memori itu. `fmt` membuang buffer > 64 KB karena masalah ini (golang/go#23199).
- Bukan untuk resource yang perlu `Close` (koneksi, file).
- Simpan pointer, bukan nilai, supaya konversi ke `any` tidak mengalokasi.

</details>

### Kapan memakai `sync.Map`?

<details><summary>Lihat jawaban</summary>

Menurut dokumentasinya: (1) key ditulis sekali lalu dibaca berkali-kali (cache append-only), atau (2) banyak goroutine mengakses set key yang saling lepas. Di luar itu, `map` + `Mutex` biasanya sama cepat atau lebih cepat, type-safe, punya `len`, dan bisa menjaga invariant lintas key.

Sejak Go 1.24 implementasinya berbasis concurrent hash-trie, sehingga lebih baik untuk beban campuran, tapi API-nya tetap `any`, tanpa `Len`, dan `Range` bukan snapshot.

</details>

### Kenapa memakai `atomic.Int64` dan bukan `atomic.AddInt64(&x, 1)`?

<details><summary>Lihat jawaban</summary>

- Tipe atomic memaksa **semua** akses lewat method atomik. Dengan `int64` biasa, satu `x++` di tempat lain sudah menjadi data race.
- `atomic.Int64` dijamin 8-byte aligned, termasuk di platform 32-bit (386, ARM). Dengan `int64` biasa di dalam struct, alignment-nya bisa salah dan operasi atomik panic.
- `go vet` (copylocks) mencegah penyalinan tipe-tipe ini.
- `atomic.Pointer[T]` type-safe, berbeda dengan `atomic.Value` yang menyimpan `any` dan panic jika tipe konkret yang di-`Store` berbeda.

</details>

### Jelaskan pola compare-and-swap loop. Kapan dipakai?

<details><summary>Lihat jawaban</summary>

Untuk update atomik yang tidak tersedia sebagai satu instruksi (maksimum, minimum, transformasi pointer):

```go
for {
    lama := x.Load()
    baru := f(lama)
    if x.CompareAndSwap(lama, baru) {
        break
    }
}
```

Jika goroutine lain mengubah nilai di antara `Load` dan `CAS`, CAS gagal dan loop mencoba lagi dengan nilai terbaru. Syaratnya: `f` murni (tanpa efek samping), karena bisa dipanggil berkali-kali. Di bawah contention sangat tinggi, retry bisa mahal. Pada titik itu mutex bisa lebih baik.

Contoh nyata: maksimum latensi di metrik, dan update config copy-on-write dengan `atomic.Pointer[Config]`.

</details>

### Apa itu copylocks, dan di mana penyalinan lock biasanya terjadi tanpa disadari?

<details><summary>Lihat jawaban</summary>

Analyzer `go vet` yang melaporkan penyalinan nilai yang berisi `sync.Mutex`, `WaitGroup`, `Once`, tipe atomic, atau tipe apa pun yang punya method `Lock`/`Unlock` (trik `noCopy`). Salinan lock adalah lock terpisah, sehingga perlindungannya hilang diam-diam.

Tempat yang sering tidak disadari: **receiver value** (`func (c Cache) Get`), `for _, v := range sliceOfStructs`, constructor yang mengembalikan struct by value, assignment `b := a`, dan mengoper struct ke fungsi.

Penting: `go test` **tidak** menjalankan copylocks secara otomatis (hanya subset kecil analyzer vet). Jalankan `go vet ./...` di CI.

</details>

### Apa yang baru di `sync.WaitGroup` di Go 1.25?

<details><summary>Lihat jawaban</summary>

`wg.Go(f)`: menggabungkan `Add(1)`, `go`, dan `defer Done()`. Ini menghilangkan dua bug klasik: `Add` di dalam goroutine (balapan dengan `Wait`) dan lupa `Done` di salah satu jalur return.

Go 1.25 juga menambahkan analyzer vet `waitgroup` yang melaporkan `WaitGroup.Add called from inside new goroutine`.

</details>

---

## Tebak Output

### Soal 1

```go
counter := 0
var wg sync.WaitGroup
for range 1000 {
    wg.Go(func() { counter++ })
}
wg.Wait()
fmt.Println(counter)
```

<details><summary>Lihat jawaban</summary>

Tidak pasti, biasanya **kurang dari 1000** (tiga kali dijalankan di Go 1.26: 970, 971, 965). `counter++` adalah baca-tambah-tulis yang tidak atomik, sehingga penambahan hilang. Dengan `-race`, program melaporkan `WARNING: DATA RACE`. Perbaikan: `atomic.Int64` atau mutex.

</details>

### Soal 2

```go
type Cache struct {
    mu sync.Mutex
    m  map[string]int
}

func (c *Cache) Get(k string) int {
    c.mu.Lock()
    defer c.mu.Unlock()
    return c.m[k]
}

func (c *Cache) GetOrDefault(k string, def int) int {
    c.mu.Lock()
    defer c.mu.Unlock()
    if v := c.Get(k); v != 0 {
        return v
    }
    return def
}

func main() {
    c := &Cache{m: map[string]int{}}
    fmt.Println(c.GetOrDefault("x", 7))
}
```

<details><summary>Lihat jawaban</summary>

```
fatal error: all goroutines are asleep - deadlock!
```

Mutex Go tidak reentrant. `GetOrDefault` memegang lock, lalu `Get` mencoba mengunci lagi dan menunggu dirinya sendiri. Perbaikan: buat versi internal `getLocked(k)` yang mengasumsikan lock sudah dipegang, dan panggil itu dari kedua method publik.

</details>

### Soal 3

```go
func main() {
    var mu sync.Mutex
    defer func() { fmt.Println("recover:", recover()) }()
    mu.Unlock()
}
```

<details><summary>Lihat jawaban</summary>

```
fatal error: sync: unlock of unlocked mutex
```

`recover:` tidak pernah tercetak. Ini **fatal error**, bukan panic, sehingga tidak bisa di-recover dan seluruh proses mati. Penyebab umum di production: `Unlock` di jalur error yang tidak pernah `Lock`, atau `Unlock` manual ditambah `defer Unlock`.

</details>

### Soal 4

```go
dibuat := 0
p := sync.Pool{New: func() any { dibuat++; return new([64]byte) }}
x := p.Get()
p.Put(x)
runtime.GC()
fmt.Println(p.Get() == x, dibuat)
p.Put(x)
runtime.GC()
runtime.GC()
fmt.Println(p.Get() == x, dibuat)
```

<details><summary>Lihat jawaban</summary>

Jawaban yang dicari: **tidak bisa dipastikan**. Hasil yang paling sering di Go 1.26:

```
true 1
false 2
```

Setelah satu GC, objek *bisa* masih ada di **victim cache**, jadi `Get` mengembalikannya. Setelah dua GC, victim juga dibuang, jadi `Get` memanggil `New`. Tapi saat dijalankan berulang, baris pertama juga sering `false 1` (lalu `false 2`): cache pool bersifat per-P, dan jika goroutine pindah P setelah `runtime.GC()`, slot privat tempat `x` disimpan tidak terlihat. Dengan `-race`, pool bahkan sengaja membuang objek secara acak.

Inti jawabannya: pool bukan cache, jangan pernah mengandalkan objek tetap ada di sana. Kandidat yang menjawab "pasti `true 1`" belum memahami victim cache dan cache per-P.

</details>

### Soal 5

```go
var v atomic.Value
v.Store("teks")
v.Store(42)
```

<details><summary>Lihat jawaban</summary>

```
panic: sync/atomic: store of inconsistently typed value into Value
```

Semua `Store` pada satu `atomic.Value` harus bertipe konkret sama. `atomic.Pointer[T]` mencegah kesalahan ini sejak compile time.

</details>

---

## Live Coding

### Implementasikan cache dengan TTL yang aman untuk concurrency, termasuk pembersihan entry kedaluwarsa.

<details><summary>Lihat jawaban</summary>

```go
type entry[V any] struct {
    v       V
    expires time.Time
}

type TTLCache[K comparable, V any] struct {
    mu  sync.Mutex
    m   map[K]entry[V]
    ttl time.Duration
}

func NewTTLCache[K comparable, V any](ctx context.Context, ttl time.Duration) *TTLCache[K, V] {
    c := &TTLCache[K, V]{m: make(map[K]entry[V]), ttl: ttl}
    go c.janitor(ctx)
    return c
}

func (c *TTLCache[K, V]) Get(k K) (V, bool) {
    c.mu.Lock()
    defer c.mu.Unlock()
    e, ok := c.m[k]
    if !ok || time.Now().After(e.expires) {
        var zero V
        return zero, false
    }
    return e.v, true
}

func (c *TTLCache[K, V]) Set(k K, v V) {
    c.mu.Lock()
    defer c.mu.Unlock()
    c.m[k] = entry[V]{v, time.Now().Add(c.ttl)}
}

func (c *TTLCache[K, V]) janitor(ctx context.Context) {
    t := time.NewTicker(c.ttl)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return // goroutine janitor punya jalan keluar
        case now := <-t.C:
            c.mu.Lock()
            maps.DeleteFunc(c.m, func(_ K, e entry[V]) bool { return now.After(e.expires) })
            c.mu.Unlock()
        }
    }
}
```

Yang dicari interviewer:

- Mutex melindungi map, receiver pointer, `defer Unlock`.
- `Get` memeriksa kedaluwarsa sendiri, karena janitor hanya membersihkan memori, bukan menjamin kebenaran.
- Goroutine janitor punya **jalan keluar** (`ctx`). Cache tanpa cara berhenti adalah goroutine leak di test.
- Diskusi lanjutan: Mutex vs RWMutex (Get juga mungkin menghapus, jadi tidak murni baca), sharding untuk contention, batas ukuran (LRU), dan `singleflight` untuk cache miss stampede.

</details>

### Implementasikan rate counter per detik untuk metrik, dengan `Inc()` yang sangat sering dipanggil dari banyak goroutine.

<details><summary>Lihat jawaban</summary>

```go
type RateCounter struct {
    n atomic.Int64
}

func (r *RateCounter) Inc() { r.n.Add(1) }

// Run dijalankan di satu goroutine: setiap detik ambil nilai dan reset secara atomik.
func (r *RateCounter) Run(ctx context.Context, lapor func(perDetik int64)) {
    t := time.NewTicker(time.Second)
    defer t.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-t.C:
            lapor(r.n.Swap(0))
        }
    }
}
```

Poin yang dicari:

- `atomic.Int64.Add` di hot path, tanpa mutex.
- `Swap(0)` membaca dan me-reset dalam satu operasi atomik. `Load` lalu `Store(0)` terpisah akan kehilangan increment yang masuk di antaranya.
- Bonus: jika `Inc` sangat panas di banyak core, satu counter atomic menjadi titik contention (cache line bouncing). Solusinya counter per-shard (misalnya `[N]struct{ n atomic.Int64; _ [56]byte }`) yang dijumlahkan saat lapor. Sebutkan bahwa ini hanya dilakukan setelah profiling.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Default yang benar.** "Saya mulai dengan Mutex, receiver pointer, `defer Unlock`, dan menjalankan `-race`." Ini lebih meyakinkan daripada langsung lompat ke lock-free.
- **Keputusan berbasis data.** RWMutex, atomic, sharding, dan Pool adalah optimasi. Sebutkan kamu akan mengukurnya dengan benchmark dan profil mutex (`runtime.SetMutexProfileFraction`, `/debug/pprof/mutex`).
- **Tahu jebakannya.** RLock rekursif, mutex tersalin, Once tanpa retry, Pool tanpa Reset, `Unlock` ganda yang fatal.
- **Melihat invariant.** Saat ditanya soal saldo/stok, langsung identifikasi check-then-act dan letakkan dalam satu critical section.

**Red flag yang harus dihindari:**

- "Pakai `sync.Map` saja supaya aman." Itu bukan default yang tepat.
- "RWMutex selalu lebih cepat untuk banyak baca."
- Melakukan HTTP call atau query DB sambil memegang lock.
- Menulis algoritme lock-free dengan beberapa variabel atomic yang saling bergantung.
- Tidak tahu bahwa `go test` tidak menjalankan copylocks.
- Mengandalkan `sync.Pool` sebagai cache.

**Cara menjelaskan dengan meyakinkan:**

1. Identifikasi state bersama dan invariant-nya.
2. Pilih alat paling sederhana yang menjaga invariant itu (biasanya Mutex).
3. Jelaskan jalur concurrent yang diuji dan bagaimana `-race` dijalankan di CI.
4. Sebutkan optimasi yang **mungkin** dilakukan (RWMutex, copy-on-write, sharding) beserta syaratnya, lalu katakan kamu akan mengukur dulu.

**Pertanyaan balik yang bagus:** "Apakah tim kalian memantau mutex contention di production, misalnya lewat mutex profile pprof atau metrik `/sync/mutex/wait/total:seconds` dari `runtime/metrics`?"
