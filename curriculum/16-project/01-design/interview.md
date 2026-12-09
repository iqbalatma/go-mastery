# Interview: Desain & Struktur Proyek

Di interview backend, soal "desain URL shortener" adalah klasik, baik sebagai system design maupun sebagai take-home. Yang membedakan kandidat biasanya bukan diagram besarnya, melainkan detail: bagaimana kode dibuat, apa yang terjadi saat tabrakan, status code apa yang dipilih dan kenapa, serta bagaimana proyek Go-nya disusun. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Bagaimana kamu membuat kode pendek untuk URL shortener? Bandingkan beberapa pendekatan.

<details><summary>Lihat jawaban</summary>

Tiga pendekatan umum:

1. **Counter + base62**: ID auto-increment dikonversi ke base62. Pendek dan tanpa tabrakan, tapi mudah ditebak (orang bisa menyusuri semua link) dan membocorkan volume bisnis. Di sistem terdistribusi juga butuh generator ID terkoordinasi.
2. **Hash URL** (mis. 7 karakter pertama dari SHA-256 dalam base62): URL yang sama menghasilkan kode yang sama, tapi tabrakan antar URL berbeda tetap mungkin karena hash dipotong, dan dua pengguna tidak bisa punya link berbeda untuk URL yang sama.
3. **Acak dari CSPRNG** (`crypto/rand`): tidak bisa ditebak, tanpa koordinasi. Tabrakan ditangani dengan constraint `UNIQUE` dan retry.

Saya memilih nomor 3 untuk layanan dengan akun, dengan rejection sampling agar tidak ada bias modulo. Poin plus: hitung ruangnya (62⁷ ≈ 3,5 triliun) dan sebutkan bahwa tabrakan *pasti* terjadi di skala besar karena paradoks ulang tahun, sehingga retry wajib ada.

</details>

### Apa itu bias modulo dan bagaimana menghindarinya?

<details><summary>Lihat jawaban</summary>

Memetakan angka acak seragam dari rentang N ke rentang M dengan `x % M` hanya seragam jika N habis dibagi M. Untuk byte (N = 256) dan base62 (M = 62), 256 = 4×62 + 8, sehingga 8 karakter pertama muncul 5/256 dan sisanya 4/256, sekitar 25% lebih sering.

Solusinya **rejection sampling**: buang nilai di atas kelipatan terbesar M (≥ 248), lalu baru pakai `% 62`. Cara lain adalah membaca bilangan yang jauh lebih besar dari M sehingga biasnya bisa diabaikan, atau memakai fungsi pustaka yang sudah menanganinya (`math/rand/v2` punya `IntN` yang tanpa bias, tapi itu bukan CSPRNG kecuali dipasangkan dengan source yang aman, mis. `rand.New(rand.NewChaCha8(seed))` dengan seed dari `crypto/rand`).

</details>

### Kenapa redirect URL shortener biasanya 302, bukan 301?

<details><summary>Lihat jawaban</summary>

301 (Moved Permanently) boleh di-cache browser tanpa batas waktu. Setelah klik pertama, browser langsung menuju tujuan tanpa menghubungi server lagi. Akibatnya penghitung klik tidak bertambah, dan jika link dihapus atau tujuannya diubah, pengguna yang pernah mengklik tetap diarahkan ke tujuan lama.

302 (Found) tidak di-cache secara default, jadi setiap klik melewati server. Trade-off-nya beban server lebih besar. Beberapa layanan memakai 301 dengan sengaja demi kecepatan dan SEO, dan menerima bahwa analitiknya tidak lengkap. 307/308 adalah versi yang mempertahankan method dan body, relevan untuk POST, bukan untuk link yang dibuka lewat GET.

</details>

### Link milik orang lain diminta lewat `GET /api/links/{code}`. 403 atau 404?

<details><summary>Lihat jawaban</summary>

404. Dengan 403, penyerang bisa membedakan "kode ini ada tapi milik orang lain" dari "kode ini tidak ada", sehingga bisa mengenumerasi kode yang terpakai. Dengan 404, keduanya tidak bisa dibedakan. GitHub melakukan hal yang sama untuk repo privat.

403 tetap tepat untuk kasus di mana keberadaan resource bukan rahasia, misalnya pengguna biasa yang mencoba mengakses endpoint admin yang memang diketahui publik.

</details>

### Bagaimana kamu menyusun folder proyek Go untuk layanan seperti ini?

<details><summary>Lihat jawaban</summary>

Mulai sederhana: satu package dengan beberapa file sampai ada alasan untuk memecahnya. Saat tumbuh, pakai `cmd/<nama>/main.go` untuk program yang bisa di-build (hanya wiring), dan `internal/` untuk semua kode aplikasi, dikelompokkan **per domain** (`internal/link`, `internal/auth`) plus satu package untuk transport (`internal/httpapi`).

Saya menghindari struktur per lapisan teknis (`models/`, `controllers/`, `services/`, `repositories/`) karena satu fitur tersebar di banyak package dan semuanya harus diekspor. Saya juga tidak memakai `pkg/` untuk aplikasi karena tidak memberi apa-apa. `internal/` justru memberi jaminan compiler bahwa kode tidak di-import dari luar modul.

</details>

### Apa kritikmu terhadap clean architecture di proyek Go?

<details><summary>Lihat jawaban</summary>

Idenya (domain tidak bergantung pada detail) bagus. Masalahnya penerapan ritual: interface untuk setiap repository dan use case padahal hanya ada satu implementasi, interface didefinisikan di sisi produsen (bertentangan dengan idiom Go "accept interfaces, return structs" dan "interface di sisi konsumen"), tiga struct identik (DTO, entity, model DB) dengan mapper bolak-balik, dan use case yang hanya meneruskan panggilan.

Biayanya: lebih banyak kode, navigasi sulit, perubahan satu fitur menyentuh banyak file. Saya menambahkan lapisan atau interface ketika bisa menyebutkan perubahan konkret yang menjadi lebih murah, misalnya butuh test double atau benar-benar ada implementasi kedua. Jawaban yang matang mengakui bahwa di sistem besar dengan banyak tim, batas yang tegas memang bernilai.

</details>

### Di mana validasi input seharusnya ditaruh?

<details><summary>Lihat jawaban</summary>

Berlapis sesuai jenisnya:

- **Transport** (handler): JSON bisa di-decode, ukuran body, tipe query parameter.
- **Aturan bisnis** (domain/service): scheme URL, alias tidak tercadang, ada pemilik. Ditaruh di domain supaya berlaku di semua pintu masuk (HTTP, CLI, gRPC).
- **Keadaan** (database): keunikan lewat constraint `UNIQUE`, karena pengecekan "SELECT lalu INSERT" punya race condition.

Validasi di frontend hanya untuk UX, tidak pernah untuk keamanan.

</details>

### Kenapa `url.Parse` tidak cukup untuk memvalidasi URL dari pengguna?

<details><summary>Lihat jawaban</summary>

`url.Parse` sangat permisif: `example.com` diterima sebagai path relatif, `javascript:alert(1)` diterima dengan scheme `javascript`, dan `https://bank.example@evil.example` diterima dengan host `evil.example` (bagian sebelum `@` adalah userinfo, trik phishing klasik). Error hanya muncul untuk sintaks yang benar-benar rusak.

Setelah parse, periksa: scheme ada di allowlist (`http`, `https`), host tidak kosong, tidak ada userinfo, panjang dibatasi. Normalkan host ke huruf kecil. Jangan melakukan request ke URL itu saat validasi, karena membuka celah SSRF.

</details>

### Bagaimana kamu menangani konfigurasi aplikasi Go di production?

<details><summary>Lihat jawaban</summary>

Environment variable (12-factor), dibaca dan divalidasi **sekali saat start** menjadi struct `Config` yang bertipe kuat (int, `time.Duration`, bukan string). Fail-fast dengan semua error dikumpulkan (`errors.Join`) supaya deploy yang salah langsung gagal dengan daftar masalah lengkap. Secret tidak pernah dicetak, baik di error maupun di log. Default dipilih yang aman, misalnya port admin hanya di `127.0.0.1`.

Loader menerima env sebagai parameter (`map[string]string` atau `func(string) string`) supaya bisa dites tanpa `t.Setenv`. Untuk beberapa variabel, stdlib sudah cukup. Library konfigurasi baru berguna jika sumbernya banyak.

</details>

### Kenapa memilih dependency injection manual daripada framework DI?

<details><summary>Lihat jawaban</summary>

Di Go, DI cukup berarti "konstruktor menerima dependency-nya" dan semuanya dirakit di `main`. Keuntungannya: kesalahan wiring adalah error compile, alurnya bisa dibaca dari atas ke bawah, dan tidak ada magic. Framework berbasis reflection (seperti fx) memindahkan error ke runtime. Wire memakai codegen, jadi tetap aman saat compile, tapi menambah langkah build dan konsep baru.

Framework baru sepadan ketika grafik dependency sangat besar. Untuk kebanyakan layanan, wiring manual hanya puluhan baris dan justru menjadi dokumentasi arsitektur terbaik.

</details>

---

## Tebak Output

### Soal 1

```go
u, _ := url.Parse("https://bank.example:443@evil.example:8080/login")
fmt.Println(u.Host, u.Hostname(), u.Port(), u.User.Username())
```

<details><summary>Lihat jawaban</summary>

```
evil.example:8080 evil.example 8080 bank.example
```

Semua sebelum `@` adalah userinfo (`bank.example:443` dibaca sebagai username `bank.example` dan password `443`). Host sebenarnya `evil.example:8080`. Pengguna yang melihat URL ini sekilas mengira ia menuju bank. Inilah kenapa validasi menolak URL dengan userinfo.

</details>

### Soal 2

```go
e1 := errors.New("a")
fmt.Println(errors.Join(nil, nil) == nil, errors.Join(e1, nil))
j := errors.Join(e1, errors.New("b"))
fmt.Printf("%q %v\n", j.Error(), errors.Is(j, e1))
```

<details><summary>Lihat jawaban</summary>

```
true a
"a\nb" true
```

`errors.Join` membuang argumen `nil` dan mengembalikan `nil` jika semuanya `nil`, sehingga aman dipakai sebagai `return cfg, errors.Join(errs...)`. Pesannya dipisah newline. `errors.Is` memeriksa setiap error di dalamnya.

</details>

### Soal 3

```go
type ValidationError struct{ Fields map[string]string }
func (e *ValidationError) Error() string { return "validasi gagal" }

func validate(ok bool) error {
    var ve *ValidationError
    if !ok {
        ve = &ValidationError{}
    }
    return ve
}

err := validate(true)
fmt.Println(err == nil, err != nil)
```

<details><summary>Lihat jawaban</summary>

```
false true
```

Jebakan nil interface (Modul 2 › Interface dari Dalam). `ve` adalah pointer nil bertipe `*ValidationError`. Saat dikembalikan sebagai `error`, interface-nya berisi tipe `*ValidationError` dengan nilai nil, dan interface seperti itu **tidak** sama dengan `nil`. Handler akan mengira validasi gagal padahal input valid. Perbaikannya: `if len(fields) > 0 { return &ValidationError{...} }; return nil`, yaitu kembalikan `nil` secara literal.

</details>

### Soal 4

```go
type ErrorBody struct {
    Code   string            `json:"code"`
    Fields map[string]string `json:"fields,omitempty"`
}
a, _ := json.Marshal(ErrorBody{Code: "x", Fields: map[string]string{}})
b, _ := json.Marshal(ErrorBody{Code: "x"})
fmt.Println(string(a), string(b))
```

<details><summary>Lihat jawaban</summary>

```
{"code":"x"} {"code":"x"}
```

`omitempty` menghilangkan map yang **kosong** (len 0), bukan hanya yang nil. Untuk bentuk error API ini justru diinginkan: `fields` hanya muncul jika ada isinya. Berbeda dengan slice di respons sukses, di mana kamu biasanya ingin `[]` dan bukan field yang hilang (Modul 7 › JSON).

</details>

### Soal 5

```go
func main() {
    defer fmt.Println("defer jalan")
    if len(os.Args) > 1 {
        os.Exit(3)
    }
}
// dijalankan dengan satu argumen
```

<details><summary>Lihat jawaban</summary>

Tidak ada yang tercetak, dan exit code proses 3.

`os.Exit` menghentikan program saat itu juga tanpa menjalankan `defer`. Jika `defer` itu menutup database atau mem-flush log, pekerjaannya hilang. Ini salah satu alasan pola `func main() { os.Exit(Run(...)) }`: semua `defer` ada di dalam `Run` dan sudah selesai sebelum `os.Exit` dipanggil. Hal yang sama berlaku untuk `log.Fatal`, yang memanggil `os.Exit(1)`.

</details>

---

## Live Coding

### Tulis fungsi yang menghasilkan kode base62 acak sepanjang n tanpa bias.

<details><summary>Lihat jawaban</summary>

```go
const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func Code(r io.Reader, n int) (string, error) {
    if n <= 0 {
        return "", errors.New("n harus > 0")
    }
    const limit = 256 - 256%len(alphabet) // 248
    out := make([]byte, 0, n)
    buf := make([]byte, n) // baca per batch untuk mengurangi syscall
    for len(out) < n {
        if _, err := io.ReadFull(r, buf); err != nil {
            return "", fmt.Errorf("baca acak: %w", err)
        }
        for _, b := range buf {
            if int(b) < limit && len(out) < n {
                out = append(out, alphabet[int(b)%len(alphabet)])
            }
        }
    }
    return string(out), nil
}
// pemakaian: Code(rand.Reader, 7)
```

Poin diskusi yang biasanya ditanyakan lanjutan:

- Kenapa `crypto/rand` dan bukan `math/rand`? Supaya kode tidak bisa ditebak.
- Kenapa menerima `io.Reader`? Supaya bisa dites secara deterministik.
- Bagaimana dengan tabrakan? Constraint `UNIQUE` + retry beberapa kali di service, lalu menyerah dengan error 500 jika tetap gagal (tanda ruang kode mulai penuh, saatnya menambah panjang).

</details>

### Tulis loader konfigurasi yang melaporkan semua error sekaligus dan bisa dites tanpa `os.Setenv`.

<details><summary>Lihat jawaban</summary>

```go
type Config struct {
    Addr    string
    Secret  string
    Timeout time.Duration
}

func Load(getenv func(string) string) (Config, error) {
    var errs []error
    cfg := Config{Addr: getenv("APP_ADDR")}
    if cfg.Addr == "" {
        cfg.Addr = ":8080"
    }

    cfg.Secret = getenv("APP_SECRET")
    if len(cfg.Secret) < 32 {
        errs = append(errs, fmt.Errorf("APP_SECRET: minimal 32 byte (sekarang %d)", len(cfg.Secret)))
    }

    t := cmp.Or(getenv("APP_TIMEOUT"), "10s")
    d, err := time.ParseDuration(t)
    if err != nil || d <= 0 {
        errs = append(errs, fmt.Errorf("APP_TIMEOUT: durasi > 0, dapat %q", t))
    }
    cfg.Timeout = d

    if err := errors.Join(errs...); err != nil {
        return Config{}, err
    }
    return cfg, nil
}

// main:  cfg, err := Load(os.Getenv)
// test:  cfg, err := Load(func(k string) string { return map[string]string{...}[k] })
```

Yang dinilai: tipe kuat (bukan string di mana-mana), semua error dikumpulkan, secret tidak dicetak, dan dependency ke environment bisa diganti. `cmp.Or` (Go 1.22+) mengembalikan argumen pertama yang bukan zero value, praktis untuk default.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mulai dari kebutuhan, bukan teknologi.** Tanyakan dulu: berapa link per hari, rasio baca:tulis, apakah link bisa diubah/dihapus, perlukah analitik. Jawaban "302 vs 301" dan "acak vs counter" bergantung pada itu.
- **Trade-off yang eksplisit.** "Saya memilih X karena A, dengan biaya B. Kalau kebutuhannya C, saya akan memilih Y." Ini terdengar jauh lebih senior daripada satu jawaban "benar".
- **Detail yang menunjukkan pengalaman production:** tabrakan kode ditangani constraint + retry, 404 untuk resource milik orang lain, error internal tidak dibocorkan, config fail-fast, secret tidak dicetak.

**Red flag yang harus dihindari:**

- Memakai `math/rand` untuk sesuatu yang tidak boleh ditebak.
- "Cek dulu apakah kodenya sudah ada, baru insert" tanpa menyebut race condition.
- Mengusulkan sepuluh lapisan dan interface untuk aplikasi CRUD kecil, atau sebaliknya: semua kode di satu handler raksasa dengan global `db`.
- Mengirim `err.Error()` mentah ke klien.
- Tidak bisa menjelaskan kenapa sebuah status code dipilih.

**Cara menjelaskan dengan meyakinkan:**

1. Tulis tabel endpoint di papan, lengkap dengan status error-nya. Ini menunjukkan kamu memikirkan jalur gagal, bukan hanya jalur bahagia.
2. Gambar tiga lapisan (handler → service → store) dan katakan apa tanggung jawab masing-masing dalam satu kalimat.
3. Untuk setiap keputusan (kode acak, 302, 404 untuk milik orang lain), sebutkan satu alasan dan satu konsekuensi.
4. Tutup dengan hal yang sengaja *tidak* kamu bangun dan kapan kamu akan menambahkannya.

**Pertanyaan balik yang bagus:** "Bagaimana tim di sini memutuskan kapan sebuah package dipecah atau sebuah interface ditambahkan?" Ini menunjukkan kamu peduli pada keterpeliharaan jangka panjang, bukan hanya membuat fitur jalan.
