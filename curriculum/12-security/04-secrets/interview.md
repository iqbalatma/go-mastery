# Interview: Secret, TLS & Konfigurasi Aman

Topik ini muncul di interview dalam bentuk pertanyaan operasional: "bagaimana aplikasimu mendapatkan password database?", "apa yang kamu lakukan kalau API key bocor?", "bagaimana service-service kalian saling mengautentikasi?". Interviewer ingin tahu apakah kamu pernah benar-benar menjalankan sistem di production, bukan hanya menulis handler. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Di mana seharusnya secret disimpan, dan bagaimana aplikasi mendapatkannya?

<details><summary>Lihat jawaban</summary>

Tidak di kode, repo, atau image. Pilihan dari yang paling sederhana: environment variable saat runtime, file yang di-mount (Docker/Kubernetes secret, dengan konvensi `NAMA_FILE`), atau secret manager (Vault, AWS/GCP Secret Manager) dengan identitas per service (IAM role, workload identity). Aplikasi membaca sekali saat startup, memvalidasi, lalu menyimpannya dalam tipe yang tidak bocor ke log.

Poin plus: env variable bisa terlihat di `docker inspect`, `/proc/<pid>/environ`, dan diwariskan ke child process. File atau secret manager lebih baik untuk secret bernilai tinggi.

</details>

### Sebuah API key ter-commit ke repo publik. Apa langkahmu?

<details><summary>Lihat jawaban</summary>

1. **Rotasi segera**: cabut key lama di penyedia dan buat yang baru. Anggap sudah disalahgunakan, karena bot memindai GitHub dalam hitungan menit.
2. Deploy key baru (idealnya tanpa downtime, dengan dua key aktif sementara).
3. Periksa log penggunaan key lama untuk aktivitas mencurigakan.
4. Baru setelah itu bersihkan riwayat Git (opsional, tidak menggantikan rotasi).
5. Cegah terulang: `.gitignore`, secret scanner di pre-commit dan CI, review proses.

</details>

### Bagaimana mencegah secret bocor ke log?

<details><summary>Lihat jawaban</summary>

- Tipe `Secret` yang mengimplementasikan `String`, `GoString`, `slog.LogValuer`, dan `json.Marshaler` untuk mengembalikan `[REDACTED]`. Nilai asli hanya lewat `Reveal()`.
- `slog.HandlerOptions.ReplaceAttr` untuk meredaksi key seperti `password`, `token`, `authorization` sebagai jaring pengaman.
- Jangan log body request di endpoint sensitif, dan jangan log header `Authorization`/`Cookie`.
- Waspadai error library yang memuat input (misalnya `url.Parse` mencetak URL lengkap dengan password). Pakai `URL.Redacted()` atau pesan error sendiri.

</details>

### Kenapa konfigurasi harus divalidasi saat startup?

<details><summary>Lihat jawaban</summary>

Supaya kesalahan konfigurasi terdeteksi saat deploy (container gagal start, rollout berhenti, versi lama tetap melayani), bukan saat request tertentu datang. Validasi semantik (rentang port, skema URL, panjang key, kombinasi untuk prod), kumpulkan semua kesalahan dengan `errors.Join`, dan jangan beri default untuk secret. Bonus: ping database dengan timeout saat startup.

</details>

### Apa saja yang perlu diatur di `tls.Config` untuk server Go?

<details><summary>Lihat jawaban</summary>

Sangat sedikit. Default Go sudah min TLS 1.2, max TLS 1.3, dengan cipher suite modern. Praktik yang baik: set `MinVersion: tls.VersionTLS12` secara eksplisit (atau TLS 1.3 untuk internal), isi `Certificates` atau `GetCertificate`, dan biarkan sisanya default. Jangan menyalin daftar `CipherSuites` dari internet (suite TLS 1.3 bahkan tidak bisa diatur), jangan menurunkan `MaxVersion`, dan jangan pernah `InsecureSkipVerify` di klien. Tambahkan juga timeout di `http.Server` (`ReadHeaderTimeout` dan seterusnya).

</details>

### Apa fungsi HSTS dan apa risikonya?

<details><summary>Lihat jawaban</summary>

`Strict-Transport-Security` menyuruh browser memakai HTTPS untuk domain itu selama `max-age`, termasuk mengubah link `http://` sebelum request dikirim. Ini menutup celah request HTTP pertama yang bisa dicegat (SSL stripping). Risikonya: sulit dibatalkan. Jika `includeSubDomains` aktif dan ada subdomain yang belum mendukung HTTPS, subdomain itu tidak bisa diakses sampai `max-age` habis. Naikkan `max-age` bertahap, dan pertimbangkan `preload` hanya setelah yakin. HSTS hanya dihormati jika diterima lewat HTTPS.

</details>

### Sebutkan security header yang biasa kamu pasang dan alasannya.

<details><summary>Lihat jawaban</summary>

- `Strict-Transport-Security`: paksa HTTPS.
- `X-Content-Type-Options: nosniff`: cegah browser menebak tipe konten (JSON/teks dirender sebagai HTML).
- `Content-Security-Policy`: batasi sumber script/style, `object-src 'none'`, `base-uri 'self'`, dan `frame-ancestors 'none'` untuk anti-clickjacking. Lapisan kedua melawan XSS.
- `Referrer-Policy: strict-origin-when-cross-origin`: URL lengkap (yang bisa berisi token) tidak bocor ke situs lain.
- Opsional: `Permissions-Policy`, `Cross-Origin-Opener-Policy`.

</details>

### Apa itu mTLS, dan kapan dipakai?

<details><summary>Lihat jawaban</summary>

Mutual TLS: selain server, klien juga menunjukkan sertifikat yang diverifikasi server (`ClientAuth: RequireAndVerifyClientCert`, `ClientCAs` = CA internal). Dipakai untuk autentikasi antar service di jaringan internal (zero trust), integrasi B2B, dan perangkat IoT. Keuntungannya: identitas terikat pada private key yang tidak pernah dikirim, dan tidak ada shared secret yang bisa bocor dari log. Tantangannya ada di siklus hidup sertifikat (penerbitan, rotasi, pencabutan), sehingga sering diserahkan ke service mesh atau SPIFFE. mTLS memberi **autentikasi**. Otorisasi (service X boleh memanggil endpoint Y) tetap harus dicek.

</details>

### Bagaimana merotasi signing key JWT tanpa membuat semua user logout?

<details><summary>Lihat jawaban</summary>

Pakai key ring dengan ID (`kid`):

1. Tambahkan key baru ke semua instance sebagai key verifikasi (belum dipakai menandatangani).
2. Setelah semua instance mengenalnya, jadikan key baru sebagai key aktif untuk menandatangani.
3. Tunggu sampai token terlama yang ditandatangani key lama kadaluarsa.
4. Hapus key lama.

Verifier memilih key berdasarkan `kid` dari daftar yang dikonfigurasi, bukan dari URL atau path. Untuk key asimetris, public key dipublikasikan lewat JWKS yang berisi beberapa key sekaligus.

</details>

### Apa itu govulncheck, dan apa bedanya dengan scanner dependency biasa?

<details><summary>Lihat jawaban</summary>

Tool resmi Go yang mencocokkan modul (dan versi Go/stdlib) dengan database kerentanan Go. Bedanya: ia menganalisis call graph, sehingga melaporkan kerentanan yang fungsi rentannya **benar-benar terjangkau** dari kodemu, dan memisahkannya dari yang hanya ada di dependency tapi tidak dipanggil. Noise jauh lebih sedikit. Jalankan di CI dan terjadwal, lalu perbarui versi Go dan dependency secara rutin. Bisa juga memeriksa binary (`-mode=binary`).

</details>

### Kenapa `InsecureSkipVerify: true` berbahaya, padahal koneksinya tetap terenkripsi?

<details><summary>Lihat jawaban</summary>

Enkripsi tanpa autentikasi tidak melindungi dari man-in-the-middle. Penyerang di jalur jaringan cukup menyodorkan sertifikat buatannya sendiri. Klien menerima, membuat koneksi terenkripsi **ke penyerang**, dan penyerang meneruskan ke server asli sambil membaca semuanya. Solusi yang benar untuk CA internal atau self-signed adalah mengisi `RootCAs` dengan CA tersebut.

</details>

---

## Tebak Output

### Soal 1

```go
type S struct{ v string }
func (S) String() string { return "[REDACTED]" }

type Cfg struct {
    Port int
    Pass S
    pass S
}
fmt.Printf("%+v\n", Cfg{8080, S{"x"}, S{"y"}})
```

<details><summary>Lihat jawaban</summary>

`{Port:8080 Pass:[REDACTED] pass:{v:y}}`

`fmt` hanya bisa memanggil method (`String`) pada field yang **exported**. Field unexported dicetak lewat reflection, field demi field, jadi nilainya bocor. Tipe `Secret` melindungi field exported, tapi struct dengan field secret unexported tetap perlu diperhatikan (atau beri struct itu sendiri method `String`/`LogValue`).

</details>

### Soal 2

```go
type J string
func (J) LogValue() slog.Value { return slog.StringValue("[REDACTED]") }

b, _ := json.Marshal(struct{ K J }{"rahasia"})
fmt.Println(string(b))
logger.Info("x", "err", fmt.Errorf("koneksi: %v", J("rahasia")))   // JSON handler
```

<details><summary>Lihat jawaban</summary>

```
{"K":"rahasia"}
{"level":"INFO","msg":"x","err":"koneksi: rahasia"}
```

(atribut waktu dibuang). `LogValuer` hanya bekerja ketika nilainya **langsung** menjadi atribut slog. Di JSON dan di dalam error yang dibuat dengan `fmt`, method itu tidak pernah dipanggil. Ini alasan tipe `Secret` mengimplementasikan `String` dan `MarshalJSON` juga.

</details>

### Soal 3

```go
_, err := url.Parse("postgres://app:s3cret@db:port/app")
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

`parse "postgres://app:s3cret@db:port/app": invalid port ":port" after host`

Pesan error memuat URL lengkap, termasuk password. `return fmt.Errorf("config: %w", err)` di validasi konfigurasi menulis password ke log startup. Tulis pesan sendiri atau tampilkan `u.Redacted()` (yang menghasilkan `postgres://app:xxxxx@...`) untuk URL yang berhasil di-parse.

</details>

### Soal 4

```go
e := errors.Join(errors.New("a"), nil, errors.New("b"))
fmt.Println(len(e.(interface{ Unwrap() []error }).Unwrap()))
fmt.Println(errors.Join(nil, nil) == nil)
```

<details><summary>Lihat jawaban</summary>

```
2
true
```

`errors.Join` membuang `nil`, dan jika semua argumennya `nil`, hasilnya `nil`. Jadi pola `return cfg, errors.Join(errs...)` aman bahkan ketika `errs` kosong. Tetap kembalikan `Config{}` saat ada error, supaya pemanggil tidak memakai konfigurasi setengah valid.

</details>

---

## Live Coding

### Tulis `main` yang memuat konfigurasi, menjalankan HTTPS dengan security headers, dan redirect HTTP→HTTPS.

<details><summary>Lihat jawaban</summary>

```go
func main() {
    cfg, err := MuatConfig(os.LookupEnv)
    if err != nil {
        fmt.Fprintln(os.Stderr, "konfigurasi tidak valid:\n"+err.Error())
        os.Exit(1)
    }
    slog.Info("mulai", "port", cfg.Port, "env", cfg.Env, "db", cfg.DatabaseURL) // db → [REDACTED]

    mux := http.NewServeMux()
    // ... route ...
    handler := http.NewCrossOriginProtection().Handler(SecurityHeaders(mux))

    srv := &http.Server{
        Addr:              fmt.Sprintf(":%d", cfg.Port),
        Handler:           handler,
        TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
        ReadHeaderTimeout: 10 * time.Second,
        ReadTimeout:       30 * time.Second,
        WriteTimeout:      30 * time.Second,
        IdleTimeout:       120 * time.Second,
    }
    go func() {
        redirect := &http.Server{Addr: ":8080", Handler: RedirectKeHTTPS("app.contoh.id"),
            ReadHeaderTimeout: 5 * time.Second}
        log.Fatal(redirect.ListenAndServe())
    }()
    log.Fatal(srv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile))
}
```

Yang dicari: fail fast sebelum listen, secret tidak tercetak, `MinVersion` eksplisit, timeout server (tanpa `ReadHeaderTimeout` server rawan Slowloris), redirect ke host kanonik, dan middleware keamanan di lapisan terluar.

</details>

### Buat klien HTTP untuk memanggil service internal dengan mTLS, dengan sertifikat yang bisa dirotasi tanpa restart.

<details><summary>Lihat jawaban</summary>

```go
type certLoader struct {
    certFile, keyFile string
    mu                sync.RWMutex
    cert              *tls.Certificate
}

func (l *certLoader) reload() error {
    c, err := tls.LoadX509KeyPair(l.certFile, l.keyFile)
    if err != nil {
        return err
    }
    l.mu.Lock()
    l.cert = &c
    l.mu.Unlock()
    return nil
}

func (l *certLoader) get(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
    l.mu.RLock()
    defer l.mu.RUnlock()
    return l.cert, nil
}

func KlienInternal(l *certLoader, ca *x509.CertPool) *http.Client {
    return &http.Client{
        Timeout: 10 * time.Second,
        Transport: &http.Transport{TLSClientConfig: &tls.Config{
            RootCAs:              ca,
            MinVersion:           tls.VersionTLS13,
            GetClientCertificate: l.get,     // dipanggil setiap handshake
        }},
    }
}
// reload() dipanggil berkala atau saat file berubah (mis. sertifikat baru dari cert-manager)
```

Yang dicari: `RootCAs` CA internal (bukan `InsecureSkipVerify`), `GetClientCertificate` untuk rotasi tanpa restart, dan sinkronisasi yang benar. Koneksi yang sudah terbuka tetap memakai sertifikat lama sampai ditutup. Sebutkan juga bahwa service mesh bisa mengambil alih semua ini.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kebiasaan operasional.** Kamu tahu secret datang dari mana, bagaimana dirotasi, dan apa yang terjadi kalau bocor.
- **Percaya pada default yang baik.** "Default TLS Go sudah aman, saya hanya set `MinVersion` eksplisit" terdengar lebih senior daripada daftar cipher suite yang panjang.
- **Pertahanan berlapis yang realistis:** TLS di edge, mTLS atau mesh di dalam, security headers di aplikasi, govulncheck di pipeline.

**Red flag yang harus dihindari:**

- "Secret-nya kami simpan di `config.yaml` di repo, tapi repo-nya private."
- `InsecureSkipVerify: true` "karena sertifikatnya self-signed".
- Default secret di kode ("kalau env kosong pakai `dev-secret`").
- Tidak tahu bahwa riwayat Git menyimpan secret yang sudah dihapus.
- Tidak punya jawaban untuk "bagaimana merotasi key ini?"

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari siklus hidup: buat, simpan, distribusikan, pakai, rotasi, cabut.
2. Untuk setiap tahap, sebutkan satu kontrol konkret (secret manager, tipe `Secret`, key ring, scanner).
3. Hubungkan ke insiden nyata: "kalau key ini bocor, berapa lama sampai kita bisa mencabutnya tanpa downtime?"
4. Tutup dengan otomasi: validasi config di startup, govulncheck dan secret scanner di CI.

**Pertanyaan balik yang bagus:** "Bagaimana proses rotasi credential database dan signing key di tim kalian, dan kapan terakhir kali dilakukan?" Jawaban mereka banyak bercerita tentang kematangan operasional tim.
