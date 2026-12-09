# Latihan: io.Reader & io.Writer: Komposisi

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/07-io/01-reader-writer/`.

**Aturan main:** hanya stdlib. Test sengaja memakai reader "nakal" dari `testing/iotest` (`OneByteReader`, `HalfReader`, `DataErrReader`) supaya kode yang menganggap "satu Read = buffer penuh" atau "data tidak pernah datang bersama EOF" gagal. Beberapa test juga mengukur memori dan jumlah goroutine.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (loop Read, `io.ReadFull`). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — CountBytes ⭐

**Test:** `TestPemanasan01CountBytes`

Hitung berapa byte yang ada di `r` dengan **loop `Read` buatanmu sendiri** (jangan `io.Copy`/`io.ReadAll`, supaya kamu merasakan kontraknya).

```go
CountBytes(strings.NewReader("hello world"))                    // 11, nil
CountBytes(iotest.DataErrReader(strings.NewReader("abc")))      // 3, nil  ← "abc" datang bersama EOF
CountBytes(io.MultiReader(strings.NewReader("12345"), iotest.ErrReader(boom))) // 5, boom
```

- `io.EOF` adalah akhir yang sukses: kembalikan `err == nil`.
- Error lain dikembalikan, bersama jumlah byte yang sempat terbaca.

<details><summary>Petunjuk</summary>

Urutan di dalam loop: tambahkan `n` ke total **dulu**, baru periksa `err == io.EOF` (return total, nil), lalu `err != nil` (return total, err). Kalau kamu memeriksa `err` dulu, kasus `DataErrReader` kehilangan 3 byte.

</details>

---

## Pemanasan 2 — ReadHeader ⭐

**Test:** `TestPemanasan02ReadHeader`

Baca **tepat** `n` byte pertama dari `r`.

```go
ReadHeader(iotest.OneByteReader(strings.NewReader("HEAD-isi")), 4) // "HEAD", nil
ReadHeader(strings.NewReader(""), 4)                                // kosong, io.EOF
ReadHeader(strings.NewReader("ab"), 4)                              // "ab", io.ErrUnexpectedEOF
```

`OneByteReader` hanya memberi 1 byte per `Read`, jadi satu kali `r.Read(buf)` tidak cukup. Sisa data setelah `n` byte tidak boleh ikut terbaca.

<details><summary>Petunjuk</summary>

Ada fungsi di package `io` yang persis melakukan ini, lengkap dengan aturan `EOF` vs `ErrUnexpectedEOF`. Kembalikan `buf[:k]` dengan `k` adalah jumlah byte yang benar-benar terbaca.

</details>

---

## Soal 1 — CountingReader ⭐

**Test:** `TestSoal01CountingReader`

Lengkapi method `Read` pada `CountingReader` sehingga `N` bertambah sebanyak byte yang dibaca.

```go
cr := &CountingReader{R: strings.NewReader("hello world")}
io.Copy(io.Discard, cr)
fmt.Println(cr.N) // 11
```

Syarat yang diperiksa:

- `io.EOF` dan error lain diteruskan **apa adanya** (test membandingkan `err == io.EOF`, bukan `errors.Is`).
- Byte yang datang bersama `io.EOF` tetap dihitung.
- Lolos `iotest.TestReader`, pemeriksa kontrak resmi dari stdlib.

<details><summary>Petunjuk</summary>

Tiga baris: panggil `c.R.Read(p)`, tambahkan `n` ke `c.N`, kembalikan `n, err`. Receiver-nya sudah pointer, jadi `N` di struct asli yang bertambah.

</details>

---

## Soal 2 — WriteAndClose ⭐

**Test:** `TestSoal02WriteAndClose`

Tulis `data` ke `w`, lalu `Close`. `Close` dipanggil **tepat sekali** di semua jalur.

| Write | Close | Hasil |
|---|---|---|
| sukses | sukses | `nil` |
| sukses | gagal | error Close |
| gagal | (apa pun) | error Write, dan Close tetap dipanggil |

Test juga memakai `gzip.Writer` sungguhan: kalau error Close diabaikan atau Close tidak dipanggil, hasil gzip-nya tidak lengkap.

<details><summary>Petunjuk</summary>

Pola paling jelas: jika Write gagal, panggil `w.Close()` (abaikan hasilnya) lalu kembalikan error Write. Jika sukses, `return w.Close()`. Alternatifnya named return + `defer` seperti di materi bagian 8.

</details>

---

## Soal 3 — UploadWithChecksum ⭐⭐

**Test:** `TestSoal03UploadWithChecksum`

Salin `src` ke `dst` sambil menghitung SHA-256, dalam **satu kali baca** dan **streaming**.

```go
n, sum, err := UploadWithChecksum(&buf, strings.NewReader("isi file"))
// n = 8, sum = "f380ef6554597935...", err = nil   (hex huruf kecil, 64 karakter)
```

- Error dari `dst` atau `src` dikembalikan (checksum boleh `""`).
- Sumber kosong → `n = 0` dan checksum SHA-256 dari data kosong.
- Test menyalin sumber **32 MB** dan gagal jika fungsi mengalokasi lebih dari 4 MB. `io.ReadAll` lalu `sha256.Sum256` tidak akan lolos.

<details><summary>Petunjuk</summary>

`sha256.New()` mengembalikan `hash.Hash`, yang juga `io.Writer`. Gabungkan dengan `io.MultiWriter(dst, h)` sebagai tujuan `io.Copy`, atau bungkus sumber dengan `io.TeeReader(src, h)`. Di akhir, `hex.EncodeToString(h.Sum(nil))`.

</details>

---

## Soal 4 — LimitStrict ⭐⭐

**Test:** `TestSoal04LimitStrict`

Buat versi "tegas" dari `io.LimitReader`: kalau sumber punya **lebih** dari `max` byte, kembalikan `ErrTooLarge` alih-alih EOF diam-diam. Ini prinsip di balik `http.MaxBytesReader`.

```go
io.ReadAll(LimitStrict(strings.NewReader("hello"), 5))  // "hello", nil
io.ReadAll(LimitStrict(strings.NewReader("hello!"), 5)) // ≤5 byte, ErrTooLarge
io.ReadAll(LimitStrict(strings.NewReader(""), 0))       // "", nil
```

Edge case:

- Tepat `max` byte → sukses. Jadi kamu tidak bisa memutuskan "terlalu besar" hanya karena sudah membaca `max` byte; harus ada bukti byte ke-`max+1`.
- Tidak boleh meneruskan lebih dari `max` byte ke pemanggil.
- Setelah `ErrTooLarge`, `Read` berikutnya juga `(0, ErrTooLarge)` (*sticky error*).
- Harus benar untuk `OneByteReader` dan `DataErrReader`.

<details><summary>Petunjuk</summary>

Simpan sisa kuota `left`. Di setiap `Read`, potong `p` menjadi paling banyak `left+1` byte, lalu baca. Jika `n <= left`, kurangi kuota dan kembalikan seperti biasa. Jika `n > left`, berarti kamu baru saja melihat byte berlebih: kembalikan `left` byte saja beserta `ErrTooLarge`, dan simpan error itu di struct. Ini persis cara kerja `http.MaxBytesReader` (lihat `net/http/request.go`).

</details>

---

## Soal 5 — PrefixWriter ⭐⭐⭐

**Test:** `TestSoal05PrefixWriter`

Writer yang menambahkan prefix di awal setiap baris, misalnya untuk menandai output subprocess di log:

```go
pw := NewPrefixWriter(os.Stdout, "[worker-1] ")
fmt.Fprint(pw, "mulai\nsel")
fmt.Fprint(pw, "esai\n")
// [worker-1] mulai
// [worker-1] selesai
```

Syarat:

- Baris yang terbelah ke beberapa `Write` menghasilkan output yang sama dengan sekali tulis. Test membandingkan versi byte per byte dengan versi sekaligus.
- Prefix ditulis saat byte **pertama** sebuah baris datang. `Write("a")` → `"> a"`. `Write("")` tidak menulis apa pun.
- Write sukses mengembalikan `(len(p), nil)`. Jika kamu mengembalikan `n` dari writer di bawah (yang lebih besar karena prefix), `io.Copy` akan gagal.
- Jangan mengubah isi `p`. Error dari writer di bawah diteruskan.
- Boleh menambah field di struct `PrefixWriter`.

<details><summary>Petunjuk</summary>

Simpan state `midLine bool`: apakah kita sedang di tengah baris. Susun output dalam slice baru: untuk setiap potongan, jika `!midLine` tambahkan prefix dulu; cari `'\n'` dengan `bytes.IndexByte`; jika ketemu, salin sampai newline dan set `midLine = false`; jika tidak, salin sisanya dan set `midLine = true`. Panggil `w.Write` sekali dengan hasil gabungan.

</details>

---

## Soal 6 — GzipStream ⭐⭐⭐

**Test:** `TestSoal06GzipStream`

Kembalikan reader yang menghasilkan versi gzip dari `src`, **tanpa** menampung hasilnya di memori. Pakai `io.Pipe` dan sebuah goroutine. Pola ini dipakai untuk upload terkompresi: `http.Post(url, "application/gzip", GzipStream(file))`.

Syarat:

- Round-trip: `gzip.NewReader(GzipStream(src))` menghasilkan isi `src`.
- Jika `src` gagal di tengah, pembaca hasil harus menerima **error itu**, bukan EOF. (Kalau tidak, penerima mengira upload sukses dengan data terpotong.)
- Jika pemanggil `Close` sebelum selesai membaca, goroutine di belakang harus berhenti. Test menghitung `runtime.NumGoroutine()` sebelum dan sesudah, dengan sumber 64 MB yang hanya dibaca 100 byte.

<details><summary>Petunjuk</summary>

Lihat materi bagian 6. Di goroutine: `zw := gzip.NewWriter(pw)`, `io.Copy(zw, src)`, `zw.Close()`, lalu `pw.CloseWithError(err)` dengan `err` adalah error pertama yang terjadi (`nil` berarti EOF normal). Kembalikan `pr` (`*io.PipeReader` sudah `io.ReadCloser`). Saat pemanggil `pr.Close()`, `Write` berikutnya ke `pw` gagal dengan `io.ErrClosedPipe`, `io.Copy` berhenti, dan goroutine selesai.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Ubah `UploadWithChecksum` supaya juga mengembalikan checksum MD5 dan CRC32 sekaligus, tetap dalam satu kali baca (petunjuk: `io.MultiWriter` dengan beberapa hash).
2. Tulis `LineCountingWriter` yang menghitung jumlah `'\n'` yang lewat, lalu uji dengan `iotest.TruncateWriter` dan `io.Copy` dari `iotest.HalfReader`.
3. Baca source `http.MaxBytesReader` di `$(go env GOROOT)/src/net/http/request.go` dan bandingkan dengan solusimu di Soal 4. Apa yang dilakukannya ke `ResponseWriter` saat batas terlewati, dan kenapa?
