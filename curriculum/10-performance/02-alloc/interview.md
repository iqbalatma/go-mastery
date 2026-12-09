# Interview: Mengurangi Alokasi

Pertanyaan tentang alokasi muncul di interview untuk posisi backend yang peduli latensi dan biaya infrastruktur. Junior diharapkan tahu stack vs heap dan pre-allocation. Senior diharapkan bisa membaca `-gcflags=-m`, menjelaskan kenapa sesuatu escape, memakai `sync.Pool` dengan benar, dan, yang paling penting, tahu **kapan berhenti** mengoptimasi. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa itu escape analysis? Berikan contoh variabel yang escape.

<details><summary>Lihat jawaban</summary>

Analisis compile-time yang memutuskan apakah sebuah variabel bisa hidup di stack (hilang saat fungsi selesai) atau harus di heap (dikelola GC). Variabel escape bila compiler tidak bisa membuktikan bahwa ia tidak dipakai setelah fungsi selesai.

Contoh: `return &u` (pointer ke lokal keluar), menyimpan pointer ke global/map/channel, konversi ke interface yang diteruskan ke fungsi yang tidak dianalisis (misalnya argumen `fmt.Println`), closure yang menangkap variabel lalu dikembalikan, `make` dengan ukuran tidak diketahui yang terlalu besar untuk buffer stack kecil.

Lihat dengan `go build -gcflags=-m`: `moved to heap: u`, `leaking param: p`, `escapes to heap`.

</details>

### Apakah "escapes to heap" di output `-gcflags=-m` selalu berarti ada alokasi saat runtime?

<details><summary>Lihat jawaban</summary>

Tidak. Contohnya konversi konstanta atau integer kecil (0–255) ke interface: compiler/runtime memakai data statis, jadi tidak ada `mallocgc`. String konstan `"id:"` yang diberikan ke `fmt.Println` juga dilaporkan "escapes to heap" tapi tidak mengalokasi. Sebaliknya, "does not escape" pada `make([]int, n)` bisa tetap mengalokasi bila `n` terlalu besar untuk buffer stack kecil.

Jawaban senior: `-m` adalah petunjuk; kebenarannya diukur dengan `testing.AllocsPerRun` atau `-benchmem`.

</details>

### Kenapa alokasi berpengaruh ke latensi, bukan hanya ke memori?

<details><summary>Lihat jawaban</summary>

1. Allocator sendiri memakan CPU.
2. Laju alokasi menentukan seberapa sering GC berjalan. GC memakai CPU (target ~25% selama fase mark), menambahkan write barrier, dan bisa memaksa goroutine yang mengalokasi ikut membantu (mark assist), yang langsung menambah latensi request tersebut.
3. Data yang tersebar di heap merusak cache locality.

Jadi mengurangi alokasi menurunkan CPU dan tail latency (p99).

</details>

### Kapan kamu memakai `sync.Pool`, dan apa jebakannya?

<details><summary>Lihat jawaban</summary>

Untuk objek sementara yang **mahal dibuat atau besar** dan dipakai sangat sering: buffer, encoder, gzip writer. Jebakan:

- Lupa `Reset` → data request lain bocor.
- Menyimpan buffer raksasa → memori tertahan; buang yang melebihi batas (stdlib `fmt` membuang buffer > 64 KiB).
- Menyimpan nilai non-pointer (`[]byte`) → `Put` mengalokasi karena boxing; simpan `*[]byte` atau `*bytes.Buffer`.
- Memakai objek setelah `Put`.
- Menganggap pool sebagai cache: isinya dibuang GC (lewat victim cache, sekitar dua siklus).
- Pool untuk objek kecil murah: overhead `Get`/`Put` bisa melebihi alokasinya.

</details>

### Apa itu pola `AppendXxx` dan kenapa stdlib memakainya?

<details><summary>Lihat jawaban</summary>

Fungsi menerima `dst []byte`, menambahkan hasilnya, dan mengembalikan slice baru, seperti `append`. Contoh: `strconv.AppendInt`, `strconv.AppendQuote`, `time.Time.AppendFormat`, `hex.AppendEncode`. Pemanggil memiliki buffer dan bisa memakainya ulang (`buf = f(buf[:0], ...)`), sehingga fungsi tidak perlu alokasi bila kapasitas cukup. Versi yang mengembalikan string bisa dibangun di atasnya: `string(AppendX(nil, ...))`.

</details>

### Kenapa `[]T` sering lebih baik daripada `[]*T` untuk koleksi besar?

<details><summary>Lihat jawaban</summary>

`[]T` adalah satu alokasi dengan elemen berdampingan (cache-friendly), sedangkan `[]*T` adalah N+1 alokasi yang tersebar. Jika `T` tidak berisi pointer, backing array `[]T` ditandai *noscan* sehingga GC tidak memindainya sama sekali. Di benchmark 10.000 titik: `[]Point` 27 µs/1 alokasi vs `[]*Point` 114 µs/10.001 alokasi.

Kapan `[]*T` tepat: `T` sangat besar dan sering dipindah/diurutkan, butuh identitas bersama (beberapa struktur menunjuk objek yang sama), atau elemen perlu nil.

</details>

### `strings.Builder` vs `bytes.Buffer`, kapan pakai yang mana?

<details><summary>Lihat jawaban</summary>

`strings.Builder` untuk menghasilkan string sekali jadi: `String()` tidak menyalin. `bytes.Buffer` bila butuh `[]byte`, perlu membaca kembali (`io.Reader`), atau ingin memakai ulang dengan `Reset()` (Buffer mempertahankan kapasitas, Builder membuangnya). `bytes.Buffer.String()` menyalin (1 alokasi). Builder juga panic bila disalin by value lalu ditulisi.

</details>

### Kapan kamu TIDAK akan mengoptimasi alokasi?

<details><summary>Lihat jawaban</summary>

- Tidak ada bukti dari profil bahwa alokasi/GC adalah bottleneck.
- Kode bukan hot path (startup, admin, batch harian).
- Latensi didominasi I/O: menghemat 40 ns dari `Sprintf` di handler yang menunggu DB 2 ms tidak terasa.
- Optimasinya mengorbankan keterbacaan atau keamanan (`unsafe`, pool tanpa reset).
- Perubahan tidak terlihat di benchmark/metrik.

Interviewer mencari keseimbangan ini; kandidat yang ingin "nol alokasi di mana-mana" adalah red flag.

</details>

---

## Tebak Output

Semua output dijalankan di Go 1.26.0, darwin/arm64. Variabel `small`, `big`, `n`, `x`, `y` adalah variabel global (supaya compiler tidak menganggapnya konstanta), dan semua hasil disimpan ke variabel global `sink*`.

### Soal 1

```go
var small, big = 200, 300
var sinkAny any

fmt.Println(
    testing.AllocsPerRun(100, func() { sinkAny = small }),
    testing.AllocsPerRun(100, func() { sinkAny = big }),
)
```

<details><summary>Lihat jawaban</summary>

`0 1`

Runtime punya tabel statis untuk integer 0–255, sehingga boxing `200` ke interface tidak mengalokasi. `300` harus disalin ke heap (8 byte).

</details>

### Soal 2

```go
type Point struct{ X, Y int }
p := Point{1, 2}
pp := &p

fmt.Println(
    testing.AllocsPerRun(100, func() { sinkAny = p }),
    testing.AllocsPerRun(100, func() { sinkAny = pp }),
)
```

<details><summary>Lihat jawaban</summary>

`1 0`

Menaruh struct (nilai) ke interface menyalinnya ke heap. Menaruh pointer ke interface tidak perlu alokasi baru, karena interface cukup menyimpan pointer itu (`p` sendiri sudah dipindah ke heap sejak awal karena alamatnya, `pp`, disimpan ke variabel global; alokasi itu terjadi sebelum `AllocsPerRun` dan tidak ikut dihitung).

</details>

### Soal 3

```go
var n = 12345

fmt.Println(
    testing.AllocsPerRun(100, func() { sinkS = strconv.Itoa(n) }),
    testing.AllocsPerRun(100, func() { sinkS = fmt.Sprint(n) }),
    testing.AllocsPerRun(100, func() { sinkS = "n=" + strconv.Itoa(n) }),
)
```

<details><summary>Lihat jawaban</summary>

`1 2 2`

- `strconv.Itoa`: hanya string hasil.
- `fmt.Sprint(n)`: boxing `n` ke `any` + string hasil.
- `"n=" + strconv.Itoa(n)`: string dari `Itoa` + string hasil penggabungan. Versi nol-alokasi (selain hasil akhir) adalah `strconv.AppendInt(append(buf[:0], "n="...), int64(n), 10)` dengan buffer yang dipakai ulang.

</details>

### Soal 4

```go
var x, y = 5, -5

func validate(n int) error {
    if n < 0 {
        return fmt.Errorf("negatif: %d", n)
    }
    return nil
}

fmt.Println(
    testing.AllocsPerRun(100, func() { sinkErr = validate(x) }),
    testing.AllocsPerRun(100, func() { sinkErr = validate(y) }),
)
```

<details><summary>Lihat jawaban</summary>

`0 3`

Jalur sukses gratis. Jalur error mengalokasi tiga kali: boxing `n`, string pesan, dan struct error-nya. Biasanya tidak masalah, karena error memang jarang. Tapi jika "error" adalah bagian dari alur normal yang sangat sering (validasi jutaan baris CSV), pertimbangkan sentinel error (`var ErrNegatif = errors.New(...)`) tanpa format.

</details>

### Soal 5

```go
var a strings.Builder
a.WriteString("halo")
b := a
b.WriteString(" dunia")
fmt.Println(b.String())
```

<details><summary>Lihat jawaban</summary>

Panic:

```
strings: illegal use of non-zero Builder copied by value
```

`strings.Builder` menyimpan pointer ke dirinya sendiri untuk mendeteksi salinan. Salinan berbagi buffer yang sama dengan aslinya, dan karena `String()` tidak menyalin, menulis lewat salinan bisa mengubah string yang sudah dikembalikan. Karena itu Builder harus dioper sebagai pointer (`*strings.Builder`).

</details>

---

## Live Coding

### Kurangi alokasi fungsi ini. Jelaskan setiap perubahan.

```go
func FormatLine(userID int, items []string, total float64) string {
    s := fmt.Sprintf("user=%d items=", userID)
    for i, it := range items {
        if i > 0 {
            s += ","
        }
        s += it
    }
    s += fmt.Sprintf(" total=%.2f", total)
    return s
}
```

<details><summary>Lihat jawaban</summary>

```go
func AppendLine(dst []byte, userID int, items []string, total float64) []byte {
    dst = append(dst, "user="...)
    dst = strconv.AppendInt(dst, int64(userID), 10)
    dst = append(dst, " items="...)
    for i, it := range items {
        if i > 0 {
            dst = append(dst, ',')
        }
        dst = append(dst, it...)
    }
    dst = append(dst, " total="...)
    dst = strconv.AppendFloat(dst, total, 'f', 2, 64)
    return dst
}

func FormatLine(userID int, items []string, total float64) string {
    return string(AppendLine(make([]byte, 0, 64), userID, items, total))
}
```

Penjelasan yang dicari interviewer:

1. `fmt.Sprintf` → `strconv.AppendInt` / `AppendFloat`: menghilangkan boxing dan parsing format string.
2. `s +=` di loop → append ke satu buffer: dari O(n²) menjadi teramortisasi O(n).
3. Pola `AppendXxx` memungkinkan pemanggil di hot path memakai ulang buffer (nol alokasi), sementara `FormatLine` tetap tersedia untuk kemudahan.
4. **Bukti:** tulis test `AllocsPerRun` dan benchmark `-benchmem` sebelum/sesudah. Tanyakan juga apakah fungsi ini memang hot path sebelum mengubahnya.

</details>

### Tulis middleware logging HTTP yang tidak mengalokasi per request untuk membangun baris log.

<details><summary>Lihat jawaban</summary>

```go
var linePool = sync.Pool{New: func() any { b := make([]byte, 0, 256); return &b }}

func logMiddleware(w io.Writer, next http.Handler) http.Handler {
    var mu sync.Mutex
    return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
        start := time.Now()
        next.ServeHTTP(rw, r)

        bp := linePool.Get().(*[]byte)
        b := (*bp)[:0]
        b = start.AppendFormat(b, time.RFC3339)
        b = append(b, ' ')
        b = append(b, r.Method...)
        b = append(b, ' ')
        b = append(b, r.URL.Path...)
        b = append(b, " dur_us="...)
        b = strconv.AppendInt(b, time.Since(start).Microseconds(), 10)
        b = append(b, '\n')

        mu.Lock()
        w.Write(b)
        mu.Unlock()

        if cap(b) <= 4096 { // jangan simpan buffer raksasa
            *bp = b
            linePool.Put(bp)
        }
    })
}
```

Poin yang dicari: pool menyimpan `*[]byte` (bukan `[]byte`), buffer di-reset dengan `[:0]`, batas ukuran sebelum `Put`, `AppendFormat`/`AppendInt` alih-alih `fmt`, dan sinkronisasi writer. Poin plus: menyebut bahwa di production biasanya cukup `log/slog` dengan atribut bertipe, dan bahwa status code butuh wrapper `ResponseWriter` (yang juga bisa di-pool).

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mengukur sebelum dan sesudah.** Sebut `-benchmem`, `AllocsPerRun`, `-memprofile` dengan `alloc_objects`, dan `benchstat`. "Saya akan cek dulu dengan profil" adalah kalimat yang dicari.
- **Memahami penyebab, bukan menghafal trik.** Jelaskan *kenapa* `fmt.Sprintf` mengalokasi (boxing + string hasil), *kenapa* `[]*T` membebani GC (pointer harus dipindai).
- **Pertimbangan trade-off.** Tunjukkan bahwa kamu tahu batasnya: keterbacaan, risiko `sync.Pool`, dan bahwa I/O sering mendominasi.

**Red flag yang harus dihindari:**

- "Pakai pointer supaya tidak disalin, jadi lebih cepat." Untuk struct kecil, nilai sering lebih cepat karena tidak mengalokasi dan tidak membebani GC.
- "Pakai `sync.Pool` untuk semua objek."
- Mengklaim sesuatu "nol alokasi" tanpa pernah mengukurnya, atau mengukurnya dengan hasil yang dibuang (`_ = f()`) sehingga compiler mengoptimasi habis.
- Memakai `unsafe` untuk konversi string/byte tanpa menyebut risikonya.

**Cara menjelaskan dengan meyakinkan:**

1. "Pertama saya lihat profil `alloc_objects` untuk menemukan site terbesar."
2. "Lalu `-gcflags=-m` untuk tahu kenapa ia escape."
3. "Perbaikan: pre-size / Builder / AppendXxx / atribut bertipe, tergantung penyebab."
4. "Saya kunci dengan test `AllocsPerRun` supaya tidak mundur, dan cek benchmark untuk memastikan waktu juga membaik."

**Pertanyaan balik yang bagus:** "Apakah ada SLO latensi p99 yang ketat di service ini, dan apakah GC sudah terlihat di profil production?" Ini menunjukkan kamu mengaitkan optimasi dengan kebutuhan bisnis, bukan sekadar hobi.
