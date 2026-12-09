# Latihan: SSE vs WebSocket vs Long Polling

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/14-realtime/01-sse-vs-ws/`.

**Aturan main:** cukup stdlib (`net/http`, `bufio`, `encoding/json`, `strconv`, `strings`, `time`, `context`). Semua test memakai `httptest` lokal, tanpa jaringan eksternal. File `pendukung.go` berisi `EventLog`, sumber event yang dipakai Soal 2 dan 3; kamu **tidak perlu** mengubahnya, tapi baca komentarnya (terutama `Since`).

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (format SSE dan `Last-Event-ID`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman. Soal 5 memakai `ParseSSE` dari Soal 1, jadi kerjakan berurutan.

---

## Pemanasan 1 — FormatSSE ⭐

**Test:** `TestPemanasan01FormatSSE`

Ubah `Event` menjadi teks wire format SSE.

- Baris `id: <ID>` hanya jika `ID` tidak kosong, lalu `event: <Event>` hanya jika `Event` tidak kosong.
- Satu baris `data: ...` untuk **setiap** baris di `Data` (pisahkan dengan `"\n"`). `Data` kosong tetap menghasilkan satu baris `data: `.
- Akhiri dengan satu baris kosong (jadi string berakhir `"\n\n"`).

| Input | Output |
|---|---|
| `{Data: "halo"}` | `"data: halo\n\n"` |
| `{ID: "7", Event: "order", Data: "a\nb"}` | `"id: 7\nevent: order\ndata: a\ndata: b\n\n"` |
| `{Event: "ping"}` | `"event: ping\ndata: \n\n"` |
| `{Data: "x\n"}` | `"data: x\ndata: \n\n"` |

<details><summary>Petunjuk</summary>

`strings.Split(e.Data, "\n")` selalu menghasilkan minimal satu elemen (untuk string kosong: `[""]`), jadi aturan "Data kosong tetap satu baris data" terpenuhi otomatis. Rangkai dengan `strings.Builder`.

</details>

---

## Pemanasan 2 — LastEventID ⭐

**Test:** `TestPemanasan02LastEventID`

Baca posisi terakhir yang sudah diterima client dari request reconnect.

- Utamakan header `Last-Event-ID`. Jika kosong, pakai query `lastEventId` (dipakai sebagian polyfill EventSource).
- Hanya bilangan bulat `>= 0` yang valid. Kosong, bukan angka, atau negatif → `0`.

| Header | Query | Output |
|---|---|---|
| `42` | | `42` |
| | `?lastEventId=7` | `7` |
| `5` | `?lastEventId=9` | `5` |
| `abc` | | `0` |
| `-3` | | `0` |

<details><summary>Petunjuk</summary>

`r.Header.Get` dan `r.URL.Query().Get` mengembalikan string kosong bila tidak ada. `strconv.Atoi` mengembalikan error untuk string kosong maupun bukan angka, jadi satu pengecekan `err != nil || n < 0` sudah cukup.

</details>

---

## Soal 1 — ParseSSE ⭐⭐

**Test:** `TestSoal01ParseSSE`

Implementasikan parser stream SSE: `ParseSSE(r io.Reader, emit func(Event)) error`.

Aturan (subset spesifikasi WHATWG, lihat materi 3.1):

1. Baca **per baris**. Akhir baris `\n` atau `\r\n` (buang `\r` di ujung). `\r` tunggal tidak perlu didukung.
2. Baris diawali `:` adalah komentar → abaikan.
3. Selain itu, pecah di `:` **pertama**: kiri = nama field, kanan = value. Jika value diawali spasi, buang **satu** spasi saja. Baris tanpa `:` berarti nama field = seluruh baris, value = `""`.
4. Field:
   - `data` → tambahkan value + `"\n"` ke buffer data.
   - `event` → set nama event.
   - `id` → set last event ID (value boleh kosong, artinya me-reset ke `""`). ID ini **tetap berlaku** untuk event-event berikutnya sampai diganti.
   - field lain (termasuk `retry`) → abaikan.
5. Baris kosong = kirim event:
   - Jika **tidak ada** field `data` sejak event terakhir → jangan panggil `emit`.
   - Jika ada → `emit(Event{ID: lastID, Event: nama atau "message" jika kosong, Data: buffer tanpa "\n" terakhir})`.
   - Dalam kedua kasus, reset buffer data dan nama event (tapi **bukan** ID).
6. EOF → kembalikan `nil`. Event yang belum diakhiri baris kosong **dibuang**. Error baca lain → kembalikan error itu (event sebelumnya tetap sudah di-`emit`).
7. **Streaming:** `emit` harus dipanggil begitu baris kosong terbaca, bukan setelah stream selesai. Test memakai `io.Pipe` yang tidak pernah ditutup untuk memeriksa ini.

```
"id: 5\ndata: x\n\ndata: y\n\n"
→ {ID:"5", Event:"message", Data:"x"}, {ID:"5", Event:"message", Data:"y"}

": keepalive\r\ndata:tanpa spasi\r\ndata:  dua spasi\r\n\r\n"
→ {Event:"message", Data:"tanpa spasi\n dua spasi"}
```

<details><summary>Petunjuk</summary>

`bufio.NewReader(r).ReadString('\n')` mengembalikan baris beserta `\n`-nya, dan `io.EOF` bila stream habis (baris terakhir tanpa `\n` boleh langsung dibuang). `bufio.Scanner` juga bisa, tapi ingat batas default 64 KB per baris dan cek `sc.Err()`. `strings.Cut(line, ":")` memisahkan di titik dua pertama. Simpan `hasData bool` terpisah, karena `data:` dengan value kosong tetap dihitung sebagai "ada data".

</details>

---

## Soal 2 — SSEHandler ⭐⭐⭐

**Test:** `TestSoal02SSEHandler`

Buat handler SSE di atas `EventLog`:

- Header `Content-Type: text/event-stream` dan `Cache-Control: no-cache`, lalu **flush segera** supaya client menerima header walau belum ada event.
- Mulai dari `LastEventID(r)`: kirim semua event dengan ID lebih besar (format dengan `FormatSSE`).
- Lalu tunggu event baru dan kirim begitu di-`Append`. Flush setelah setiap kiriman.
- Berhenti (return) begitu `r.Context()` selesai.

Test mengirim `Last-Event-ID: 1` ke log berisi 3 event, mengharapkan event 2 dan 3, lalu menambahkan event 4 dan 5 dan mengharapkan keduanya datang tanpa reconnect. Terakhir test membatalkan request, dan handler harus selesai dalam 2 detik.

<details><summary>Petunjuk</summary>

Pola loop-nya: `evs, wait := log.Since(last)`, tulis semua `evs`, majukan `last` (`strconv.Atoi(e.ID)`), flush, lalu `select` pada `wait` dan `r.Context().Done()`. Flush bisa lewat `http.NewResponseController(w).Flush()` atau `w.(http.Flusher)`. Ingat `Since` mengembalikan channel di dalam lock yang sama dengan snapshot, jadi tidak ada event yang terlewat di celah antara membaca dan menunggu.

</details>

---

## Soal 3 — LongPollHandler ⭐⭐

**Test:** `TestSoal03LongPollHandler`

Handler long polling untuk `GET ?after=N`:

| Kondisi | Respons |
|---|---|
| `after` tidak ada | anggap `0` |
| `after` bukan bilangan bulat `>= 0` (`x`, `-1`, `1.5`) | `400` |
| Ada event dengan ID > N | `200`, `Content-Type: application/json`, body array JSON `[]Event` |
| Belum ada, lalu ada `Append` sebelum timeout | `200` seperti di atas, **segera** setelah Append |
| Belum ada sampai `timeout` | `204` tanpa body |
| Client memutus koneksi | langsung return |

Timeout dihitung sejak request datang (bukan di-reset setiap kali dibangunkan).

<details><summary>Petunjuk</summary>

Buat `time.NewTimer(timeout)` sekali di awal (dan `defer timer.Stop()`), lalu loop: `Since(after)` → kalau ada event, encode dan return; kalau tidak, `select` pada `wait`, `timer.C`, dan `r.Context().Done()`. Kalau `wait` yang terpicu, ulangi loop.

</details>

---

## Soal 4 — PollLoop ⭐⭐

**Test:** `TestSoal04PollLoop`

Client long polling: ulangi `GET baseURL + "?after=N"` dengan `http.NewRequestWithContext(ctx, ...)`.

- `200`: decode `[]Event`, panggil `handle` untuk tiap event **berurutan**, lalu `N` = ID event terakhir.
- `204`: poll lagi dengan `N` yang sama.
- Status lain: kembalikan error yang menyebut status kodenya (misalnya `"poll: status 500"`).
- `ctx` selesai (termasuk saat dibatalkan dari dalam `handle`): kembalikan `ctx.Err()`, bukan error jaringan yang dibungkus.
- Selalu tutup `resp.Body`.

Test server mengirim `[1,2]`, lalu `204`, lalu `[3]`, lalu `[4,5]`, lalu menahan request. Test memeriksa urutan `?after=` yang dikirim: `0, 2, 2, 3`.

<details><summary>Petunjuk</summary>

Saat `client.Do` gagal, cek `ctx.Err()` lebih dulu: kalau tidak nil, itulah alasan sebenarnya. Setelah memproses event dalam satu response, cek `ctx.Err()` lagi supaya loop berhenti tanpa mengirim request baru yang sia-sia.

</details>

---

## Soal 5 — Follow (client SSE yang tahan putus) ⭐⭐⭐

**Test:** `TestSoal05Follow`

Tiru perilaku `EventSource` di browser:

1. `GET url` dengan header `Accept: text/event-stream`. Jika `lastID` tidak kosong, tambahkan header `Last-Event-ID: <lastID>`.
2. Status `200`: parse body dengan `ParseSSE` (Soal 1). Untuk setiap event, panggil `handle` dan simpan `e.ID` sebagai `lastID` baru.
3. Stream berakhir (EOF atau error jaringan): tunggu `retry`, lalu kembali ke langkah 1 dengan `lastID` terbaru.
4. Status `204`: server menyuruh berhenti → kembalikan `nil`.
5. Status lain: kembalikan error.
6. `ctx` selesai kapan pun (termasuk saat menunggu `retry`): kembalikan `ctx.Err()`.

Test server mengirim paling banyak 2 event per koneksi lalu memutus. Header `Last-Event-ID` yang diharapkan per koneksi: `""`, `"2"`, `"4"`, `"5"` (yang terakhir dijawab `204`). Event ke-3 punya nama `tick` dan data dua baris.

<details><summary>Petunjuk</summary>

Loop luar = satu koneksi per iterasi. Jeda: `select { case <-ctx.Done(): return ctx.Err(); case <-time.After(retry): }`. Saat `ctx` dibatalkan, `ParseSSE` akan kembali dengan error baca dari body, lalu `select` di atas langsung melihat `ctx.Done()`. Karena `ParseSSE` menyimpan ID yang "menempel", `e.ID` selalu berisi last event ID terkini.

</details>

---

## Tantangan lanjutan (opsional)

1. Tambahkan keep-alive ke `SSEHandler`: kirim `": ping\n\n"` setiap 15 detik bila tidak ada event. Tulis test dengan `testing/synctest` supaya tidak perlu menunggu 15 detik sungguhan.
2. Buat `EventLog` versi ring buffer yang hanya menyimpan 1.000 event terakhir. Bila `Last-Event-ID` sudah terlalu lama, kirim `event: reset` supaya client memuat ulang state penuh.
3. Tambahkan dukungan field `retry:` ke `Follow`: jeda reconnect mengikuti nilai dari server, plus jitter acak ±20%.
