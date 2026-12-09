# Latihan: http.Client: Transport, Connection Pool & Timeout

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/06-http/04-client/`.

Semua test memakai server lokal `httptest` di `127.0.0.1` dengan port acak, jadi tidak butuh internet. Beberapa test **menghitung koneksi TCP baru** yang diterima server (lewat `http.Server.ConnState`). Solusi yang "berhasil tapi boros koneksi" akan gagal. Itu disengaja: di production, pemborosan koneksi adalah bug.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (timeout, membaca dan menutup body, status bukan error). Soal 1–6 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — NewClient ⭐

**Test:** `TestPemanasan01NewClient`

Kembalikan `*http.Client` **baru** dengan `Timeout` sesuai argumen.

```go
c := NewClient(2 * time.Second)
c.Timeout                // 2s
c == http.DefaultClient  // false
```

Test juga mengirim request ke server yang sengaja lambat (5 detik) dengan `NewClient(150 * time.Millisecond)` dan memastikan request gagal jauh sebelum 5 detik.

<details><summary>Petunjuk</summary>

Satu baris: `return &http.Client{Timeout: timeout}`. `Transport` boleh dibiarkan nil (artinya `http.DefaultTransport`).

</details>

---

## Pemanasan 2 — GetBody ⭐

**Test:** `TestPemanasan02GetBody`

`GetBody(ctx, c, url)` melakukan GET dan mengembalikan isi body.

```go
GetBody(ctx, c, srv.URL+"/ok")     // "halo dunia", nil
GetBody(ctx, c, srv.URL+"/hilang") // "", error yang memuat "404"
GetBody(ctx, c, srv.URL+"/big")    // body 2 MiB → hanya 1 MiB pertama yang dikembalikan
```

Syarat yang diperiksa test:

- Request membawa `ctx` (context dengan timeout 100 ms ke server lambat harus gagal cepat).
- Status di luar 2xx → error berisi kode status.
- Body **selalu** dibaca habis dan ditutup: 10 request berurutan (5 sukses, 5 berstatus 404) hanya boleh membuka **1** koneksi.

<details><summary>Petunjuk</summary>

- `http.NewRequestWithContext(ctx, http.MethodGet, url, nil)` lalu `c.Do(req)`.
- `defer resp.Body.Close()` tepat setelah `err` dicek.
- `io.ReadAll(io.LimitReader(resp.Body, 1<<20))`.
- Pada jalur 404, body juga harus dibaca (supaya koneksi kembali ke pool) sebelum kamu mengembalikan error. Cara paling mudah: selalu baca body dulu, baru periksa status.

</details>

---

## Soal 1 — NewTransport ⭐

**Test:** `TestSoal01NewTransport`

Buat Transport untuk client yang memanggil satu service internal dengan trafik tinggi:

| Field | Nilai |
|---|---|
| `MaxIdleConns` | 200 |
| `MaxIdleConnsPerHost` | 50 |
| `IdleConnTimeout` | 90s |
| `TLSHandshakeTimeout` | 5s |
| `ResponseHeaderTimeout` | 10s |

Field lain (Proxy, DialContext, ForceAttemptHTTP2) harus tetap terisi seperti `http.DefaultTransport`, dan `http.DefaultTransport` sendiri **tidak boleh** berubah.

Test lalu menembakkan 3 gelombang × 20 request paralel dan memastikan server hanya melihat paling banyak 20 koneksi. Dengan nilai default (`MaxIdleConnsPerHost` = 2), angkanya sekitar 50-an.

<details><summary>Petunjuk</summary>

`http.DefaultTransport.(*http.Transport).Clone()` memberi salinan lengkap. Jangan menulis `t := http.DefaultTransport.(*http.Transport)` lalu mengubah field-nya: itu pointer ke objek global.

</details>

---

## Soal 2 — DrainAndClose ⭐⭐

**Test:** `TestSoal02DrainAndClose`

Buang sisa body **maksimal `MaxDrain` (256 KiB)**, lalu tutup.

Test memeriksa tiga hal:

1. Lima request yang masing-masing hanya membaca 10 byte pertama lalu memanggil `DrainAndClose` hanya membuka **1** koneksi.
2. Untuk server yang mengirim body **tanpa ujung**, `DrainAndClose` harus selesai (tidak membaca selamanya).
3. `Close` selalu dipanggil.

<details><summary>Petunjuk</summary>

`io.Copy(io.Discard, io.LimitReader(body, MaxDrain))`, lalu `return body.Close()`. Saat body lebih besar dari batas, `Close` akan membuang koneksinya, dan itu memang yang diinginkan.

</details>

---

## Soal 3 — AuthTransport ⭐⭐

**Test:** `TestSoal03AuthTransport`

`AuthTransport` adalah `http.RoundTripper` yang menambahkan `Authorization: Bearer <Token>`.

```go
c := &http.Client{Transport: &AuthTransport{Token: "rahasia"}}
req, _ := http.NewRequest("GET", url, nil)
c.Do(req)
// server menerima "Authorization: Bearer rahasia"
// req.Header.Get("Authorization") == "" ← request pemanggil TIDAK berubah
```

- `Base` nil → `http.DefaultTransport`.
- Test juga memakai `Base` palsu untuk memastikan `Base` benar-benar dipakai.

<details><summary>Petunjuk</summary>

Kontrak `RoundTripper`: jangan memodifikasi request. `r := req.Clone(req.Context())` menyalin header secara dalam (deep copy), jadi `r.Header.Set(...)` aman.

</details>

---

## Soal 4 — RetryTransport ⭐⭐⭐

**Test:** `TestSoal04RetryTransport`

Retry yang aman. Aturan lengkap ada di doc comment `RetryTransport`. Ringkasnya:

| Situasi | Perilaku |
|---|---|
| GET, base mengembalikan 503, 503, 200 (`MaxAttempts` 5) | 3 percobaan, kembalikan 200 |
| GET, error jaringan lalu 200 | 2 percobaan, kembalikan 200 |
| GET, 404 | 1 percobaan, kembalikan 404 |
| GET, selalu 500, `MaxAttempts` 3 | 3 percobaan, kembalikan response 500 **terakhir** |
| `MaxAttempts` 0 | dianggap 1 |
| POST tanpa `Idempotency-Key` | 1 percobaan, apa pun hasilnya |
| POST dengan `Idempotency-Key` + body | diulang; **setiap** percobaan mengirim body yang utuh |
| Context dibatalkan saat menunggu backoff | segera kembalikan `(nil, context.Canceled)` |

Test juga memastikan body response yang gagal **ditutup** sebelum percobaan berikutnya (kalau tidak, koneksi bocor).

<details><summary>Petunjuk</summary>

- Tentukan dulu apakah request boleh diulang: method idempotent atau ada `Idempotency-Key`, dan (jika ada body) `req.GetBody != nil`. Jika tidak boleh, jumlah percobaan = 1.
- Loop `for n := 1; ; n++`. Untuk `n > 1` dan body tidak nil: `body, err := req.GetBody()`, `r := req.Clone(req.Context())`, `r.Body = body`.
- Kembalikan langsung jika `n == attempts`, atau tidak ada error dan status bukan 5xx.
- Backoff: `t.Backoff << (n-1)`. Tunggu dengan `select` antara `timer.C` dan `req.Context().Done()`.

</details>

---

## Soal 5 — SameHostRedirect ⭐⭐

**Test:** `TestSoal05SameHostRedirect`

Buat fungsi untuk `http.Client.CheckRedirect`:

- Redirect ke host yang sama dengan request pertama (`via[0].URL.Host`, termasuk port) diikuti, maksimal `max` kali.
- Redirect ke-(`max`+1) → `ErrTooManyRedirects`.
- Redirect ke host lain → **tidak diikuti**, pemanggil menerima response 3xx-nya tanpa error.

```go
c := &http.Client{CheckRedirect: SameHostRedirect(3)}
c.Get(srv + "/a")      // /a → /b → /final: body "sampai"
c.Get(srv + "/keluar") // 302 ke server lain: resp.StatusCode == 302, err == nil
c.Get(srv + "/loop")   // err: errors.Is(err, ErrTooManyRedirects)
```

Test memakai dua `httptest.Server` (port berbeda = host berbeda).

<details><summary>Petunjuk</summary>

`len(via)` adalah jumlah request yang sudah dikirim sebelum `req`, jadi saat redirect pertama `len(via) == 1`. Kembalikan `http.ErrUseLastResponse` untuk host lain. Error lain yang kamu kembalikan akan dibungkus `*url.Error`, dan `errors.Is` tetap bisa menemukannya.

</details>

---

## Soal 6 — Classify ⭐⭐

**Test:** `TestSoal06Classify`

Kelompokkan error dari client ke `KindNone`, `KindTimeout`, `KindCanceled`, atau `KindOther`. Test membuat error **sungguhan**:

| Sumber error | Harus |
|---|---|
| `nil` | `KindNone` |
| `Client.Timeout` habis | `KindTimeout` |
| deadline context habis | `KindTimeout` |
| context dibatalkan dengan `cancel()` | `KindCanceled` |
| `Transport.ResponseHeaderTimeout` habis | `KindTimeout` |
| koneksi ditolak (port tertutup) | `KindOther` |

<details><summary>Petunjuk</summary>

Error dibungkus `*url.Error`. Pakai `errors.Is(err, context.Canceled)`, `errors.Is(err, context.DeadlineExceeded)`, dan `errors.As(err, &ne)` dengan `var ne net.Error` lalu `ne.Timeout()`. Satu jenis timeout di tabel di atas **tidak** memenuhi `errors.Is(err, context.DeadlineExceeded)`. Yang mana? Lihat materi bagian 5.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan **jitter** ke `RetryTransport` (misalnya ±50% dari backoff) dan hormati header `Retry-After` dari response 503.
2. Tulis `LoggingTransport` yang mencatat durasi **sampai body selesai dibaca**, bukan hanya sampai header diterima. Petunjuk: bungkus `resp.Body` dengan tipe yang mencatat waktu saat `Close` atau `io.EOF`.
3. Pakai `net/http/httptrace` (`GotConn` dengan field `Reused`) untuk membuktikan connection reuse tanpa menghitung dari sisi server.
