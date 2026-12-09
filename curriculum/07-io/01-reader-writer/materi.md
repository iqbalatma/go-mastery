# io.Reader & io.Writer: Komposisi

Hampir semua data di backend Go mengalir lewat dua interface kecil: request body (`io.ReadCloser`), response (`http.ResponseWriter` adalah `io.Writer`), file, koneksi database, gzip, hash, upload ke S3. Karena semuanya bicara "bahasa" yang sama, kamu bisa **menyambungkan** potongan-potongan kecil seperti pipa air: baca dari file, hitung hash sambil jalan, kompres, lalu kirim ke jaringan, tanpa pernah memuat seluruh file ke memori. Topik ini membahas kontrak kedua interface itu dengan teliti, karena bug I/O hampir selalu berasal dari **salah membaca kontrak**: menganggap `Read` selalu mengisi buffer penuh, mengabaikan data yang datang bersama `io.EOF`, atau mengabaikan error dari `Close`.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis loop `Read` yang benar dan tahu arti `n` dan `err` yang dikembalikan.
- **(Dasar)** Memakai `io.Copy`, `io.ReadAll`, `io.ReadFull`, dan `strings.NewReader`/`bytes.Buffer` untuk pekerjaan sehari-hari.
- **(Dasar)** Menyambungkan reader dan writer dengan `io.MultiWriter`, `io.TeeReader`, dan `io.LimitReader`.
- Menjelaskan kenapa `io.Copy` kadang tidak memakai buffer sama sekali (`WriterTo`/`ReaderFrom`).
- Memakai `io.Pipe` untuk menyambungkan kode yang "ingin menulis" dengan kode yang "ingin membaca", termasuk propagasi error.
- Membungkus reader/writer sendiri (menghitung byte, menghitung hash saat upload, gzip) tanpa melanggar kontrak.
- Menangani error `Close` dengan benar, terutama pada writer yang menulis data terakhirnya saat `Close`.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: keran dan ember

Bayangkan sebuah **keran** dan sebuah **ember**:

- `io.Reader` adalah keran. Kamu menyodorkan gelas (buffer `[]byte`), keran mengisinya **sebagian atau penuh**, lalu memberi tahu berapa banyak yang masuk. Kalau airnya habis, keran bilang "habis" (`io.EOF`).
- `io.Writer` adalah ember. Kamu menuangkan isi gelas ke ember, ember memberi tahu berapa banyak yang berhasil masuk.

Definisinya sangat kecil:

```go
type Reader interface {
    Read(p []byte) (n int, err error)
}

type Writer interface {
    Write(p []byte) (n int, err error)
}
```

Yang penting dari analogi ini: **keran tidak berjanji mengisi gelas sampai penuh.** Koneksi jaringan bisa memberi 3 byte sekarang dan 1000 byte nanti. Kode yang benar selalu melihat `n`.

### Membaca dengan loop

```go
r := strings.NewReader("halo dunia")
buf := make([]byte, 4)
for {
    n, err := r.Read(buf)
    fmt.Printf("n=%d data=%q err=%v\n", n, buf[:n], err)
    if err == io.EOF {
        break
    }
}
```

Output:

```
n=4 data="halo" err=<nil>
n=4 data=" dun" err=<nil>
n=2 data="ia" err=<nil>
n=0 data="" err=EOF
```

Perhatikan tiga hal:

1. Data yang valid hanya `buf[:n]`, **bukan** `buf`. Di putaran ketiga, `buf` masih berisi sisa "un" dari putaran sebelumnya di posisi 2 dan 3.
2. `io.EOF` bukan kegagalan. Itu sinyal "datanya sudah habis".
3. Loop di atas belum sempurna untuk semua reader. Ada reader yang mengembalikan data **dan** `io.EOF` sekaligus. Kita bahas di bawah.

### Aturan emas: proses n dulu, baru lihat err

Beberapa reader mengembalikan byte terakhir bersamaan dengan `io.EOF`:

```go
r := iotest.DataErrReader(strings.NewReader("abc")) // reader "nakal" dari testing/iotest
b := make([]byte, 10)
n, err := r.Read(b)
fmt.Printf("n=%d data=%q err=%v\n", n, b[:n], err)
```

Output:

```
n=3 data="abc" err=EOF
```

Kalau kodemu menulis `if err != nil { return }` **sebelum** memakai `b[:n]`, tiga byte "abc" hilang. Pola yang benar:

```go
for {
    n, err := r.Read(buf)
    if n > 0 {
        proses(buf[:n]) // 1. pakai datanya dulu
    }
    if err == io.EOF {
        break // 2. habis, bukan error
    }
    if err != nil {
        return err // 3. error sungguhan
    }
}
```

Kabar baiknya, kamu jarang perlu menulis loop ini sendiri. Fungsi bawaan sudah menanganinya.

### Fungsi bantu yang paling sering dipakai

```go
data, err := io.ReadAll(r)          // baca semua sampai EOF ke memori
n, err := io.Copy(dst, src)         // salin semua dari src ke dst, sedikit demi sedikit
n, err := io.ReadFull(r, buf)       // isi buf SAMPAI PENUH, atau error
n, err := io.WriteString(w, "teks") // tulis string ke writer
```

`io.ReadAll` mengembalikan `err == nil` saat berhasil membaca sampai habis. EOF sudah "ditelan", karena memang itu tujuannya.

`io.Copy` adalah cara paling umum untuk memindahkan data tanpa memuat semuanya ke memori:

```go
n, err := io.Copy(os.Stdout, strings.NewReader("disalin ke stdout\n"))
fmt.Println(n, err)
```

Output:

```
disalin ke stdout
18 <nil>
```

`io.ReadFull` dipakai saat kamu butuh **tepat** sejumlah byte, misalnya header biner 4 byte:

```go
b4 := make([]byte, 4)
n, err := io.ReadFull(strings.NewReader("ab"), b4)
fmt.Println(n, err)
n, err = io.ReadFull(strings.NewReader(""), b4)
fmt.Println(n, err)
```

Output:

```
2 unexpected EOF
0 EOF
```

Kalau tidak ada byte sama sekali → `io.EOF`. Kalau hanya sebagian → `io.ErrUnexpectedEOF`. Perbedaan ini berguna: EOF di awal record berarti "data selesai dengan rapi", sedangkan EOF di tengah record berarti "data terpotong".

### Sumber dan tujuan di memori

Untuk test dan kode sehari-hari, kamu akan sering memakai:

| Tipe | Peran |
|---|---|
| `strings.NewReader(s)` | Reader dari string |
| `bytes.NewReader(b)` | Reader dari `[]byte` |
| `*bytes.Buffer` | Reader **dan** Writer: tulis ke dalamnya, lalu baca lagi |
| `*strings.Builder` | Writer yang hasil akhirnya string (`.String()`) |
| `io.Discard` | Writer yang membuang semua data (seperti `/dev/null`) |

```go
var buf bytes.Buffer
fmt.Fprintf(&buf, "user=%s id=%d", "andi", 7) // bytes.Buffer adalah io.Writer
fmt.Println(buf.String())                      // user=andi id=7
```

Inilah kekuatan interface: `fmt.Fprintf` tidak tahu apakah ia menulis ke file, ke jaringan, atau ke buffer di memori.

### Menyambung pipa: Multi, Tee, Limit

```go
mr := io.MultiReader(strings.NewReader("satu "), strings.NewReader("dua "), strings.NewReader("tiga"))
all, _ := io.ReadAll(mr)
fmt.Println(string(all))

var b1, b2 bytes.Buffer
mw := io.MultiWriter(&b1, &b2)
fmt.Fprint(mw, "sama")
fmt.Println(b1.String(), b2.String())

lr := io.LimitReader(strings.NewReader("0123456789"), 4)
all, err := io.ReadAll(lr)
fmt.Printf("%q %v\n", all, err)
```

Output:

```
satu dua tiga
sama sama
"0123" <nil>
```

- `io.MultiReader` menyambung beberapa reader berurutan, seperti `cat a b c`.
- `io.MultiWriter` menyalin setiap tulisan ke semua writer, seperti `tee`.
- `io.LimitReader` berhenti setelah N byte. Perhatikan: ia **diam-diam** mengembalikan EOF, bukan error. Kamu tidak tahu apakah datanya memang 4 byte atau terpotong.
- `io.TeeReader(r, w)` mengembalikan reader yang setiap kali dibaca, juga menulis byte yang sama ke `w`. Dipakai untuk "mengintip" aliran data, misalnya menghitung hash sambil membaca.

### Close: jangan lupa, dan jangan abaikan

Banyak reader/writer memegang sumber daya (file descriptor, koneksi). Mereka mengimplementasikan `io.Closer`:

```go
type Closer interface {
    Close() error
}
```

```go
f, err := os.Open("data.csv")
if err != nil {
    return err
}
defer f.Close() // untuk FILE YANG DIBACA, mengabaikan error Close umumnya aman
```

Untuk **writer**, ceritanya berbeda. Banyak writer baru benar-benar menulis data terakhir saat `Close` (gzip menulis footer, file mungkin baru gagal flush ke disk). Kita bahas polanya di Pendalaman bagian 8.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Reader / Writer** | Apa pun yang punya method `Read` / `Write` dengan signature di atas. |
| **Buffer** | Potongan memori (`[]byte`) tempat data ditampung sementara. |
| **EOF** (end of file) | Sinyal "data habis". Di Go berupa nilai `io.EOF`. |
| **Short read** | `Read` mengembalikan lebih sedikit byte dari `len(p)`. Normal dan sah. |
| **Short write** | `Write` menulis lebih sedikit dari `len(p)`. **Wajib** disertai error. |
| **Streaming** | Memproses data sedikit demi sedikit tanpa memuat semuanya ke memori. |
| **Wrapper / decorator** | Tipe yang membungkus reader/writer lain dan menambah perilaku (hitung, hash, kompres). |
| **Syscall** | Panggilan ke kernel OS (misalnya `read()` dan `write()` pada file/socket). Relatif mahal. |
| **Zero-copy** | Data dipindahkan tanpa disalin lewat buffer di program kita, misalnya `sendfile` di Linux. |
| **Backpressure** | Penulis otomatis tertahan bila pembaca lebih lambat. `io.Pipe` punya sifat ini. |
| **Sentinel error** | Error yang dibandingkan identitasnya, seperti `io.EOF` dan `io.ErrUnexpectedEOF`. |

### Cek pemahaman

**1.** `n, err := r.Read(buf)` mengembalikan `n=5, err=io.EOF`. Apa yang harus kamu lakukan dengan 5 byte itu?

<details><summary>Jawaban</summary>

Memprosesnya seperti biasa. Kontrak `io.Reader` mengizinkan data terakhir datang bersama `io.EOF`. Selalu proses `buf[:n]` jika `n > 0` sebelum memeriksa `err`.

</details>

**2.** `len(buf)` 1024 dan `Read` mengembalikan `n=10, err=nil`. Apakah datanya pasti habis?

<details><summary>Jawaban</summary>

Tidak. Itu *short read* yang sah. Reader hanya memberikan yang tersedia saat itu (misalnya paket jaringan baru tiba 10 byte). Data habis hanya ditandai dengan `io.EOF`.

</details>

**3.** Kamu perlu membaca header biner tepat 8 byte. Fungsi apa yang dipakai, dan apa artinya jika ia mengembalikan `io.ErrUnexpectedEOF`?

<details><summary>Jawaban</summary>

`io.ReadFull(r, buf[:8])`. `io.ErrUnexpectedEOF` berarti sumber habis setelah sebagian byte terbaca, jadi datanya terpotong (bukan selesai dengan rapi).

</details>

**4.** Kenapa `io.LimitReader(body, 1<<20)` saja tidak cukup untuk menolak upload yang lebih besar dari 1 MB?

<details><summary>Jawaban</summary>

Karena `LimitReader` hanya berhenti dengan `io.EOF` setelah 1 MB. Kode pembaca mengira datanya memang 1 MB dan memproses data yang terpotong tanpa tahu. Untuk menolak, kamu harus mendeteksi bahwa masih ada byte setelah batas (contohnya `http.MaxBytesReader`, atau Soal 4 di latihan).

</details>

**5.** Apa yang dicetak?

```go
var b1, b2 bytes.Buffer
w := io.MultiWriter(&b1, &b2)
io.WriteString(w, "x")
fmt.Println(b1.Len() + b2.Len())
```

<details><summary>Jawaban</summary>

`2`. Setiap tulisan ke `MultiWriter` diteruskan ke semua writer di dalamnya.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa interface sekecil ini

`io.Reader` hanya punya satu method, dan itu disengaja. Prinsip Go: *"The bigger the interface, the weaker the abstraction."* Karena syaratnya sangat ringan, ratusan tipe di stdlib dan ribuan di luar stdlib bisa menjadi Reader:

```
             io.Reader
                 ▲
   ┌──────┬──────┼───────┬──────────┬─────────────┬──────────────┐
 *os.File  net.Conn  *bytes.Reader  *gzip.Reader  http.Request.Body  *tar.Reader ...
```

Desain lainnya: **pemanggil yang menyediakan buffer** (`Read(p []byte)`). Bandingkan dengan desain "reader mengembalikan slice baru" (`Read() ([]byte, error)`): itu memaksa alokasi di setiap panggilan. Dengan `Read(p)`, pemanggil bisa memakai ulang satu buffer untuk jutaan pembacaan, dan GC tidak terbebani.

Konsekuensinya, kamu bisa menulis fungsi yang menerima **interface paling kecil yang dibutuhkan**:

```go
// buruk: hanya bisa dipakai dengan file
func ParseCSV(f *os.File) ([]Row, error)

// baik: bisa dipakai dengan file, request body, gzip, string di test
func ParseCSV(r io.Reader) ([]Row, error)
```

Ini juga yang membuat kode mudah di-test: di test cukup `ParseCSV(strings.NewReader("a,b\n1,2"))`.

---

## 2. Kontrak Read, kalimat demi kalimat

Dokumentasi `io.Reader` panjang dan setiap kalimatnya penting. Ringkasannya:

| Kontrak | Akibat untuk kode kamu |
|---|---|
| `0 <= n <= len(p)` | Jangan anggap `n == len(p)`. |
| Read boleh memakai **seluruh** `p` sebagai ruang kerja, bahkan jika `n < len(p)` | Isi `p[n:]` tidak bermakna; jangan dibaca. |
| Jika ada data tersedia tapi kurang dari `len(p)`, Read **lazimnya** langsung mengembalikan yang ada, tidak menunggu | Short read normal untuk socket/pipe. |
| Setelah membaca `n > 0` lalu menemui EOF/error, Read boleh mengembalikan `(n, err)` **atau** `(n, nil)` lalu `(0, err)` di panggilan berikutnya | Proses `n` dulu, baru `err`. |
| Implementasi **tidak dianjurkan** mengembalikan `(0, nil)` kecuali `len(p) == 0` | `(0, nil)` artinya "tidak terjadi apa-apa", bukan EOF. Pemanggil harus mencoba lagi. |
| Implementasi **tidak boleh** menyimpan `p` | Buffer milik pemanggil; boleh dipakai ulang setelah Read kembali. |

### Jebakan: mengabaikan n

```go
// SALAH: menganggap buffer penuh
buf := make([]byte, 512)
conn.Read(buf)
header := parseHeader(buf) // mungkin baru 20 byte yang valid, sisanya nol
```

Di localhost test ini lulus, karena paket datang sekaligus. Di production dengan jaringan lambat, `Read` mengembalikan potongan kecil dan `parseHeader` membaca sampah. Perbaikannya: `io.ReadFull(conn, buf)` jika kamu butuh tepat 512 byte.

### Jebakan: (0, nil) tak berujung

Reader yang terus mengembalikan `(0, nil)` membuat `io.ReadAll` dan `io.Copy` **berputar selamanya** (100% CPU). `bufio.Reader` punya pertahanan: setelah 100 kali berturut-turut `(0, nil)` ia menyerah dengan `io.ErrNoProgress`. Jika kamu menulis reader sendiri, jangan pernah mengembalikan `(0, nil)` saat `len(p) > 0`.

### Mengetes reader sendiri: `testing/iotest`

Package `testing/iotest` berisi reader "nakal" untuk menguji ketahanan kodemu:

| Fungsi | Perilaku |
|---|---|
| `iotest.OneByteReader(r)` | Setiap Read hanya mengembalikan 1 byte. Menguji asumsi "buffer penuh". |
| `iotest.HalfReader(r)` | Setiap Read mengembalikan separuh dari yang diminta. |
| `iotest.DataErrReader(r)` | Byte terakhir dikembalikan **bersama** EOF. |
| `iotest.TimeoutReader(r)` | Read kedua mengembalikan `iotest.ErrTimeout`. |
| `iotest.ErrReader(err)` | Selalu `(0, err)`. |
| `iotest.TestReader(r, content)` | Memeriksa reader **buatanmu** mematuhi kontrak (termasuk `ReadAt`/`Seek` jika ada). |

Jalankan parser kamu dengan `OneByteReader` dan `DataErrReader`. Kalau masih benar, besar kemungkinan ia benar di jaringan sungguhan.

---

## 3. Kontrak Write

Kontrak Write lebih ketat daripada Read:

- `Write` harus mengembalikan **error non-nil jika `n < len(p)`**. Tidak ada "short write" diam-diam.
- `Write` tidak boleh mengubah isi `p`, bahkan sementara.
- `Write` tidak boleh menyimpan `p` setelah kembali. Kalau writer perlu menyimpan datanya (misalnya buffering), ia harus **menyalin**.

Akibatnya pemanggil cukup memeriksa `err`. `io.Copy` tetap waspada: jika writer mengembalikan `n < len(p)` tanpa error, ia mengubahnya menjadi `io.ErrShortWrite`:

```go
type shortW struct{}

func (shortW) Write(p []byte) (int, error) { return len(p) - 1, nil } // melanggar kontrak

_, err := io.Copy(shortW{}, strings.NewReader("abc"))
fmt.Println(err) // short write
```

### Jebakan: writer yang menyimpan p

```go
type collector struct{ chunks [][]byte }

func (c *collector) Write(p []byte) (int, error) {
    c.chunks = append(c.chunks, p) // BUG: menyimpan buffer milik pemanggil
    return len(p), nil
}
```

`io.Copy` memakai **satu** buffer 32 KB berulang-ulang. Semua elemen `c.chunks` akan menunjuk ke buffer yang sama, dan isinya adalah data dari putaran terakhir. Perbaikannya: `append(c.chunks, bytes.Clone(p))`.

---

## 4. Di dalam io.Copy: buffer 32 KB dan fast path

Versi disederhanakan dari `io.copyBuffer` (lihat `$(go env GOROOT)/src/io/io.go`):

```go
func copyBuffer(dst Writer, src Reader, buf []byte) (written int64, err error) {
    if wt, ok := src.(WriterTo); ok {   // 1. sumber tahu cara menulis dirinya sendiri
        return wt.WriteTo(dst)
    }
    if rf, ok := dst.(ReaderFrom); ok { // 2. tujuan tahu cara menyedot dari reader
        return rf.ReadFrom(src)
    }
    if buf == nil {
        buf = make([]byte, 32*1024)     // 3. jalan umum: buffer 32 KB
    }
    for {
        nr, er := src.Read(buf)
        if nr > 0 {
            nw, ew := dst.Write(buf[0:nr])
            // ... cek ew, cek nw != nr → ErrShortWrite
            written += int64(nw)
        }
        if er != nil {
            if er != EOF { err = er }
            break
        }
    }
    return written, err
}
```

```
 jalan umum:      src ──Read──► [ buf 32KB ] ──Write──► dst
 WriterTo:        src.WriteTo(dst)   (src menulis langsung dari memorinya)
 ReaderFrom:      dst.ReadFrom(src)  (dst membaca langsung ke memorinya / kernel)
```

Kenapa ini penting:

| Kombinasi | Yang terjadi |
|---|---|
| `strings.Reader` / `bytes.Reader` → apa pun | `WriteTo`: satu `Write` berisi seluruh data, tanpa buffer perantara. |
| apa pun → `*bytes.Buffer` | `ReadFrom`: buffer tumbuh dan membaca langsung ke dalam memorinya. |
| apa pun → `io.Discard` | `ReadFrom` dengan buffer dari pool internal. |
| `*os.File` → `net.TCPConn` (Linux) | `ReadFrom` pada koneksi TCP memakai `sendfile`/`splice`: data tidak pernah melewati user space. |
| `*os.File` → `*os.File` (Linux) | `copy_file_range`: kernel menyalin langsung. |

Detail zero-copy ini bergantung pada OS. Di macOS jalurnya berbeda, tapi kodemu tidak perlu berubah: `io.Copy` memilih jalur terbaik secara otomatis.

### Jebakan: wrapper menyembunyikan fast path

Kalau kamu membungkus `*os.File` dalam struct sendiri yang hanya punya `Read`, type assertion `src.(WriterTo)` gagal dan `io.Copy` kembali ke jalan umum. Biasanya tidak masalah, tapi untuk server file besar, kehilangan `sendfile` itu terasa. Karena itu `io.NopCloser` sejak Go 1.20 mengembalikan tipe yang **tetap** mengimplementasikan `WriterTo` jika reader di dalamnya punya:

```go
var x any = io.NopCloser(strings.NewReader("a"))
_, ok := x.(io.WriterTo)
fmt.Println(ok) // true
```

### Jebakan: io.CopyBuffer tidak selalu memakai buffer kamu

`io.CopyBuffer(dst, src, buf)` hanya memakai `buf` di jalan umum. Jika ada `WriterTo`/`ReaderFrom`, buffer kamu diabaikan. Jangan memakai `CopyBuffer` untuk "membatasi ukuran Write" karena tidak ada jaminan.

---

## 5. Kotak peralatan komposisi

### MultiReader dan MultiWriter

```go
// kirim header, isi file, lalu footer sebagai satu aliran
body := io.MultiReader(strings.NewReader(header), file, strings.NewReader(footer))
http.Post(url, "text/plain", body)
```

`MultiWriter` menulis berurutan ke setiap writer. Jika satu writer gagal, `MultiWriter` **berhenti dan mengembalikan error itu**. Writer berikutnya tidak menerima data. Jadi `io.MultiWriter(file, slowNetwork)` membuat penulisan file ikut tertahan oleh jaringan, dan kegagalan jaringan menghentikan penulisan file. Kalau kamu tidak mau itu, pisahkan alirannya.

### TeeReader: mengintip sambil membaca

```go
h := sha256.New()
tr := io.TeeReader(strings.NewReader("isi file"), h)
data, _ := io.ReadAll(tr)
fmt.Println(string(data), hex.EncodeToString(h.Sum(nil))[:16])
```

Output:

```
isi file f380ef6554597935
```

`hash.Hash` adalah `io.Writer`, jadi hash bisa dipasang di mana pun ada writer. Pola produksi: **upload file ke object storage sambil menghitung checksum**, tanpa membaca file dua kali:

```go
h := sha256.New()
n, err := io.Copy(storageWriter, io.TeeReader(file, h))
// h.Sum(nil) sekarang checksum dari tepat byte yang ter-upload
```

Hati-hati: TeeReader menulis ke `w` **setelah** Read berhasil. Jika pembaca berhenti di tengah (misalnya upload gagal), hash hanya mencakup bagian yang sudah terbaca. Hash hanya valid jika `io.Copy` selesai tanpa error.

### LimitReader dan SectionReader

```go
sr := io.NewSectionReader(strings.NewReader("0123456789"), 3, 4)
all, _ := io.ReadAll(sr)
fmt.Printf("%q size=%d\n", all, sr.Size())
// "3456" size=4
```

`SectionReader` butuh `io.ReaderAt` (dibaca berdasarkan offset, tanpa mengubah posisi bersama). Karena itu beberapa goroutine bisa membaca bagian berbeda dari satu `*os.File` secara paralel, misalnya untuk multipart upload: bagian 1 dari offset 0, bagian 2 dari offset 5 MB, dan seterusnya. `archive/zip` juga memakainya untuk membaca entri tanpa membuka file berkali-kali.

`io.LimitReader(r, n)` sudah dibahas: berhenti diam-diam. Untuk HTTP, `http.MaxBytesReader(w, r.Body, n)` mengembalikan error `*http.MaxBytesError` saat batas terlewati dan memberi sinyal ke server untuk menutup koneksi. Gunakan yang itu di handler.

### Ringkasan cepat

| Kebutuhan | Alat |
|---|---|
| Gabung beberapa sumber berurutan | `io.MultiReader` |
| Satu tulisan ke banyak tujuan | `io.MultiWriter` |
| Amati data yang lewat (hash, log, hitung) | `io.TeeReader` |
| Ambil N byte pertama | `io.LimitReader` |
| Baca potongan [off, off+n) secara independen | `io.NewSectionReader` |
| Tulis di offset tertentu | `io.NewOffsetWriter` (Go 1.20) |
| Sambungkan penulis dan pembaca di goroutine berbeda | `io.Pipe` |
| Tambah `Close()` kosong ke reader | `io.NopCloser` |

---

## 6. io.Pipe: menyambung dunia "push" dan "pull"

Ada dua gaya API:

- **Push (writer):** `gzip.NewWriter(w)`, `json.NewEncoder(w)`, `csv.NewWriter(w)`, `multipart.NewWriter(w)`. Mereka *menulis* ke kamu.
- **Pull (reader):** `http.Post(url, ct, body io.Reader)`, `s3.PutObject(Body: io.Reader)`. Mereka *membaca* dari kamu.

Bagaimana menghubungkan JSON encoder (push) ke `http.Post` (pull) tanpa menampung semua di `bytes.Buffer`? Pakai `io.Pipe`:

```go
pr, pw := io.Pipe()
go func() {
    err := json.NewEncoder(pw).Encode(bigPayload)
    pw.CloseWithError(err) // nil → pembaca mendapat EOF; non-nil → pembaca mendapat err
}()
resp, err := http.Post(url, "application/json", pr)
```

```
 goroutine penulis                         goroutine pembaca (http.Post)
 json.Encoder ──Write(p)──► [ io.Pipe ] ──Read(buf)──► kirim ke jaringan
                    ▲            │
                    └── BLOK sampai semua byte p sudah diambil pembaca
```

Sifat penting `io.Pipe`:

1. **Sinkron, tanpa buffer internal.** Setiap `Write` menunggu sampai datanya habis dikonsumsi oleh satu atau beberapa `Read`. Jadi penulis otomatis melambat mengikuti pembaca (backpressure gratis).
2. **Aman untuk concurrent.** Boleh dipanggil dari banyak goroutine; Write paralel diserialkan.
3. **Harus di goroutine berbeda.** Menulis dan membaca di goroutine yang sama = deadlock.
4. **Propagasi error dua arah:**
   - `pw.CloseWithError(err)` → `Read` di sisi pembaca mengembalikan `err` (atau `io.EOF` jika `err == nil`).
   - `pr.CloseWithError(err)` / `pr.Close()` → `Write` di sisi penulis mengembalikan `err` (atau `io.ErrClosedPipe`). Ini cara pembaca bilang "berhenti, aku tidak butuh lagi".

```go
pr, pw := io.Pipe()
go func() { pw.CloseWithError(errors.New("sumber rusak")) }()
_, err := io.ReadAll(pr)
fmt.Println(err) // sumber rusak
```

### Jebakan: goroutine bocor

```go
func compressed(src io.Reader) io.Reader {
    pr, pw := io.Pipe()
    go func() {
        zw := gzip.NewWriter(pw)
        io.Copy(zw, src)
        zw.Close()
        pw.Close()
    }()
    return pr
}
```

Dua bug:

1. Error dari `io.Copy`/`zw.Close` dibuang, dan `pw.Close()` memberi EOF normal. Pembaca menerima **gzip yang terpotong tanpa error**.
2. Jika pembaca berhenti di tengah dan tidak menutup `pr`, goroutine penulis tertahan di `Write` **selamanya**. Satu goroutine bocor per request.

Versi yang benar mengembalikan `io.ReadCloser` (supaya pembaca bisa `Close`) dan memakai `CloseWithError`:

```go
func compressed(src io.Reader) io.ReadCloser {
    pr, pw := io.Pipe()
    go func() {
        zw := gzip.NewWriter(pw)
        _, err := io.Copy(zw, src)
        if cerr := zw.Close(); err == nil {
            err = cerr
        }
        pw.CloseWithError(err) // err nil → EOF normal
    }()
    return pr // pemanggil WAJIB Close; Close membuat Write di goroutine gagal → goroutine selesai
}
```

Ini persis Soal 6 di latihan.

---

## 7. Membungkus reader dan writer

Pola decorator: struct yang menyimpan reader di dalamnya, lalu menambah perilaku di `Read`.

```go
type CountingReader struct {
    R io.Reader
    N int64
}

func (c *CountingReader) Read(p []byte) (int, error) {
    n, err := c.R.Read(p)
    c.N += int64(n) // hitung n, apa pun err-nya
    return n, err   // teruskan err APA ADANYA, termasuk io.EOF
}
```

```go
cr := &CountingReader{R: strings.NewReader("hello world")}
io.Copy(io.Discard, cr)
fmt.Println(cr.N) // 11
```

Aturan menulis wrapper yang benar:

1. **Hitung/proses `n` sebelum melihat `err`**, persis seperti pembaca.
2. **Teruskan `io.EOF` tanpa dibungkus.** Banyak kode membandingkan `err == io.EOF`. Jika kamu mengembalikan `fmt.Errorf("baca: %w", io.EOF)`, `io.ReadAll` dan `io.Copy` menganggapnya error sungguhan.
3. **Jangan simpan `p`.**
4. **Gunakan receiver pointer** jika wrapper menyimpan state (`N`). Dengan receiver value, setiap Read mengubah salinan.
5. **Pertimbangkan Close.** Jika reader di dalam punya `Close`, wrapper mungkin juga perlu meneruskannya.

### Gzip: wrapper yang punya state

`gzip.Writer` adalah writer yang membungkus writer lain. Ia menampung data, mengompresnya, dan baru menulis footer (CRC32 + panjang) saat `Close`:

```go
var gz bytes.Buffer
zw := gzip.NewWriter(&gz)
zw.Write([]byte(strings.Repeat("go ", 1000)))
fmt.Println("sebelum Close:", gz.Len())
zw.Close()
fmt.Println("sesudah Close:", gz.Len())
```

Output:

```
sebelum Close: 10
sesudah Close: 47
```

Sebelum `Close`, hanya header 10 byte yang tertulis. Kalau kamu lupa `Close`, penerima mendapat:

```
gzip: unexpected EOF   (dari gzip.Reader saat membaca sampai akhir)
```

Di HTTP middleware kompresi, lupa `Close` (atau mengabaikan errornya) menghasilkan response yang terlihat sukses (status 200) tapi rusak di sisi klien.

### Gzip reader: ingat dua lapis Close

```go
zr, err := gzip.NewReader(resp.Body)
if err != nil { return err }
defer zr.Close()        // menutup gzip.Reader (tidak menutup Body!)
defer resp.Body.Close() // Body ditutup terpisah
```

`gzip.Reader.Close` **tidak** menutup reader di bawahnya. Ini umum di stdlib: wrapper tidak memiliki (own) reader yang dibungkusnya.

---

## 8. Close dan error-nya

### Kenapa `defer f.Close()` bisa menyembunyikan kehilangan data

Saat menulis file, `Write` biasanya hanya menyalin data ke page cache kernel. Error disk (kuota penuh di NFS, misalnya) bisa baru dilaporkan saat `close`. Untuk writer berlapis seperti gzip, `bufio.Writer`, `csv.Writer`, atau `zip.Writer`, data terakhir **memang baru ditulis** saat Close/Flush.

```go
// BUG: jika Close gagal, fungsi tetap mengembalikan nil
func save(path string, data []byte) error {
    f, err := os.Create(path)
    if err != nil {
        return err
    }
    defer f.Close()
    _, err = f.Write(data)
    return err
}
```

### Pola yang benar: named return + defer

```go
func save(path string, data []byte) (err error) {
    f, err := os.Create(path)
    if err != nil {
        return err
    }
    defer func() {
        if cerr := f.Close(); err == nil {
            err = cerr // jangan timpa error Write yang lebih penting
        }
    }()
    _, err = f.Write(data)
    return err
}
```

Atau lebih eksplisit, panggil `Close` di jalur sukses dan `defer` hanya untuk jalur error:

```go
f, err := os.Create(path)
if err != nil { return err }
if _, err := f.Write(data); err != nil {
    f.Close()      // jalur error: error Close tidak penting lagi
    return err
}
return f.Close()   // jalur sukses: error Close adalah hasil akhir
```

Alternatif ketiga: `errors.Join(err, f.Close())` jika kamu ingin melaporkan keduanya.

Prinsipnya:

| Situasi | Error Close |
|---|---|
| File/koneksi yang hanya **dibaca** | Boleh diabaikan (`defer f.Close()`). |
| Writer yang menulis data terakhir saat Close (gzip, zip, csv+bufio, file) | **Wajib** diperiksa dan dikembalikan. |
| Write sudah gagal | Close tetap dipanggil (lepas sumber daya), tapi error Write yang dilaporkan. |
| Butuh daya tahan (durability) terhadap crash | `f.Sync()` sebelum `Close`. Close saja tidak menjamin data sampai ke disk. |

### Close dua kali

`*os.File.Close` kedua kali mengembalikan error `os.ErrClosed`, tidak panic. Tapi tidak semua implementasi seaman itu. Pola `defer x.Close()` ditambah `return x.Close()` di jalur sukses berarti Close terpanggil dua kali. Itu aman untuk `*os.File`, tapi untuk tipe lain baca dokumentasinya, atau gunakan pola named return di atas yang hanya memanggil Close sekali.

### io.NopCloser

Kadang API meminta `io.ReadCloser` padahal kamu hanya punya reader biasa (misalnya di test: `req.Body = io.NopCloser(strings.NewReader("{}"))`). `io.NopCloser` menambahkan `Close()` yang tidak melakukan apa-apa. Kebalikannya juga sering perlu: meneruskan Close ke reader asli setelah dibungkus:

```go
type readCloser struct {
    io.Reader
    io.Closer
}

body := readCloser{Reader: io.LimitReader(resp.Body, 1<<20), Closer: resp.Body}
```

Embedding dua interface ini adalah cara singkat menggabungkan "baca dari wrapper, tutup yang asli".

---

## 9. Menulis writer kustom yang benar

Contoh: writer yang mengubah huruf menjadi kapital sebelum meneruskan ke writer lain.

```go
type upperWriter struct{ w io.Writer }

func (u upperWriter) Write(p []byte) (int, error) {
    up := bytes.ToUpper(p)     // salinan baru, p tidak diubah
    n, err := u.w.Write(up)
    if n > len(p) {
        n = len(p)
    }
    return n, err
}
```

Perhatikan **nilai n yang dikembalikan**: kontrak berkata `n` adalah jumlah byte dari **`p`** yang dikonsumsi, bukan jumlah byte yang ditulis ke bawah. Untuk writer yang mengubah panjang data (menambah prefix, meng-escape, mengompres), kamu harus mengembalikan `len(p)` saat sukses, bukan `n` dari writer di bawahnya:

```go
type prefixWriter struct {
    w      io.Writer
    prefix []byte
}

// BUG: mengembalikan n dari w.Write, yang lebih besar dari len(p) karena ada prefix
func (pw prefixWriter) Write(p []byte) (int, error) {
    return pw.w.Write(append(pw.prefix, p...))
}
```

`fmt.Fprintf` dan `io.Copy` akan bingung jika `n > len(p)`. `io.Copy` bahkan menganggapnya error (`errInvalidWrite`). Ada bug kedua di kode itu juga: `append(pw.prefix, p...)` bisa menulis ke backing array milik `pw.prefix` jika cap-nya lebih besar (lihat topik Slice).

Writer "per baris" punya tantangan lain: **satu baris bisa terbelah ke beberapa panggilan Write**. `Write([]byte("hal"))` lalu `Write([]byte("o\ndunia\n"))` harus menghasilkan hal yang sama dengan `Write([]byte("halo\ndunia\n"))`. Artinya writer perlu menyimpan state "apakah aku sedang di awal baris". Ini Soal 5 di latihan.

---

## 10. Checklist best practice

1. **Terima interface terkecil** (`io.Reader`, bukan `*os.File`). Kembalikan tipe konkret jika memungkinkan.
2. **Proses `n` sebelum `err`** di setiap loop Read.
3. **Jangan pernah menganggap buffer penuh.** Butuh N byte tepat? `io.ReadFull`.
4. **Teruskan `io.EOF` apa adanya** dari wrapper. Jangan bungkus dengan `%w`.
5. **Writer: kembalikan error jika `n < len(p)`**, jangan simpan dan jangan ubah `p`, dan `n` dihitung terhadap `p`.
6. **Streaming, bukan `ReadAll`**, untuk data yang ukurannya tidak dibatasi. `ReadAll` pada body 2 GB = 2 GB+ RAM.
7. **Batasi input tak tepercaya**: `http.MaxBytesReader` di handler, atau reader yang menolak data berlebih.
8. **Periksa error Close pada writer.** Pakai named return + defer, atau Close eksplisit di jalur sukses.
9. **`io.Pipe`: selalu `CloseWithError`** di sisi penulis, dan kembalikan `io.ReadCloser` supaya pembaca bisa menghentikan penulis.
10. **Test reader/writer buatanmu** dengan `testing/iotest` (`OneByteReader`, `DataErrReader`, `TestReader`).

---

## Ringkasan

- `io.Reader` dan `io.Writer` adalah interface satu method. Pemanggil menyediakan buffer, sehingga buffer bisa dipakai ulang tanpa alokasi.
- `Read` boleh mengembalikan lebih sedikit dari yang diminta, dan boleh mengembalikan data **bersama** `io.EOF`. Proses `n` dulu.
- `Write` wajib mengembalikan error jika tidak menulis semuanya, tidak boleh menyimpan `p`, dan `n` dihitung terhadap `p`.
- `io.Copy` memakai buffer 32 KB, kecuali sumber punya `WriterTo` atau tujuan punya `ReaderFrom`. Itulah jalur zero-copy seperti `sendfile`.
- `MultiReader`, `MultiWriter`, `TeeReader`, `LimitReader`, `SectionReader` menyusun aliran data tanpa menampungnya.
- `io.Pipe` sinkron tanpa buffer: menyambungkan API push ke API pull, dengan backpressure. Selalu `CloseWithError`, dan pastikan pembaca bisa menutupnya.
- Writer berlapis (gzip, bufio, csv) menulis data terakhir saat Close/Flush, jadi error Close harus diperiksa.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
