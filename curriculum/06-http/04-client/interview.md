# Interview: http.Client: Transport, Connection Pool & Timeout

Pertanyaan tentang `http.Client` sering dipakai interviewer untuk memisahkan kandidat yang "pernah memanggil API" dari yang pernah mengoperasikan service di production. Jawaban yang kuat selalu menyebut akibat nyata: goroutine menggantung, koneksi bocor, port habis, transaksi ganda. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda http.Client dan http.Transport?

<details><summary>Lihat jawaban</summary>

`http.Client` adalah lapisan atas: mengikuti redirect (`CheckRedirect`), mengelola cookie (`Jar`), dan menerapkan `Timeout` total. Ia mendelegasikan pengiriman satu request ke `Transport` yang bertipe interface `http.RoundTripper`.

`*http.Transport` adalah implementasi `RoundTripper` bawaan: dial TCP, TLS, HTTP/1.1 dan HTTP/2, dan **connection pool**. Karena pool tinggal di Transport, Transport-lah yang harus dipakai ulang. Client sendiri murah (struct kecil), tapi Client baru dengan Transport baru berarti pool baru.

</details>

### Kenapa http.Get dan http.DefaultClient dianggap berbahaya di production?

<details><summary>Lihat jawaban</summary>

1. `Timeout` 0: request ke upstream yang menggantung akan menunggu selamanya, menahan goroutine, koneksi, dan memori.
2. Global: library lain bisa mengubah `http.DefaultClient` atau `http.DefaultTransport` dan memengaruhi seluruh program.
3. `MaxIdleConnsPerHost` efektif 2 sehingga trafik paralel ke satu host terus membuka koneksi baru.

Jawaban senior menambahkan: buat client per upstream, dengan timeout yang sesuai SLA upstream itu, dan suntikkan lewat constructor supaya bisa diganti di test.

</details>

### Kapan sebuah koneksi bisa dipakai ulang?

<details><summary>Lihat jawaban</summary>

Untuk HTTP/1.1, koneksi kembali ke pool hanya jika body response dibaca sampai EOF (atau memang kosong) dan ditutup. Kalau body ditutup sebelum habis, Transport tidak bisa memastikan posisi stream di koneksi itu, sehingga koneksi ditutup. Server juga harus mengizinkan keep-alive (tidak mengirim `Connection: close`).

Pola yang aman: `defer resp.Body.Close()` setelah cek `err`, dan drain sisa body dengan batas (`io.Copy(io.Discard, io.LimitReader(body, 256<<10))`) bila belum dibaca habis.

</details>

### Jelaskan jebakan MaxIdleConnsPerHost.

<details><summary>Lihat jawaban</summary>

Nilai 0 berarti `http.DefaultMaxIdleConnsPerHost` = 2. Field ini tidak membatasi koneksi **aktif**, hanya berapa koneksi idle yang **disimpan** per host. Dengan 50 request paralel ke satu service, 50 koneksi dibuka, lalu 48 ditutup setelah selesai. Gelombang berikutnya membuka 48 koneksi baru lagi. Akibatnya: handshake berulang (latensi), ribuan socket TIME_WAIT, dan pada kasus parah ephemeral port habis (`cannot assign requested address`).

Perbaikannya: `DefaultTransport.Clone()` lalu set `MaxIdleConnsPerHost` mendekati konkurensi puncak, dan pastikan `MaxIdleConns` tidak lebih kecil.

</details>

### Apa beda Client.Timeout, context deadline, dan ResponseHeaderTimeout?

<details><summary>Lihat jawaban</summary>

- `Client.Timeout`: batas total satu request, termasuk semua redirect **dan membaca body**. Sama untuk semua request client itu.
- Context deadline: juga batas total termasuk body, tapi per request, dan bisa diturunkan dari request masuk (`r.Context()`), sehingga pembatalan dari user ikut merambat.
- `Transport.ResponseHeaderTimeout`: hanya fase menunggu header response setelah request terkirim. Tidak membatasi body.

Untuk download besar atau streaming, `Client.Timeout` justru salah karena memotong body. Pakai timeout per fase (`Dialer.Timeout`, `TLSHandshakeTimeout`, `ResponseHeaderTimeout`) plus context.

</details>

### Status 500 dari server: apakah client.Do mengembalikan error?

<details><summary>Lihat jawaban</summary>

Tidak. `err` hanya terisi jika response tidak didapat (gagal konek, timeout, context batal, redirect gagal, error protokol). Status 4xx/5xx adalah response yang sah, sehingga pemanggil wajib memeriksa `resp.StatusCode`. Ini juga bagian dari kontrak `RoundTripper`: RoundTripper tidak boleh menafsirkan status sebagai error.

</details>

### Apa saja kontrak sebuah RoundTripper?

<details><summary>Lihat jawaban</summary>

1. Tidak boleh memodifikasi request (clone bila perlu mengubah header).
2. Tidak menafsirkan response: status apa pun dikembalikan sebagai response, bukan error.
3. Mengembalikan error hanya jika tidak ada response; kalau `err != nil`, response nil.
4. Menutup body request, bahkan saat error.
5. Aman dipakai banyak goroutine sekaligus.

Melanggar poin 1 menyebabkan bug yang sulit dilacak: header yang menumpuk saat retry, atau data race karena request yang sama dipakai bersamaan.

</details>

### Kapan retry aman dilakukan?

<details><summary>Lihat jawaban</summary>

Hanya jika mengulang tidak mengubah hasil: method safe/idempotent (GET, HEAD, OPTIONS, PUT, DELETE, dengan catatan PUT/DELETE harus benar-benar diimplementasikan idempotent oleh server), atau POST yang membawa `Idempotency-Key` yang dihormati server. Kegagalan yang layak di-retry: error jaringan, 502/503/504 (dan 429 dengan menghormati `Retry-After`). Jangan retry 4xx lain, dan jangan retry jika context sudah batal.

Tambahan wajib: body harus bisa diputar ulang (`req.GetBody`), response gagal di-drain dan ditutup, exponential backoff dengan jitter, dan batas percobaan. Tanpa itu, retry menjadi retry storm yang memperparah gangguan.

</details>

### Bagaimana http.Client memperlakukan redirect untuk POST?

<details><summary>Lihat jawaban</summary>

Untuk 301, 302, dan 303, POST diubah menjadi GET tanpa body (perilaku historis browser). Untuk 307 dan 308, method dan body dipertahankan, dengan syarat body bisa diputar ulang lewat `GetBody`; kalau tidak, client berhenti dan mengembalikan response 307/308 itu. Default-nya berhenti setelah 10 redirect dengan error `stopped after 10 redirects`.

</details>

### Kenapa redirect bisa menjadi masalah keamanan?

<details><summary>Lihat jawaban</summary>

Dua alasan:

1. **SSRF**: kalau service mengambil URL dari user (webhook, preview link), server jahat bisa me-redirect ke alamat internal (`169.254.169.254`, `localhost:6379`, service admin). Validasi URL awal saja tidak cukup; redirect dan hasil DNS juga harus divalidasi.
2. **Kebocoran kredensial**: Client membuang header sensitif yang diset manual saat pindah domain, tapi header yang dipasang RoundTripper kustom dipasang ulang di setiap hop. Token bisa terkirim ke domain lain.

Solusinya `CheckRedirect` yang membatasi host, atau `http.ErrUseLastResponse` untuk tidak mengikuti redirect sama sekali.

</details>

### Bagaimana membedakan timeout dan pembatalan di error client?

<details><summary>Lihat jawaban</summary>

`errors.Is(err, context.Canceled)` untuk pembatalan. Untuk timeout: `errors.Is(err, context.DeadlineExceeded)` atau `errors.As(err, &netErr) && netErr.Timeout()`. Keduanya perlu dicek karena `ResponseHeaderTimeout` hanya memenuhi yang kedua.

Kenapa penting: pembatalan biasanya berasal dari sisi kita (user menutup koneksi, shutdown), bukan tanda upstream bermasalah. Kalau keduanya dicatat sebagai "upstream error", alarm akan berbunyi untuk hal yang bukan masalah.

</details>

### Kenapa memakai DefaultTransport.Clone() dan bukan &http.Transport{}?

<details><summary>Lihat jawaban</summary>

`&http.Transport{}` dari nol tidak punya `Proxy` (proxy dari environment tidak dihormati), `DialContext` dengan timeout dan keep-alive TCP, `TLSHandshakeTimeout`, `IdleConnTimeout`, dan `ForceAttemptHTTP2`. `Clone()` menyalin semua default yang masuk akal itu, lalu kamu hanya mengubah yang perlu. Menulis langsung ke `http.DefaultTransport.(*http.Transport)` juga salah karena memutasi objek global.

</details>

---

## Tebak Output

### Soal 1

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    http.Error(w, "boom", 500)
}))
defer srv.Close()
resp, err := http.Get(srv.URL)
fmt.Println(resp.StatusCode, err)
```

<details><summary>Lihat jawaban</summary>

```
500 <nil>
```

Status 500 adalah response yang sah, bukan error transport.

</details>

### Soal 2

```go
resp, err := http.Get("http://127.0.0.1:1/") // tidak ada server di port 1
defer resp.Body.Close()
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
panic: runtime error: invalid memory address or nil pointer dereference
```

Panic terjadi **di baris `defer`**, bahkan sebelum `fmt.Println`: argumen `defer` (termasuk `resp.Body`) dievaluasi saat statement `defer` dijalankan, dan `resp` bernilai nil karena request gagal. Cek `err` dulu, baru `defer resp.Body.Close()`.

</details>

### Soal 3

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    http.Redirect(w, r, "/loop", http.StatusFound)
}))
defer srv.Close()
_, err := http.Get(srv.URL)
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
Get "/loop": stopped after 10 redirects
```

Kebijakan default `Client` berhenti setelah 10 redirect. Perhatikan URL di pesan error adalah URL redirect terakhir.

</details>

### Soal 4

```go
// server: kirim "awal", Flush, lalu diam 1 detik sebelum selesai
c := &http.Client{Timeout: 100 * time.Millisecond}
resp, err := c.Get(srv.URL)
fmt.Println("header ok err:", err)
_, err = io.ReadAll(resp.Body)
fmt.Println("read body err:", err)
```

<details><summary>Lihat jawaban</summary>

```
header ok err: <nil>
read body err: context deadline exceeded (Client.Timeout or context cancellation while reading body)
```

`Client.Timeout` juga menjaga pembacaan body. Header tiba tepat waktu, tapi body dipotong saat 100 ms habis.

</details>

### Soal 5

```go
// server mencetak method & path setiap request; /302 me-redirect ke /tujuan dengan 302
resp, _ := http.Post(srv.URL+"/302", "text/plain", strings.NewReader("data"))
```

Apa yang dicetak server?

<details><summary>Lihat jawaban</summary>

```
POST /302 body="data"
GET /tujuan body=""
```

Untuk 301/302/303, client mengubah POST menjadi GET tanpa body. Kalau server memakai 307 atau 308, yang tercetak adalah `POST /tujuan body="data"`.

</details>

### Soal 6

```go
c := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
    return http.ErrUseLastResponse
}}
resp, err := c.Get(srv.URL) // server: 302 Location: /loop
fmt.Println(resp.StatusCode, resp.Header.Get("Location"), err)
```

<details><summary>Lihat jawaban</summary>

```
302 /loop <nil>
```

`http.ErrUseLastResponse` menghentikan redirect dan mengembalikan response 3xx tanpa error. Body-nya belum ditutup, jadi pemanggil tetap wajib menutupnya.

</details>

---

## Live Coding

### Tulis RoundTripper yang menambahkan header User-Agent dan menghitung jumlah request per host.

<details><summary>Lihat jawaban</summary>

```go
type CountingUA struct {
    Base  http.RoundTripper
    UA    string
    mu    sync.Mutex
    count map[string]int
}

func (t *CountingUA) RoundTrip(req *http.Request) (*http.Response, error) {
    t.mu.Lock()
    if t.count == nil {
        t.count = make(map[string]int)
    }
    t.count[req.URL.Host]++
    t.mu.Unlock()

    r := req.Clone(req.Context())
    r.Header.Set("User-Agent", t.UA)

    base := t.Base
    if base == nil {
        base = http.DefaultTransport
    }
    return base.RoundTrip(r)
}
```

Yang dicari interviewer:

- `req.Clone`, bukan `req.Header.Set` langsung.
- Map dilindungi mutex karena RoundTripper dipakai banyak goroutine.
- Fallback ke `http.DefaultTransport`.
- Tidak menafsirkan status dan tidak menelan error.

</details>

### Tulis fungsi yang memanggil API JSON dengan benar.

`func FetchUser(ctx context.Context, c *http.Client, baseURL, id string) (User, error)`

<details><summary>Lihat jawaban</summary>

```go
func FetchUser(ctx context.Context, c *http.Client, baseURL, id string) (User, error) {
    u := baseURL + "/users/" + url.PathEscape(id)
    req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
    if err != nil {
        return User{}, err
    }
    req.Header.Set("Accept", "application/json")

    resp, err := c.Do(req)
    if err != nil {
        return User{}, fmt.Errorf("fetch user %s: %w", id, err)
    }
    defer func() {
        io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
        resp.Body.Close()
    }()

    if resp.StatusCode == http.StatusNotFound {
        return User{}, ErrNotFound
    }
    if resp.StatusCode != http.StatusOK {
        msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
        return User{}, fmt.Errorf("fetch user %s: status %d: %s", id, resp.StatusCode, msg)
    }

    var out User
    if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
        return User{}, fmt.Errorf("decode user %s: %w", id, err)
    }
    return out, nil
}
```

Poin yang dinilai: context, `url.PathEscape` untuk input, cek `err` sebelum menyentuh `resp`, drain + Close, status dipetakan ke error domain (`ErrNotFound`), batas ukuran body, dan error yang dibungkus dengan konteks.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Refleks production.** Begitu melihat `http.Get` atau `&http.Client{}` di kode, kandidat kuat langsung bertanya "timeout-nya berapa?" dan "client ini dibuat di mana?".
- **Pemahaman pool.** Bisa menjelaskan kenapa body harus dibaca habis, dan apa arti `MaxIdleConnsPerHost` = 2 untuk trafik paralel, lengkap dengan gejalanya (TIME_WAIT, latensi handshake).
- **Retry yang bertanggung jawab.** Menyebut idempotency sebelum ditanya. Retry tanpa menyebut idempotency adalah salah satu sinyal paling jelas bahwa kandidat belum pernah menangani insiden pembayaran ganda.

**Red flag yang harus dihindari:**

- Membuat `http.Client` (dengan Transport baru) di setiap fungsi atau setiap request.
- `defer resp.Body.Close()` sebelum memeriksa `err`.
- Menganggap `err == nil` berarti request sukses tanpa memeriksa status.
- "Saya set `Client.Timeout` 30 detik untuk semua hal", termasuk download file besar dan streaming.
- RoundTripper yang memodifikasi request asli.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari lapisan: "Client mengurus redirect dan timeout total, Transport mengurus koneksi dan pool."
2. Lanjut ke siklus hidup koneksi: dial, handshake, dipakai, dikembalikan ke pool saat body EOF, ditutup saat idle terlalu lama.
3. Petakan setiap timeout ke fasenya, lalu jelaskan pilihanmu untuk request biasa vs streaming.
4. Tutup dengan pengalaman: "Kami pernah melihat ribuan TIME_WAIT; penyebabnya Transport per request. Setelah dipakai ulang dan `MaxIdleConnsPerHost` dinaikkan, p99 turun."

**Pertanyaan balik yang bagus:** "Untuk panggilan antar service di sini, retry dan timeout diatur di level library client, service mesh, atau keduanya?" Pertanyaan ini menunjukkan kamu sadar retry di dua lapisan bisa saling mengalikan jumlah request.
