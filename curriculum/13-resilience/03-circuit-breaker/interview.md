# Interview: Circuit Breaker & Bulkhead

Circuit breaker hampir selalu muncul di interview untuk posisi backend di perusahaan dengan microservices, biasanya dalam bentuk "service A bergantung pada B, dan B mulai lambat. Apa yang terjadi, dan bagaimana kamu mencegahnya?" Junior diharapkan tahu tiga state. Senior diharapkan menjelaskan kenapa dependency lambat berbahaya, memilih ambang, membahas half-open dan konkurensi, serta menyusun breaker bersama timeout, retry, bulkhead, dan fallback. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan tiga state circuit breaker dan transisinya.

<details><summary>Lihat jawaban</summary>

- **Closed**: panggilan diteruskan, kegagalan dihitung. Jika ambang tercapai → Open.
- **Open**: panggilan langsung ditolak tanpa menyentuh dependency (fail fast). Setelah `OpenTimeout` → Half-open.
- **Half-open**: sejumlah kecil probe diizinkan. Sukses (cukup banyak) → Closed; satu gagal → Open lagi dengan timer baru.

Poin plus: transisi Open → Half-open dihitung malas saat ada panggilan, tanpa timer; dan "closed" berarti normal (seperti sirkuit listrik yang tersambung).

</details>

### Kenapa dependency yang lambat lebih berbahaya daripada yang mati?

<details><summary>Lihat jawaban</summary>

Dependency mati gagal dalam milidetik dan melepaskan sumber daya seketika. Dependency lambat menahan goroutine, koneksi, dan memori selama durasi timeout. Menurut hukum Little, jumlah request yang tertahan = laju × waktu tunggu: 200 req/detik × 30 detik = 6.000 request menggantung. Pool koneksi habis, request lain yang berbagi pool ikut menunggu, dan service jatuh: cascading failure. Pertahanannya timeout, bulkhead, lalu breaker.

</details>

### Kegagalan berturut-turut atau rasio dalam jendela? Kapan memilih masing-masing?

<details><summary>Lihat jawaban</summary>

Consecutive sederhana dan cepat bereaksi saat dependency mati total, tapi buta terhadap kegagalan sebagian: pola gagal-sukses berselang-seling (50% error) tidak pernah membukanya. Rasio dalam jendela bergulir menangkap kegagalan sebagian, tapi butuh `minRequests` agar satu error di jam sepi tidak membuka breaker. Untuk trafik tinggi pakai rasio; untuk trafik rendah atau sebagai pengaman tambahan, consecutive. Banyak library mengizinkan keduanya lewat fungsi `ReadyToTrip`.

</details>

### Error apa yang seharusnya dihitung breaker?

<details><summary>Lihat jawaban</summary>

Hanya kegagalan **dependency**: error jaringan, timeout, 5xx. Bukan 4xx (dependency sehat, request kita yang salah atau data tidak ada) dan bukan `context.Canceled` (pemanggil yang berhenti). Menghitung 404 bisa membuat user yang mencari data tidak ada memutus akses semua user lain. Error yang tidak dihitung tetap dikembalikan ke pemanggil.

</details>

### Kenapa half-open membatasi jumlah probe?

<details><summary>Lihat jawaban</summary>

Dependency yang baru pulih biasanya rapuh (cache dingin, pool koneksi kosong, JIT belum panas). Melepas semua trafik sekaligus bisa menjatuhkannya lagi, dan breaker berosilasi open-half-open-open. Probe terbatas menguji kondisi dengan risiko kecil; panggilan lain tetap ditolak (dengan error berbeda dari `ErrOpen`, agar bisa dibedakan di metrik).

</details>

### Breaker menjalankan `fn` tanpa memegang lock. Masalah apa yang muncul, dan bagaimana mengatasinya?

<details><summary>Lihat jawaban</summary>

State bisa berubah selagi `fn` berjalan. Contoh: dua probe half-open berjalan, A gagal (breaker kembali open), lalu B sukses. Jika B dihitung, breaker bisa menutup padahal kegagalan baru saja terjadi. Solusinya nomor **generasi**: setiap transisi menaikkan generasi; `Do` mencatat generasi saat mulai, dan hasilnya diabaikan jika generasi sudah berganti. Menjalankan `fn` sambil memegang lock bukan solusi, karena semua panggilan menjadi serial.

</details>

### Apa itu bulkhead dan bagaimana mengimplementasikannya di Go?

<details><summary>Lihat jawaban</summary>

Sekat yang membatasi sumber daya untuk satu dependency agar kerusakannya tidak menyebar, biasanya berupa batas panggilan bersamaan. Di Go: channel berkapasitas sebagai semaphore. Ambil slot dengan `select` (dengan `default` untuk tolak seketika, atau `<-ctx.Done()` untuk antre dengan batas waktu) dan lepaskan dengan `defer` agar tetap kembali saat panic. Alternatif: `golang.org/x/sync/semaphore` untuk semaphore berbobot. Satu bulkhead per dependency, ukurannya diperkirakan dari laju × latency normal dengan ruang 2-3×.

</details>

### Apa bedanya load shedding dan rate limiting?

<details><summary>Lihat jawaban</summary>

Rate limiting membatasi **per client** berdasarkan kuota yang disepakati, dengan status 429. Load shedding membatasi **total** berdasarkan kapasitas server saat ini, tanpa peduli siapa client-nya, dengan status 503. Rate limit menjaga keadilan; load shedding menjaga server tetap hidup saat kebanjiran. Load shedding yang baik memprioritaskan request penting (checkout, health check) dan membuang request yang sudah melewati deadline client.

</details>

### Bagaimana breaker berinteraksi dengan retry?

<details><summary>Lihat jawaban</summary>

Breaker diletakkan **di dalam** retry (retry memanggil breaker), dan retry harus memperlakukan `ErrOpen` sebagai error permanen. Kalau tidak, retry akan menunggu dan mencoba breaker yang jelas terbuka. Setiap percobaan retry juga dihitung oleh breaker, jadi saat dependency mati, breaker cepat terbuka dan retry otomatis berhenti. Fallback ada di lapisan paling luar, menangkap error apa pun dan mengembalikan data cadangan.

</details>

---

## Tebak Output

### Soal 1

```go
type State int

const (
    Closed State = iota
    Open
    HalfOpen
)

func (s State) String() string { return [...]string{"closed", "open", "half-open"}[s] }

var s State
fmt.Println(s)
```

<details><summary>Lihat jawaban</summary>

`closed`

Zero value `State` adalah `Closed` (iota 0). Inilah alasan state normal sengaja diletakkan di posisi 0: breaker yang dibuat tanpa inisialisasi khusus langsung berada di state yang aman.

</details>

### Soal 2

```go
sem := make(chan struct{}, 2)
sem <- struct{}{}
sem <- struct{}{}
select {
case sem <- struct{}{}:
    fmt.Println("masuk")
default:
    fmt.Println("penuh")
}
fmt.Println(len(sem), cap(sem))
```

<details><summary>Lihat jawaban</summary>

```
penuh
2 2
```

Dua slot sudah terisi, jadi pengiriman ketiga akan memblokir, dan `select` memilih `default`. Inilah pola `TryAcquire` pada bulkhead. `len(sem)` adalah jumlah slot terpakai.

</details>

### Soal 3

```go
ErrFull := errors.New("bulkhead penuh")
e := fmt.Errorf("%w: %w", ErrFull, context.DeadlineExceeded)
fmt.Println(e, errors.Is(e, context.DeadlineExceeded))
```

<details><summary>Lihat jawaban</summary>

`bulkhead penuh: context deadline exceeded true`

Dengan dua `%w`, error membungkus keduanya, sehingga pemanggil bisa memeriksa `errors.Is(e, ErrFull)` (untuk metrik bulkhead) maupun `errors.Is(e, context.DeadlineExceeded)` (untuk logika timeout).

</details>

### Soal 4

Memakai `SimpleBreaker` dari materi (semua error dihitung, ambang 5):

```go
b2 := &SimpleBreaker{threshold: 5, timeout: time.Minute}
nf := errors.New("404 not found")
for range 5 {
    b2.Do(now, func() error { return nf })
}
fmt.Println(b2.Do(now, func() error { return nil }))
```

<details><summary>Lihat jawaban</summary>

`circuit breaker terbuka`

Lima 404 dihitung sebagai kegagalan, sehingga breaker terbuka dan panggilan berikutnya (yang akan sukses) ditolak. Dependency-nya sehat; yang salah adalah klasifikasi error. Perbaikannya: `IsFailure` yang mengabaikan 4xx.

</details>

---

## Live Coding

### Tulis circuit breaker dengan tiga state, aman untuk banyak goroutine.

<details><summary>Lihat jawaban</summary>

```go
type Breaker struct {
    mu        sync.Mutex
    state     State
    gen       uint64
    fails     int
    threshold int
    timeout   time.Duration
    openedAt  time.Time
    probing   bool
}

func (b *Breaker) Do(fn func() error) error {
    b.mu.Lock()
    now := time.Now()
    if b.state == Open && now.Sub(b.openedAt) >= b.timeout {
        b.set(HalfOpen, now)
    }
    switch {
    case b.state == Open:
        b.mu.Unlock()
        return ErrOpen
    case b.state == HalfOpen && b.probing:
        b.mu.Unlock()
        return ErrTooManyProbes
    case b.state == HalfOpen:
        b.probing = true
    }
    gen := b.gen
    b.mu.Unlock()

    err := fn() // tanpa lock

    b.mu.Lock()
    defer b.mu.Unlock()
    if gen != b.gen {
        return err // generasi lama
    }
    now = time.Now()
    switch {
    case err != nil && b.state == HalfOpen:
        b.set(Open, now)
    case err != nil:
        if b.fails++; b.fails >= b.threshold {
            b.set(Open, now)
        }
    case b.state == HalfOpen:
        b.set(Closed, now)
    default:
        b.fails = 0
    }
    return err
}

func (b *Breaker) set(s State, now time.Time) {
    b.state, b.gen, b.fails, b.probing = s, b.gen+1, 0, false
    if s == Open {
        b.openedAt = now
    }
}
```

Yang dicari interviewer: lock tidak dipegang saat `fn` berjalan, probe tunggal di half-open, generasi, transisi malas, dan diskusi tentang error mana yang dihitung. Bonus: menyuntikkan clock untuk test, dan callback perubahan state untuk metrik.

</details>

### Rancang perlindungan untuk halaman produk yang memanggil 4 service: katalog, harga, stok, dan rekomendasi.

<details><summary>Lihat jawaban</summary>

1. **Klasifikasikan**: katalog dan harga **wajib** (tanpa itu halaman tidak bermakna), stok **penting** (bisa ditampilkan "cek ketersediaan"), rekomendasi **opsional**.
2. **Timeout per dependency** sesuai SLO: rekomendasi 200 ms, lainnya 500 ms, dengan deadline total halaman 1 detik. Panggil paralel dengan `errgroup` (rekomendasi tidak boleh membatalkan grup).
3. **Bulkhead per dependency**, agar rekomendasi yang lambat tidak menghabiskan goroutine/koneksi untuk katalog.
4. **Breaker per dependency** dengan ambang rasio + `minRequests`.
5. **Fallback**: rekomendasi → daftar "terlaris" statis dari cache; stok → "cek ketersediaan"; harga → cache maksimal 1 menit lalu gagal jelas; katalog → 503 cepat.
6. **Retry** hanya untuk katalog/harga (GET idempotent), satu kali dengan jitter, tidak untuk `ErrOpen`.
7. **Observabilitas**: metrik state breaker, jumlah fallback, dan header/log yang menandai respons terdegradasi.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pemahaman masalah sebelum solusi.** Jelaskan cascading failure dan kenapa latency (bukan error) adalah musuh utamanya, sebelum menyebut breaker.
- **Lapisan pertahanan yang tersusun.** Timeout → bulkhead → breaker → retry → fallback, beserta urutan pembungkusannya.
- **Detail konkurensi.** Lock tidak dipegang saat `fn` berjalan, generasi, probe terbatas.
- **Keputusan produk.** Fallback yang tepat bergantung pada jenis data dan fitur; tidak semua operasi boleh "pura-pura sukses".

**Red flag yang harus dihindari:**

- Menghitung semua error, termasuk 4xx, sebagai kegagalan.
- Satu breaker global untuk semua dependency.
- Half-open yang melepas semua trafik.
- Menyebut breaker tanpa menyebut timeout.
- Fallback yang memanggil dependency yang sama mahalnya.

**Cara menjelaskan dengan meyakinkan:**

1. "Masalahnya: dependency lambat menahan sumber daya dan menjatuhkan service kita."
2. "Pertahanan pertama timeout, lalu bulkhead untuk mengisolasi, lalu breaker untuk berhenti mencoba."
3. Gambar mesin state, sebut ambang yang dipilih dan alasannya.
4. "Saat breaker terbuka, kita kembalikan fallback X yang ditandai stale, dan alert dikirim saat state berubah."

**Pertanyaan balik yang bagus:** "Apakah breaker di sini diimplementasikan di level aplikasi atau di service mesh (Envoy/Istio outlier detection)? Bagaimana kalian menguji perilakunya, misalnya dengan chaos testing?" Ini menunjukkan kamu tahu ada beberapa tempat untuk memasang pola ini dan bahwa perilakunya harus diuji, bukan diasumsikan.
