# Latihan: bufio, Buffer Pooling & Backpressure

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/07-io/02-buffering/`.

**Aturan main:** hanya stdlib. Di Soal 5 (`BufWriter`) kamu **tidak boleh** memakai `bufio`, karena tujuannya menulis ulang mekanismenya. Test menghitung berapa kali writer tujuan dipanggil dan berapa panjang setiap panggilan, jadi solusi yang hasilnya benar tapi tidak mem-buffer akan gagal. Soal 4 memakai `testing/synctest`: goroutine yang bocor dilaporkan sebagai kegagalan "deadlock".

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (Scanner, `Flush`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — CountLines ⭐

**Test:** `TestPemanasan01CountLines`

Hitung jumlah baris memakai `bufio.Scanner`.

```go
CountLines(strings.NewReader(""))               // 0, nil
CountLines(strings.NewReader("satu\ndua\ntiga")) // 3, nil  (baris terakhir tanpa \n tetap dihitung)
CountLines(strings.NewReader("a\n\nb\n"))        // 3, nil  (baris kosong juga baris)
```

Test juga memberi reader yang gagal di tengah. Error itu harus dikembalikan.

<details><summary>Petunjuk</summary>

`for sc.Scan() { n++ }`, lalu `return n, sc.Err()`. `sc.Err()` bernilai `nil` saat berhenti karena EOF biasa.

</details>

---

## Pemanasan 2 — WriteLines ⭐

**Test:** `TestPemanasan02WriteLines`

Tulis setiap string diikuti `\n` ke `w`, lewat `bufio.Writer`.

```go
WriteLines(w, []string{"a", "", "b"}) // w menerima "a\n\nb\n"
```

Test menulis 1000 baris dan gagal jika `w` menerima lebih dari 10 panggilan `Write`, atau jika isinya tidak lengkap (lupa `Flush`). Error dari `w` harus dikembalikan.

<details><summary>Petunjuk</summary>

`bw := bufio.NewWriter(w)`, tulis dengan `bw.WriteString` dan `bw.WriteByte('\n')`, lalu `return bw.Flush()`. Kamu tidak perlu memeriksa error setiap `WriteString`, karena error `bufio.Writer` bersifat sticky dan akan muncul lagi di `Flush`.

</details>

---

## Soal 1 — LongestLine ⭐⭐

**Test:** `TestSoal01LongestLine`

Kembalikan baris terpanjang. Baris sampai `maxLen` byte harus didukung, walaupun `maxLen` jauh di atas 64 KB. Baris yang lebih panjang → error `bufio.ErrTooLong`.

```go
LongestLine(strings.NewReader("a\nccc\nbb\n"), 100)       // "ccc", nil
LongestLine(strings.NewReader("aa\nbb\n"), 100)           // "aa", nil  (seri → yang pertama)
LongestLine(r_dengan_baris_300KB, 1<<20)                  // baris 300 KB itu, nil
LongestLine(strings.NewReader(strings.Repeat("z", 51)), 50) // _, bufio.ErrTooLong
```

Test memeriksa **tepat di batas**: baris 50 byte dengan `maxLen` 50 harus berhasil, baris 51 byte harus gagal, dengan atau tanpa newline di akhir.

<details><summary>Petunjuk</summary>

`sc.Buffer(buf, max)` sebelum `Scan` pertama. Baca materi bagian 3: Scanner menolak token yang membuat buffer **penuh**, jadi `max` harus lebih besar dari panjang baris terpanjang yang diizinkan. Coba `max = maxLen` dulu, lihat test yang gagal, lalu perbaiki. Untuk membandingkan panjang tanpa alokasi, pakai `len(sc.Bytes())`, dan panggil `sc.Text()` hanya saat menemukan rekor baru.

</details>

---

## Soal 2 — TailLines ⭐⭐

**Test:** `TestSoal02TailLines`

Seperti `tail -n`: kembalikan `n` baris terakhir, urut dari yang paling lama. Simpan paling banyak `n` baris di memori.

```go
TailLines(strings.NewReader("a\nb\nc\n"), 2) // [b c]
TailLines(strings.NewReader("a\nb\nc"), 5)   // [a b c]
TailLines(strings.NewReader("a\nb\n"), 0)    // []
```

Tipe hasilnya `[][]byte`, dan di sinilah jebakannya: `sc.Bytes()` menunjuk ke buffer internal Scanner yang ditimpa saat `Scan` berikutnya. Test membaca 50.000 baris dan meminta 500 baris terakhir (sekitar 15 KB, lebih besar dari buffer awal Scanner). Jika kamu menyimpan `sc.Bytes()` tanpa menyalin, isinya rusak.

<details><summary>Petunjuk</summary>

Pakai **ring buffer**: `ring := make([][]byte, n)` dan penghitung `count`. Setiap baris ditulis ke `ring[count%n]`. Supaya hemat alokasi, pakai ulang slice lama: `ring[i] = append(ring[i][:0], sc.Bytes()...)`. Di akhir, jika `count < n` kembalikan `ring[:count]`; jika tidak, susun ulang mulai dari `ring[count%n]`.

</details>

---

## Soal 3 — BufferPool ⭐⭐

**Test:** `TestSoal03BufferPool`

Bungkus `sync.Pool` untuk `*bytes.Buffer`:

- `Get()` selalu mengembalikan buffer **kosong**. Test menulis "rahasia request sebelumnya" lalu `Put`, dan memastikan data itu tidak pernah terlihat lagi.
- Buffer harus benar-benar dipakai ulang: dari 100 kali Get/Put berurutan, jumlah buffer berbeda harus jauh di bawah 100. (Di bawah `-race`, `sync.Pool` sengaja membuang sekitar 25% `Put`, jadi batas test-nya 75.)
- `Put` **membuang** buffer dengan `Cap() > maxCap`. Test mengembalikan buffer 1 MB dan memastikan ia tidak pernah keluar lagi dari `Get`.

<details><summary>Petunjuk</summary>

Di `NewBufferPool`, isi `p.pool.New = func() any { return new(bytes.Buffer) }` dan simpan `maxCap`. `Get`: ambil, type-assert ke `*bytes.Buffer`, `Reset()`. `Put`: jika `b.Cap() > p.maxCap`, langsung `return`; kalau tidak, `Reset()` lalu `p.pool.Put(b)`.

</details>

---

## Soal 4 — Produce ⭐⭐

**Test:** `TestSoal04Produce`

Producer dengan backpressure:

```go
ch := Produce(ctx, []int{0, 10, 20, ...}, 3)
// cap(ch) == 3
// tanpa consumer, producer berhenti setelah channel berisi 3 item dan MENUNGGU
for v := range ch { ... } // menerima semua item berurutan, lalu channel tertutup
```

Syarat:

- Kapasitas channel tepat `capacity` (negatif → 0). Jangan menampung item di slice lain.
- Producer berjalan di goroutine sendiri dan menutup channel saat selesai.
- Jika `ctx` dibatalkan, producer berhenti, menutup channel, dan goroutine-nya selesai, walaupun tidak ada yang membaca. Test membatalkan context saat channel penuh, lalu memastikan paling banyak 3 item masih diterima. Goroutine yang masih blok di akhir test dilaporkan sebagai deadlock.

<details><summary>Petunjuk</summary>

`ch := make(chan int, max(capacity, 0))`. Di goroutine: `defer close(ch)`, lalu untuk setiap item `select { case ch <- v: case <-ctx.Done(): return }`. Jika kamu memakai `ch <- v` biasa, producer tidak pernah melihat pembatalan saat channel penuh.

</details>

---

## Soal 5 — BufWriter ⭐⭐⭐

**Test:** `TestSoal05BufWriter`

Tulis versi sederhana `bufio.Writer` **tanpa memakai `bufio`**. Struktur dan algoritmanya ada di materi bagian 2.

```go
b := NewBufWriter(w, 16)
for i := range 10 {
    b.Write([]byte("12345")) // 5 byte × 10 = 50 byte
}
// w menerima 3 Write masing-masing 16 byte; 2 byte masih di buffer
b.Flush() // w menerima Write ke-4 berisi 2 byte
```

Aturan yang diperiksa test:

| Situasi | Perilaku yang diharapkan |
|---|---|
| Tulisan kecil | Ditampung; `w` menerima Write sebesar buffer penuh |
| Buffer kosong, `p` lebih besar dari buffer | `p` ditulis langsung ke `w` dalam satu Write |
| Buffer berisi "ab", lalu `p` 100 byte (buffer 16) | `w` menerima `[16 86]`: buffer diisi penuh, flush, sisa 86 langsung |
| Pemanggil mengubah `p` setelah Write | Isi yang ditulis tetap yang lama (salin, jangan simpan `p`) |
| `w` gagal | Error sticky: Write/Flush berikutnya mengembalikan error yang sama tanpa memanggil `w` |
| `w` menulis lebih sedikit tanpa error | `io.ErrShortWrite` |
| `Flush` saat buffer kosong | Tidak memanggil `w` |
| `size <= 0` | Buffer 4096 byte |

<details><summary>Petunjuk</summary>

Ikuti algoritma `bufio.Writer.Write` di materi: loop selama `len(p) > ruang tersisa` dan belum ada error. Di dalam loop, jika buffer kosong tulis `p` langsung; jika tidak, `copy` sebanyak mungkin ke buffer lalu `Flush`. Setelah loop, `copy` sisa `p` ke buffer. Di `Flush`, simpan error ke `b.err` supaya sticky, dan ubah `n < b.n` tanpa error menjadi `io.ErrShortWrite`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark `BenchmarkWriteLines` yang menulis ke file sementara (`b.TempDir()`), lalu bandingkan dengan versi tanpa `bufio`. Berapa rasionya di mesinmu?
2. Tambahkan `ReadFrom(r io.Reader) (int64, error)` ke `BufWriter` supaya `io.Copy(bw, src)` membaca langsung ke buffer internal. Bandingkan dengan `bufio.Writer.ReadFrom` di `$(go env GOROOT)/src/bufio/bufio.go`.
3. Ubah `Produce` menjadi versi "drop jika penuh" yang tidak pernah blok dan mengembalikan jumlah item yang dibuang. Kapan strategi ini lebih tepat daripada backpressure?
