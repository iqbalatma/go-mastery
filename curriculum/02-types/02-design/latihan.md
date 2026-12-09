# Latihan: Desain Interface: Kecil, di Sisi Konsumen

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/02-types/02-design/`.

Jangan ubah `soal_test.go`, tapi **bacalah**: fake di dalamnya (`getterFunc`, `senderFunc`, `hijackRW`) adalah contoh nyata testing tanpa library mock. Semua soal hanya memakai stdlib.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (menerima `io.Reader`, adapter func type). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — HitungByte ⭐

**Test:** `TestPemanasan01HitungByte`

Baca `r` sampai habis dan kembalikan jumlah byte-nya. `io.EOF` bukan error. Error lain dikembalikan bersama jumlah byte yang sempat terbaca.

```go
HitungByte(strings.NewReader("halo dunia"))   // 10, nil
HitungByte(bytes.NewBufferString("abc"))      // 3, nil
HitungByte(readerYangGagalSetelah7Byte)       // 7, errDisk
```

Satu fungsi, dan ia bisa dipakai untuk file, request body, koneksi jaringan, dan reader di test. Itu kekuatan parameter `io.Reader`.

<details><summary>Petunjuk</summary>

Kamu bisa menulis loop `Read` sendiri (ingat: proses `n` byte **sebelum** memeriksa `err`), atau cukup satu baris: `io.Copy(io.Discard, r)`. `io.Copy` sudah memperlakukan `io.EOF` sebagai akhir normal.

</details>

---

## Pemanasan 2 — GreeterFunc ⭐

**Test:** `TestPemanasan02Greeter`

Lengkapi method `Greet` milik tipe fungsi `GreeterFunc` (pola `http.HandlerFunc`), lalu `SapaSemua(g Greeter, names []string) []string`.

```go
g := GreeterFunc(func(n string) string { return "Halo, " + n + "!" })
g.Greet("Ani")                      // "Halo, Ani!"
SapaSemua(g, []string{"Ani", "Budi"}) // ["Halo, Ani!", "Halo, Budi!"]
SapaSemua(formal{}, []string{"Citra"}) // struct biasa juga bisa
```

<details><summary>Petunjuk</summary>

Method `Greet` cukup memanggil penerimanya sendiri: `return f(name)`. `f` bertipe `GreeterFunc`, yang pada dasarnya fungsi.

</details>

---

## Soal 1 — Reminder dengan dependency kecil ⭐

**Test:** `TestSoal01Reminder`

`Reminder` bergantung pada dua interface kecil yang didefinisikan **di sisi konsumen**: `UserGetter` dan `Sender`. Implementasikan `Remind(ctx, id)`:

1. Ambil user. Jika error, bungkus: `fmt.Errorf("ambil user %d: %w", id, err)`.
2. Jika `Email` kosong, kembalikan `ErrNoEmail` **tanpa** memanggil `Send`.
3. Kirim: `Send(ctx, user.Email, "Pengingat", "Halo <Nama>, jangan lupa menyelesaikan pesananmu.")`.
4. Jika `Send` gagal, bungkus: `fmt.Errorf("kirim: %w", err)`.
5. Teruskan `ctx` yang sama ke kedua dependency.

Test memakai fake berbasis **adapter func type** (`getterFunc`, `senderFunc`), sehingga setiap skenario (sukses, user tidak ada, SMTP mati) hanya butuh beberapa baris tanpa database atau server email.

<details><summary>Petunjuk</summary>

Logikanya lurus dari atas ke bawah. Hal yang sering terlupa: memakai `%w` (bukan `%v`) supaya `errors.Is(err, ErrNotFound)` tetap bekerja, dan mengoper `ctx` dari parameter (bukan `context.Background()`).

</details>

---

## Soal 2 — Size lewat interface opsional ⭐⭐

**Test:** `TestSoal02Size`

Tentukan jumlah byte yang **tersisa** di sebuah `io.Reader` tanpa membacanya:

1. Jika punya `Len() int` (`*strings.Reader`, `*bytes.Reader`, `*bytes.Buffer`): `(int64(Len()), true)`.
2. Jika punya `Stat() (fs.FileInfo, error)` (`*os.File`), `Stat` sukses, dan hasilnya file biasa: `(Size(), true)`.
3. Selain itu: `(0, false)`.

```go
Size(strings.NewReader("halo"))               // 4, true
Size(fileBerisi10Byte)                        // 10, true
Size(direktoriYangDibuka)                     // 0, false (bukan file biasa)
Size(io.LimitReader(r, 2))                    // 0, false
Size(nil)                                     // 0, false
```

Ini pola yang sama dengan `io.Copy` mengecek `io.WriterTo`: terima interface dasar, lalu "upgrade" jika nilai itu punya kemampuan lebih.

<details><summary>Petunjuk</summary>

Kamu tidak perlu mendeklarasikan tipe interface bernama. Anonymous interface langsung di type assertion sudah cukup: `if l, ok := r.(interface{ Len() int }); ok { ... }`. Type assertion pada interface nil selalu `ok == false`, jadi `nil` aman.

</details>

---

## Soal 3 — Chain & RequireHeader ⭐⭐

**Test:** `TestSoal03Chain`

1. `Chain(h, mws...)`: bungkus `h` sehingga **`mws[0]` menjadi lapisan terluar**. `Chain(h, A, B, C)` sama dengan `A(B(C(h)))`. Tanpa middleware, kembalikan `h`.
2. `RequireHeader(name)`: middleware yang menolak request tanpa header `name` (atau header kosong) dengan `http.Error(w, "header <name> wajib", 400)`. Request valid diteruskan.

```
Chain(h, A, B, C) dipanggil → A> B> C> h <C <B <A
```

Test memakai `httptest.NewRecorder` dan `httptest.NewRequest`, tanpa server sungguhan.

<details><summary>Petunjuk</summary>

Supaya `mws[0]` menjadi yang terluar, ia harus dipanggil **terakhir**. Loop dari belakang: `for i := len(mws)-1; i >= 0; i-- { h = mws[i](h) }`. Untuk `RequireHeader`, kembalikan `func(next http.Handler) http.Handler { return http.HandlerFunc(func(w, r) { ... }) }`, dan jangan lupa `return` setelah `http.Error`.

</details>

---

## Soal 4 — CountingConn (embedding interface di struct) ⭐⭐

**Test:** `TestSoal04CountingConn`

`CountingConn` meng-embed `net.Conn`. Kamu cukup meng-override `Read` dan `Write` untuk menghitung byte. Semua method lain (`Close`, `SetDeadline`, `LocalAddr`, ...) otomatis diteruskan.

- `NewCountingConn(c)` membungkus `c`.
- `Read`/`Write` meneruskan ke conn asli, lalu menambah penghitung sebesar `n` yang **benar-benar** terbaca/tertulis (walaupun ada error).
- `BytesRead()`/`BytesWritten()` aman dipanggil dari goroutine lain saat `Read`/`Write` sedang berjalan.

Test memakai `net.Pipe()` (koneksi in-memory) dan race detector.

<details><summary>Petunjuk</summary>

- Panggil method asli lewat nama field embed: `c.Conn.Read(p)`. Kalau kamu menulis `c.Read(p)` di dalam `Read`, itu rekursi tak hingga.
- Pakai `atomic.Int64` untuk kedua penghitung. Read dan Write di koneksi jaringan hampir selalu berjalan di goroutine berbeda.
- `var _ net.Conn = (*CountingConn)(nil)` di `soal.go` menjamin tipe ini tetap `net.Conn`.

</details>

---

## Soal 5 — StatusRecorder yang tidak menyembunyikan Flusher ⭐⭐⭐

**Test:** `TestSoal05StatusRecorder`

Ini perbaikan bug middleware logging dari Pendalaman bagian 8. Lengkapi `StatusRecorder` dan middleware `LogStatus`:

| Method | Perilaku |
|---|---|
| `WriteHeader(code)` | catat code **pertama** saja, lalu teruskan |
| `Write(p)` | jika belum ada status, catat 200; teruskan; tambah jumlah byte |
| `Status()` | status tercatat, atau 0 jika belum ada yang ditulis |
| `BytesWritten()` | total byte body |
| `Flush()` | teruskan jika `ResponseWriter` asli memenuhi `http.Flusher`; jika tidak, diam saja (tidak panic) |
| `Unwrap()` | kembalikan `ResponseWriter` asli |

`LogStatus(next, logFn)` menjalankan `next` dengan `StatusRecorder`, lalu memanggil `logFn(status, bytes)`. Jika handler tidak menulis apa pun, laporkan 200.

Test memastikan:

- `w.(http.Flusher)` tetap berhasil setelah dibungkus, dan flush benar-benar sampai ke writer asli.
- `http.NewResponseController(sr).Hijack()` bekerja lewat `Unwrap()` walaupun `StatusRecorder` sendiri tidak punya method `Hijack`.

<details><summary>Petunjuk</summary>

- Field: `status int`, `bytes int64`. Satu request dilayani satu goroutine, jadi tidak perlu atomic.
- `Flush`: `if f, ok := s.ResponseWriter.(http.Flusher); ok { f.Flush() }`.
- `Unwrap` cukup satu baris. `http.ResponseController` mencari method `Unwrap() http.ResponseWriter` secara berulang sampai menemukan writer yang mendukung fitur yang diminta.
- Di `LogStatus`, ubah status 0 menjadi 200 **setelah** `next.ServeHTTP` selesai.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis `RoundTripperFunc` (adapter untuk `http.RoundTripper`) dan pakai untuk mengetes sebuah klien API tanpa jaringan. Bandingkan dengan pendekatan `httptest.NewServer`.
2. `CountingConn` menyembunyikan `io.ReaderFrom` milik `*net.TCPConn` (yang dipakai untuk `sendfile`). Bagaimana cara meneruskannya tanpa merusak penghitungan byte?
3. Cari interface di codebase kerjamu yang hanya punya satu implementasi dan tidak dipakai di test. Apa yang terjadi jika interface itu dihapus dan diganti struct?
