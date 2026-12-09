# bufio, Buffer Pooling & Backpressure

Di topik sebelumnya kamu belajar menyambung reader dan writer. Topik ini membahas **seberapa sering** data berpindah dan **di mana** ia ditampung. Dua program yang hasilnya sama bisa berbeda kecepatan ratusan kali hanya karena yang satu memanggil `write()` ke kernel per byte, dan yang lain menampung dulu 4 KB. Di sisi lain, menampung terlalu banyak juga berbahaya: buffer yang tumbuh tanpa batas, pool yang menahan buffer 50 MB, atau producer yang terus menghasilkan data padahal consumer tertinggal, semuanya berakhir dengan OOM kill di production.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Membaca file baris per baris dengan `bufio.Scanner` dan menulis cepat dengan `bufio.Writer`.
- **(Dasar)** Tidak pernah lupa `Flush`, dan tahu gejalanya kalau lupa.
- **(Dasar)** Menangani baris yang lebih panjang dari 64 KB.
- Menjelaskan kenapa buffering mempercepat I/O (biaya syscall) dan bagaimana memilih ukuran buffer.
- Memahami isi `bytes.Buffer` (`buf`, `off`), `Reset`, dan jebakan aliasing `Bytes()`.
- Memakai `sync.Pool` untuk buffer dengan benar, termasuk membuang buffer raksasa.
- Merancang producer/consumer yang punya backpressure (channel berbatas, `io.Pipe`).

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: kurir dan karung

Bayangkan kamu harus mengirim 1000 surat ke kantor pos. Ada dua cara:

1. Jalan ke kantor pos **1000 kali**, membawa satu surat setiap kali.
2. Masukkan surat ke **karung**. Kalau karung penuh, bawa sekali jalan. Di akhir hari, bawa karung yang setengah penuh.

Cara kedua jelas lebih cepat, karena biaya terbesar adalah **perjalanannya**, bukan suratnya. Di komputer, "perjalanan ke kantor pos" adalah **syscall**: panggilan ke kernel untuk benar-benar membaca/menulis file atau socket. Karungnya adalah **buffer**.

Package `bufio` menyediakan karung itu:

- `bufio.Writer` menampung tulisan kecil, lalu menulis ke tujuan dalam potongan besar.
- `bufio.Reader` membaca potongan besar sekaligus, lalu melayani pembacaan kecil dari memori.
- `bufio.Scanner` membaca per baris (atau per kata) di atas buffer itu.

Dan satu aturan dari analogi: **karung yang belum dibawa ke kantor pos belum terkirim.** Itulah `Flush`.

### Menulis dengan bufio.Writer

Kita hitung berapa kali `Write` sampai ke tujuan:

```go
type countW struct {
    calls int
    buf   bytes.Buffer
}

func (c *countW) Write(p []byte) (int, error) { c.calls++; return c.buf.Write(p) }

c := &countW{}
for i := 0; i < 1000; i++ {
    fmt.Fprintf(c, "baris %d\n", i)
}
fmt.Println("tanpa bufio:", c.calls, "Write")

c2 := &countW{}
bw := bufio.NewWriter(c2)
for i := 0; i < 1000; i++ {
    fmt.Fprintf(bw, "baris %d\n", i)
}
fmt.Println("sebelum Flush:", c2.calls, "Write,", c2.buf.Len(), "byte sampai, buffered", bw.Buffered())
bw.Flush()
fmt.Println("sesudah Flush:", c2.calls, "Write,", c2.buf.Len(), "byte sampai")
```

Output:

```
tanpa bufio: 1000 Write
sebelum Flush: 2 Write, 8192 byte sampai, buffered 1698
sesudah Flush: 3 Write, 9890 byte sampai
```

- Tanpa buffer: 1000 kali `Write`. Kalau tujuannya file atau socket, itu 1000 syscall.
- Dengan `bufio.Writer` (default 4096 byte): hanya 3 kali.
- **Sebelum `Flush`, 1698 byte terakhir masih di memori.** Kalau program berhenti di sini, data itu hilang.

### Lupa Flush: bug yang paling sering

```go
func writeReport(path string, rows []Row) error {
    f, err := os.Create(path)
    if err != nil {
        return err
    }
    defer f.Close()
    w := bufio.NewWriter(f)
    for _, r := range rows {
        fmt.Fprintf(w, "%s,%d\n", r.Name, r.Total)
    }
    return nil // BUG: lupa w.Flush(). File berisi kelipatan 4096 byte, sisanya hilang
}
```

Gejalanya licik: untuk laporan kecil (< 4 KB) file **kosong sama sekali**, untuk laporan besar file **terpotong** di tengah baris. Perbaikannya:

```go
    if err := w.Flush(); err != nil {
        return err
    }
    return f.Close()
```

`Flush` juga mengembalikan error. Error tulis yang terjadi saat buffer penuh disimpan di dalam `bufio.Writer` dan dikembalikan lagi oleh `Write`/`Flush` berikutnya, jadi memeriksa error `Flush` di akhir sudah menangkap semuanya.

### Membaca baris dengan bufio.Scanner

```go
sc := bufio.NewScanner(strings.NewReader("satu\ndua\r\ntiga"))
for sc.Scan() {
    fmt.Printf("%q\n", sc.Text())
}
fmt.Println(sc.Err())
```

Output:

```
"satu"
"dua"
"tiga"
<nil>
```

- `Scan()` maju ke baris berikutnya dan mengembalikan `false` saat habis atau error.
- `Text()` mengembalikan baris **tanpa** `\n` (dan tanpa `\r` sebelum `\n`, jadi file Windows aman).
- Baris terakhir tanpa newline tetap terbaca.
- **Selalu periksa `sc.Err()` setelah loop.** `Scan()` mengembalikan `false` baik saat selesai normal maupun saat error, dan hanya `Err()` yang membedakannya. EOF normal → `Err()` bernilai `nil`.

Untuk file: `sc := bufio.NewScanner(f)` dengan `f` dari `os.Open`. Memorinya tetap kecil berapa pun ukuran file, karena hanya satu buffer yang dipakai ulang.

### Batas 64 KB per baris

```go
long := strings.Repeat("x", 70*1024) + "\nok\n"
sc := bufio.NewScanner(strings.NewReader(long))
n := 0
for sc.Scan() {
    n++
}
fmt.Println("baris:", n, "err:", sc.Err())
```

Output:

```
baris: 0 err: bufio.Scanner: token too long
```

Secara default `Scanner` menolak baris lebih dari 64 KB (`bufio.MaxScanTokenSize`). Ini sering muncul di production: file log berisi satu baris JSON besar, atau CSV dengan kolom teks panjang. Kalau kamu lupa memeriksa `sc.Err()`, program **diam-diam berhenti** di baris itu dan sisa file tidak pernah diproses.

Solusinya, naikkan batas dengan `Buffer` **sebelum** `Scan` pertama:

```go
sc := bufio.NewScanner(strings.NewReader(long))
sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) // buffer awal 64 KB, boleh tumbuh sampai 1 MB
```

Output dengan perubahan itu:

```
baris: 2 err: <nil>
```

Batas tetap penting. Tanpa batas, satu baris raksasa (atau file tanpa newline sama sekali) membuat buffer tumbuh sampai memori habis.

### bytes.Buffer: buffer serbaguna di memori

`bytes.Buffer` adalah slice `[]byte` yang bisa ditulisi di belakang dan dibaca dari depan:

```go
b := bytes.NewBufferString("hello")
p := make([]byte, 2)
b.Read(p)
fmt.Println(string(p), b.String(), b.Len())
```

Output:

```
he llo 3
```

Membaca **mengonsumsi** data: setelah `Read`, `b` hanya berisi `llo`. `Reset()` mengosongkan buffer **tanpa membuang memorinya**, sehingga bisa dipakai ulang:

```go
var b bytes.Buffer
b.WriteString("hello")
fmt.Println(b.Len(), b.Cap())
b.Grow(1000)
b.Reset()
fmt.Println(b.Len(), b.Cap())
```

Output:

```
5 64
0 1024
```

Kapasitas 1024 tetap ada setelah `Reset`. Itulah dasar dari buffer pooling: pakai ulang memori daripada mengalokasi baru.

### Producer lebih cepat dari consumer

Bayangkan satu goroutine membaca baris dari file (cepat), dan goroutine lain mengirim tiap baris ke API eksternal (lambat). Kalau di antara keduanya ada antrian **tanpa batas** (slice yang terus di-`append`), antrian itu tumbuh sampai memori habis.

Solusinya: antrian **berbatas**. Di Go, itu channel ber-buffer:

```go
lines := make(chan string, 100) // paling banyak 100 baris menunggu
```

Kalau channel penuh, `lines <- s` **menunggu** sampai consumer mengambil satu. Producer otomatis melambat menyesuaikan consumer. Sifat ini namanya **backpressure**: tekanan dari hilir merambat ke hulu.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Syscall** | Panggilan ke kernel OS (`read`, `write`). Ada biaya tetap per panggilan. |
| **Buffer** | Memori penampung sementara agar data bisa dipindah dalam potongan besar. |
| **Flush** | Mengirim isi buffer ke tujuan sekarang juga. |
| **Token** | Satu potongan hasil `Scanner`: satu baris, satu kata, dll. |
| **Split function** | Fungsi yang menentukan cara `Scanner` memotong token (`ScanLines`, `ScanWords`). |
| **Pool** | Tempat menyimpan objek bekas pakai agar bisa dipakai ulang tanpa alokasi. |
| **`sync.Pool`** | Pool bawaan Go yang aman untuk concurrent dan bisa dikosongkan oleh GC. |
| **Backpressure** | Mekanisme yang membuat producer melambat saat consumer tertinggal. |
| **Bounded queue** | Antrian dengan kapasitas maksimum, misalnya channel ber-buffer. |
| **Throughput** | Jumlah data/pekerjaan per satuan waktu. |
| **Latency** | Waktu tunggu sampai satu data/pekerjaan selesai. Buffer besar bisa menaikkan throughput tapi juga latency. |
| **OOM** (out of memory) | Proses kehabisan memori dan dimatikan OS/container. |

### Cek pemahaman

**1.** Program menulis 100 baris kecil ke file lewat `bufio.Writer`, lalu `f.Close()` tanpa `Flush`. Apa isi file?

<details><summary>Jawaban</summary>

Kemungkinan besar **kosong**. 100 baris kecil muat di buffer 4096 byte, jadi belum ada satu pun `Write` ke file. `f.Close()` tidak tahu apa-apa tentang buffer milik `bufio.Writer`. Harus `w.Flush()` dulu (dan periksa errornya).

</details>

**2.** `for sc.Scan() { ... }` berhenti setelah 3000 baris dari file 10.000 baris, tanpa error yang terlihat. Apa yang kemungkinan terjadi?

<details><summary>Jawaban</summary>

Ada baris yang lebih dari 64 KB, sehingga `Scan` mengembalikan `false` dengan `sc.Err() == bufio.ErrTooLong`. Kode tidak memeriksa `sc.Err()` setelah loop. Perbaikannya: periksa `Err()`, dan naikkan batas dengan `sc.Buffer(...)` jika baris panjang memang sah.

</details>

**3.** Apa beda `b.Reset()` dengan `b = bytes.Buffer{}`?

<details><summary>Jawaban</summary>

`Reset` mengosongkan isi tapi **mempertahankan kapasitas** memori, sehingga tulisan berikutnya tidak perlu alokasi. `bytes.Buffer{}` membuat buffer baru tanpa memori, dan memori lama menjadi sampah untuk GC.

</details>

**4.** Kenapa channel tanpa buffer atau dengan buffer kecil justru bisa **lebih aman** daripada slice yang terus di-append sebagai antrian?

<details><summary>Jawaban</summary>

Karena channel berbatas memaksa producer menunggu saat penuh (backpressure), sehingga memori yang dipakai antrian punya batas atas. Slice yang terus di-append tidak pernah menahan producer, jadi jika consumer lebih lambat, memori tumbuh tanpa batas.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa buffering mempercepat: biaya syscall

Setiap `f.Write(p)` pada `*os.File` adalah syscall `write(2)`. Syscall punya biaya tetap: berpindah dari user mode ke kernel mode, validasi argumen, mengambil lock file, lalu kembali. Biaya tetap ini jauh lebih besar dari menyalin beberapa byte.

Percobaan sederhana: tulis 100.000 kali masing-masing 1 byte ke file sementara, langsung vs lewat `bufio.Writer`:

```go
for i := 0; i < 100_000; i++ {
    f.Write(data) // data = []byte("x")
}
// vs
bw := bufio.NewWriter(f2)
for i := 0; i < 100_000; i++ {
    bw.Write(data)
}
bw.Flush()
```

Hasil di satu kali percobaan (Go 1.26, darwin/arm64):

```
langsung: 225ms bufio: 555µs rasio 405
```

Sekitar **2 mikrodetik per syscall** dibanding beberapa nanodetik per `copy` ke buffer. Angka pastinya bergantung pada OS, hardware, dan jenis file (disk, pipe, socket), tapi rasio ratusan kali adalah hal yang umum. Di socket, setiap `write` kecil juga bisa menjadi paket TCP terpisah, sehingga dampaknya terasa di jaringan.

```
tanpa buffer:   app ──write(1B)──► kernel   ×100.000 syscall
dengan bufio:   app ──copy──► [ buf 4KB ] ──write(4KB)──► kernel   ×25 syscall
```

### Memilih ukuran buffer

| Ukuran | Kapan |
|---|---|
| 4 KB (default `bufio`) | Umumnya cukup: sama dengan ukuran page memori. |
| 32–64 KB | Menyalin file besar, streaming ke jaringan. `io.Copy` memakai 32 KB. |
| > 1 MB | Jarang memberi manfaat tambahan; memakan memori per koneksi. |

Ingat bahwa buffer ini **per koneksi/per goroutine**. Server dengan 10.000 koneksi dan buffer 1 MB per koneksi = 10 GB. Server HTTP Go memakai buffer baca/tulis 4 KB per koneksi untuk alasan ini.

Buffer juga menambah **latency**: data duduk di buffer sampai penuh atau di-flush. Untuk protokol interaktif (chat, server-sent events, log streaming), flush setelah setiap pesan, misalnya `http.Flusher` di handler SSE.

---

## 2. Di dalam bufio.Writer

Struktur disederhanakan:

```go
type Writer struct {
    err error     // error pertama yang terjadi (sticky)
    buf []byte    // buffer berukuran tetap
    n   int       // jumlah byte terisi di buf
    wr  io.Writer // tujuan
}
```

```
buf: [ d a t a . . . . . . . . . . . . ]
       ◄── n ──►◄──── Available() ────►
```

Algoritma `Write(p)` (lihat `$(go env GOROOT)/src/bufio/bufio.go`):

```go
func (b *Writer) Write(p []byte) (nn int, err error) {
    for len(p) > b.Available() && b.err == nil {
        var n int
        if b.Buffered() == 0 {
            // buffer kosong & p besar: tulis LANGSUNG, tanpa menyalin ke buffer
            n, b.err = b.wr.Write(p)
        } else {
            n = copy(b.buf[b.n:], p) // isi buffer sampai penuh
            b.n += n
            b.Flush()
        }
        nn += n
        p = p[n:]
    }
    if b.err != nil {
        return nn, b.err
    }
    n := copy(b.buf[b.n:], p) // sisa yang muat → tampung
    b.n += n
    nn += n
    return nn, nil
}
```

Tiga sifat penting:

1. **Penulisan besar melewati buffer.** Jika buffer kosong dan `p` lebih besar dari buffer, `p` ditulis langsung. Menyalin 1 MB ke buffer 4 KB sedikit demi sedikit hanya membuang waktu.
2. **Error bersifat sticky.** Setelah satu kali gagal, setiap `Write` dan `Flush` berikutnya langsung mengembalikan error yang sama. Kamu cukup memeriksa error `Flush` di akhir.
3. **`Flush` pada short write** mengembalikan `io.ErrShortWrite` jika tujuan menulis lebih sedikit tanpa error, lalu menggeser sisa data ke depan buffer.

Contoh sifat pertama, dengan buffer 16 byte:

```go
c := &countW{}
bw := bufio.NewWriterSize(c, 16)
bw.Write(make([]byte, 100))
fmt.Println("calls:", c.calls, "buffered:", bw.Buffered())
// calls: 1 buffered: 0
```

Soal 5 di latihan memintamu menulis versi sederhana dari `bufio.Writer` ini.

### bufio.Writer dan ReaderFrom

`bufio.Writer` mengimplementasikan `ReadFrom`, sehingga `io.Copy(bw, src)` membaca langsung ke buffer internal. Dan jika buffer kosong serta tujuan di bawahnya juga `ReaderFrom` (misalnya `*os.File`), ia meneruskan ke sana untuk jalur zero-copy.

---

## 3. bufio.Reader dan Scanner

### bufio.Reader

```go
br := bufio.NewReader(strings.NewReader("a\nb"))
for {
    line, err := br.ReadString('\n')
    fmt.Printf("%q %v\n", line, err)
    if err != nil {
        break
    }
}
```

Output:

```
"a\n" <nil>
"b" EOF
```

`ReadString` mengembalikan baris **termasuk** delimiter, dan pada baris terakhir tanpa newline mengembalikan data **bersama** `io.EOF` (kontrak yang sama seperti `Read`). `ReadString` tidak punya batas panjang, jadi untuk input tak tepercaya baris tanpa newline bisa memakan memori tanpa batas.

Method lain yang berguna:

| Method | Kegunaan |
|---|---|
| `Peek(n)` | Lihat n byte berikutnya tanpa mengonsumsi. Berguna untuk deteksi format (magic bytes gzip `1f 8b`). |
| `ReadByte`, `UnreadByte`, `ReadRune` | Parser per karakter. |
| `ReadSlice(delim)` | Seperti `ReadBytes` tapi mengembalikan slice **ke buffer internal** (tanpa alokasi, berlaku sampai pembacaan berikutnya). `ErrBufferFull` jika tidak ketemu. |
| `Discard(n)` | Lewati n byte. |

### bufio.Scanner dari dalam

```
Scanner
 ┌──────────────────────────────────────────────┐
 │ buf: [ ....sudah dipakai.... | belum diproses | kosong ] │
 │                              ▲start           ▲end      │
 └──────────────────────────────────────────────┘
  Scan():
   1. panggil split(buf[start:end], atEOF)
   2. jika split minta data lagi:
        - geser data belum diproses ke depan buf
        - jika buf penuh: gandakan ukuran (maks maxTokenSize) atau ErrTooLong
        - baca dari reader ke ruang kosong
   3. token = slice dari buf → Bytes()
```

Konsekuensi yang perlu diingat:

- **Buffer mulai dari 4096 byte** dan digandakan sampai `maxTokenSize` (default 64 KB).
- **Batas efektif sedikit lebih kecil dari `max`.** Hasil percobaan dengan `sc.Buffer(nil, 10)`: baris 9 karakter berhasil, baris 10 karakter gagal dengan `token too long`, baik ada newline maupun tidak. Jadi kalau kamu ingin mengizinkan baris sampai N byte, berikan `max` minimal N+1 (dan ingat `\r` pada file Windows ikut menghabiskan satu byte).
- **`Bytes()` menunjuk ke buffer internal.** Isinya ditimpa pada `Scan` berikutnya. `Text()` membuat salinan string, jadi aman disimpan.

### Jebakan: menyimpan sc.Bytes()

```go
sc := bufio.NewScanner(iotest.HalfReader(strings.NewReader("aaa\nbbb\nccc\n")))
sc.Buffer(make([]byte, 8), 8)
var saved [][]byte
for sc.Scan() {
    saved = append(saved, sc.Bytes()) // BUG: menyimpan slice ke buffer yang dipakai ulang
}
fmt.Printf("%q\n", saved)
```

Output:

```
["ccc" "bbb" "ccc"]
```

Hasilnya bergantung pada bagaimana data tiba dan kapan buffer digeser, sehingga bug ini sering lolos test kecil lalu merusak data di file besar. Perbaikannya: `bytes.Clone(sc.Bytes())`, atau `sc.Text()` jika kamu butuh string. Kalau kamu hanya memproses baris di dalam loop (parse lalu buang), `Bytes()` tanpa salinan justru pilihan paling hemat.

### Split function kustom

```go
sc.Split(bufio.ScanWords) // per kata
sc.Split(bufio.ScanRunes) // per karakter UTF-8
```

Kamu bisa menulis split sendiri, misalnya memotong di `;` atau membaca record berawalan panjang. Signature-nya `func(data []byte, atEOF bool) (advance int, token []byte, err error)`. Kembalikan `0, nil, nil` untuk meminta data lagi.

### Membaca file besar baris per baris: ringkasan pilihan

| Kebutuhan | Pilihan |
|---|---|
| Baris normal (< 64 KB), butuh isi baris | `bufio.Scanner` + `sc.Err()` |
| Baris bisa panjang tapi ada batas wajar | `Scanner` + `sc.Buffer(buf, max)` |
| Baris tanpa batas yang diketahui, input tepercaya | `bufio.Reader.ReadString('\n')` |
| Hanya menghitung baris/byte | Loop `Read` 64 KB + `bytes.Count` |
| JSON per baris (NDJSON) | `json.NewDecoder(r)` langsung, tanpa Scanner (topik berikutnya) |

Semua pilihan ini memakai memori konstan. Yang **tidak** boleh untuk file besar: `os.ReadFile` lalu `strings.Split(string(data), "\n")`. Itu memuat file utuh, menyalinnya ke string, lalu membuat slice header untuk setiap baris: kira-kira 2–3 kali ukuran file di memori.

---

## 4. bytes.Buffer dari dalam

```go
type Buffer struct {
    buf      []byte // isi: buf[off:len(buf)] adalah data yang belum dibaca
    off      int    // posisi baca
    lastRead readOp // untuk UnreadByte/UnreadRune
}
```

```
buf:  [ sudah dibaca | belum dibaca      | kapasitas kosong ]
      0             off              len(buf)            cap(buf)
```

- **Write** menambah di `len(buf)`. Jika kapasitas kurang, `grow` dulu mencoba **menggeser** data belum dibaca ke depan (memakai ulang ruang yang sudah dibaca), dan baru mengalokasi jika tetap tidak cukup (kira-kira 2× kapasitas).
- **Read** memajukan `off`. Saat semua data sudah terbaca, `Read` otomatis memanggil `Reset()` sehingga ruang dipakai ulang.
- **Alokasi pertama** untuk tulisan kecil adalah 64 byte (`smallBufferSize`), itu sebabnya `Cap()` di contoh Dasar menunjukkan 64.
- **Reset** = `buf = buf[:0]; off = 0`. Memori tidak dibebaskan.

### Jebakan: Bytes() berbagi memori

```go
var b bytes.Buffer
b.WriteString("abc")
view := b.Bytes()
b.Reset()
b.WriteString("XYZ")
fmt.Println(string(view)) // XYZ
```

`Bytes()` mengembalikan slice ke memori internal, bukan salinan. Setelah `Reset` dan tulisan baru, isi `view` ikut berubah. Ini sangat sering terjadi bersama pool: kamu mengambil `buf.Bytes()`, mengembalikan buffer ke pool, lalu request lain menimpa datanya. Aturan: **jangan pakai hasil `Bytes()` setelah buffer dimodifikasi atau dikembalikan ke pool**. Butuh lebih lama? `bytes.Clone(b.Bytes())` atau `b.String()` (yang menyalin).

### Jebakan: buffer yang tidak pernah menyusut

`bytes.Buffer` tidak pernah mengembalikan memori. Satu request dengan body 100 MB membuat buffer berkapasitas 100 MB, dan `Reset` mempertahankan semuanya. Kalau buffer itu disimpan di struct berumur panjang (atau di pool), 100 MB itu tertahan selamanya. Bagian berikutnya membahas cara mencegahnya.

---

## 5. sync.Pool untuk buffer

Di hot path (misalnya encoding response di setiap request), mengalokasi `bytes.Buffer` baru per request membebani GC. `sync.Pool` menyimpan buffer bekas agar bisa dipakai ulang:

```go
var bufPool = sync.Pool{
    New: func() any { return new(bytes.Buffer) },
}

func render(w io.Writer, data any) error {
    buf := bufPool.Get().(*bytes.Buffer)
    buf.Reset()
    defer bufPool.Put(buf)

    if err := json.NewEncoder(buf).Encode(data); err != nil {
        return err
    }
    _, err := w.Write(buf.Bytes()) // dipakai SEBELUM Put (defer jalan setelah ini)
    return err
}
```

### Cara kerja sync.Pool

```
             P0                      P1                      P2
     ┌───────────────┐       ┌───────────────┐       ┌───────────────┐
     │ private: obj  │       │ private: nil  │       │ private: obj  │
     │ shared: [...] │◄─curi─│ shared: [ ]   │       │ shared: [...] │
     └───────────────┘       └───────────────┘       └───────────────┘
          per-P (prosesor logis), hampir tanpa lock

  GC #1: semua isi pool → "victim cache"
  GC #2: victim cache dibuang
```

- Penyimpanan **per-P** (per prosesor logis scheduler), sehingga Get/Put hampir tanpa kontensi.
- Jika P lokal kosong, `Get` mencoba mencuri dari P lain, lalu victim cache, lalu memanggil `New`.
- Isi pool **dibersihkan oleh GC** (bertahan satu siklus lewat victim cache sejak Go 1.13). Pool bukan cache: kamu tidak boleh bergantung pada objek tertentu tetap ada.
- Di bawah `-race`, `Put` sengaja membuang sekitar 1 dari 4 objek secara acak, supaya kode yang diam-diam bergantung pada "pasti dapat objek yang sama" ketahuan.

### Jebakan: buffer raksasa kembali ke pool

Bayangkan 99,9% response berukuran 2 KB, tapi sesekali ada export 50 MB. Buffer yang dipakai export tumbuh menjadi 50 MB dan dikembalikan ke pool. Sekarang pool berisi buffer 50 MB yang akan dipakai request 2 KB berikutnya, dan memori 50 MB itu **tidak pernah dilepas** selama pool terus dipakai: buffer itu terus beredar Get → Put di antara siklus GC, sehingga tidak pernah sempat dibuang. Dengan banyak P, bisa ada beberapa buffer raksasa sekaligus.

Ini bukan teori: stdlib sendiri pernah kena masalah ini (issue golang/go#23199) dan `fmt` sekarang membuang buffer yang terlalu besar sebelum dikembalikan ke pool:

```go
// $(go env GOROOT)/src/fmt/print.go
if cap(p.buf) > 64*1024 {
    p.buf = nil
} else {
    p.buf = p.buf[:0]
}
```

Pola yang sama untuk kode kamu:

```go
const maxPooledCap = 64 << 10

func putBuf(b *bytes.Buffer) {
    if b.Cap() > maxPooledCap {
        return // biarkan GC yang mengurus
    }
    b.Reset()
    bufPool.Put(b)
}
```

### Aturan sync.Pool

1. **Selalu Reset** objek sebelum dipakai (atau sebelum Put). Jangan bocorkan data request A ke request B.
2. **Jangan pakai objek setelah Put.** Termasuk slice dari `buf.Bytes()`.
3. **Buang objek yang terlalu besar.** Objek di pool sebaiknya berukuran kira-kira seragam.
4. **Simpan pointer** (`*bytes.Buffer`, `*[]byte`), bukan nilai. `pool.Put([]byte)` mengalokasi saat slice dikonversi ke `any`. Itu sebabnya stdlib memakai `*[]byte`.
5. **Ukur dulu.** Pool menambah kerumitan. Pakai hanya jika profil menunjukkan alokasi di hot path benar-benar mahal.

---

## 6. Backpressure

Setiap pipeline punya tahap paling lambat. Pertanyaannya: apa yang terjadi pada data yang menunggu di depan tahap itu?

```
 producer (cepat)  ──►  [ antrian ]  ──►  consumer (lambat)
   10.000/detik                              100/detik

 antrian tanpa batas: tumbuh 9.900 item/detik → OOM
 antrian berbatas:    penuh → producer menunggu → laju producer = 100/detik
```

### Channel berbatas

```go
func produce(ctx context.Context, src *bufio.Scanner, out chan<- string) error {
    defer close(out)
    for src.Scan() {
        select {
        case out <- src.Text(): // blok jika channel penuh → backpressure
        case <-ctx.Done():
            return ctx.Err()    // consumer menyerah: jangan blok selamanya
        }
    }
    return src.Err()
}

lines := make(chan string, 64) // batas memori: 64 baris
go produce(ctx, sc, lines)
for line := range lines {
    callSlowAPI(line)
}
```

Hal yang harus diperhatikan:

- **Ukuran buffer channel bukan untuk "mempercepat".** Buffer hanya meredam lonjakan sesaat. Jika consumer rata-rata lebih lambat, buffer sebesar apa pun akan penuh, dan throughput tetap ditentukan consumer.
- **Selalu sediakan jalan keluar** (`ctx.Done()`) di sisi send. Tanpa itu, jika consumer berhenti (error, timeout), producer blok selamanya dan goroutine bocor.
- **Siapa yang menutup channel:** producer, satu-satunya pengirim.

### io.Pipe: backpressure di level byte

`io.Pipe` (topik sebelumnya) tidak punya buffer sama sekali: `Write` menunggu sampai `Read` mengambil semuanya. Ini backpressure paling ketat. Saat meng-upload `GzipStream(file)` ke jaringan yang lambat, goroutine gzip otomatis hanya membaca file secepat jaringan mengirim, dan memori tetap konstan.

### Alternatif saat tidak boleh menunggu

Kadang producer **tidak boleh** diperlambat (misalnya handler HTTP yang mengirim event analytics). Pilihannya:

| Strategi | Cara | Konsekuensi |
|---|---|---|
| Block (backpressure) | `out <- v` | Producer melambat. Latency naik. |
| Drop terbaru | `select { case out <- v: default: dropped++ }` | Data hilang, tapi producer tidak pernah tertahan. Hitung yang di-drop! |
| Drop terlama | Ring buffer, timpa yang paling lama | Cocok untuk metrik/status terbaru. |
| Timeout | `select` dengan `time.After` / ctx deadline | Gagal cepat dan beri tahu pemanggil (misalnya HTTP 503). |
| Batasi di pintu masuk | Rate limiter, semaphore, `MaxConns` | Tolak pekerjaan baru sebelum masuk ke sistem. |

Yang **tidak** boleh: antrian tanpa batas yang diam-diam tumbuh. Itu hanya menunda OOM.

---

## 7. Checklist best practice

1. **Bungkus file/socket dengan `bufio`** jika kamu melakukan banyak tulisan atau bacaan kecil.
2. **Selalu `Flush` dan periksa errornya**, sebelum `Close`.
3. **Selalu periksa `sc.Err()`** setelah loop `Scan`.
4. **Naikkan batas Scanner dengan sadar**: `sc.Buffer(buf, max)` dengan `max` > panjang baris terpanjang yang sah, tetap ada batas.
5. **Salin `sc.Bytes()` / `buf.Bytes()`** jika data perlu hidup setelah Scan/Reset berikutnya.
6. **`Reset` untuk memakai ulang**, tapi ingat `bytes.Buffer` tidak pernah menyusut.
7. **Di `sync.Pool`: Reset, jangan pakai setelah Put, buang yang raksasa, simpan pointer.**
8. **Antrian harus berbatas.** Pilih secara sadar: block, drop, atau timeout.
9. **Setiap send yang bisa blok butuh jalan keluar** (`ctx.Done()`).
10. **Ukur dulu sebelum mengoptimasi** buffer dan pool: `go test -bench . -benchmem` dan pprof.

---

## Ringkasan

- Syscall punya biaya tetap besar; buffering mengubah ribuan syscall kecil menjadi beberapa syscall besar.
- `bufio.Writer` menampung sampai penuh atau `Flush`. Lupa `Flush` = data hilang. Errornya sticky, cukup periksa di `Flush`.
- `bufio.Scanner` membaca per baris dengan batas default 64 KB; naikkan dengan `Buffer` (max harus lebih besar dari baris terpanjang) dan selalu periksa `Err()`.
- `Scanner.Bytes()` dan `bytes.Buffer.Bytes()` menunjuk ke memori internal yang dipakai ulang.
- `bytes.Buffer` = `buf` + `off`; `Reset` mempertahankan kapasitas dan tidak pernah menyusut.
- `sync.Pool` mengurangi alokasi di hot path, dikosongkan GC, dan harus menolak buffer raksasa.
- Backpressure: antrian berbatas (channel, `io.Pipe`) membuat producer mengikuti laju consumer. Selalu sediakan jalan keluar lewat context.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
