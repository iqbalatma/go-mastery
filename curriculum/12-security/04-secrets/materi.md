# Secret, TLS & Konfigurasi Aman

Kode yang aman bisa tetap bocor karena hal di sekitarnya: password database di-commit ke Git, API key tercetak di log, server berjalan tanpa HTTPS, atau dependency punya CVE yang tidak pernah dicek. Topik ini membahas "kebersihan operasional" yang menjadi tanggung jawab backend developer: dari mana secret dibaca, bagaimana mencegahnya bocor, bagaimana memvalidasi konfigurasi saat startup, bagaimana mengonfigurasi TLS dan security header, bagaimana service saling mengautentikasi dengan mTLS, bagaimana merotasi secret tanpa downtime, dan bagaimana memeriksa kerentanan dependency.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan kenapa secret tidak boleh ada di kode atau repo, dan membacanya dari environment atau file.
- **(Dasar)** Membuat tipe `Secret` yang tidak bocor lewat `fmt`, `slog`, dan JSON.
- **(Dasar)** Menjalankan server HTTPS dengan `http.ListenAndServeTLS` dan tahu apa itu sertifikat.
- Memvalidasi konfigurasi saat startup dan melaporkan semua kesalahan sekaligus (fail fast).
- Mengonfigurasi `tls.Config` yang aman tanpa mengutak-atik cipher suite.
- Memasang HSTS, CSP, `nosniff`, dan redirect HTTP→HTTPS yang tidak bisa disalahgunakan.
- Menyiapkan mTLS antar service, termasuk membuat sertifikat test dengan `crypto/x509`.
- Merotasi signing key tanpa membuat token lama langsung tidak valid.
- Memakai `govulncheck` untuk menemukan kerentanan yang benar-benar terjangkau di kodemu.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: kunci rumah dan buku catatan

Menulis password database di kode itu seperti **menempelkan kunci rumah di sampul buku catatan** yang kamu fotokopi untuk semua teman. Repo Git disalin ke laptop setiap developer, ke server CI, ke backup, dan sering kali tanpa sengaja ke repo publik. Riwayat Git juga **tidak lupa**: menghapus baris di commit berikutnya tidak menghapusnya dari commit lama.

Prinsipnya: **kode bersifat publik di dalam organisasi, secret tidak.** Kode membaca secret dari luar saat berjalan, dari environment variable, file yang di-mount, atau secret manager.

### Membaca dari environment

```go
dsn, ok := os.LookupEnv("DATABASE_URL")
if !ok || dsn == "" {
    log.Fatal("DATABASE_URL wajib diisi")
}
```

`os.LookupEnv` membedakan "tidak diset" dari "diset kosong". `os.Getenv` mengembalikan `""` untuk keduanya.

Di Docker dan Kubernetes, secret sering di-mount sebagai **file**, dan aplikasi diberi path-nya lewat variabel berakhiran `_FILE` (misalnya `DATABASE_URL_FILE=/run/secrets/db_url`). Ini lebih aman dari env biasa, karena env bisa terlihat di `docker inspect`, `/proc/<pid>/environ`, dan crash dump.

### Secret bocor lewat log

```go
type Cfg struct {
    User string
    Pass string
}
fmt.Printf("%+v\n", Cfg{"app", "s3cret"})
```

Output:

```
{User:app Pass:s3cret}
```

Satu baris `log.Printf("config: %+v", cfg)` saat debugging, dan password ada di sistem log, yang biasanya bisa dibaca jauh lebih banyak orang daripada secret manager. Solusinya tipe khusus yang tahu cara "menyensor dirinya sendiri":

```go
type Secret struct{ v string }

func (s Secret) Reveal() string             { return s.v }
func (s Secret) String() string             { return "[REDACTED]" }  // fmt %v, %s
func (s Secret) GoString() string           { return "secretlab.Secret([REDACTED])" } // %#v
func (s Secret) LogValue() slog.Value       { return slog.StringValue("[REDACTED]") } // slog
func (s Secret) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil } // JSON
```

Nilai asli hanya keluar lewat `Reveal()`, yang mudah dicari saat code review.

`slog.LogValuer` hanya berlaku untuk slog. Tipe yang hanya mengimplementasikan `LogValue`:

```go
type Rahasia string
func (Rahasia) LogValue() slog.Value { return slog.StringValue("[REDACTED]") }

log.Info("konek", "pass", "s3cret")
log.Info("konek", "pass", Rahasia("s3cret"))
fmt.Println(Rahasia("s3cret"))
```

Output (atribut waktu dibuang):

```
level=INFO msg=konek pass=s3cret
level=INFO msg=konek pass=[REDACTED]
s3cret
```

`fmt.Println` tetap mencetak nilai aslinya. Itu sebabnya `Secret` di atas mengimplementasikan semua interface sekaligus.

### Fail fast: gagal di awal, bukan di tengah malam

Bayangkan `JWT_KEY` lupa diisi di server production. Kalau aplikasi baru memeriksanya saat ada request login, aplikasi terlihat "sehat" setelah deploy, lalu gagal ketika user mulai berdatangan. Lebih baik aplikasi **menolak start** dan menjelaskan semua yang kurang:

```go
err := errors.Join(errors.New("PORT salah"), errors.New("JWT_KEY kosong"))
fmt.Println(err)
```

Output:

```
PORT salah
JWT_KEY kosong
```

`errors.Join` (Go 1.20+) menggabungkan beberapa error menjadi satu, dan setiap pesannya dicetak di baris sendiri. Pola dasarnya:

1. Baca semua variabel sekali di `main`.
2. Kumpulkan semua masalah ke `[]error`.
3. Jika ada masalah, cetak `errors.Join(...)` dan `os.Exit(1)`.
4. Jika tidak, oper struct `Config` ke bagian lain aplikasi.

Orchestrator seperti Kubernetes akan melihat container gagal start dan tidak mengalihkan traffic ke versi yang rusak.

### Jangan pernah ada di repo

- File `.env` masuk `.gitignore`. Yang di-commit hanya `.env.example` berisi **nama** variabel tanpa nilai.
- Test memakai nilai palsu yang jelas palsu, misalnya `strings.Repeat("k", 32)`.
- Kalau secret terlanjur ter-commit, **rotasi** dulu, baru bersihkan riwayat.

### HTTPS dalam satu baris

```go
log.Fatal(http.ListenAndServeTLS(":443", "cert.pem", "key.pem", mux))
```

HTTPS = HTTP di atas **TLS**. TLS memberi tiga hal: **kerahasiaan** (isi terenkripsi), **integritas** (tidak bisa diubah di jalan), dan **autentikasi server** (browser yakin ia bicara dengan `app.contoh.id`, bukan peniru). Bagian ketiga datang dari **sertifikat**: dokumen berisi public key dan nama domain, ditandatangani oleh **Certificate Authority (CA)** yang dipercaya browser. Untuk domain publik, sertifikat gratis tersedia dari Let's Encrypt. Di Go ada `golang.org/x/crypto/acme/autocert` untuk mengurusnya otomatis, walaupun di banyak arsitektur TLS diterminasi di load balancer atau reverse proxy.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Secret** | Nilai yang memberi akses: password DB, API key, signing key, private key TLS. |
| **Secret manager** | Layanan penyimpan secret dengan kontrol akses dan audit (Vault, AWS Secrets Manager, GCP Secret Manager). |
| **Redaction** | Mengganti nilai sensitif dengan penanda seperti `[REDACTED]` sebelum ditulis. |
| **Fail fast** | Gagal segera saat startup jika konfigurasi salah, bukan saat request pertama. |
| **TLS** | Protokol enkripsi di bawah HTTPS. Versi aman saat ini: 1.2 dan 1.3. |
| **Sertifikat X.509** | Public key + identitas (domain/nama) yang ditandatangani CA. |
| **CA** | Certificate Authority, pihak yang menandatangani sertifikat. |
| **Cipher suite** | Kombinasi algoritma yang dipakai satu koneksi TLS. |
| **HSTS** | Header yang menyuruh browser selalu memakai HTTPS untuk domain ini. |
| **CSP** | Content-Security-Policy, aturan sumber script/style/frame yang boleh dimuat. |
| **mTLS** | Mutual TLS: klien juga menunjukkan sertifikat, jadi kedua pihak saling mengautentikasi. |
| **Rotasi** | Mengganti secret secara berkala atau setelah bocor. |
| **CVE** | Identitas publik untuk sebuah kerentanan yang diketahui. |

### Cek pemahaman

**1.** Developer meng-commit `.env` berisi API key, lalu menghapusnya di commit berikutnya. Apakah masalahnya selesai?

<details><summary>Jawaban</summary>

Tidak. Key masih ada di riwayat Git dan di setiap clone. Anggap key itu bocor: **rotasi** (cabut dan buat baru) di penyedia layanan. Membersihkan riwayat Git boleh dilakukan, tapi rotasi tetap wajib. Pencegahannya: `.env` di `.gitignore` dan secret scanner di CI.

</details>

**2.** Kenapa `slog.LogValuer` saja tidak cukup untuk tipe secret?

<details><summary>Jawaban</summary>

Karena `LogValue` hanya dipanggil oleh `slog`. `fmt.Printf`, `log.Printf`, `encoding/json`, dan pesan error dengan `%v` tetap mencetak nilai asli. Tipe secret perlu `String`, `GoString`, dan `MarshalJSON` juga.

</details>

**3.** Apa beda `os.Getenv` dan `os.LookupEnv`?

<details><summary>Jawaban</summary>

`os.Getenv` mengembalikan `""` jika variabel tidak diset maupun diset kosong. `os.LookupEnv` mengembalikan `(nilai, ok)`, jadi kamu bisa membedakan keduanya, misalnya untuk menerapkan default hanya saat variabel benar-benar tidak ada.

</details>

**4.** Apa yang dijamin oleh sertifikat TLS server, dan apa yang tidak?

<details><summary>Jawaban</summary>

Sertifikat menjamin bahwa server yang kamu hubungi memegang private key untuk nama domain itu, yang sudah diverifikasi oleh CA. Ia **tidak** menjamin server itu jujur atau aman, dan tidak mengautentikasi **klien**. Untuk autentikasi klien di level TLS, dibutuhkan mTLS.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Siklus hidup secret

```
  buat ──► simpan ──► distribusi ──► pakai ──► rotasi ──► cabut
   │        │            │             │         │          │
 crypto/  secret     env / file /   Reveal()   dua key    hapus key
  rand    manager    sidecar         di satu    aktif      lama
                                     tempat
```

Aturan praktis:

| Tempat | Boleh berisi secret? |
|---|---|
| Kode, konstanta, test fixture | Tidak (kecuali nilai palsu untuk test) |
| Repo Git, termasuk `.env.example` | Tidak. `.env.example` hanya berisi nama variabel |
| Image Docker (`ENV`, `COPY .env`) | Tidak. Layer image bisa dibaca siapa pun yang bisa pull |
| Environment variable runtime | Boleh, dengan kesadaran bahwa env ikut ke child process dan crash dump |
| File yang di-mount (`/run/secrets/...`, permission 0400) | Baik |
| Secret manager + IAM per service | Terbaik untuk production |

Kebiasaan yang membantu:

- **Secret scanner** di CI dan pre-commit (gitleaks, trufflehog, GitHub secret scanning).
- **Satu secret per service per environment.** Staging dan production tidak berbagi password DB.
- **Least privilege.** User DB aplikasi tidak perlu hak DDL. API key pihak ketiga dibuat dengan scope minimal.
- **Jangan kirim secret lewat chat.** Kalau terpaksa, rotasi setelahnya.

---

## 2. Mencegah kebocoran lewat log, error, dan respons

### Tipe Secret

Lihat bagian Dasar. Dengan `Secret` di struct konfigurasi, `log.Printf("%+v", cfg)` aman:

```go
type Config struct {
    Port        int
    DatabaseURL Secret
    JWTKey      Secret
}
// {Port:8080 DatabaseURL:[REDACTED] JWTKey:[REDACTED]}
```

### Redaksi berbasis nama key di slog

Untuk data yang bukan tipe `Secret` (misalnya field dari request), `HandlerOptions.ReplaceAttr` bisa menyensor berdasarkan nama atribut:

```go
red := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
    ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
        switch a.Key {
        case "password", "token", "authorization":
            return slog.String(a.Key, "[REDACTED]")
        }
        return a
    },
}))
red.Info("login", "user", "ani", "password", "hunter2")
```

Output (tanpa atribut waktu):

```
level=INFO msg=login user=ani password=[REDACTED]
```

Ini jaring pengaman, bukan solusi utama: ia bergantung pada nama key yang konsisten.

### Error yang membawa secret

Jebakan yang sering tidak disadari: error dari library sering **memuat input-nya**.

```go
_, err := url.Parse("postgres://app:s3cret@db:port/app")
fmt.Println(err)
u, _ := url.Parse("postgres://app:s3cret@db:5432/app")
fmt.Println(u.Redacted())
```

Output:

```
parse "postgres://app:s3cret@db:port/app": invalid port ":port" after host
postgres://app:xxxxx@db:5432/app
```

Kalau kamu menulis `return fmt.Errorf("DATABASE_URL tidak valid: %w", err)`, password ikut ke log startup. Untuk nilai rahasia, buat pesan error sendiri tanpa membungkus error asli, atau pakai `(*url.URL).Redacted()` saat perlu menampilkan URL.

Tempat lain kebocoran: log request/response body di middleware (endpoint login dan reset password), header `Authorization` di log access, query string berisi token, panic yang mencetak struct, dan pesan error yang dikirim ke klien. Di respons ke klien, kirim pesan generik dan simpan detailnya di log internal yang sudah diredaksi.

---

## 3. Konfigurasi: validasi saat startup

Konfigurasi yang salah sebaiknya membuat aplikasi **gagal start**, bukan gagal di request pertama jam 3 pagi. Lebih baik lagi kalau semua kesalahan dilaporkan sekaligus, sehingga operator tidak perlu deploy lima kali untuk menemukan lima variabel yang salah.

```go
func MuatConfig(lookup func(string) (string, bool)) (Config, error) {
    var errs []error
    c := Config{Port: 8080, Env: "dev"}
    if p, ok := lookup("PORT"); ok && p != "" {
        n, err := strconv.Atoi(p)
        if err != nil || n < 1 || n > 65535 {
            errs = append(errs, fmt.Errorf("PORT harus 1..65535, dapat %q", p))
        }
        c.Port = n
    }
    // ... DATABASE_URL, JWT_KEY (via BacaSecret), ENV, TLS ...
    if len(errs) > 0 {
        return Config{}, errors.Join(errs...)
    }
    return c, nil
}

func main() {
    cfg, err := MuatConfig(os.LookupEnv)
    if err != nil {
        fmt.Fprintln(os.Stderr, "konfigurasi tidak valid:\n"+err.Error())
        os.Exit(1)
    }
    // ...
}
```

`errors.Join` menghasilkan error yang `Error()`-nya menggabungkan pesan dengan baris baru:

```
PORT salah
JWT_KEY kosong
```

Prinsip desain:

- **Parameter `lookup func(string) (string, bool)`** alih-alih memanggil `os.LookupEnv` langsung. Test cukup memberi map, tanpa `t.Setenv` dan tanpa efek samping global. Di `main`, oper `os.LookupEnv`.
- **Muat sekali, oper sebagai struct.** Jangan memanggil `os.Getenv` di tengah handler. Konfigurasi tersebar sulit divalidasi dan dites.
- **Validasi semantik, bukan hanya "ada".** Panjang minimum key (32 byte untuk HMAC-SHA256), skema URL, rentang port, kombinasi (prod wajib TLS).
- **Default yang aman.** Default `ENV=dev` boleh, tapi jangan ada default untuk secret. Kalau `JWT_KEY` kosong, jangan diam-diam memakai `"dev-secret"`, karena suatu hari itu akan berjalan di production.
- **Cek koneksi saat startup** (`db.PingContext`) dengan timeout, supaya kesalahan credential langsung terlihat.

---

## 4. tls.Config yang aman

Kabar baiknya: default `crypto/tls` di Go modern sudah baik. Dari dokumentasi `tls.Config` di Go 1.26: *"By default, TLS 1.2 is currently used as the minimum"*, dan maksimumnya TLS 1.3. Default cipher suite tidak memuat RC4, 3DES, atau suite tanpa forward secrecy. `tls.InsecureCipherSuites()` mengembalikan 12 suite yang dikategorikan tidak aman, dan tidak ada yang dipakai secara default.

```go
srv := &http.Server{
    Addr:    ":443",
    Handler: mux,
    TLSConfig: &tls.Config{
        MinVersion: tls.VersionTLS12,   // eksplisit, walaupun sudah default
    },
    ReadHeaderTimeout: 10 * time.Second,
}
log.Fatal(srv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile))
```

Kenapa tetap menulis `MinVersion` padahal sudah default? Default bisa dikembalikan ke TLS 1.0 lewat `GODEBUG=tls10server=1`. Menulisnya eksplisit membuat niat terlihat saat review dan audit.

Yang **jangan** dilakukan:

| Pengaturan | Kenapa |
|---|---|
| `InsecureSkipVerify: true` di klien | Mematikan verifikasi sertifikat, sehingga man-in-the-middle bisa membaca semua lalu lintas. Kalau butuh CA internal, isi `RootCAs`. |
| Menyalin daftar `CipherSuites` dari blog lama | Mudah tertinggal zaman. Untuk TLS 1.3, suite tidak bisa diatur sama sekali di Go. |
| `MaxVersion: tls.VersionTLS12` | Mematikan TLS 1.3 tanpa alasan. |
| `PreferServerCipherSuites` | Sudah deprecated dan diabaikan. |

Yang **layak** ditambahkan: `MinVersion: tls.VersionTLS13` untuk komunikasi internal antar service yang semuanya kamu kendalikan. Go 1.24+ juga sudah mengaktifkan key exchange hybrid post-quantum (X25519MLKEM768) secara default, tanpa konfigurasi tambahan.

### Redirect HTTP→HTTPS

```go
go http.ListenAndServe(":80", RedirectKeHTTPS("app.contoh.id"))

func RedirectKeHTTPS(host string) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
    })
}
```

- **308** (Permanent Redirect) mempertahankan method dan body. 301 secara historis mengubah POST menjadi GET di beberapa klien.
- **Host kanonik dari konfigurasi**, bukan `r.Host`. Header `Host` dikendalikan klien. Redirect ke `"https://" + r.Host` bisa menjadi open redirect atau cache poisoning di belakang proxy yang salah konfigurasi.
- Request pertama lewat HTTP tetap bisa dicegat. Itulah fungsi HSTS.

---

## 5. Security headers

| Header | Nilai contoh | Fungsi |
|---|---|---|
| `Strict-Transport-Security` | `max-age=63072000; includeSubDomains` | Browser memakai HTTPS untuk domain ini selama 2 tahun, tanpa mencoba HTTP |
| `X-Content-Type-Options` | `nosniff` | Browser tidak menebak tipe konten (JSON tidak dirender sebagai HTML) |
| `Content-Security-Policy` | `default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'` | Membatasi sumber script/style/frame. Lapisan kedua melawan XSS |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | Path dan query (bisa berisi token) tidak dikirim ke situs lain |
| `Permissions-Policy` | `camera=(), geolocation=()` | Mematikan API browser yang tidak dipakai |

```go
func SecurityHeaders(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        h := w.Header()
        h.Set("X-Content-Type-Options", "nosniff")
        h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
        h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
        if r.TLS != nil {
            h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
        }
        next.ServeHTTP(w, r)   // header di-set SEBELUM next menulis
    })
}
```

Catatan penting:

- **Header harus di-set sebelum `WriteHeader`/`Write` pertama.** Setelah itu, perubahan pada `w.Header()` diabaikan.
- **HSTS hanya bermakna lewat HTTPS.** Browser mengabaikan HSTS yang diterima lewat HTTP. Di belakang load balancer yang menerminasi TLS, `r.TLS` bernilai nil. Kamu harus memakai header dari proxy tepercaya (misalnya `X-Forwarded-Proto`), dan hanya jika proxy itu memang menimpanya. Banyak tim memasang HSTS langsung di load balancer.
- **HSTS sulit dibatalkan.** Mulai dengan `max-age` kecil, pastikan semua subdomain siap HTTPS sebelum `includeSubDomains`, dan baru pertimbangkan `preload`.
- **`frame-ancestors 'none'`** mencegah halamanmu dimuat di iframe situs lain (clickjacking). Ini pengganti modern untuk `X-Frame-Options: DENY`. Mengirim keduanya juga tidak masalah untuk browser lama.
- **CSP untuk API JSON murni** bisa sangat ketat (`default-src 'none'`). Untuk halaman HTML, mulai dengan `Content-Security-Policy-Report-Only` untuk melihat apa yang akan terblokir sebelum menegakkannya. CSP dengan `'unsafe-inline'` untuk script hampir menghilangkan manfaatnya terhadap XSS.

---

## 6. mTLS antar service

Di TLS biasa, hanya server yang menunjukkan sertifikat. Di **mutual TLS**, klien juga. Server bisa tahu "request ini dari `svc-billing`" tanpa API key, karena identitasnya terikat pada private key yang tidak pernah dikirim lewat jaringan.

```
svc-billing (klien)                                   api.internal (server)
  cert: CN=svc-billing, ditandatangani CA internal      cert: SAN=api.internal, ditandatangani CA internal
  RootCAs: CA internal  ───── handshake TLS ─────►      ClientCAs: CA internal
                        ◄──── sertifikat server ─        ClientAuth: RequireAndVerifyClientCert
  verifikasi server ✓    ───── sertifikat klien ──►      verifikasi klien ✓
                                                         r.TLS.PeerCertificates[0].Subject.CommonName == "svc-billing"
```

```go
// server
&tls.Config{
    Certificates: []tls.Certificate{serverCert},
    MinVersion:   tls.VersionTLS13,
    ClientAuth:   tls.RequireAndVerifyClientCert,
    ClientCAs:    caInternal,               // HANYA CA internal, bukan system pool
}

// klien
&tls.Config{
    Certificates: []tls.Certificate{clientCert},
    RootCAs:      caInternal,
    MinVersion:   tls.VersionTLS12,
}
```

### Membuat sertifikat untuk test dengan crypto/x509

Di test, kamu tidak perlu file PEM atau `openssl`. Buat CA dan sertifikat di memori:

```go
key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
tmpl := &x509.Certificate{
    SerialNumber:          big.NewInt(1),
    Subject:               pkix.Name{CommonName: "CA internal"},
    NotBefore:             time.Now().Add(-time.Minute),
    NotAfter:              time.Now().Add(time.Hour),
    IsCA:                  true,
    BasicConstraintsValid: true,
    KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
}
der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key) // self-signed
```

Sertifikat leaf dibuat dengan cara yang sama, tapi `parent` = sertifikat CA, `IsCA` false, dan:

- server: `ExtKeyUsage: ServerAuth`, `DNSNames`/`IPAddresses` sesuai alamat yang dihubungi (misalnya `127.0.0.1` untuk `httptest`),
- klien: `ExtKeyUsage: ClientAuth`.

File `pendukung.go` di latihan berisi helper ini (`BuatCA`, `(*CA).Terbitkan`). Lalu pasang ke `httptest.NewUnstartedServer`, set `srv.TLS`, dan `srv.StartTLS()`.

Detail perilaku: di TLS 1.3, klien menyelesaikan handshake **sebelum** server memeriksa sertifikat klien. Jadi klien tanpa sertifikat sering baru melihat error (`tls: certificate required`) saat membaca respons pertama, bukan saat dial. `http.Client` tetap mengembalikan error, tapi jangan heran jika error-nya muncul di tahap berbeda.

### Kenyataan operasional

mTLS yang sebenarnya sulit bukan konfigurasinya, tapi **siklus hidup sertifikat**: penerbitan otomatis, umur pendek (jam sampai hari), rotasi tanpa restart (`tls.Config.GetCertificate` / `GetClientCertificate` untuk memuat ulang), dan pencabutan. Karena itu banyak organisasi menyerahkannya ke service mesh (Istio, Linkerd) atau SPIFFE/SPIRE. Sebagai developer, pahami alurnya supaya bisa men-debug "handshake failure", dan pastikan otorisasi tetap dicek: sertifikat yang valid membuktikan **siapa** pemanggilnya, bukan **apa** yang boleh ia lakukan.

---

## 7. Rotasi secret: dua key aktif

Secret harus bisa diganti kapan saja: terjadwal, saat karyawan keluar, atau saat bocor. Masalahnya, mengganti signing key secara langsung membuat semua token/cookie yang sudah beredar langsung tidak valid, sehingga semua user ter-logout.

Solusinya: **verifikasi dengan beberapa key, tandatangani dengan satu key aktif**, dan tandai setiap tanda tangan dengan ID key-nya (seperti header `kid` di JWT).

```
fase 0:  ring = {k1*}           sign: k1     verify: k1
fase 1:  ring = {k1*, k2}       sign: k1     verify: k1, k2    ← deploy key baru ke SEMUA instance dulu
fase 2:  ring = {k1, k2*}       sign: k2     verify: k1, k2    ← baru aktifkan
         ... tunggu sampai token k1 terlama kadaluarsa ...
fase 3:  ring = {k2*}           sign: k2     verify: k2        ← hapus k1
                         (* = aktif)
```

Fase 1 penting di sistem dengan banyak instance. Kalau instance A sudah menandatangani dengan k2 sementara instance B belum mengenal k2, token dari A ditolak oleh B.

```go
tag := idAktif + "." + base64url(HMAC(keyAktif, msg))      // "2026-02.Xk3..."

// verifikasi: pilih key dari ID di tag (lookup ke ring, bukan path/URL), lalu hmac.Equal
id, sig, _ := strings.Cut(tag, ".")
key, ok := ring[id]
```

Pola yang sama berlaku untuk:

- **Password DB:** buat user/password kedua, deploy aplikasi dengan credential baru, lalu cabut yang lama. Secret manager seperti AWS Secrets Manager punya pola rotasi bawaan.
- **API key pihak ketiga:** banyak penyedia mengizinkan dua key aktif bersamaan untuk tujuan ini.
- **Kunci enkripsi data:** simpan ID key bersama ciphertext, lalu re-encrypt bertahap (atau pakai envelope encryption: data key dienkripsi oleh master key di KMS).
- **Pepper password** (topik 01): simpan versi pepper bersama hash.

Ring juga harus aman dipakai paralel (`sync.RWMutex`), dan sebaiknya menyimpan **salinan** key, supaya pemanggil yang menimpa slice-nya tidak mengubah key di ring.

---

## 8. govulncheck: dependency yang rentan

Kodemu bisa sempurna, tapi dependency punya CVE. `govulncheck` adalah tool resmi Go yang mencocokkan modul dan versi Go-mu dengan database kerentanan Go (vuln.go.dev):

```bash
go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck ./...
```

Keunggulannya dibanding scanner berbasis daftar versi: govulncheck menganalisis **call graph**. Ia melaporkan apakah fungsi yang rentan **benar-benar dipanggil** dari kodemu. Jadi laporannya tidak berisi ratusan peringatan yang tidak relevan. Hasilnya terbagi menjadi kerentanan yang terjangkau (perlu ditindak) dan yang ada di modul tapi tidak terpanggil (informasi).

Praktik yang disarankan:

- Jalankan di CI pada setiap PR dan secara terjadwal (CVE baru muncul untuk kode lama).
- Perbarui **versi Go** secara rutin. Banyak perbaikan keamanan ada di stdlib (`net/http`, `crypto/tls`, `html/template`), dan govulncheck juga memeriksanya.
- `govulncheck -mode=binary ./app` untuk memeriksa binary yang sudah di-build.
- Kurangi dependency. Setiap modul adalah kode orang lain yang berjalan dengan hak aksesmu.

Tool pelengkap: `gosec` (pola kode berbahaya seperti SQL dari string, `InsecureSkipVerify`), `go vet`, dan secret scanner.

---

## 9. Bug production yang sering terjadi

| Bug | Akibat | Perbaikan |
|---|---|---|
| Secret di kode/repo/image | Bocor ke semua yang punya akses repo/image | Env/file/secret manager + scanner di CI |
| `log.Printf("%+v", cfg)` | Password di log | Tipe `Secret` dengan `String`/`LogValue`/`MarshalJSON` |
| `fmt.Errorf("...: %w", urlErr)` | DSN lengkap dengan password di log | Pesan error sendiri, `URL.Redacted()` |
| Default `"changeme"` untuk signing key | Production berjalan dengan key yang diketahui publik | Tanpa default untuk secret, fail fast |
| Validasi config satu per satu | Deploy berulang kali | `errors.Join` semua kesalahan |
| `InsecureSkipVerify: true` | MITM | `RootCAs` dengan CA internal |
| Redirect ke `https://` + `r.Host` | Open redirect | Host kanonik dari config |
| HSTS `includeSubDomains; preload` tanpa persiapan | Subdomain HTTP mati, sulit dibatalkan | Naikkan `max-age` bertahap |
| Mengganti signing key langsung | Semua user logout, atau token lama tetap valid jika key lama tidak dihapus | Key ring dengan ID, fase rotasi |
| Tidak pernah update dependency/Go | CVE yang sudah diperbaiki tetap terbuka | govulncheck di CI, update rutin |

---

## 10. Checklist

1. Tidak ada secret di kode, repo, atau image. Ada secret scanner di CI.
2. Secret dibaca dari env atau `_FILE`, dibungkus tipe `Secret`, dan hanya `Reveal()` di titik pemakaian.
3. Konfigurasi dimuat sekali, divalidasi menyeluruh, gagal start dengan semua kesalahan sekaligus.
4. Tidak ada default untuk secret. Panjang minimum key ditegakkan.
5. Error dan log tidak membawa secret (cek error dari `url.Parse`, driver DB, dan HTTP client).
6. `tls.Config` dengan `MinVersion` eksplisit, tanpa `InsecureSkipVerify`, tanpa daftar cipher kustom.
7. HTTP→HTTPS dengan 308 ke host kanonik. HSTS dikirim lewat HTTPS.
8. `nosniff`, CSP (dengan `frame-ancestors`), dan `Referrer-Policy` di semua respons.
9. mTLS (atau mesh) untuk komunikasi antar service, dan otorisasi tetap dicek setelah identitas diketahui.
10. Semua secret bisa dirotasi tanpa downtime (key ring dengan ID).
11. `govulncheck ./...` di CI. Versi Go dan dependency diperbarui rutin.

---

## Ringkasan

- Secret tidak boleh ada di kode. Baca dari env, file (`_FILE`), atau secret manager.
- Tipe `Secret` dengan `String`, `GoString`, `LogValue`, dan `MarshalJSON` mencegah kebocoran lewat `fmt`, `slog`, dan JSON. `LogValuer` saja tidak cukup.
- Error library bisa membawa secret (`url.Parse` mencetak URL lengkap). Tulis pesan sendiri atau pakai `Redacted()`.
- Muat konfigurasi sekali, validasi semantik, laporkan semua masalah dengan `errors.Join`, gagal saat startup.
- Default TLS Go sudah aman (min TLS 1.2, max 1.3). Set `MinVersion` eksplisit, jangan `InsecureSkipVerify`, jangan menyalin daftar cipher.
- Redirect 308 ke host kanonik, lalu HSTS, `nosniff`, CSP, dan `Referrer-Policy`.
- mTLS: `ClientAuth: RequireAndVerifyClientCert` + `ClientCAs` di server, `Certificates` + `RootCAs` di klien. Sertifikat test bisa dibuat dengan `crypto/x509`.
- Rotasi tanpa downtime: tandatangani dengan key aktif, verifikasi dengan semua key di ring berdasarkan ID.
- `govulncheck` melaporkan kerentanan yang benar-benar terjangkau dari kodemu.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
