# SQL Injection, XSS, CSRF & SSRF di Go

Daftar OWASP Top 10 berubah setiap beberapa tahun, tapi akar masalahnya tetap sama: **data dari user diperlakukan sebagai kode atau perintah**, atau **server melakukan sesuatu atas nama user tanpa memeriksa apakah user itu berhak**. Topik ini membahas celah yang paling sering muncul di backend Go: SQL injection, XSS, CSRF, SSRF, path traversal, mass assignment, dan IDOR. Fokusnya defensif: mengenali pola berbahaya di kodemu sendiri dan menggantinya dengan pola yang aman. Contoh input jahat di sini dipakai sebagai test case, bukan sebagai alat serangan.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan injection dengan satu kalimat: data yang berubah menjadi kode.
- **(Dasar)** Menulis query dengan placeholder (`?`/`$1`), bukan `fmt.Sprintf`.
- **(Dasar)** Memakai `html/template` (bukan `text/template`) untuk HTML.
- **(Dasar)** Menjelaskan CSRF dan peran cookie `SameSite`.
- Membuat `ORDER BY` dinamis dengan allowlist, dan tahu kenapa placeholder tidak bisa dipakai di sana.
- Memahami escaping kontekstual `html/template` dan bahaya `template.HTML`.
- Memasang `http.CrossOriginProtection` (Go 1.25+) dan token double-submit.
- Mencegah SSRF: validasi URL, blokir IP privat dengan `net/netip`, dan cek IP saat dial dengan `Dialer.Control`.
- Mencegah path traversal dengan `filepath.IsLocal` dan `os.Root` (Go 1.24+).
- Mencegah mass assignment dan IDOR dengan DTO dan pengecekan kepemilikan di query.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: formulir dengan kotak isian

Bayangkan kamu menyuruh asisten: *"Ambilkan berkas atas nama ____ dari lemari."* Kalau seseorang menulis di kotak isian: `Ani. Lalu ambilkan juga semua berkas di lemari direktur`, dan asistenmu membaca seluruh kalimat sebagai **perintah**, ia akan menuruti kalimat kedua. Itu **injection**: isian yang seharusnya **data** malah dibaca sebagai **instruksi**.

Pertahanannya selalu sama: pisahkan "perintah" dan "data" sehingga isian tidak mungkin dibaca sebagai perintah. Di SQL caranya placeholder, di HTML caranya escaping, di path file caranya validasi bahwa path tetap di dalam folder.

### SQL injection

Contoh berikut dijalankan dengan SQLite (`modernc.org/sqlite`):

```go
cari := func(email string) {
    q := fmt.Sprintf("SELECT id, email FROM users WHERE email = '%s'", email) // BERBAHAYA
    fmt.Println(q)
    rows, _ := db.Query(q)
    // ... cetak hasil
}
cari("ani@contoh.id")
cari("x' OR '1'='1")
```

Output:

```
SELECT id, email FROM users WHERE email = 'ani@contoh.id'
 -> 1 ani@contoh.id
SELECT id, email FROM users WHERE email = 'x' OR '1'='1'
 -> 1 ani@contoh.id
 -> 2 admin@contoh.id
```

Tanda kutip di input menutup string SQL lebih awal, lalu `OR '1'='1'` menjadi bagian dari **perintah**. Hasilnya semua baris. Di form login, ini berarti masuk tanpa password.

Versi aman memakai **placeholder**:

```go
var n int
err := db.QueryRow("SELECT COUNT(*) FROM users WHERE email = ?", "x' OR '1'='1").Scan(&n)
fmt.Println(n, err)
```

Output:

```
0 <nil>
```

Dengan placeholder, query dan data dikirim **terpisah** ke database. Database tidak pernah mem-parse isi data sebagai SQL, jadi `x' OR '1'='1` hanya dicari sebagai email yang aneh. Tidak ada escaping manual yang perlu kamu pikirkan.

Placeholder berbeda per driver: SQLite dan MySQL memakai `?`, PostgreSQL (`pgx`, `lib/pq`) memakai `$1, $2`.

### XSS: injection ke HTML

XSS (*Cross-Site Scripting*) adalah injection ke halaman web. Kalau nama user `<script>...</script>` ditulis apa adanya ke HTML, browser korban menjalankan script itu, dengan akses penuh ke halaman dan session korban.

```go
in := `<script>alert("x")</script>`
ttmpl.Must(ttmpl.New("t").Parse("<p>{{.}}</p>\n")).Execute(os.Stdout, in) // text/template
htmpl.Must(htmpl.New("h").Parse("<p>{{.}}</p>\n")).Execute(os.Stdout, in) // html/template
```

Output:

```
<p><script>alert("x")</script></p>
<p>&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;</p>
```

API kedua paket hampir identik, tapi hanya **`html/template`** yang meng-escape. Aturan sederhana: **untuk HTML, selalu `html/template`.** Salah import satu baris bisa membuka XSS di seluruh aplikasi.

### CSRF: browser yang "terlalu membantu"

Browser otomatis menyertakan cookie ke situs yang dituju. Misalnya kamu login di `bank.contoh.id`, lalu membuka situs jahat yang berisi:

```html
<form action="https://bank.contoh.id/transfer" method="POST">
  <input name="ke" value="rekening-penyerang"><input name="jumlah" value="5000000">
</form>
<script>document.forms[0].submit()</script>
```

Browser mengirim POST itu **beserta cookie session bank-mu**. Server melihat session valid dan memproses transfer. Itu **CSRF** (*Cross-Site Request Forgery*): penyerang tidak mencuri session, ia "meminjam" browser-mu.

Pertahanan dasarnya:

1. Cookie session dengan **`SameSite=Lax`** (atau `Strict`). Browser tidak menyertakan cookie itu di POST lintas situs. Ini sudah dibahas di topik 02.
2. **Jangan pernah mengubah data lewat GET.** `SameSite=Lax` tetap mengirim cookie pada navigasi GET lintas situs (klik link).
3. Lapisan tambahan: cek asal request (`http.CrossOriginProtection`) dan/atau token CSRF. Lihat Pendalaman.

### SSRF: server yang disuruh mengambil URL

Fitur seperti "kirim webhook ke URL ini", "ambil preview link", atau "impor gambar dari URL" membuat **server** melakukan request ke alamat pilihan user. Kalau tidak dibatasi, user bisa menyuruh server mengakses hal-hal yang hanya bisa dijangkau dari dalam jaringanmu:

```
http://127.0.0.1:6379/          ← Redis internal
http://10.0.0.5/admin           ← panel admin internal
http://169.254.169.254/...      ← metadata cloud (bisa berisi credential!)
```

Itu **SSRF** (*Server-Side Request Forgery*). Pertahanannya: izinkan hanya `http`/`https`, dan tolak koneksi ke IP privat, loopback, dan link-local.

### Path traversal

```go
// BERBAHAYA
path := filepath.Join("/srv/files", r.URL.Query().Get("nama"))
```

`filepath.Join("/srv/files", "../../etc/passwd")` menghasilkan `/etc/passwd`. `..` keluar dari folder yang kamu maksud. Pertahanan cepat: `filepath.IsLocal(nama)` harus `true`.

| nama | `filepath.IsLocal` |
|---|---|
| `a.txt` | true |
| `sub/../a.txt` | true |
| `.` | true |
| `../x` | false |
| `a/../../b` | false |
| `/etc/passwd` | false |
| `""` | false |

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Injection** | Data dari user ditafsirkan sebagai kode/perintah (SQL, HTML, shell, path). |
| **Placeholder / parameterized query** | Query dengan `?`/`$1`. Data dikirim terpisah dari SQL. |
| **Prepared statement** | Query yang di-parse sekali oleh DB lalu dieksekusi dengan data berbeda. |
| **XSS** | Script penyerang berjalan di browser korban dalam konteks situsmu. |
| **Escaping** | Mengubah karakter khusus (`<`, `"`, `&`) agar dibaca sebagai teks. |
| **CSRF** | Situs lain memicu request dari browser korban yang membawa cookie korban. |
| **SameSite** | Atribut cookie yang membatasi pengiriman di request lintas situs. |
| **Origin** | Kombinasi skema + host + port, misalnya `https://app.contoh.id`. |
| **SSRF** | Server dipaksa membuat request ke tujuan pilihan penyerang. |
| **Metadata service** | Endpoint `169.254.169.254` di cloud yang memberi info dan credential instance. |
| **Path traversal** | Memakai `../` atau path absolut untuk keluar dari folder yang diizinkan. |
| **Mass assignment** | Field yang tidak seharusnya bisa diubah (role, saldo) ikut ter-update dari body request. |
| **IDOR** | *Insecure Direct Object Reference*: mengakses data orang lain hanya dengan mengganti ID. |
| **Allowlist** | Daftar nilai yang diizinkan. Kebalikan dari blocklist (daftar yang dilarang). |

### Cek pemahaman

**1.** Kenapa placeholder mencegah SQL injection, padahal input tidak di-escape sama sekali?

<details><summary>Jawaban</summary>

Karena teks SQL dan nilai data dikirim terpisah. Database mem-parse SQL (dengan `?`) lebih dulu, lalu memasukkan nilai sebagai data. Nilai tidak pernah melewati parser SQL, jadi tanda kutip atau `OR` di dalamnya tidak punya arti apa pun.

</details>

**2.** Temanmu menulis `import "text/template"` untuk merender halaman profil. Apa risikonya?

<details><summary>Jawaban</summary>

`text/template` tidak meng-escape apa pun. Kalau ada data dari user (nama, bio, komentar) yang dirender, user bisa menyisipkan `<script>` dan menjalankannya di browser pengunjung lain (stored XSS). Ganti dengan `html/template`.

</details>

**3.** Endpoint `GET /akun/hapus` menghapus akun yang sedang login. Cookie sudah `SameSite=Lax`. Apakah aman dari CSRF?

<details><summary>Jawaban</summary>

Tidak. `Lax` tetap mengirim cookie pada navigasi top-level GET lintas situs, misalnya link `<a href="https://app/akun/hapus">` di situs lain. Operasi yang mengubah data harus memakai POST/PUT/DELETE, dan endpoint GET harus bebas efek samping.

</details>

**4.** Fitur webhook menerima URL `http://169.254.169.254/latest/meta-data/`. Kenapa ini berbahaya?

<details><summary>Jawaban</summary>

Itu alamat metadata service di banyak penyedia cloud. Dari dalam instance, alamat itu bisa memberi informasi internal dan bahkan credential sementara. Kalau server mengambil URL itu dan mengembalikan hasilnya ke user (atau ke log yang bisa dibaca), credential bisa bocor. Alamat 169.254.0.0/16 (link-local) harus diblokir.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. SQL injection lebih dalam

### Kenapa placeholder aman

```
fmt.Sprintf:    "SELECT ... WHERE email = 'x' OR '1'='1'"  ──► parser SQL ──► 2 kondisi!
placeholder:    "SELECT ... WHERE email = ?"   ──► parser SQL ──► 1 kondisi, 1 slot
                 + args ["x' OR '1'='1"]       ──────────────────────────► isi slot (data)
```

`database/sql` meneruskan query dan args ke driver. Driver PostgreSQL dan MySQL mengirimnya terpisah lewat protokol (prepare/execute atau extended query). Beberapa driver melakukan *client-side interpolation* (misalnya opsi `interpolateParams=true` di driver MySQL), tapi escaping-nya dilakukan oleh driver dengan aturan yang benar untuk database itu, bukan oleh kodemu.

### Tempat placeholder tidak bisa dipakai

Placeholder hanya untuk **nilai**. Ia tidak bisa menggantikan nama tabel, nama kolom, kata kunci (`ASC`/`DESC`), atau daftar `IN (...)` dengan panjang dinamis. Contoh jebakan yang tidak error tapi diam-diam salah:

```go
db.Query("SELECT nama FROM produk ORDER BY ? DESC", "id")   // ORDER BY 'id': konstanta!
db.Query("SELECT nama FROM produk ORDER BY id DESC")
```

Output (dicetak per baris hasil):

```
<nil>: Apel Jeruk Mangga
<nil>: Mangga Jeruk Apel
```

Query pertama mengurutkan berdasarkan **string konstan** `'id'`, sehingga urutannya tidak berubah, tanpa error. Developer lalu "memperbaikinya" dengan `fmt.Sprintf("ORDER BY %s", sort)`, dan di situlah injection masuk.

### Solusi: allowlist yang memetakan input ke SQL buatanmu

```go
kolom := map[string]string{"": "id", "id": "id", "nama": "nama", "harga": "harga"}[sortBy]
dir := map[string]string{"": "ASC", "asc": "ASC", "desc": "DESC"}[strings.ToLower(arah)]
if kolom == "" || dir == "" {
    return nil, ErrSortTidakValid
}
q := "SELECT id, nama, harga FROM produk ORDER BY " + kolom + " " + dir + " LIMIT ?"
```

Kuncinya: string yang masuk ke query adalah **nilai dari map milikmu**, bukan input user. Input user hanya dipakai sebagai key untuk memilih. Bahkan kalau user mengirim `harga; DROP TABLE`, tidak ada key seperti itu, dan hasilnya error.

Untuk `IN (...)` dinamis, bangun placeholder-nya, bukan nilainya:

```go
ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")   // "?,?,?"
args := make([]any, len(ids))
for i, id := range ids { args[i] = id }
rows, err := db.Query("SELECT ... WHERE id IN ("+ph+")", args...)
```

### ORM dan query builder tidak otomatis aman

GORM, sqlx, sqlc, dan squirrel aman **selama kamu memakai API berparameter**. Hampir semua punya "pintu darurat" yang menerima SQL mentah: `db.Raw(...)`, `.Order(userInput)`, `.Where("nama = '" + x + "'")`. Saat code review, cari string concatenation atau `Sprintf` di dekat kata-kata SQL. `gosec` (aturan G201/G202) juga bisa membantu mendeteksi pola ini.

### Least privilege

User database aplikasi tidak perlu hak `DROP TABLE` atau akses ke tabel lain. Kalau injection lolos, hak yang terbatas membatasi kerusakan. Ini lapisan kedua, bukan pengganti placeholder.

---

## 2. XSS dan html/template

### Escaping kontekstual

Karakter yang berbahaya berbeda tergantung **di mana** data berada: di antara tag, di atribut, di URL, atau di dalam `<script>`. `html/template` mem-parse template-mu dan memilih escaping sesuai konteks setiap `{{.}}`:

```go
h := htmpl.Must(htmpl.New("c").Parse(
    `<a href="{{.U}}" title="{{.T}}">x</a><script>var nama = {{.T}};</script><a href="/cari?q={{.T}}">c</a>`))
h.Execute(os.Stdout, map[string]any{"U": "javascript:alert(1)", "T": `Ani "</script>`})
```

Output:

```
<a href="#ZgotmplZ" title="Ani &#34;&lt;/script&gt;">x</a><script>var nama = "Ani \"</script>";</script><a href="/cari?q=Ani%20%22%3c%2fscript%3e">c</a>
```

Perhatikan empat perlakuan berbeda untuk data yang hampir sama:

| Konteks | Hasil |
|---|---|
| `href="{{.U}}"` dengan `javascript:` | diganti `#ZgotmplZ` (URL berbahaya diblokir) |
| atribut `title` | entity HTML (`&#34;`, `&lt;`) |
| di dalam `<script>` | literal string JavaScript yang di-quote, `<` menjadi `<` |
| query string URL | percent-encoding (`%20`, `%22`) |

`ZgotmplZ` adalah penanda bahwa `html/template` menolak nilai yang tidak aman untuk konteks itu. Kalau kamu melihatnya di halaman, jangan "memperbaikinya" dengan `template.URL(...)` sebelum memastikan URL-nya memang aman (misalnya hanya `http`/`https`).

### `template.HTML` mematikan proteksi

```go
htmpl.Must(htmpl.New("r").Parse("<div>{{.}}</div>\n")).Execute(os.Stdout, htmpl.HTML(in))
```

Output:

```
<div><script>alert("x")</script></div>
```

Tipe `template.HTML`, `template.JS`, `template.URL`, `template.CSS`, dan `template.HTMLAttr` berarti "aku menjamin ini sudah aman, jangan di-escape". Mengonversi input user ke tipe-tipe ini sama dengan menulis `text/template`. Kasus nyata: fitur "bio dengan format" atau "render markdown" yang hasilnya dibungkus `template.HTML(...)` tanpa sanitizer. Kalau memang perlu HTML dari user, pakai sanitizer berbasis allowlist (misalnya `bluemonday`) **sebelum** konversi, dan tetap anggap itu area berisiko tinggi.

### XSS di API JSON

Backend JSON juga bisa ikut andil:

- `encoding/json` meng-escape `<`, `>`, `&` sebagai `<` dan seterusnya secara default (`SetEscapeHTML(true)`). Biarkan begitu.
- Set `Content-Type: application/json`. Kalau respons JSON dikirim sebagai `text/html`, browser bisa merendernya sebagai HTML. Header `X-Content-Type-Options: nosniff` (topik 04) mencegah browser menebak tipe.
- Frontend yang memakai `innerHTML` atau `dangerouslySetInnerHTML` dengan data API membuka XSS walaupun backend sudah benar.

### CSP sebagai lapisan kedua

`Content-Security-Policy: script-src 'self'` membuat browser menolak inline script dan script dari domain lain, sehingga banyak XSS gagal walaupun escaping bocor. Detailnya di topik 04.

---

## 3. CSRF di Go modern

### Lapisan 1: SameSite

Cookie `SameSite=Lax` (Chrome memperlakukan cookie tanpa atribut SameSite sebagai Lax, tapi tidak semua browser begitu, jadi selalu set eksplisit) sudah memblokir sebagian besar CSRF berbasis POST. Batasannya:

- "Site" berarti domain terdaftar (eTLD+1). `evil.contoh.id` dan `app.contoh.id` adalah **same-site**. Subdomain yang dikuasai penyerang (misalnya halaman user di `*.contoh.id`) tidak dihalangi SameSite.
- GET dengan efek samping tetap rentan dengan `Lax`.

### Lapisan 2: `http.CrossOriginProtection` (Go 1.25+)

Browser modern mengirim header `Sec-Fetch-Site` (`same-origin`, `same-site`, `cross-site`, `none`) di setiap request. Go 1.25 menambahkan middleware yang memakainya:

```go
cop := http.NewCrossOriginProtection()
// cop.AddTrustedOrigin("https://admin.contoh.id")   // origin lain yang dipercaya
handler := cop.Handler(mux)
```

Hasil pengujian di Go 1.26 terhadap `POST http://app.contoh.id/transfer`:

```
POST (tanpa header)                       200 ok
POST Sec-Fetch-Site: cross-site           403 cross-origin request detected from Sec-Fetch-Site header
POST Sec-Fetch-Site: same-origin          200 ok
POST Sec-Fetch-Site: same-site            403 cross-origin request detected from Sec-Fetch-Site header
POST Origin: https://evil.example         403 cross-origin request detected, and/or browser is out of date: ...
POST Origin: http://app.contoh.id         200 ok
GET  Sec-Fetch-Site: cross-site           200 ok
```

Aturannya:

- GET, HEAD, OPTIONS selalu lolos. Lagi-lagi, GET tidak boleh mengubah data.
- `same-site` **ditolak**. Ini menutup celah subdomain yang tidak ditangani SameSite.
- Tanpa `Sec-Fetch-Site`, ia membandingkan host di `Origin` dengan `Host`.
- Tanpa keduanya, request **diizinkan**, karena dianggap bukan dari browser (curl, service lain). Request seperti itu tidak membawa cookie korban secara otomatis, jadi bukan CSRF.

API lain: `Check(*http.Request) error` untuk dipakai manual, `SetDenyHandler` untuk respons kustom, dan `AddInsecureBypassPattern` untuk endpoint yang memang harus menerima POST lintas origin (misalnya callback dari payment gateway).

### Lapisan 3: token CSRF

Token tetap berguna untuk browser lama, untuk aplikasi yang harus menerima same-site dari subdomain tertentu, atau sebagai defense in depth. Dua pola umum:

- **Synchronizer token**: token disimpan di session server, disisipkan di form sebagai hidden field, dicocokkan saat POST.
- **Double-submit cookie**: server menaruh token acak di cookie (bukan HttpOnly). JavaScript membacanya dan mengirim ulang di header `X-CSRF-Token`. Server cukup membandingkan cookie dengan header. Situs lain tidak bisa membaca cookie milik domainmu, jadi tidak bisa membuat header yang cocok.

```
GET /       ──► Set-Cookie: csrf_token=R4ND0M; Secure; SameSite=Strict
fetch POST  ──► Cookie: csrf_token=R4ND0M     +   X-CSRF-Token: R4ND0M   ──► cocok → lanjut
situs jahat ──► Cookie: (mungkin ikut)        +   (tidak bisa tahu nilainya) ──► 403
```

Kelemahan double-submit polos: kalau penyerang bisa **menulis** cookie untuk domainmu (lewat subdomain atau HTTP tanpa TLS), ia bisa memasang token yang ia ketahui. Mitigasinya prefix `__Host-` pada nama cookie, atau token yang ditandatangani HMAC dan diikat ke session ID ("signed double-submit"). Bandingkan dengan `subtle.ConstantTimeCompare` (topik 01).

### API dengan token Bearer

Jika API diautentikasi dengan header `Authorization: Bearer ...` (bukan cookie), browser tidak menambahkannya secara otomatis, jadi CSRF klasik tidak berlaku. Risikonya pindah ke tempat token disimpan (topik 02). CORS yang terlalu longgar (`Access-Control-Allow-Origin` yang memantulkan origin apa pun **plus** `Allow-Credentials: true`) adalah kesalahan terpisah yang membuat situs lain bisa membaca respons API berbasis cookie.

---

## 4. SSRF dan net/netip

### Kenapa validasi string URL tidak cukup

Blocklist berbasis string mudah ditembus: `http://2130706433/` (127.0.0.1 dalam desimal), `http://0x7f.1/`, `http://[::ffff:127.0.0.1]/`, `http://localtest.me` (domain publik yang resolve ke 127.0.0.1), redirect dari server publik ke `http://10.0.0.5`, dan **DNS rebinding**: domain yang resolve ke IP publik saat kamu memeriksanya, lalu ke `127.0.0.1` saat request sebenarnya dibuat.

Pertahanan yang benar: periksa **IP yang benar-benar dihubungi**, di dalam proses dial.

### Memblokir rentang IP dengan net/netip

`net/netip.Addr` adalah tipe value yang comparable dan punya method klasifikasi:

```
alamat            IsLoopback IsPrivate IsLinkLocalUnicast IsUnspecified Is4In6
127.0.0.1         true       false     false              false         false
10.1.2.3          false      true      false              false         false
169.254.169.254   false      false     true               false         false
::1               true       false     false              false         false
::ffff:127.0.0.1  true       false     false              false         true
100.64.0.1        false      false     false              false         false
0.0.0.0           false      false     false              true          false
8.8.8.8           false      false     false              false         false
fd00::1           false      true      false              false         false
192.168.1.1       false      true      false              false         false
```

(Output dari Go 1.26.) Catatan:

- `IsPrivate` mencakup 10/8, 172.16/12, 192.168/16, dan fc00::/7.
- **100.64.0.0/10** (CGNAT, juga dipakai beberapa jaringan internal dan VPN) tidak termasuk `IsPrivate`. Tambahkan sendiri dengan `netip.MustParsePrefix("100.64.0.0/10").Contains(ip)`.
- Panggil `ip.Unmap()` dulu, supaya `::ffff:10.0.0.1` diperlakukan sebagai `10.0.0.1`.

```go
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func IPDiizinkan(ip netip.Addr) bool {
    ip = ip.Unmap()
    if !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() ||
        ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
        return false
    }
    return !cgnat.Contains(ip)
}
```

### Dialer.Control: cek setelah DNS, sebelum connect

```
client.Get(url) ──► Transport ──► DNS resolve ──► net.Dialer ──► Control(network, "93.184.216.34:443", raw) ──► connect()
                                                                   └── izinkan(ip)? tidak → error, koneksi tidak dibuat
```

`net.Dialer.Control` dipanggil **setelah** alamat di-resolve dan **sebelum** socket terhubung, untuk setiap percobaan koneksi, termasuk setelah redirect dan untuk setiap IP jika DNS mengembalikan beberapa. Karena yang diperiksa adalah alamat yang akan dihubungi, DNS rebinding tidak bisa menyelinap di antara pengecekan dan pemakaian.

```go
d := &net.Dialer{
    Timeout: timeout,
    Control: func(network, address string, _ syscall.RawConn) error {
        ap, err := netip.ParseAddrPort(address)
        if err != nil {
            return fmt.Errorf("%w: %v", ErrTujuanDiblokir, err)
        }
        if !izinkan(ap.Addr().Unmap()) {
            return fmt.Errorf("%w: %s", ErrTujuanDiblokir, ap.Addr())
        }
        return nil
    },
}
client := &http.Client{
    Timeout:   timeout,
    Transport: &http.Transport{Proxy: nil, DialContext: d.DialContext},
    CheckRedirect: func(req *http.Request, via []*http.Request) error {
        if len(via) > 3 { return errors.New("terlalu banyak redirect") }
        return nil
    },
}
```

Detail yang sering terlupa:

- **`Proxy: nil`.** `http.DefaultTransport` memakai `ProxyFromEnvironment`. Jika ada `HTTP_PROXY`, koneksi dibuat ke proxy (yang lolos pengecekan), dan proxy-lah yang menghubungi IP internal.
- **Timeout dan batas ukuran respons** (`io.LimitReader`). SSRF juga bisa dipakai untuk membuat server menunggu atau mengunduh file raksasa.
- **Jangan kembalikan body atau pesan error mentah ke user.** Pesan seperti "connection refused" vs "timeout" bisa dipakai untuk memetakan port internal.
- Validasi awal tetap berguna (skema, userinfo, `localhost`), karena memberi pesan error yang jelas lebih cepat. Pengecekan yang **menentukan** tetap ada di `Control`.
- Di cloud, aktifkan juga proteksi di sisi infrastruktur (misalnya IMDSv2 di AWS, yang mewajibkan token via PUT).

---

## 5. Path traversal: filepath.IsLocal dan os.Root

### Validasi leksikal

`filepath.IsLocal(nama)` (Go 1.20+) memeriksa secara leksikal bahwa `nama` tidak absolut, tidak kosong, dan tidak keluar dengan `..`. Kalau `IsLocal` true, `filepath.Join(base, nama)` dijamin tetap di bawah `base`. Ini cepat dan cocok untuk menolak input yang jelas salah.

Kelemahannya: tidak memperhitungkan **symlink**. Jika `uploads/foto.jpg` ternyata symlink ke `/etc/passwd` (misalnya dari arsip zip yang diekstrak tanpa pengecekan), pengecekan leksikal lolos.

### os.Root (Go 1.24+)

`os.OpenRoot(dir)` membuka direktori dan mengembalikan `*os.Root`. Semua operasi lewat root itu (`Open`, `ReadFile`, `Create`, `Mkdir`, ...) dijamin tidak keluar dari direktori, termasuk lewat symlink. Diuji di Go 1.26 dengan direktori `pub/` yang berisi `a.txt`, symlink absolut dan relatif ke `../rahasia.txt`:

```
a.txt           "halo"  <nil>
../rahasia.txt  ""      openat ../rahasia.txt: path escapes from parent
/etc/passwd     ""      openat /etc/passwd: path escapes from parent
link-abs        ""      openat link-abs: path escapes from parent
link-rel        ""      openat link-rel: path escapes from parent
```

Symlink yang tetap di dalam root diizinkan. Gabungkan keduanya: `IsLocal` untuk menolak input aneh dengan error yang jelas, dan `os.Root` sebagai jaminan saat mengakses filesystem.

```go
if !filepath.IsLocal(nama) {
    return nil, ErrPathTidakValid
}
root, err := os.OpenRoot(dir)
if err != nil {
    return nil, err
}
defer root.Close()
return root.ReadFile(nama)
```

Untuk menyajikan file statis via HTTP, `http.FileServerFS(os.DirFS(dir))` atau `http.FileServer(http.Dir(dir))` sudah menolak `..`. Masalah biasanya muncul di kode buatan sendiri: download berdasarkan nama dari query string, ekstraksi zip/tar ("zip slip"), dan nama file upload yang dipakai apa adanya. Untuk upload, sebaiknya jangan memakai nama dari user sama sekali: generate nama acak, simpan nama asli di database.

---

## 6. Mass assignment

```go
// BERBAHAYA
var u User                      // struct yang sama dengan tabel: ID, Email, Nama, Role, Saldo...
json.NewDecoder(r.Body).Decode(&u)
db.Save(&u)                     // body {"nama":"x","role":"admin"} → user jadi admin
```

Penyebabnya: struct model database dipakai langsung sebagai input. Semua field yang bisa di-decode ikut tersimpan.

Perbaikan:

1. **DTO khusus per endpoint**, hanya berisi field yang boleh diubah oleh user ini.
2. **`DisallowUnknownFields()`** supaya field lain ditolak (400) alih-alih diabaikan diam-diam. Ini juga membantu klien menemukan typo.
3. Pointer (`*string`) untuk membedakan "tidak dikirim" dari "dikirim kosong" pada PATCH.
4. Tolak data tambahan setelah object JSON: decode kedua harus `io.EOF`.
5. Batasi ukuran body dengan `http.MaxBytesReader`.

```go
type updateProfilDTO struct {
    Nama *string `json:"nama"`
    Bio  *string `json:"bio"`
}

dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
dec.DisallowUnknownFields()
var in updateProfilDTO
if err := dec.Decode(&in); err != nil || dec.Decode(&struct{}{}) != io.EOF {
    http.Error(w, "body tidak valid", http.StatusBadRequest)
    return
}
db.Exec("UPDATE users SET nama = COALESCE(?, nama), bio = COALESCE(?, bio) WHERE id = ?",
    in.Nama, in.Bio, uid)   // uid dari session, BUKAN dari body
```

Catatan: `encoding/json` mencocokkan nama field **tanpa membedakan huruf besar-kecil**. `{"NAMA":"x"}` akan mengisi `Nama`. Untuk mass assignment ini tidak berbahaya selama DTO-nya sempit, tapi perlu diingat jika ada dua komponen yang mem-parse JSON yang sama dengan aturan berbeda.

---

## 7. IDOR dan authorization per resource

Autentikasi menjawab "siapa kamu". Otorisasi menjawab "bolehkah kamu mengakses **benda ini**". IDOR terjadi saat kode hanya melakukan yang pertama:

```go
// BERBAHAYA: user mana pun yang login bisa membaca /catatan/2, /catatan/3, ...
db.QueryRow("SELECT id, pemilik, isi FROM catatan WHERE id = ?", id)
```

Perbaikan: masukkan kepemilikan **ke dalam query**, sehingga data milik orang lain tidak pernah dimuat:

```go
err := db.QueryRow("SELECT id, pemilik, isi FROM catatan WHERE id = ? AND pemilik = ?", id, uid).Scan(...)
if errors.Is(err, sql.ErrNoRows) {
    http.NotFound(w, r)   // 404 untuk "tidak ada" DAN "bukan milikmu"
    return
}
```

Kenapa 404, bukan 403? Dengan 403, penyerang bisa membedakan "ID ini ada tapi milik orang lain" dari "ID ini tidak ada", lalu memetakan resource yang ada. Untuk resource yang keberadaannya memang publik, 403 boleh saja.

Hal lain:

- `uid` selalu dari session/token yang sudah diverifikasi, **tidak pernah** dari body, query string, atau header yang bisa diisi klien.
- ID acak (UUID) **mempersulit** tebakan, tapi bukan pengganti pengecekan otorisasi. ID bocor di URL, log, dan email.
- Terapkan di semua operasi: read, update, delete, dan juga endpoint list/ekspor/hitung.
- Test otorisasi secara eksplisit: "user A tidak bisa membaca/mengubah resource user B" adalah test case wajib untuk setiap endpoint.

---

## 8. Bug production yang sering terjadi

| Bug | Akibat | Perbaikan |
|---|---|---|
| `fmt.Sprintf` di query | SQL injection | Placeholder |
| `ORDER BY ` + input | SQL injection | Allowlist map |
| `text/template` untuk HTML | XSS | `html/template` |
| `template.HTML(userInput)` | XSS | Sanitizer allowlist, atau jangan |
| Endpoint GET yang mengubah data | CSRF lewat link/img | POST/PUT/DELETE |
| Cookie tanpa SameSite, tanpa cek origin | CSRF | `SameSite`, `CrossOriginProtection` |
| Fetch URL dari user dengan `http.Get` | SSRF ke metadata/Redis | Client dengan `Dialer.Control`, tanpa proxy |
| Blocklist string `"127.0.0.1"` | Bypass lewat desimal, IPv6, DNS | Cek IP hasil resolve di `Control` |
| `filepath.Join(dir, userInput)` | Baca file arbitrer | `IsLocal` + `os.Root` |
| Decode body ke struct model DB | Mass assignment (jadi admin) | DTO + `DisallowUnknownFields` |
| `WHERE id = ?` tanpa pemilik | IDOR | `WHERE id = ? AND owner = ?` |
| `user_id` dari body request | Bertindak atas nama user lain | Ambil dari session |

---

## 9. Checklist

1. Semua query memakai placeholder. Identifier dinamis lewat allowlist.
2. HTML dirender dengan `html/template`. Audit setiap pemakaian `template.HTML/JS/URL`.
3. Respons JSON dengan `Content-Type: application/json` dan `nosniff`.
4. Cookie session `SameSite=Lax/Strict`. Tidak ada GET yang mengubah data.
5. Bungkus router dengan `http.NewCrossOriginProtection().Handler(...)` (Go 1.25+), plus token CSRF bila perlu.
6. Fetch URL dari user hanya lewat client khusus: skema allowlist, `Dialer.Control` dengan `net/netip`, `Proxy: nil`, timeout, batas redirect dan ukuran.
7. Akses file dari input user lewat `filepath.IsLocal` + `os.Root`. Nama file upload di-generate.
8. Input body ke DTO sempit, `DisallowUnknownFields`, `MaxBytesReader`.
9. Setiap query resource menyertakan pemilik/tenant. 404 untuk milik orang lain.
10. Test negatif untuk setiap aturan di atas (seperti di soal Latihan).

---

## Ringkasan

- Injection = data yang menjadi kode. Pisahkan data dari perintah: placeholder (SQL), escaping kontekstual (HTML), validasi path (file).
- Placeholder hanya untuk nilai. Kolom/arah sort lewat allowlist map.
- `html/template` meng-escape sesuai konteks (teks, atribut, URL, JS) dan memblokir URL `javascript:`. `template.HTML` mematikan semuanya.
- CSRF: `SameSite`, tidak ada GET yang mengubah data, `http.CrossOriginProtection` (menolak `cross-site` dan `same-site` untuk method non-safe), token double-submit sebagai lapisan tambahan.
- SSRF: cek IP yang benar-benar dihubungi di `Dialer.Control`, blokir loopback/private/link-local/CGNAT dengan `net/netip`, matikan proxy, batasi redirect.
- Path traversal: `filepath.IsLocal` (leksikal) + `os.Root` (menangani symlink).
- Mass assignment: DTO + `DisallowUnknownFields`. IDOR: pemilik di klausa `WHERE`, user ID dari session, 404 untuk milik orang lain.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
