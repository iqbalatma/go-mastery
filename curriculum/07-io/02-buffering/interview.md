# Interview: bufio, Buffer Pooling & Backpressure

Topik ini sering muncul dalam bentuk soal desain ("proses file log 50 GB", "service ini OOM saat traffic naik, kenapa?") dan dalam review kode ("ada yang salah dengan handler ini?"). Interviewer mencari tiga hal: kamu paham kenapa buffering mempercepat I/O, kamu tahu jebakan memori di balik buffer dan pool, dan kamu selalu bertanya "kalau consumer lebih lambat, data menumpuk di mana?". Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa `bufio.Writer` mempercepat penulisan ke file atau socket?

<details><summary>Lihat jawaban</summary>

Setiap `Write` ke `*os.File` atau `net.Conn` adalah syscall dengan biaya tetap (transisi ke kernel, validasi, lock), jauh lebih mahal daripada menyalin beberapa byte di memori. `bufio.Writer` menampung tulisan kecil di buffer (default 4 KB) dan melakukan satu syscall saat penuh atau saat `Flush`. Ribuan syscall kecil menjadi beberapa syscall besar. Di socket, ini juga mengurangi paket TCP kecil.

Poin plus: sebut trade-off-nya, yaitu latency (data menunggu di buffer) dan risiko kehilangan data jika lupa `Flush`.

</details>

### Apa yang terjadi jika kamu lupa `Flush`? Kenapa bug ini sulit terdeteksi?

<details><summary>Lihat jawaban</summary>

Data yang masih di buffer tidak pernah sampai ke tujuan. Gejalanya bergantung pada ukuran: output kecil (< 4 KB) menghasilkan file **kosong**, output besar menghasilkan file yang **terpotong** di kelipatan ukuran buffer. Test dengan data besar bisa terlihat "hampir benar". `Close` pada file di bawahnya tidak membantu karena file tidak tahu tentang buffer milik `bufio.Writer`.

Cara mencegahnya: `Flush` (dan periksa errornya) sebelum `Close`, idealnya dalam satu fungsi yang mengembalikan error, bukan di `defer` tanpa pemeriksaan.

</details>

### Kenapa error `bufio.Writer` disebut sticky, dan apa manfaatnya?

<details><summary>Lihat jawaban</summary>

Setelah writer di bawahnya gagal satu kali, `bufio.Writer` menyimpan error itu dan setiap `Write`/`Flush` berikutnya langsung mengembalikannya tanpa mencoba menulis lagi. Manfaatnya: kode bisa menulis banyak kali tanpa memeriksa error setiap `Write`, lalu cukup memeriksa error `Flush` di akhir. Error pertama tidak hilang.

Pola yang sama dipakai `bufio.Scanner` (`Err()`), `csv.Writer` (`Error()`), dan `tabwriter`.

</details>

### Apa batas default `bufio.Scanner`, dan bagaimana menanganinya dengan aman?

<details><summary>Lihat jawaban</summary>

Satu token maksimal 64 KB (`bufio.MaxScanTokenSize`). Baris yang lebih panjang membuat `Scan` mengembalikan `false` dengan `Err() == bufio.ErrTooLong`. Jika kode tidak memeriksa `Err()`, pemrosesan berhenti diam-diam di tengah file.

Penanganannya: `sc.Buffer(make([]byte, 0, 64*1024), maxLine)` dengan batas yang masuk akal (bukan tak terbatas, agar input jahat tidak menghabiskan memori), dan selalu memeriksa `sc.Err()`. Detail: `max` harus sedikit lebih besar dari baris terpanjang yang diizinkan, karena Scanner menolak saat buffer penuh. Jika baris memang tidak punya batas wajar, pakai `bufio.Reader` atau decoder streaming.

</details>

### Apa beda `sc.Bytes()` dan `sc.Text()`? Kapan memakai masing-masing?

<details><summary>Lihat jawaban</summary>

`Bytes()` mengembalikan slice ke buffer internal Scanner, tanpa alokasi, tapi isinya ditimpa pada `Scan` berikutnya. `Text()` mengalokasi string baru (salinan), aman disimpan.

Pakai `Bytes()` untuk memproses baris di dalam loop lalu membuangnya (parse angka, `bytes.Contains`, dll.). Pakai `Text()` atau `bytes.Clone(sc.Bytes())` jika baris disimpan ke slice, map, atau dikirim ke goroutine lain. Menyimpan `Bytes()` adalah bug yang sering lolos test kecil.

</details>

### Jelaskan isi `bytes.Buffer` dan apa yang dilakukan `Reset`.

<details><summary>Lihat jawaban</summary>

`bytes.Buffer` berisi slice `buf` dan offset baca `off`. Data yang belum dibaca adalah `buf[off:]`. Write menambah di akhir (tumbuh kira-kira 2× jika perlu, setelah mencoba menggeser data ke depan). Read memajukan `off`, dan saat semua terbaca buffer otomatis di-reset. `Reset()` mengatur `buf = buf[:0]` dan `off = 0`: isi hilang, kapasitas tetap.

Implikasi: `Reset` membuat buffer bisa dipakai ulang tanpa alokasi, tapi buffer **tidak pernah menyusut**. Dan `Bytes()` mengembalikan slice ke memori internal, sehingga tidak boleh dipakai setelah buffer dimodifikasi.

</details>

### Bagaimana `sync.Pool` bekerja, dan apa jebakan memakainya untuk buffer?

<details><summary>Lihat jawaban</summary>

`sync.Pool` menyimpan objek per-P (prosesor logis), sehingga Get/Put hampir tanpa kontensi. `Get` mengambil dari P lokal, mencuri dari P lain, lalu dari victim cache, lalu memanggil `New`. Isi pool dibersihkan oleh GC (bertahan satu siklus lewat victim cache).

Jebakan:

1. **Lupa Reset**: data request sebelumnya bocor ke request berikutnya.
2. **Memakai objek setelah Put** (termasuk slice dari `buf.Bytes()`): data ditimpa goroutine lain.
3. **Buffer raksasa kembali ke pool**: satu request besar membuat buffer 50 MB yang terus beredar dan tidak pernah dilepas. Solusinya buang buffer di atas batas, seperti `fmt` yang membuang buffer > 64 KB (golang/go#23199).
4. **Menyimpan nilai non-pointer** (`[]byte`): konversi ke `any` mengalokasi. Simpan `*[]byte` atau `*bytes.Buffer`.
5. **Menganggap pool sebagai cache**: objek bisa hilang kapan saja.

</details>

### Apa itu backpressure? Bagaimana menerapkannya di Go?

<details><summary>Lihat jawaban</summary>

Backpressure adalah mekanisme yang membuat tahap hulu melambat ketika tahap hilir tidak sanggup mengikuti, sehingga data tidak menumpuk tanpa batas di tengah. Di Go:

- **Channel berbatas**: send blok saat penuh. Selalu dengan `select` + `ctx.Done()` supaya producer bisa berhenti.
- **`io.Pipe`**: Write blok sampai Read mengambil data. Backpressure di level byte.
- **Semaphore / worker pool berukuran tetap**: membatasi pekerjaan yang berjalan bersamaan.
- **Di pintu masuk**: rate limiter, batas koneksi, menolak dengan 429/503.

Jika producer tidak boleh blok, pilih secara sadar: drop (dan hitung yang di-drop), timeout, atau ring buffer yang menimpa data lama. Yang tidak boleh adalah antrian tak terbatas.

</details>

### Apakah memperbesar buffer channel menyelesaikan masalah consumer yang lambat?

<details><summary>Lihat jawaban</summary>

Tidak. Buffer hanya meredam **lonjakan sementara**. Jika laju rata-rata producer lebih besar dari consumer, buffer sebesar apa pun akan penuh, lalu producer tetap tertahan (atau, jika antrian tak terbatas, memori habis). Throughput sistem ditentukan tahap paling lambat. Solusi sebenarnya: percepat consumer (paralelkan, batch), kurangi beban di hulu, atau buang data secara sadar.

Buffer yang terlalu besar malah memperburuk: latency naik (item menunggu lama di antrian), dan saat shutdown lebih banyak item yang harus di-drain atau hilang.

</details>

---

## Tebak Output

### Soal 1

```go
w := bufio.NewWriter(os.Stdout)
fmt.Fprintln(w, "halo")
fmt.Println("---1")
// program selesai di sini
```

<details><summary>Lihat jawaban</summary>

```
---1
```

`"halo\n"` masih di buffer `bufio.Writer` dan tidak pernah di-flush. `fmt.Println` menulis langsung ke `os.Stdout` (tanpa buffer), jadi hanya `---1` yang muncul. Saat program keluar, Go **tidak** mem-flush `bufio.Writer` secara otomatis.

</details>

### Soal 2

```go
in := "a\nb\n" + strings.Repeat("x", 70*1024) + "\nc\n"
sc := bufio.NewScanner(strings.NewReader(in))
n := 0
for sc.Scan() {
    n++
}
fmt.Println(n, sc.Err())
```

<details><summary>Lihat jawaban</summary>

```
2 bufio.Scanner: token too long
```

Dua baris pertama terbaca. Baris ketiga 70 KB melebihi batas 64 KB, `Scan` berhenti dengan error, dan baris `c` tidak pernah dibaca. Tanpa mencetak `sc.Err()`, kamu hanya melihat "2" dan mengira file berisi 2 baris.

</details>

### Soal 3

```go
var sink bytes.Buffer
bw := bufio.NewWriterSize(&sink, 16)
bw.WriteString("hello")
fmt.Println(bw.Buffered(), bw.Available(), sink.Len())
bw.WriteString(" world, apa kabar")
fmt.Println(bw.Buffered(), bw.Available(), sink.Len())
```

<details><summary>Lihat jawaban</summary>

```
5 11 0
6 10 16
```

`"hello"` muat di buffer 16 byte, belum ada yang sampai ke `sink`. String kedua 17 byte tidak muat di 11 byte tersisa: 11 byte pertama mengisi buffer sampai penuh, buffer di-flush (16 byte ke `sink`), lalu 6 byte sisanya (`" kabar"`) ditampung.

</details>

### Soal 4

```go
var b bytes.Buffer
b.WriteString("abc")
view := b.Bytes()
b.Reset()
b.WriteString("XYZ")
fmt.Println(string(view))
```

<details><summary>Lihat jawaban</summary>

`XYZ`

`Bytes()` mengembalikan slice ke memori internal, bukan salinan. `Reset` tidak membebaskan memori, dan `WriteString` berikutnya menulis ke byte yang sama. Bayangkan ini terjadi antar request lewat `sync.Pool`: response pengguna A berisi data pengguna B.

</details>

### Soal 5

```go
var b bytes.Buffer
b.WriteString("abcdef")
x := make([]byte, 4)
b.Read(x)
b.WriteString("gh")
fmt.Println(b.String(), b.Len())
```

<details><summary>Lihat jawaban</summary>

`efgh 4`

`Read` mengonsumsi `abcd` (memajukan `off`). `String()` dan `Len()` hanya melihat data yang belum dibaca: `ef` ditambah `gh`.

</details>

---

## Live Coding

### Proses file log 50 GB: hitung jumlah request per status code. Memori harus konstan.

<details><summary>Lihat jawaban</summary>

```go
func CountStatus(r io.Reader) (map[string]int, error) {
    sc := bufio.NewScanner(r)
    sc.Buffer(make([]byte, 0, 64*1024), 1<<20) // baris sampai ~1 MB
    counts := map[string]*int{} // nilai pointer: increment tanpa menulis ulang key
    for sc.Scan() {
        line := sc.Bytes() // tidak disimpan → tidak perlu salin
        fields := bytes.Fields(line)
        if len(fields) < 9 {
            continue // baris rusak: lewati (atau hitung terpisah)
        }
        key := fields[8]
        if p, ok := counts[string(key)]; ok { // lookup m[string(b)]: tanpa alokasi
            *p++
        } else {
            counts[string(key)] = new(int) // key baru: string dialokasi sekali
            *counts[string(key)] = 1
        }
    }
    out := make(map[string]int, len(counts))
    for k, p := range counts {
        out[k] = *p
    }
    return out, sc.Err()
}
```

Yang dicari interviewer:

- Streaming dengan `Scanner`, bukan `os.ReadFile`.
- Memakai `Bytes()` karena baris tidak disimpan. Bonus jika tahu bahwa compiler menghindari alokasi untuk **lookup** `m[string(b)]`, tapi tidak untuk `m[string(b)]++` (di Go 1.26 bentuk itu tetap mengalokasi string setiap kali, terukur dengan `testing.AllocsPerRun`). Assignment `m[string(b)] = v` juga mengalokasi. Karena itu kode di atas memakai `map[string]*int`: baris yang key-nya sudah ada hanya melakukan lookup lalu `*p++`, nol alokasi. Untuk 50 GB log dengan beberapa puluh status code, ini menghapus miliaran alokasi kecil.
- Batas baris dinaikkan dengan sadar, dan `sc.Err()` diperiksa.
- Diskusi lanjutan: jika CPU menjadi bottleneck, pecah file menjadi beberapa bagian dengan `io.NewSectionReader` (sejajarkan ke awal baris), proses paralel, gabungkan map.

</details>

### Implementasikan pipeline: baca baris dari file, kirim ke N worker yang memanggil API lambat. Memori harus terbatas dan semua berhenti saat ada error.

<details><summary>Lihat jawaban</summary>

```go
func Pipeline(ctx context.Context, r io.Reader, workers int, call func(context.Context, string) error) error {
    g, ctx := errgroup.WithContext(ctx)
    lines := make(chan string, workers) // berbatas → backpressure ke pembaca file

    g.Go(func() error {
        defer close(lines)
        sc := bufio.NewScanner(r)
        for sc.Scan() {
            select {
            case lines <- sc.Text(): // Text: string disalin, aman lintas goroutine
            case <-ctx.Done():
                return ctx.Err()
            }
        }
        return sc.Err()
    })

    for range workers {
        g.Go(func() error {
            for line := range lines {
                if err := call(ctx, line); err != nil {
                    return err // membatalkan ctx → producer berhenti
                }
            }
            return nil
        })
    }
    return g.Wait()
}
```

Poin diskusi:

- Channel berbatas = memori terbatas. Producer membaca file secepat worker memproses.
- `select` dengan `ctx.Done()` di sisi send mencegah producer blok selamanya saat worker berhenti karena error.
- `sc.Text()`, bukan `sc.Bytes()`, karena data menyeberang ke goroutine lain.
- Catatan halus: jika semua worker berhenti karena error, item yang tersisa di channel tidak di-drain. Itu tidak masalah di sini karena producer keluar lewat `ctx.Done()`, dan channel di-GC.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kesadaran biaya.** Bisa menjelaskan *kenapa* (syscall, alokasi, GC), bukan hanya *apa* (`bufio` lebih cepat).
- **Kesadaran memori.** Setiap kali ada buffer, antrian, atau pool, kamu otomatis bertanya: "batas atasnya berapa?"
- **Kebiasaan memeriksa error yang tertunda**: `Flush`, `sc.Err()`, error sticky.

**Red flag yang harus dihindari:**

- `os.ReadFile` + `strings.Split` untuk file yang ukurannya tidak dibatasi.
- `defer w.Flush()` tanpa memeriksa error, atau lupa sama sekali.
- Loop `Scan` tanpa `sc.Err()`.
- Menjawab "consumer lambat" dengan "perbesar buffer channel".
- Memakai `sync.Pool` tanpa `Reset`, atau mengklaim pool "menyimpan objek selamanya".

**Cara menjelaskan dengan meyakinkan:**

1. Gambar pipeline-nya: sumber → buffer → tujuan, dan tandai tahap paling lambat.
2. Untuk setiap buffer/antrian, sebut batasnya dan apa yang terjadi saat penuh (blok, drop, error).
3. Sebut cara mengukur: `go test -bench -benchmem`, `pprof` alloc profile, metrik panjang antrian.
4. Tutup dengan trade-off: "Buffer lebih besar menaikkan throughput sampai titik tertentu, tapi menaikkan latency dan memori per koneksi."

**Pertanyaan balik yang bagus:** "Saat downstream kalian lambat atau mati, perilaku yang diinginkan apa: request ikut melambat, ditolak cepat, atau data di-buffer ke disk/queue?" Ini menunjukkan kamu tahu bahwa backpressure adalah keputusan produk, bukan sekadar detail teknis.
