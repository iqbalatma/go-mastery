# Latihan: Streaming & Server-Sent Events

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/06-http/05-streaming/`.

Semua test berjalan lokal: `httptest.NewServer` (127.0.0.1, port acak), `httptest.NewRecorder`, atau `ResponseWriter` palsu di `soal_test.go` yang **mencatat isi body pada setiap Flush**. Jadi test bisa membedakan "menulis tiga baris lalu Flush sekali" dari "Flush setelah setiap baris". Beberapa test juga mensimulasikan client yang menutup koneksi dan memastikan handler kamu berhenti dalam 3 detik.

Selama stub belum diisi, handler-handler mengembalikan `http.NotFoundHandler()` supaya test gagal dengan rapi, bukan panic.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (format SSE dan Flush). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — FormatSSE ⭐

**Test:** `TestPemanasan01FormatSSE`

Ubah `Event` menjadi teks SSE. Urutan field: `id`, `event`, `retry`, lalu `data`, diakhiri baris kosong.

```go
FormatSSE(Event{Data: "halo"})
// "data: halo\n\n"

FormatSSE(Event{ID: "7", Event: "harga", Data: "a\nb"})
// "id: 7\nevent: harga\ndata: a\ndata: b\n\n"

FormatSSE(Event{Retry: 3000, Data: "x"})
// "retry: 3000\ndata: x\n\n"
```

Edge case yang diuji:

- `Data` kosong tetap menulis `"data: \n"`.
- `"\r\n"`, `"\r"`, dan `"\n"` di `Data` semuanya pemisah baris.
- `"\r"` dan `"\n"` di `ID` dan `Event` **dibuang**. Tanpa ini, `ID: "1\ndata: palsu"` akan menyuntikkan field palsu.
- `Retry <= 0` tidak ditulis.

<details><summary>Petunjuk</summary>

`strings.Builder` untuk merakit hasil. Normalisasi `Data` dulu dengan `strings.NewReplacer("\r\n", "\n", "\r", "\n")`, lalu pecah dengan `strings.Split(data, "\n")`. `strings.Split("", "\n")` menghasilkan satu elemen kosong, jadi data kosong otomatis menjadi `"data: \n"`.

</details>

---

## Pemanasan 2 — StreamLines ⭐

**Test:** `TestPemanasan02StreamLines`

Tulis setiap baris + `"\n"`, dan **Flush setelah setiap baris**.

```go
StreamLines(w, []string{"satu", "dua", "tiga"})
// isi yang terkirim per Flush: "satu\n", "dua\n", "tiga\n"
```

- Writer yang tidak bisa di-flush → kembalikan error yang `errors.Is(err, http.ErrNotSupported)`.
- Write yang gagal → kembalikan error-nya.

<details><summary>Petunjuk</summary>

Buat `rc := http.NewResponseController(w)` sekali di awal, lalu di loop: `io.WriteString(w, l+"\n")` dan `rc.Flush()`, periksa error keduanya. Jangan pakai `w.(http.Flusher)`: writer palsu di test yang tidak punya Flush akan membuat type assertion panic.

</details>

---

## Soal 1 — SSEHandler ⭐⭐

**Test:** `TestSoal01SSEHandler`

Handler SSE lengkap. Spesifikasi ada di doc comment. Yang diuji:

1. Header `Content-Type: text/event-stream` dan `Cache-Control: no-cache` diterima client **sebelum** event pertama dikirim (flush header di awal).
2. Setiap event dari channel sampai ke client saat itu juga (test menunggu baris tiba sebelum mengirim event berikutnya).
3. Client membatalkan context → handler **return** dalam 3 detik.
4. Channel ditutup → handler return; body berisi semua event.
5. `heartbeat > 0` dan tidak ada event → client menerima `": ping\n"`.

<details><summary>Petunjuk</summary>

- Set header, `w.WriteHeader(http.StatusOK)`, lalu `rc.Flush()`.
- Satu `for { select { ... } }` dengan tiga case: `r.Context().Done()`, `ev, ok := <-events`, dan `<-tick`.
- Heartbeat mati? Biarkan `tick` bernilai nil channel: `var tick <-chan time.Time`. Case untuk nil channel tidak pernah terpilih.
- Jangan lupa `defer ticker.Stop()`.

</details>

---

## Soal 2 — ReadSSE ⭐⭐

**Test:** `TestSoal02ReadSSE`

Sekarang sisi client: parse stream SSE. Aturan lengkap ada di doc comment. Contoh dari test:

```
: komentar pembuka
retry: 5000
id: 1
event: harga
data: baris1
data:baris2

data:  dua spasi

event: tanpa-data

data
retry: abc
field-aneh: x

data: terpotong tanpa baris kosong
```

menghasilkan tepat tiga event:

```go
{ID: "1", Event: "harga", Data: "baris1\nbaris2", Retry: 5000}
{Data: " dua spasi"}  // hanya SATU spasi yang dibuang
{Data: ""}            // baris "data" tanpa titik dua → data kosong
```

`event: tanpa-data` tidak dikirim karena tidak punya baris `data`. Event terakhir dibuang karena tidak ditutup baris kosong sebelum EOF. Baris kosong yang berupa `"\r\n"` juga harus dikenali.

Test juga memastikan `ReadSSE(FormatSSE(x))` mengembalikan `x` (round trip), berhenti saat `fn` mengembalikan `false`, dan meneruskan error dari reader.

<details><summary>Petunjuk</summary>

- `bufio.Scanner` dengan split default (`ScanLines`) sudah membuang `\r` di akhir baris.
- `name, val, _ := strings.Cut(line, ":")` lalu `val = strings.TrimPrefix(val, " ")`.
- Kumpulkan baris data di `[]string`, dan pakai `data != nil` untuk tahu apakah sudah ada baris data (termasuk data kosong). Saat dispatch: `strings.Join(data, "\n")`.
- `strconv.Atoi` untuk `retry`.

</details>

---

## Soal 3 — NDJSONHandler ⭐⭐

**Test:** `TestSoal03NDJSONHandler`

Alirkan item dari `iter.Seq[any]` sebagai NDJSON.

```
{"n":1}
{"n":2}
{"n":3}
```

Yang diuji:

- `Content-Type: application/x-ndjson`.
- Iterator di test **baru membuat item berikutnya setelah client menerima baris sebelumnya**. Tanpa Flush per item, test macet dan gagal setelah 3 detik.
- Client disconnect → iterator berhenti (test memeriksa fungsi iterator benar-benar return).
- Item yang gagal di-encode (misalnya `chan int`) → berhenti; iterator tidak diminta item berikutnya.

<details><summary>Petunjuk</summary>

`json.NewEncoder(w).Encode(item)` sudah menambahkan `"\n"`. Di dalam `for item := range items`, cek `r.Context().Err() != nil` dulu, lalu Encode dan Flush. `return` dari dalam loop range-over-func membuat `yield` mengembalikan `false` di iterator.

</details>

---

## Soal 4 — UploadHandler ⭐⭐

**Test:** `TestSoal04UploadHandler`

Terima upload secara streaming, hitung jumlah byte dan SHA-256-nya, jawab dengan JSON:

```json
{"bytes":3145728,"sha256":"5f1c..."}
```

| Kasus | Status |
|---|---|
| Body 3 MiB, batas 5 MiB (dikirim lewat `io.Pipe`) | 200 + JSON benar |
| Body 101 byte, batas 100 | 413 |
| Body tepat 100 byte, batas 100 | 200 |
| Reader mengembalikan error di tengah | 400 |

<details><summary>Petunjuk</summary>

`body := http.MaxBytesReader(w, r.Body, maxBytes)`, `h := sha256.New()`, `n, err := io.Copy(h, body)`. Bedakan error dengan `var mbe *http.MaxBytesError; errors.As(err, &mbe)`. Hex huruf kecil: `hex.EncodeToString(h.Sum(nil))`. Set `Content-Type` **sebelum** menulis body.

</details>

---

## Soal 5 — TickerHandler ⭐⭐⭐

**Test:** `TestSoal05TickerHandler`

Kirim `n` event `data: 1`, `data: 2`, ... dengan jeda `interval`, di server yang `WriteTimeout`-nya lebih pendek dari total durasi stream.

Test utama menjalankan server dengan `WriteTimeout = 150ms`, lalu `TickerHandler(5, 60ms, 1s)` (total ~240 ms). Tanpa perpanjangan deadline, client hanya menerima 3 event lalu `unexpected EOF`. Dengan `SetWriteDeadline(time.Now().Add(perWrite))` sebelum setiap event, kelima event sampai.

Yang juga diuji:

- `SetWriteDeadline` dipanggil tepat sekali sebelum setiap event, dengan nilai sekitar `time.Now() + perWrite` (writer palsu mencatatnya).
- Dengan `httptest.ResponseRecorder` (yang tidak mendukung `SetWriteDeadline`), handler tetap mengirim semua event.
- Client disconnect saat menunggu interval → handler return.

<details><summary>Petunjuk</summary>

- Jeda **di antara** event: tunggu hanya jika `i > 1`, dengan `select` antara `time.After(interval)` dan `r.Context().Done()`.
- `_ = rc.SetWriteDeadline(...)`: abaikan `ErrNotSupported` dengan sengaja.
- `fmt.Fprintf(w, "data: %d\n\n", i)` lalu `rc.Flush()`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis `Broker` (materi bagian 5) dan hubungkan ke `SSEHandler`: setiap request memanggil `Subscribe`, `defer unsubscribe()`. Tulis test yang membuktikan satu subscriber yang tidak pernah membaca tidak menghambat subscriber lain.
2. Dukung `Last-Event-ID`: simpan 100 event terakhir di ring buffer, dan kirim ulang event yang terlewat saat client reconnect.
3. Tambahkan sinyal shutdown ke `SSEHandler` (`RegisterOnShutdown`) dan buktikan `srv.Shutdown` selesai cepat walaupun ada client SSE yang terhubung.
