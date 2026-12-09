# Interview: SQL Injection, XSS, CSRF & SSRF di Go

Pertanyaan keamanan web di interview backend jarang meminta definisi hafalan. Biasanya bentuknya: "review kode ini", "apa yang salah dengan endpoint ini", atau "bagaimana kamu membuat fitur webhook dengan aman". Interviewer ingin melihat apakah kamu **mengenali pola berbahaya** dan tahu **perbaikan idiomatik di Go**. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa akar masalah semua jenis injection?

<details><summary>Lihat jawaban</summary>

Data yang tidak dipercaya digabungkan ke dalam sesuatu yang akan **ditafsirkan** (SQL, HTML, perintah shell, path, LDAP, template), sehingga data itu bisa mengubah struktur perintah. Solusi umumnya: API yang memisahkan struktur dari data (placeholder, escaping kontekstual otomatis, `exec.Command` dengan argumen terpisah, bukan `sh -c`), ditambah validasi allowlist untuk bagian yang memang harus dinamis.

</details>

### Kenapa prepared statement / placeholder mencegah SQL injection?

<details><summary>Lihat jawaban</summary>

Teks SQL di-parse oleh database dengan slot kosong. Nilai dikirim terpisah dan hanya mengisi slot sebagai data, tidak pernah di-parse sebagai SQL. Jadi tanda kutip, `OR`, `;`, dan `--` di dalam nilai tidak punya arti sintaksis. Escaping manual rawan salah (charset, jenis quote, backslash), sedangkan placeholder menghilangkan kelas bug itu sepenuhnya.

</details>

### Bagaimana membuat sorting dinamis dari query string dengan aman?

<details><summary>Lihat jawaban</summary>

Placeholder tidak bisa dipakai untuk identifier. `ORDER BY ?` akan mengurutkan berdasarkan konstanta string, tanpa error. Petakan input ke string SQL yang ditulis developer lewat allowlist:

```go
kolom, ok := map[string]string{"nama": "nama", "harga": "harga"}[r.URL.Query().Get("sort")]
if !ok { /* 400 */ }
```

Input user hanya menjadi **key** map, tidak pernah masuk ke query. Arah sort sama (`ASC`/`DESC`). `LIMIT`/`OFFSET` tetap pakai placeholder dan di-clamp.

</details>

### Apa beda `html/template` dan `text/template`? Apa itu escaping kontekstual?

<details><summary>Lihat jawaban</summary>

`text/template` tidak meng-escape apa pun. `html/template` memahami struktur HTML dan memilih escaping sesuai lokasi data: entity HTML di teks dan atribut, percent-encoding di URL, literal JavaScript yang di-quote di dalam `<script>`, dan pemblokiran URL berbahaya seperti `javascript:` (diganti `#ZgotmplZ`). Satu jenis escaping tidak cukup untuk semua konteks. Itu sebabnya escaping manual dengan `html.EscapeString` di dalam atribut `href` atau di dalam `<script>` tetap bisa bocor.

</details>

### Kapan `template.HTML` boleh dipakai?

<details><summary>Lihat jawaban</summary>

Hanya untuk konten yang **kamu** buat atau yang sudah melewati sanitizer HTML berbasis allowlist (misalnya `bluemonday`). Konversi ke `template.HTML`, `template.JS`, atau `template.URL` berarti "jangan escape", jadi kalau isinya berasal dari user, XSS terjadi. Dalam code review, setiap konversi ke tipe-tipe ini harus bisa dibuktikan aman.

</details>

### Jelaskan CSRF dan pertahanannya di Go modern.

<details><summary>Lihat jawaban</summary>

CSRF memanfaatkan browser yang otomatis mengirim cookie. Situs lain memicu request yang mengubah data (POST transfer, ganti email) dengan session korban. Pertahanan berlapis:

1. Cookie `SameSite=Lax/Strict`.
2. Tidak ada GET yang mengubah data.
3. `http.CrossOriginProtection` (Go 1.25+), yang menolak method non-safe jika `Sec-Fetch-Site` bukan `same-origin`/`none`, atau `Origin` tidak cocok dengan `Host`.
4. Token CSRF (synchronizer atau double-submit) untuk lapisan tambahan atau browser lama.

API dengan header `Authorization: Bearer` tidak rentan CSRF klasik, karena header itu tidak dikirim otomatis.

</details>

### Kenapa `SameSite=Lax` saja tidak cukup?

<details><summary>Lihat jawaban</summary>

- "Same-site" dihitung dari domain terdaftar, jadi subdomain lain (misalnya halaman user di `*.contoh.id`, atau subdomain yang di-takeover) dianggap same-site, dan cookie ikut terkirim.
- `Lax` mengirim cookie pada navigasi GET top-level, jadi GET yang mengubah data tetap rentan.
- Tidak semua browser menerapkan default yang sama untuk cookie tanpa atribut SameSite.

`CrossOriginProtection` menutup kasus subdomain karena ia menolak `Sec-Fetch-Site: same-site`.

</details>

### Apa itu SSRF dan kenapa berbahaya di cloud?

<details><summary>Lihat jawaban</summary>

SSRF: server dipaksa membuat request ke tujuan pilihan penyerang, biasanya lewat fitur fetch URL (webhook, preview, import). Server berada di dalam jaringan, jadi ia bisa menjangkau layanan internal (Redis, admin panel, database HTTP) dan **metadata service** cloud (`169.254.169.254`), yang bisa memberikan credential IAM sementara. Satu SSRF bisa berujung pada pengambilalihan akun cloud.

</details>

### Kenapa validasi hostname/IP sebelum request tidak cukup untuk mencegah SSRF?

<details><summary>Lihat jawaban</summary>

Karena ada jarak antara pengecekan dan pemakaian:

- **DNS rebinding:** lookup pertama memberi IP publik, lookup saat connect memberi `127.0.0.1` (TTL 0).
- **Redirect:** server publik membalas `302 Location: http://10.0.0.5/`.
- **Representasi alternatif:** desimal, hex, IPv4-mapped IPv6, domain publik yang resolve ke loopback.
- **Proxy dari environment:** koneksi dibuat ke proxy, bukan ke tujuan.

Solusinya: periksa IP di `net.Dialer.Control` (dipanggil untuk setiap koneksi, setelah resolve, sebelum connect), `Transport.Proxy = nil`, batasi redirect, timeout, dan ukuran respons.

</details>

### Bagaimana mencegah path traversal di Go?

<details><summary>Lihat jawaban</summary>

- Jangan memakai nama file dari user jika bisa dihindari (generate ID, simpan nama asli di DB).
- `filepath.IsLocal(nama)` untuk menolak path absolut, kosong, atau yang keluar dengan `..` (leksikal).
- `os.OpenRoot(dir)` (Go 1.24+) lalu operasi lewat `*os.Root`, yang menjamin akses tidak keluar dari direktori, termasuk lewat symlink.
- Untuk menyajikan file statis, `http.FileServerFS`.

`strings.Contains(nama, "..")` atau `filepath.Clean` saja tidak cukup dan mudah salah.

</details>

### Apa itu mass assignment? Bagaimana mencegahnya di handler Go?

<details><summary>Lihat jawaban</summary>

Body request di-decode langsung ke struct model (yang punya field `Role`, `IsAdmin`, `Saldo`), lalu disimpan. User cukup menambahkan `"role":"admin"` di JSON. Pencegahan: DTO khusus per endpoint yang hanya berisi field yang boleh diubah, `json.Decoder.DisallowUnknownFields()` agar field lain ditolak dengan 400, `http.MaxBytesReader`, dan field sensitif (user ID, tenant) selalu diambil dari session, bukan dari body.

</details>

### Apa itu IDOR? Kenapa ID acak (UUID) bukan solusi?

<details><summary>Lihat jawaban</summary>

IDOR: endpoint mengambil resource berdasarkan ID dari request tanpa memeriksa apakah user yang login berhak atasnya. Contoh: `GET /invoice/1002` mengembalikan invoice user lain. UUID hanya mempersulit tebakan. ID tetap bocor lewat URL yang dibagikan, log, email, referer, dan endpoint list. Solusinya pengecekan otorisasi per resource, idealnya di query itu sendiri (`WHERE id = ? AND owner_id = ?`), dengan 404 untuk resource milik orang lain agar keberadaannya tidak bocor.

</details>

---

## Tebak Output

### Soal 1

```go
// tabel produk: (1 Apel), (2 Jeruk), (3 Mangga)
rows, err := db.Query("SELECT nama FROM produk ORDER BY ? DESC", "id")
// cetak err dan semua nama
```

<details><summary>Lihat jawaban</summary>

```
<nil>: Apel Jeruk Mangga
```

Tidak ada error, tapi urutannya tidak berubah. `?` diisi string `'id'`, sehingga SQL mengurutkan berdasarkan konstanta yang sama untuk semua baris. Bug ini sering "diperbaiki" dengan `fmt.Sprintf`, yang membuka SQL injection. Jawaban yang benar adalah allowlist.

</details>

### Soal 2

```go
h := template.Must(template.New("c").Parse(`<a href="{{.}}">x</a>`)) // html/template
h.Execute(os.Stdout, "javascript:alert(1)")
```

<details><summary>Lihat jawaban</summary>

`<a href="#ZgotmplZ">x</a>`

`html/template` tahu bahwa `href` adalah konteks URL dan menolak skema `javascript:`. Nilai diganti `#ZgotmplZ`. URL `https://contoh.id/a b` akan lolos dan di-encode menjadi `https://contoh.id/a%20b`.

</details>

### Soal 3

```go
fmt.Println(filepath.Join("/srv/files", "../../etc/passwd"))
fmt.Println(filepath.IsLocal("sub/../a.txt"), filepath.IsLocal("a/../../b"), filepath.IsLocal(""))
```

<details><summary>Lihat jawaban</summary>

```
/etc/passwd
true false false
```

`filepath.Join` membersihkan path, termasuk keluar dari base dengan `..`. Join bukan fitur keamanan. `IsLocal` menerima `sub/../a.txt` karena hasilnya tetap di dalam, menolak yang keluar, dan menolak string kosong.

</details>

### Soal 4

```go
for _, s := range []string{"100.64.0.1", "::ffff:127.0.0.1", "169.254.169.254"} {
    a := netip.MustParseAddr(s)
    fmt.Println(s, a.IsPrivate(), a.IsLoopback(), a.IsLinkLocalUnicast())
}
```

<details><summary>Lihat jawaban</summary>

```
100.64.0.1 false false false
::ffff:127.0.0.1 false true false
169.254.169.254 false false true
```

`100.64.0.0/10` (CGNAT) **tidak** dianggap private oleh Go, jadi blocklist yang hanya memakai `IsPrivate` dan `IsLoopback` meloloskannya. Metadata cloud `169.254.169.254` adalah link-local, bukan private. Fungsi pemblokir harus memeriksa semua kategori.

</details>

---

## Live Coding

### Review handler ini dan perbaiki semua masalahnya.

```go
func (h *H) UpdateInvoice(w http.ResponseWriter, r *http.Request) {
    var inv Invoice
    json.NewDecoder(r.Body).Decode(&inv)
    q := fmt.Sprintf("UPDATE invoices SET amount=%d, status='%s' WHERE id=%s",
        inv.Amount, inv.Status, r.URL.Query().Get("id"))
    h.db.Exec(q)
    w.Write([]byte("ok"))
}
```

<details><summary>Lihat jawaban</summary>

Masalah: SQL injection (`status` dan `id` lewat `Sprintf`), mass assignment (decode ke model penuh), IDOR (tidak ada cek pemilik), error diabaikan (decode dan exec), tanpa batas ukuran body, dan kemungkinan CSRF jika auth berbasis cookie.

```go
type updateInvoiceDTO struct {
    Status string `json:"status"`
}

var statusSah = map[string]bool{"draft": true, "sent": true}

func (h *H) UpdateInvoice(w http.ResponseWriter, r *http.Request) {
    uid, ok := UserIDDariRequest(r)
    if !ok {
        http.Error(w, "unauthorized", http.StatusUnauthorized)
        return
    }
    id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
    if err != nil {
        http.NotFound(w, r)
        return
    }
    dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
    dec.DisallowUnknownFields()
    var in updateInvoiceDTO
    if err := dec.Decode(&in); err != nil || !statusSah[in.Status] {
        http.Error(w, "bad request", http.StatusBadRequest)
        return
    }
    res, err := h.db.ExecContext(r.Context(),
        "UPDATE invoices SET status = ? WHERE id = ? AND owner_id = ?", in.Status, id, uid)
    if err != nil {
        http.Error(w, "internal error", http.StatusInternalServerError)
        return
    }
    if n, _ := res.RowsAffected(); n == 0 {
        http.NotFound(w, r)
        return
    }
    w.WriteHeader(http.StatusNoContent)
}
```

Poin plus: `amount` sengaja tidak bisa diubah user (logika bisnis), router dibungkus `CrossOriginProtection`, dan ada test "user A tidak bisa mengubah invoice user B".

</details>

### Rancang fungsi `FetchPreview(ctx, rawURL)` untuk fitur link preview.

<details><summary>Lihat jawaban</summary>

```go
func FetchPreview(ctx context.Context, raw string) ([]byte, error) {
    u, err := ValidasiURLTujuan(raw)        // skema http/https, tanpa userinfo, bukan localhost/IP terlarang
    if err != nil {
        return nil, err
    }
    req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
    if err != nil {
        return nil, err
    }
    resp, err := klienPreview.Do(req)       // KlienAman(IPDiizinkan, 5*time.Second), dibuat sekali
    if err != nil {
        return nil, ErrTidakBisaDiambil     // jangan bocorkan detail jaringan ke user
    }
    defer resp.Body.Close()
    if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
        return nil, ErrBukanHTML
    }
    return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}
```

Yang dicari: pengecekan IP di `Dialer.Control` (bukan hanya validasi string), proxy dimatikan, timeout, batas redirect, batas ukuran, pesan error generik, dan idealnya dijalankan dari worker/egress terpisah yang tidak punya akses ke jaringan internal sama sekali.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Pengenalan pola.** Saat melihat `Sprintf` di dekat SQL, `template.HTML`, `http.Get(userURL)`, `filepath.Join(dir, userInput)`, atau `Decode(&model)`, kamu langsung menandainya.
- **Perbaikan idiomatik Go.** Placeholder, `html/template`, `CrossOriginProtection`, `net/netip` + `Dialer.Control`, `os.Root`, DTO + `DisallowUnknownFields`.
- **Pertahanan berlapis.** Satu kontrol jarang cukup: SameSite + cek origin, escaping + CSP, validasi URL + cek IP saat dial.

**Red flag yang harus dihindari:**

- "Saya escape tanda kutip secara manual" untuk SQL.
- "Saya pakai regex untuk membuang `<script>`." Blocklist HTML selalu bisa dilewati.
- "SSRF dicegah dengan blocklist string 127.0.0.1 dan localhost."
- Menganggap autentikasi = otorisasi ("kan sudah login").
- Menjawab tanpa menyebut test negatif.

**Cara menjelaskan dengan meyakinkan:**

1. Sebut kategori celahnya dan akar masalahnya dalam satu kalimat.
2. Tunjukkan baris kode yang rentan dan input yang memicunya (sebagai test case).
3. Beri perbaikan idiomatik, lalu lapisan kedua.
4. Tutup dengan cara mencegah regresi: test negatif, linter (`gosec`), code review checklist.

**Pertanyaan balik yang bagus:** "Apakah ada fitur yang membuat server mengambil URL dari user, seperti webhook atau import? Bagaimana egress dari service itu dibatasi di level jaringan?" Pertanyaan ini menunjukkan kamu berpikir di level sistem, bukan hanya kode.
