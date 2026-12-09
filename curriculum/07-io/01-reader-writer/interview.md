# Interview: io.Reader & io.Writer: Komposisi

Pertanyaan tentang `io.Reader`/`io.Writer` adalah cara cepat interviewer menguji apakah kamu benar-benar menulis Go di production atau hanya membaca tutorial. Junior biasanya tahu `io.Copy` dan `io.ReadAll`. Senior diharapkan hafal kontraknya (short read, data bersama EOF, short write), tahu kapan `io.Copy` mengambil jalur zero-copy, dan bisa merancang pipeline streaming dengan propagasi error yang benar. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa `Read` menerima buffer dari pemanggil, bukan mengembalikan slice baru?

<details><summary>Lihat jawaban</summary>

Supaya pemanggil yang mengendalikan alokasi. Dengan `Read(p []byte)`, satu buffer bisa dipakai ulang untuk jutaan pembacaan, dan buffer itu bisa berasal dari pool, dari stack, atau dari array tetap. Desain `Read() []byte` memaksa alokasi di setiap panggilan dan membebani GC.

Konsekuensinya ada dua aturan: implementasi tidak boleh menyimpan `p` setelah kembali, dan pemanggil hanya boleh memakai `p[:n]`.

</details>

### Apa yang harus dilakukan jika `Read` mengembalikan `n > 0` dan `err == io.EOF` bersamaan?

<details><summary>Lihat jawaban</summary>

Proses `n` byte itu, lalu anggap stream selesai. Kontrak `io.Reader` mengizinkan dua gaya: `(n, EOF)` sekaligus, atau `(n, nil)` lalu `(0, EOF)`. Kode pembaca harus benar untuk keduanya, sehingga urutannya selalu: pakai `p[:n]` jika `n > 0`, baru periksa `err`.

Poin plus: sebut `iotest.DataErrReader` sebagai alat untuk menguji kode terhadap gaya pertama.

</details>

### Apa beda `io.ReadAll`, `io.Copy`, dan `io.ReadFull`? Kapan masing-masing dipakai?

<details><summary>Lihat jawaban</summary>

- `io.ReadAll(r)`: baca sampai EOF ke satu `[]byte` di memori. Cocok untuk data kecil yang ukurannya dibatasi. Berbahaya untuk input tak tepercaya tanpa batas.
- `io.Copy(dst, src)`: pindahkan sampai EOF secara streaming (buffer 32 KB, atau jalur `WriterTo`/`ReaderFrom`). Cocok untuk file, proxy, upload/download.
- `io.ReadFull(r, buf)`: isi `buf` sampai penuh. Cocok untuk record berukuran tetap (header biner, frame protokol). Mengembalikan `io.EOF` jika tidak ada byte sama sekali, dan `io.ErrUnexpectedEOF` jika terpotong.

Ketiganya "menelan" EOF yang wajar dan mengembalikan `nil` saat sukses.

</details>

### Bagaimana `io.Copy` bisa menyalin tanpa buffer di user space?

<details><summary>Lihat jawaban</summary>

`io.Copy` memeriksa dulu apakah `src` mengimplementasikan `io.WriterTo` atau `dst` mengimplementasikan `io.ReaderFrom`. Jika ya, ia menyerahkan pekerjaan ke method itu. `*net.TCPConn.ReadFrom(*os.File)` di Linux memakai `sendfile`/`splice`, sehingga kernel memindahkan data dari page cache ke socket tanpa melewati memori program. `*os.File.ReadFrom` bisa memakai `copy_file_range`. Kalau tidak ada keduanya, `io.Copy` memakai buffer 32 KB.

Jebakannya: membungkus `*os.File` dalam struct sendiri yang hanya punya `Read` menyembunyikan `WriterTo`/`ReaderFrom`, sehingga jalur cepat hilang. Itu sebabnya `io.NopCloser` sejak Go 1.20 mempertahankan `WriterTo`.

</details>

### Kenapa wrapper reader tidak boleh membungkus `io.EOF` dengan `fmt.Errorf("...: %w", err)`?

<details><summary>Lihat jawaban</summary>

Karena banyak kode (termasuk stdlib seperti `io.ReadAll`, `io.Copy`, `bufio`) membandingkan `err == io.EOF` secara langsung, bukan `errors.Is`. Dokumentasi `io.EOF` sendiri menyatakan bahwa `Read` harus mengembalikan `EOF` itu sendiri, bukan error yang membungkusnya. EOF yang dibungkus akan dianggap error sungguhan: `io.ReadAll` mengembalikan error padahal datanya lengkap.

Error lain boleh dibungkus untuk konteks, tapi wrapper yang transparan (counting, hashing) sebaiknya meneruskan semua error apa adanya.

</details>

### Apa yang terjadi jika satu writer di `io.MultiWriter` gagal?

<details><summary>Lihat jawaban</summary>

`MultiWriter` menulis ke writer satu per satu secara berurutan. Begitu satu gagal (atau short write), ia langsung mengembalikan error itu, dan writer setelahnya tidak menerima data untuk Write tersebut. Selain itu writer yang lambat memperlambat semuanya, karena tidak ada paralelisme.

Implikasinya: `io.MultiWriter(file, network)` membuat penulisan file ikut berhenti jika jaringan gagal. Kalau tujuan-tujuan itu harus independen, pakai goroutine terpisah dengan `io.Pipe` atau channel.

</details>

### Jelaskan cara kerja `io.Pipe`. Kapan kamu memakainya?

<details><summary>Lihat jawaban</summary>

`io.Pipe` mengembalikan pasangan `*PipeReader`/`*PipeWriter` yang tersambung **secara sinkron tanpa buffer internal**: setiap `Write` menunggu sampai datanya habis dikonsumsi oleh `Read` di goroutine lain. Penutupan menyebar dua arah: `pw.CloseWithError(err)` membuat `Read` mengembalikan `err` (atau EOF jika `nil`), dan `pr.Close()` membuat `Write` gagal.

Dipakai untuk menyambungkan API yang ingin **menulis** (gzip.Writer, json.Encoder, multipart.Writer) dengan API yang ingin **membaca** (http.Post, SDK upload) tanpa menampung semua di memori.

Jebakan yang harus disebut: harus dua goroutine (satu goroutine = deadlock), selalu `CloseWithError` agar error tidak berubah menjadi EOF, dan pastikan pembaca bisa menutup pipe supaya goroutine penulis tidak bocor.

</details>

### Kenapa error dari `Close` penting, dan bagaimana menanganinya dengan `defer`?

<details><summary>Lihat jawaban</summary>

Banyak writer baru menulis data terakhir saat `Close`: `gzip.Writer` menulis footer, `zip.Writer` menulis central directory, file bisa melaporkan error I/O tertunda. Mengabaikan error Close berarti kehilangan data tanpa jejak.

Pola dengan defer memakai named return:

```go
func save(path string, data []byte) (err error) {
    f, err := os.Create(path)
    if err != nil { return err }
    defer func() {
        if cerr := f.Close(); err == nil {
            err = cerr
        }
    }()
    _, err = f.Write(data)
    return err
}
```

Untuk file yang hanya dibaca, `defer f.Close()` tanpa memeriksa error umumnya diterima. Untuk daya tahan terhadap crash, `f.Sync()` sebelum Close.

</details>

### Bagaimana membatasi ukuran request body di handler HTTP, dan kenapa `io.LimitReader` kurang tepat?

<details><summary>Lihat jawaban</summary>

`io.LimitReader` berhenti dengan EOF biasa setelah N byte. Handler tidak tahu apakah body memang N byte atau terpotong, sehingga bisa memproses JSON terpotong atau menyimpan file tidak lengkap. `http.MaxBytesReader(w, r.Body, n)` mengembalikan `*http.MaxBytesError` saat batas terlewati, dan memberi tahu server untuk menutup koneksi setelah response (supaya klien tidak terus mengirim data).

Cara kerjanya: membaca paling banyak `n+1` byte. Jika byte ke-`n+1` ada, berarti terlalu besar.

</details>

---

## Tebak Output

### Soal 1

```go
r := strings.NewReader("abcde")
buf := make([]byte, 3)
r.Read(buf)
r.Read(buf)
fmt.Println(string(buf))
```

<details><summary>Lihat jawaban</summary>

`dec`

Read pertama mengisi `abc`. Read kedua hanya mendapat 2 byte (`de`) dan menulisnya ke `buf[0:2]`, sedangkan `buf[2]` masih `c` dari putaran sebelumnya. Yang valid hanya `buf[:n]` = `de`. Mencetak seluruh `buf` adalah bug klasik.

</details>

### Soal 2

```go
type collector struct{ chunks [][]byte }

func (c *collector) Write(p []byte) (int, error) {
    c.chunks = append(c.chunks, p)
    return len(p), nil
}

c := &collector{}
io.Copy(c, iotest.OneByteReader(strings.NewReader("abc")))
fmt.Printf("%q\n", c.chunks)
```

<details><summary>Lihat jawaban</summary>

`["c" "c" "c"]`

`io.Copy` memakai satu buffer 32 KB untuk semua putaran. Setiap `Write` menerima `buf[0:1]`, slice ke memori yang sama. Writer menyimpan slice itu (melanggar kontrak), jadi ketiga elemen menunjuk ke `buf[0]`, yang terakhir berisi `c`.

Bonus: jika sumbernya `strings.NewReader("abc")` langsung, outputnya `["abc"]`, karena `strings.Reader` punya `WriteTo` yang memanggil `Write` sekali dengan seluruh data. Bug yang sama tersembunyi di test dan muncul di production.

</details>

### Soal 3

```go
lr := io.LimitReader(strings.NewReader("0123456789"), 4)
all, err := io.ReadAll(lr)
fmt.Printf("%q %v\n", all, err)
```

<details><summary>Lihat jawaban</summary>

`"0123" <nil>`

`LimitReader` berhenti dengan EOF biasa, dan `io.ReadAll` menelan EOF. Tidak ada tanda bahwa data terpotong.

</details>

### Soal 4

```go
var gz bytes.Buffer
zw := gzip.NewWriter(&gz)
zw.Write([]byte(strings.Repeat("go ", 1000)))
fmt.Println(gz.Len())
zw.Close()
fmt.Println(gz.Len())
```

<details><summary>Lihat jawaban</summary>

```
10
47
```

Sebelum `Close`, hanya header gzip 10 byte yang tertulis; data terkompresi masih di buffer internal compressor. `Close` mem-flush blok deflate dan menulis footer (CRC32 + panjang). Penerima gzip tanpa `Close` mendapat `unexpected EOF`.

</details>

### Soal 5

```go
pr, pw := io.Pipe()
pw.Write([]byte("x"))
pr.Read(make([]byte, 1))
fmt.Println("selesai")
```

<details><summary>Lihat jawaban</summary>

Program tidak mencetak apa pun dan berhenti dengan:

```
fatal error: all goroutines are asleep - deadlock!
```

`io.Pipe` tidak punya buffer. `pw.Write` menunggu sampai ada `Read` yang mengambil datanya, tapi `Read` baru dipanggil di baris berikutnya di goroutine yang sama. Penulis dan pembaca harus berada di goroutine berbeda.

</details>

---

## Live Coding

### Implementasikan `TeeReader` sendiri.

<details><summary>Lihat jawaban</summary>

```go
type teeReader struct {
    r io.Reader
    w io.Writer
}

func TeeReader(r io.Reader, w io.Writer) io.Reader { return &teeReader{r, w} }

func (t *teeReader) Read(p []byte) (int, error) {
    n, err := t.r.Read(p)
    if n > 0 {
        if nw, werr := t.w.Write(p[:n]); werr != nil {
            return n, werr
        } else if nw != n {
            return n, io.ErrShortWrite
        }
    }
    return n, err
}
```

Yang dicari interviewer:

- Menulis `p[:n]`, bukan `p`.
- Menulis **sebelum** melihat `err` dari Read, sehingga byte yang datang bersama EOF tidak hilang.
- Menangani error Write (stdlib mengembalikan `n, werr`).
- Tidak menyimpan `p`.

</details>

### Hitung jumlah baris dari reader yang bisa berukuran gigabyte, tanpa memuatnya ke memori.

<details><summary>Lihat jawaban</summary>

```go
func CountLines(r io.Reader) (int, error) {
    buf := make([]byte, 64*1024)
    count := 0
    for {
        n, err := r.Read(buf)
        count += bytes.Count(buf[:n], []byte{'\n'})
        if err == io.EOF {
            return count, nil
        }
        if err != nil {
            return count, err
        }
    }
}
```

Poin diskusi:

- Memori konstan 64 KB, berapa pun ukuran input.
- `bytes.Count` memakai instruksi SIMD, jauh lebih cepat dari loop per byte.
- Lebih cepat dari `bufio.Scanner` karena tidak perlu memotong token. Tapi `Scanner` lebih tepat jika kamu perlu isi barisnya, dan ia punya batas 64 KB per baris (topik berikutnya).
- Tanyakan definisi: apakah baris terakhir tanpa `\n` dihitung? Ini kebiasaan bagus di interview: klarifikasi edge case.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Hafal kontrak, bukan hanya API.** "Read boleh short, data bisa datang bersama EOF, Write wajib error jika short, jangan simpan p" adalah empat kalimat yang langsung membedakan kandidat.
- **Berpikir streaming.** Saat diberi soal file besar, jawaban pertama yang baik bukan `os.ReadFile`. Sebut memori konstan dan backpressure.
- **Propagasi error di pipeline.** Di setiap desain dengan `io.Pipe` atau goroutine, jelaskan: error sumber sampai ke mana, siapa yang menutup apa, goroutine berhenti kapan.

**Red flag yang harus dihindari:**

- Mencetak atau memproses `buf` alih-alih `buf[:n]`.
- `if err != nil { return err }` sebelum memproses `n`.
- `defer w.Close()` pada writer gzip/file tanpa memeriksa errornya, lalu mengklaim penulisan "pasti sukses".
- `io.ReadAll(r.Body)` di handler tanpa batas ukuran.
- Menganggap `io.Pipe` punya buffer.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari interface: "Reader satu method, pemanggil menyediakan buffer."
2. Sebut kontrak dan konsekuensinya: "Karena itu saya selalu proses n dulu."
3. Tunjukkan komposisi: "Upload ke S3 dengan checksum: `io.Copy(dst, io.TeeReader(file, sha256.New()))`, satu kali baca."
4. Tutup dengan operasional: "Body dibatasi `MaxBytesReader`, error Close writer diperiksa, goroutine pipe punya jalur berhenti."

**Pertanyaan balik yang bagus:** "Untuk upload besar di sistem kalian, apakah body di-stream langsung ke storage, atau ditampung dulu di disk/memori?" Ini menunjukkan kamu memikirkan memori dan backpressure di level arsitektur.
