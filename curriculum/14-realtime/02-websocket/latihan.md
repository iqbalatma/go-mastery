# Latihan: WebSocket: Handshake, Frame & Ping/Pong

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/14-realtime/02-websocket/`.

**Aturan main:** Soal 1–4 (handshake dan frame) cukup memakai stdlib: `crypto/sha1`, `encoding/base64`, `encoding/binary`, `io`, `strings`, `unicode/utf8`. Pemanasan 2, Soal 5, dan Soal 6 memakai `github.com/coder/websocket` (dan `github.com/coder/websocket/wsjson`), yang sudah tersedia di `go.mod`. Semua test berjalan di `httptest` lokal.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (rumus Accept dan server echo dengan `coder/websocket`). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — ComputeAccept ⭐

**Test:** `TestPemanasan01ComputeAccept`

Hitung `Sec-WebSocket-Accept` dari `Sec-WebSocket-Key`: `base64(SHA-1(key + websocketGUID))`. Konstanta `websocketGUID` sudah ada di `soal.go`.

| Key | Accept |
|---|---|
| `dGhlIHNhbXBsZSBub25jZQ==` (contoh RFC) | `s3pPLMBiTxaQ9kYGzzhZRbK+xOo=` |
| `x3JJHMbDL1EzLkh9GBhXDw==` | `HSmrc0sMlYUkAGmm5OPpG2HaGWk=` |

Key **tidak** di-decode dulu; string base64-nya langsung disambung dengan GUID.

<details><summary>Petunjuk</summary>

`sha1.Sum([]byte(key + websocketGUID))` mengembalikan `[20]byte`. Encode dengan `base64.StdEncoding.EncodeToString(h[:])`.

</details>

---

## Pemanasan 2 — UpperEcho ⭐

**Test:** `TestPemanasan02UpperEcho`

Tulis handler WebSocket dengan `coder/websocket`:

- `websocket.Accept(w, r, nil)`; jika error, langsung return (Accept sudah menulis response error).
- Loop: `Read` satu pesan. Pesan **teks** dibalas versi HURUF BESAR (tetap teks). Pesan **biner** dibalas apa adanya (tetap biner).
- Saat `Read` error (misalnya client menutup koneksi), return. Pastikan koneksi ditutup (`defer c.CloseNow()`).

```
client kirim text "halo"           → terima text "HALO"
client kirim binary [00 61 ff]     → terima binary [00 61 ff]
client Close(1000)                 → handler return
```

<details><summary>Petunjuk</summary>

Contoh echo di bagian Dasar hampir sama persis. `Read` mengembalikan `(websocket.MessageType, []byte, error)`. Pakai `bytes.ToUpper` hanya bila `typ == websocket.MessageText`, lalu `Write` dengan `typ` yang sama.

</details>

---

## Soal 1 — ValidateHandshake ⭐⭐

**Test:** `TestSoal01ValidateHandshake`

Validasi request handshake dan kembalikan nilai `Sec-WebSocket-Accept`. Periksa **berurutan**, dan kembalikan error pertama yang ditemui:

1. Method bukan `GET` → `ErrMethod`.
2. Header `Upgrade` tidak mengandung token `websocket`, **atau** header `Connection` tidak mengandung token `upgrade` → `ErrNotUpgrade`. Token dibandingkan case-insensitive. Header bisa berupa daftar dipisah koma (`keep-alive, Upgrade`). `Connection: upgraded` **tidak** valid.
3. `Sec-WebSocket-Version` bukan tepat `"13"` → `ErrVersion`.
4. `Sec-WebSocket-Key` kosong, bukan base64 standar, atau hasil decode-nya bukan 16 byte → `ErrKey`.
5. Semua lolos → `(ComputeAccept(key), nil)`.

Test terakhir memakai fungsimu di server sungguhan: handshake divalidasi, koneksi di-*hijack*, response 101 ditulis manual, lalu satu frame teks dikirim. Client `coder/websocket` harus bisa membacanya.

<details><summary>Petunjuk</summary>

Untuk token: loop `r.Header.Values(name)`, `strings.Split(v, ",")`, `strings.TrimSpace`, lalu `strings.EqualFold`. Untuk key: `base64.StdEncoding.DecodeString(key)` lalu cek `len(b) == 16`.

</details>

---

## Soal 2 — EncodeFrame ⭐⭐

**Test:** `TestSoal02EncodeFrame`

Susun `Frame` menjadi byte wire format (materi bagian 2):

- Byte 0: `0x80` jika `Fin`, di-OR dengan `Opcode`. Bit RSV selalu 0.
- Byte 1: `0x80` jika `Masked`, di-OR dengan panjang 7 bit.
- Panjang ≤ 125: langsung di 7 bit. 126–65535: nilai `126` + 2 byte big-endian. Lebih besar: nilai `127` + 8 byte big-endian. Selalu pakai bentuk terpendek.
- Jika `Masked`: tulis 4 byte `MaskKey`, lalu payload yang di-XOR `MaskKey[i%4]`.
- **Jangan** mengubah `f.Payload` milik pemanggil (test memeriksanya).

```
{Fin, OpText, "Hello"}                      → 81 05 48 65 6c 6c 6f
{Fin, OpText, Masked, 37 fa 21 3d, "Hello"} → 81 85 37 fa 21 3d 7f 9f 4d 51 58
{OpText, "Hel"} (FIN=0)                     → 01 03 48 65 6c
{Fin, OpPong} (kosong)                      → 8a 00
```

<details><summary>Petunjuk</summary>

`binary.BigEndian.AppendUint16` / `AppendUint64` menambahkan angka big-endian ke slice. Untuk mask, tulis hasil XOR ke slice output (`append(out, b^key[i%4])`), bukan ke `f.Payload`.

</details>

---

## Soal 3 — DecodeFrame ⭐⭐⭐

**Test:** `TestSoal03DecodeFrame`

Baca **tepat satu** frame dari `r` dan kembalikan `Frame` dengan payload yang sudah di-unmask (`Masked` dan `MaskKey` tetap diisi sesuai wire).

Error yang harus dikembalikan (cek dengan `errors.Is`):

| Kondisi | Error |
|---|---|
| Stream habis sebelum byte pertama | `io.EOF` |
| Stream habis di tengah frame (header, panjang, kunci, payload) | `io.ErrUnexpectedEOF` |
| Bit RSV menyala | `ErrProtocol` |
| Opcode bukan 0x0/0x1/0x2/0x8/0x9/0xA | `ErrProtocol` |
| Control frame (opcode ≥ 0x8) dengan FIN = 0 atau panjang > 125 | `ErrProtocol` |
| Panjang 64 bit dengan MSB menyala | `ErrProtocol` |
| Panjang > `maxPayload` | `ErrTooLarge` |

Test mengirim header yang mengklaim payload 2^62 byte dengan `maxPayload` 1 MB. Kalau kamu mengalokasikan buffer sebelum mengecek batas, test akan gagal karena panic.

<details><summary>Petunjuk</summary>

`io.ReadFull` mengembalikan `io.EOF` bila 0 byte terbaca dan `io.ErrUnexpectedEOF` bila terbaca sebagian. Untuk header 2 byte pertama, teruskan error-nya apa adanya. Untuk semua bacaan **sesudahnya**, ubah `io.EOF` menjadi `io.ErrUnexpectedEOF` (helper kecil `readFull` membantu). Simpan panjang sebagai `uint64`, cek MSB (`n>>63 != 0`), lalu cek `n > uint64(maxPayload)` sebelum `make`.

</details>

---

## Soal 4 — Assemble ⭐⭐

**Test:** `TestSoal04Assemble`

Gabungkan urutan frame menjadi pesan utuh (materi bagian 5):

- `OpText`/`OpBinary` memulai pesan. Jika `Fin`, pesan langsung selesai.
- `OpContinuation` menambah data ke pesan yang sedang berjalan; jika `Fin`, pesan selesai.
- Control frame (`OpClose`, `OpPing`, `OpPong`) **dilewati**, termasuk yang menyelip di tengah pesan.
- Pesan teks yang selesai harus UTF-8 valid. Validasi pesan **utuh**: karakter multi-byte boleh terbelah di antara fragmen.
- Tidak ada pesan sama sekali → `len(result) == 0`, error `nil`.

Error (kembalikan `nil, err`):

| Kondisi | Error |
|---|---|
| Continuation tanpa pesan yang sedang berjalan | `ErrProtocol` |
| Text/binary baru saat pesan sebelumnya belum selesai | `ErrProtocol` |
| Frame habis di tengah pesan | `io.ErrUnexpectedEOF` |
| Pesan teks bukan UTF-8 | `ErrInvalidUTF8` |

```
[text FIN=0 "Hel", ping, continuation FIN=1 "lo"] → [{OpText "Hello"}]
[text FIN=0 "caf\xc3", continuation FIN=1 "\xa9"] → [{OpText "café"}]
```

<details><summary>Petunjuk</summary>

Simpan `cur *Message` (nil = tidak ada pesan berjalan). Salin payload frame pertama (`append([]byte(nil), f.Payload...)`) supaya hasil tidak berbagi memori dengan input. Validasi dengan `utf8.Valid(cur.Data)` saat pesan selesai.

</details>

---

## Soal 5 — RPCHandler ⭐⭐⭐

**Test:** `TestSoal05RPCHandler`

Buat endpoint WebSocket JSON-RPC mini dengan `coder/websocket`:

- `websocket.Accept` dengan `AcceptOptions{OriginPatterns: allowedOrigins}`. Origin asing harus ditolak **403** (sudah dilakukan library bila opsinya benar). Request tanpa `Origin` diterima.
- `c.SetReadLimit(1024)`. Pesan lebih besar → library menutup koneksi dengan **1009**.
- Loop: `wsjson.Read` sebuah `Request`, balas `wsjson.Write` sebuah `Response` dengan `ID` yang sama, **berurutan**:
  - `"sum"` → `Result` = jumlah `Params` (kosong → 0).
  - `"max"` → `Result` = nilai terbesar; `Params` kosong → `Error` tidak kosong.
  - method lain → `Error` tidak kosong (misalnya `"method tidak dikenal: x"`).
- Pesan yang bukan JSON → koneksi ditutup dengan **1007** (`wsjson.Read` melakukannya otomatis).
- Saat `Read` error, return. `defer c.CloseNow()`.

```json
→ {"id":1,"method":"sum","params":[1,2,3]}
← {"id":1,"result":6}
→ {"id":3,"method":"max","params":[]}
← {"id":3,"result":0,"error":"params kosong"}
```

<details><summary>Petunjuk</summary>

Jangan pakai `r.Context()` setelah `Accept`; buat context sendiri (`context.Background()` sudah cukup di sini). `slices.Max` panic untuk slice kosong, jadi cek panjangnya dulu. Test origin memakai pola `"app.example.com"` dan Origin `https://app.example.com`.

</details>

---

## Soal 6 — Heartbeat ⭐⭐

**Test:** `TestSoal06Heartbeat`

Deteksi koneksi mati dengan ping/pong:

- Setiap `interval`, panggil `c.Ping` dengan context ber-timeout `timeout` (turunan dari `ctx`).
- `ctx` selesai → kembalikan `ctx.Err()`.
- Ping gagal (pong tidak datang dalam `timeout`) → `c.CloseNow()`, lalu kembalikan error yang membungkus error ping (misalnya `fmt.Errorf("heartbeat: %w", err)`).

Test 1: client membaca (`CloseRead`) sehingga pong selalu datang. Dengan interval 20ms, server harus menerima ≥ 3 pong dalam 250ms, dan `Heartbeat` mengembalikan `context.Canceled` setelah ctx dibatalkan.
Test 2: client tidak pernah membaca, sehingga pong tidak pernah dikirim. `Heartbeat` harus mengembalikan error (bukan error context) setelah setidaknya `timeout`.

Di kedua test, server sudah memanggil `CloseRead`, karena `Ping` butuh pembaca yang berjalan bersamaan.

<details><summary>Petunjuk</summary>

`time.NewTicker(interval)` + `select` pada `ctx.Done()` dan `ticker.C`. Buat `context.WithTimeout(ctx, timeout)` per ping dan panggil `cancel()` setelahnya (jangan `defer` di dalam loop). Bila ping gagal tetapi `ctx.Err() != nil`, kembalikan `ctx.Err()`, karena penyebabnya pembatalan, bukan peer yang mati.

</details>

---

## Tantangan lanjutan (opsional)

1. Gabungkan `DecodeFrame` dan `Assemble` menjadi `ReadMessage(r io.Reader, maxMessage int64)` yang membaca frame demi frame dari koneksi, menjawab ping dengan pong, dan membatasi **total** ukuran pesan (bukan hanya per frame).
2. Tulis server WebSocket minimal tanpa library: `ValidateHandshake` + Hijack + `DecodeFrame`/`EncodeFrame`, yang menolak frame client tanpa mask dengan close 1002. Uji dengan `websocket.Dial`.
3. Tambahkan ke `RPCHandler` autentikasi lewat pesan pertama: `{"type":"auth","token":"..."}` dalam 2 detik, atau koneksi ditutup dengan kode `4001`.
