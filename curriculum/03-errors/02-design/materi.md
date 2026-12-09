# Sentinel vs Custom Type vs Opaque Error

Topik sebelumnya membahas *mekanisme*: `%w`, `errors.Is`, `errors.As`. Topik ini membahas *desain*: error seperti apa yang sebaiknya kamu buat, di package mana ia tinggal, dan bagaimana ia bergerak dari repository ke service ke handler sampai menjadi status HTTP yang tepat. Kesalahan desain error jarang membuat crash. Akibatnya lebih halus: endpoint yang mengembalikan 500 untuk "data tidak ditemukan", log yang mencatat satu kegagalan lima kali, atau pesan `pq: duplicate key value violates unique constraint "users_email_key"` yang bocor ke pengguna.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Mengenali tiga gaya error: sentinel, custom type, dan opaque (berbasis perilaku).
- **(Dasar)** Memakai sentinel dari stdlib seperti `io.EOF` dan `sql.ErrNoRows` dengan benar.
- **(Dasar)** Mengubah error menjadi status HTTP di satu tempat, di lapisan handler.
- **(Dasar)** Menjelaskan kenapa error sebaiknya di-log satu kali saja.
- Memilih gaya error berdasarkan siapa yang perlu memeriksanya dan seberapa kuat coupling yang bisa diterima.
- Merancang error validasi multi-field yang bisa dirender menjadi JSON.
- Menerjemahkan error di batas lapisan supaya detail implementasi (driver database) tidak bocor ke atas.
- Memeriksa error berdasarkan perilaku (`Timeout()`), bukan tipe konkret.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: tiga cara memberi tahu "ada masalah"

Bayangkan kamu bekerja di gudang dan perlu melapor ke atasan.

1. **Rambu standar.** Ada beberapa rambu yang semua orang kenal: "STOK HABIS", "BARANG TIDAK ADA". Atasan cukup melihat rambunya. Ini **sentinel error**: satu nilai tetap yang dikenali identitasnya.
2. **Formulir isian.** Kadang atasan butuh detail: barang apa, rak mana, berapa yang kurang. Kamu mengisi formulir dengan kolom-kolom. Ini **custom error type**: struct yang membawa data.
3. **Lampu indikator.** Atasan tidak peduli apa persisnya masalahmu, ia hanya perlu tahu "boleh dicoba lagi nanti atau tidak?". Kamu cukup menyalakan lampu kuning. Ini **opaque error dengan perilaku**: pemanggil hanya menanyakan sifatnya, misalnya `Timeout()`.

Ketiganya sah. Yang penting adalah memilih sesuai kebutuhan pemanggil.

### Sentinel: nilai tetap yang dikenali identitasnya

Sentinel adalah variabel error di level package, biasanya bernama `ErrXxx`:

```go
var ErrNotFound = errors.New("not found")
```

Contoh paling terkenal adalah `io.EOF`. Ia **bukan kegagalan**, melainkan tanda "data sudah habis":

```go
r := strings.NewReader("halo")
buf := make([]byte, 3)
for {
    n, err := r.Read(buf)
    fmt.Printf("n=%d data=%q err=%v\n", n, buf[:n], err)
    if err == io.EOF {
        break
    }
}
```

Output:

```
n=3 data="hal" err=<nil>
n=1 data="o" err=<nil>
n=0 data="" err=EOF
```

Contoh lain yang pasti kamu temui di aplikasi web adalah `sql.ErrNoRows`, yang dikembalikan `QueryRow(...).Scan(...)` jika query tidak menghasilkan baris (dijalankan dengan driver SQLite):

```go
var nama string
err := db.QueryRow("SELECT 'budi' WHERE 1 = 0").Scan(&nama)
fmt.Println(err, errors.Is(err, sql.ErrNoRows))
```

Output:

```
sql: no rows in result set true
```

Penting: dua `errors.New` dengan pesan yang sama adalah **dua error berbeda**. `errors.New("not found") == errors.New("not found")` bernilai `false`. Sentinel dikenali dari **identitas variabelnya**, bukan pesannya. Itu sebabnya sentinel harus dideklarasikan sekali sebagai `var` lalu dipakai ulang.

### Custom type: error yang membawa data

Saat pemanggil butuh detail, buat struct yang mengimplementasikan `error`:

```go
type ValidationError struct {
    Fields map[string]string // field → pesan
}

func (e *ValidationError) Error() string {
    return fmt.Sprintf("validasi gagal: %d field", len(e.Fields))
}
```

Pemanggil mengambil datanya dengan `errors.As`:

```go
var ve *ValidationError
if errors.As(err, &ve) {
    fmt.Println(ve.Fields["email"])
}
```

### Opaque: tanyakan perilakunya, bukan tipenya

Ketika client HTTP timeout, error yang kamu terima berbentuk `*url.Error` yang membungkus beberapa lapis lain. Kamu tidak perlu tahu semua tipe itu. Cukup tanyakan: "apakah ini timeout?"

```go
c := &http.Client{Timeout: 50 * time.Millisecond}
_, err := c.Get(srv.URL) // server sengaja lambat 200ms

fmt.Println(err)
var t interface{ Timeout() bool }
fmt.Println(errors.As(err, &t) && t.Timeout())
```

Output (port akan berbeda):

```
Get "http://127.0.0.1:57178": context deadline exceeded (Client.Timeout exceeded while awaiting headers)
true
```

Target `errors.As` di sini adalah **interface**, bukan struct. Siapa pun yang punya method `Timeout() bool` cocok. Ini disebut memeriksa **perilaku**.

### Dari error ke status HTTP: di handler, satu tempat

Repository dan service tidak boleh tahu soal HTTP. Mereka mengembalikan error domain. Handler yang menerjemahkan:

```go
func statusOf(err error) int {
    var ve *ValidationError
    switch {
    case errors.As(err, &ve):
        return http.StatusBadRequest
    case errors.Is(err, ErrNotFound):
        return http.StatusNotFound
    case errors.Is(err, context.DeadlineExceeded):
        return http.StatusGatewayTimeout
    default:
        return http.StatusInternalServerError
    }
}
```

Error yang tidak dikenal selalu jatuh ke 500. Pesan detailnya **tidak** dikirim ke klien, cukup "Internal Server Error". Detailnya ditulis ke log.

### Log satu kali saja

Pola yang sering terlihat di codebase baru:

```go
func repoFind(id int) error {
    err := errors.New("pq: connection reset by peer")
    logger.Error("query user gagal", "err", err)        // log #1
    return fmt.Errorf("find user %d: %w", id, err)
}
func serviceProfil(id int) error {
    if err := repoFind(id); err != nil {
        logger.Error("ambil profil gagal", "err", err)  // log #2
        return fmt.Errorf("profil: %w", err)
    }
    return nil
}
// handler: logger.Error("handler gagal", "err", err)   // log #3
```

Output:

```
level=ERROR msg="query user gagal" err="pq: connection reset by peer"
level=ERROR msg="ambil profil gagal" err="find user 7: pq: connection reset by peer"
level=ERROR msg="handler gagal" err="profil: find user 7: pq: connection reset by peer"
```

Satu kegagalan, tiga baris log. Di dashboard, ini terlihat seperti tiga insiden. Aturannya: **tangani error ATAU kembalikan, jangan keduanya.** "Log" termasuk menangani. Biarkan lapisan bawah cukup membungkus dengan konteks, lalu lapisan paling atas (handler/middleware) yang mencatatnya sekali. Baris ketiga sudah berisi seluruh jejaknya.

### Istilah yang perlu dikenal

Istilah-istilah ini muncul di bagian Pendalaman. Cukup pahami artinya dulu.

| Istilah | Arti singkat |
|---|---|
| **Sentinel error** | Variabel error tetap (`io.EOF`, `sql.ErrNoRows`) yang dikenali dari identitasnya. |
| **Custom error type** | Tipe (biasanya struct) yang mengimplementasikan `error` dan membawa data tambahan. |
| **Opaque error** | Error yang isinya sengaja tidak diekspos. Pemanggil hanya tahu "ada error", atau menanyakan perilakunya. |
| **Behavior interface** | Interface kecil seperti `interface{ Timeout() bool }` untuk menanyakan sifat error. |
| **Error domain** | Error yang bermakna bagi bisnis (`ErrUserNotFound`, `ErrSaldoKurang`), bukan bagi teknologi (`sql.ErrNoRows`). |
| **Layer / lapisan** | Pembagian kode: handler (HTTP), service (logika bisnis), repository (akses data). |
| **Batas lapisan** | Titik ketika error berpindah dari satu lapisan ke lapisan di atasnya, tempat yang tepat untuk menerjemahkan error. |
| **Coupling** | Seberapa besar satu package bergantung pada detail package lain. Makin besar, makin sulit diubah. |
| **4xx / 5xx** | 4xx: kesalahan dari sisi klien (input salah, tidak ditemukan). 5xx: kesalahan dari sisi server. |
| **Structured logging** | Log berbentuk key=value (misalnya `log/slog`) yang mudah dicari dan difilter. |
| **Retry** | Mencoba ulang operasi yang gagal karena masalah sementara (timeout, koneksi putus). |

### Cek pemahaman

**1.** Kenapa `if err.Error() == "not found"` adalah cara buruk mengecek error?

<details><summary>Jawaban</summary>

Pesan bisa berubah (diperbaiki ejaannya, diterjemahkan, ditambah konteks lewat wrapping), dan dua error berbeda bisa punya pesan yang sama. Cek identitas dengan `errors.Is(err, ErrNotFound)` atau tipe dengan `errors.As`.

</details>

**2.** `io.EOF` dikembalikan saat data habis. Apakah handler perlu me-log-nya sebagai error?

<details><summary>Jawaban</summary>

Tidak. `io.EOF` adalah sinyal normal akhir aliran data, bukan kegagalan. Kode yang membaca sampai habis biasanya memperlakukan `io.EOF` sebagai sukses dan hanya meneruskan error lain.

</details>

**3.** Kamu butuh tahu field mana saja yang gagal validasi. Sentinel, custom type, atau opaque?

<details><summary>Jawaban</summary>

Custom type, karena pemanggil butuh **data** (daftar field dan pesannya). Sentinel hanya bisa bilang "validasi gagal" tanpa detail.

</details>

**4.** Di lapisan mana error diubah menjadi status HTTP, dan kenapa bukan di repository?

<details><summary>Jawaban</summary>

Di handler (atau helper yang dipanggil handler). Repository dan service juga dipakai dari tempat lain: CLI, worker antrean, gRPC. Kalau repository tahu soal HTTP, ia terikat ke satu jenis transport.

</details>

**5.** Repository me-log error lalu mengembalikannya, service juga, handler juga. Apa masalahnya?

<details><summary>Jawaban</summary>

Satu kegagalan tercatat tiga kali, sehingga log berisik, metrik error menggelembung, dan insiden sulit dihitung. Lapisan bawah cukup membungkus dengan konteks. Log satu kali di lapisan paling atas.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Tiga strategi, satu pertanyaan: siapa yang perlu tahu apa?

| | Sentinel | Custom type | Opaque + perilaku |
|---|---|---|---|
| Bentuk | `var ErrX = errors.New(...)` | `type XError struct{...}` | error apa pun + method `Timeout()`, dsb. |
| Cara cek | `errors.Is` | `errors.As` / `errors.AsType` | `errors.As` ke interface |
| Membawa data | tidak | ya | tidak (atau tersembunyi) |
| Coupling ke package asal | sedang: pemanggil mengimpor variabel | tinggi: pemanggil mengimpor tipe dan fieldnya | rendah: cukup interface kecil, bisa didefinisikan ulang di pemanggil |
| Cocok untuk | kondisi diskrit yang sering dicek (not found, EOF, conflict) | detail yang dipakai pemanggil (field validasi, kode, path) | keputusan generik (retry? timeout?) lintas banyak package |

Urutan preferensi yang sering dikutip (Dave Cheney, "Don't just check errors, handle them gracefully"):

1. **Opaque** sebisa mungkin: pemanggil cukup tahu "gagal", lalu meneruskan.
2. Jika pemanggil perlu bercabang, tanyakan **perilaku**.
3. Jika perlu identitas yang stabil, **sentinel**.
4. Jika perlu data, **custom type**.

Dalam praktik aplikasi web, semuanya dipakai: sentinel untuk error domain, custom type untuk validasi, perilaku untuk keputusan retry. Yang penting: setiap sentinel atau tipe yang diekspor adalah **API publik** yang harus dipertahankan.

---

## 2. Sentinel secara mendalam

### Kontrak `io.EOF`: jangan dibungkus

Dokumentasi `io.Reader` mewajibkan `Read` mengembalikan `io.EOF` **apa adanya**, bukan dibungkus, karena banyak kode lama (dan stdlib sendiri) mengeceknya dengan `err == io.EOF`. Jika kamu menulis `io.Reader` sendiri, jangan pernah `fmt.Errorf("baca: %w", io.EOF)`. Untuk fungsi lain, pemanggil sebaiknya tetap memakai `errors.Is`.

### Sentinel adalah variabel, dan variabel bisa ditimpa

```go
io.EOF = nil // compile, dan merusak seluruh program
```

Tidak ada yang melakukannya dengan sengaja, tapi ini menunjukkan sentinel `var` bukan konstanta. Beberapa codebase memakai pola **const error**:

```go
type constErr string
func (e constErr) Error() string { return string(e) }

const ErrX = constErr("x")

fmt.Println(errors.Is(fmt.Errorf("w: %w", ErrX), constErr("x"))) // true
```

Perhatikan konsekuensinya: karena `constErr` adalah string yang comparable, **dua nilai dengan teks sama dianggap sama**. Package lain yang kebetulan membuat `constErr("x")` akan cocok. Kalau tipenya tidak diekspor, risikonya kecil. Stdlib tetap memakai `var` + `errors.New`, dan itu pilihan yang aman.

### Sentinel domain di aplikasi web

```go
// package domain (atau package yang memiliki konsep tersebut)
var (
    ErrNotFound     = errors.New("not found")
    ErrConflict     = errors.New("conflict")
    ErrUnauthorized = errors.New("unauthorized")
    ErrForbidden    = errors.New("forbidden")
)
```

Kenapa di package domain, bukan di package repository Postgres? Karena handler akan mengimpornya. Handler yang mengimpor package `postgres` hanya untuk `postgres.ErrNotFound` sudah terikat ke database.

Variasi yang lebih kaya: sentinel per entitas (`ErrUserNotFound`, `ErrOrderNotFound`) yang setara dengan `ErrNotFound` lewat method `Is`, atau custom type `*NotFoundError{Resource, ID}` (Soal 2 di topik sebelumnya). Handler cukup memeriksa `ErrNotFound` yang umum, sementara log tetap mendapat detail.

---

## 3. Custom type: membawa data, menanggung coupling

### Validasi multi-field

Form registrasi bisa gagal di beberapa field sekaligus. Ada dua desain populer:

**A. Satu tipe pengumpul:**

```go
type FieldViolation struct {
    Field string `json:"field"`
    Pesan string `json:"pesan"`
}

type ValidationError struct {
    Fields []FieldViolation
}

func (e *ValidationError) Add(field, pesan string) {
    e.Fields = append(e.Fields, FieldViolation{field, pesan})
}

func (e *ValidationError) Err() error {
    if len(e.Fields) == 0 {
        return nil // literal nil, bukan e
    }
    return e
}
```

Pemakaian:

```go
func (in RegisterInput) Validate() error {
    var v ValidationError
    if in.Nama == "" { v.Add("nama", "wajib diisi") }
    if !strings.Contains(in.Email, "@") { v.Add("email", "format tidak valid") }
    return v.Err()
}
```

**B. `errors.Join` dari banyak `*FieldError`** (topik sebelumnya). Lebih sederhana dibuat, tapi handler harus menelusuri pohon untuk mengumpulkan semua field.

Desain A lebih mudah dirender ke JSON dan tipenya jelas di dokumentasi. Perhatikan method `Err()`: ia mencegah **typed nil**. Jika `Validate` langsung `return &v` saat kosong, hasilnya tidak pernah `nil`.

### Bolehkah error domain membawa status HTTP?

Godaannya:

```go
type AppError struct {
    Code    int    // 404, 409, ...
    Message string
    Err     error
}
```

Ini praktis untuk aplikasi kecil, tapi membuat logika bisnis tahu tentang HTTP. Ketika service yang sama dipakai oleh gRPC (kode `NotFound`, `AlreadyExists`) atau worker antrean (retry vs dead letter), angka 404 tidak berarti apa-apa. Alternatif yang lebih tahan lama: error domain membawa **kategori** (`Kind`), lalu setiap transport punya tabel terjemahannya sendiri:

```go
type Kind int
const (
    KindInternal Kind = iota
    KindNotFound
    KindConflict
    KindInvalid
)

// di package httpapi
var httpStatus = map[Kind]int{
    KindNotFound: 404, KindConflict: 409, KindInvalid: 400,
}
```

Untuk codebase menengah, sentinel domain + `errors.Is` di handler (seperti contoh Dasar) sudah cukup dan paling mudah dibaca.

### Aturan tipe yang diekspor

- Field yang diekspor adalah kontrak. Menghapus atau mengganti tipenya adalah breaking change.
- Pointer receiver untuk struct (`*ValidationError`), dan konsisten di dokumentasi: "periksa dengan `errors.As(err, new(*ValidationError))`".
- Jangan simpan `*http.Request`, koneksi DB, atau objek besar lain di error. Error bisa hidup lama (dikirim ke channel, disimpan di cache retry).

---

## 4. Opaque error dan behavior interface

### Kenapa memeriksa perilaku?

Bayangkan logika retry yang harus mengenali timeout dari `net/http`, driver Postgres, client Redis, dan SDK cloud. Jika kamu memeriksa tipe konkret, package retry harus mengimpor keempatnya. Dengan perilaku, cukup:

```go
type timeout interface{ Timeout() bool }
```

Interface ini bahkan tidak perlu diimpor dari mana pun: Go memakai structural typing, jadi siapa pun yang punya method `Timeout() bool` otomatis cocok. `net.Error`, `*url.Error`, `*net.OpError`, dan `context.DeadlineExceeded` semuanya punya method ini:

```go
var to interface{ Timeout() bool }
fmt.Println(errors.As(fmt.Errorf("x: %w", context.DeadlineExceeded), &to), to.Timeout()) // true true
fmt.Println(errors.As(context.Canceled, &to))                                            // false
```

### `Temporary()` sudah deprecated

`net.Error` dulu punya `Temporary() bool`. Sejak Go 1.18 method itu ditandai deprecated karena maknanya tidak jelas ("sementara" menurut siapa?) dan sebagian besar error yang dilaporkan "temporary" sebenarnya timeout. Kamu masih akan menemuinya di kode lama dan beberapa library, jadi logika retry yang toleran memeriksa keduanya. Untuk error buatanmu sendiri, lebih baik definisikan perilaku yang eksplisit, misalnya `Retryable() bool`.

### Jebakan: `errors.As` berhenti di simpul pertama

```go
var t interface{ Timeout() bool }
if errors.As(err, &t) && t.Timeout() { ... }
```

`errors.As` mengembalikan simpul **pertama** yang punya method `Timeout()`, walaupun method itu mengembalikan `false`. Jika ada simpul lebih dalam yang `Timeout()`-nya true, ia tidak pernah diperiksa. Dalam pohon yang dibangun dari `errors.Join` (misalnya hasil beberapa goroutine), ini bisa salah. Untuk keputusan "adakah satu saja yang bisa di-retry?", telusuri semua simpul (Soal 3).

### Opaque dari sisi pembuat

Sisi lain dari opaque: **jangan ekspos** tipe internal jika pemanggil tidak perlu. Package boleh punya tipe error tidak diekspor yang mengimplementasikan perilaku publik:

```go
type rateLimited struct{ retryAfter time.Duration }
func (e rateLimited) Error() string               { return "rate limited" }
func (e rateLimited) Retryable() bool             { return true }
func (e rateLimited) RetryAfter() time.Duration   { return e.retryAfter }
```

Kamu bebas mengganti implementasinya tanpa merusak pemanggil, selama perilakunya tetap.

---

## 5. Error di batas lapisan

```
 HTTP request
     │
 ┌───▼──────────────────────────────────────────────┐
 │ handler   parse input → panggil service          │  error → status + body
 │           log SEKALI (5xx), sembunyikan detail    │  (satu fungsi writeError)
 └───┬──────────────────────────────────────────────┘
     │ error domain (ErrNotFound, *ValidationError, ...)
 ┌───▼──────────────────────────────────────────────┐
 │ service   validasi, aturan bisnis                │  tambah konteks bisnis
 │           tidak tahu HTTP, tidak tahu SQL        │  ("checkout order 91: ...")
 └───┬──────────────────────────────────────────────┘
     │ error domain
 ┌───▼──────────────────────────────────────────────┐
 │ repository  SQL, Redis, HTTP ke service lain     │  TERJEMAHKAN:
 │                                                  │  sql.ErrNoRows → ErrNotFound
 │                                                  │  unique violation → ErrConflict
 │                                                  │  lainnya → bungkus opaque (%v)
 └───┬──────────────────────────────────────────────┘
     │ sql.ErrNoRows, *pq.Error, *pgconn.PgError, ...
   database
```

### Repository: penerjemah

```go
func (r *UserRepo) ByID(ctx context.Context, id int) (User, error) {
    var u User
    err := r.db.QueryRowContext(ctx, `SELECT id, nama FROM users WHERE id = ?`, id).Scan(&u.ID, &u.Nama)
    switch {
    case err == nil:
        return u, nil
    case errors.Is(err, sql.ErrNoRows):
        return User{}, fmt.Errorf("user %d: %w", id, ErrNotFound)
    case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
        return User{}, fmt.Errorf("user repo by id %d: %w", id, err)
    default:
        return User{}, fmt.Errorf("user repo by id %d: %v", id, err)
    }
}
```

Tiga keputusan berbeda:

- `sql.ErrNoRows` **diterjemahkan** ke `ErrNotFound`. Handler tidak pernah melihat `database/sql`.
- Error context **dipertahankan** dengan `%w`, karena handler perlu membedakan "klien membatalkan" dan "server lambat".
- Error lain dibungkus dengan `%v`: pesannya utuh untuk log, tapi tidak ada yang bisa bergantung pada tipe driver. Jika suatu saat kamu memang butuh membedakan (misalnya unique violation), terjemahkan juga ke error domain.

### Service: konteks bisnis, bukan terjemahan ulang

Service menambah konteks yang hanya ia tahu dan **meneruskan identitas** error domain dengan `%w`:

```go
func (s *OrderService) Checkout(ctx context.Context, orderID int) error {
    if err := s.stock.Reserve(ctx, orderID); err != nil {
        return fmt.Errorf("checkout order %d: %w", orderID, err)
    }
    ...
}
```

Service juga tempat error domain **lahir**: `ErrSaldoKurang`, `*ValidationError` untuk aturan bisnis, dan seterusnya.

### Handler: satu `writeError`

Semua handler memanggil satu fungsi, sehingga terjemahan konsisten di seluruh API:

```go
func writeError(w http.ResponseWriter, r *http.Request, err error) {
    code := statusOf(err)
    body := map[string]any{"error": http.StatusText(code)}
    var ve *ValidationError
    if errors.As(err, &ve) {
        body["fields"] = ve.Fields
    }
    if code >= 500 {
        logger.Error("request gagal", "method", r.Method, "path", r.URL.Path, "err", err)
    }
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(code)
    json.NewEncoder(w).Encode(body)
}
```

Dijalankan untuk tiga error berbeda (versi `ValidationError` dengan `Fields map[string]string`):

```
404 {"error":"Not Found"}
400 {"error":"Bad Request","fields":{"email":"format tidak valid"}}
level=ERROR msg="request gagal" method=GET path=/users/7 err="profil user 7: find user 7: pq: connection reset by peer"
500 {"error":"Internal Server Error"}
```

Perhatikan:

- 4xx tidak di-log sebagai error. Itu kesalahan klien, bukan insiden. (Boleh dicatat di level `Info`/`Debug` atau di access log.)
- 5xx di-log **sekali**, dengan pesan lengkap dan atribut request.
- Body 5xx tidak berisi detail internal. `pq: connection reset by peer` hanya ada di log.

### Tabel terjemahan yang umum

| Error | Status | Catatan |
|---|---|---|
| `*ValidationError` | 400 (atau 422) | sertakan detail field |
| `ErrUnauthorized` | 401 | belum login / token tidak valid |
| `ErrForbidden` | 403 | sudah login tapi tidak berhak |
| `ErrNotFound` | 404 | |
| `ErrConflict` | 409 | email sudah dipakai, versi optimistic lock bentrok |
| `context.DeadlineExceeded` | 504 | operasi hilir terlalu lama |
| `context.Canceled` | 499 | konvensi nginx "Client Closed Request". Klien sudah pergi, body tidak penting, jangan di-log sebagai error |
| lainnya | 500 | log sekali, body generik |

Urutan pengecekan penting: periksa yang paling spesifik dulu. Jika sebuah error sekaligus membungkus `ErrNotFound` dan `context.Canceled` (misalnya hasil `errors.Join`), pilih aturan yang konsisten dan uji.

---

## 6. Jangan log dan return sekaligus

Contoh di bagian Dasar menunjukkan tiga baris log untuk satu kegagalan. Masalahnya lebih dari estetika:

- **Alert palsu:** alert "error rate > X" menghitung tiga kali lipat.
- **Korelasi sulit:** di sistem dengan ratusan request per detik, tiga baris itu tidak bersebelahan.
- **Biaya:** log adalah salah satu tagihan observability terbesar.

Aturannya: setiap error ditangani **tepat sekali**. Menangani berarti salah satu dari:

1. Mengembalikannya ke atas (dengan atau tanpa konteks).
2. Mencatatnya dan **tidak** mengembalikannya, karena di titik ini ia dianggap selesai (misalnya error kirim email notifikasi yang tidak boleh menggagalkan checkout).
3. Mengubahnya menjadi respons (handler).

Kapan lapisan bawah boleh log? Ketika ia **menelan** error (kasus 2), atau mencatat informasi yang **tidak bisa** dimasukkan ke error, misalnya log `Debug` berisi query lengkap untuk investigasi. Itu pun sebaiknya level debug, bukan error.

### Atribut terstruktur tanpa log berlapis

Kadang lapisan bawah ingin menyumbang atribut (query, tenant ID) ke log akhir. Caranya: taruh di error, bukan di log. Custom type bisa mengimplementasikan `slog.LogValuer`, atau handler mengekstrak field lewat `errors.As` sebelum mencatat. Dengan begitu satu baris log memuat semua konteks dari setiap lapisan.

---

## 7. Pesan untuk manusia, kode untuk mesin

Klien API (frontend, aplikasi mobile) tidak boleh bercabang berdasarkan teks pesan, sama seperti kamu tidak boleh di Go. Jika klien perlu membedakan "email sudah dipakai" dari "username sudah dipakai" (keduanya 409), berikan **kode stabil**:

```json
{"error": "Conflict", "code": "email_taken"}
```

Kode tinggal di error domain (`ErrEmailTaken`), diterjemahkan di `writeError`, dan didokumentasikan di spesifikasi API. Teks pesan boleh berubah dan diterjemahkan ke bahasa lain tanpa merusak klien.

---

## 8. Jebakan production

1. **Sentinel per paket yang terduplikasi.** `repo.ErrNotFound` dan `service.ErrNotFound` dengan pesan sama, handler hanya mengecek salah satunya. Hasilnya: sebagian endpoint mengembalikan 500 untuk data tidak ditemukan. Satukan di package domain, atau hubungkan dengan method `Is`.
2. **`sql.ErrNoRows` dari query list.** `Query` (bukan `QueryRow`) **tidak pernah** mengembalikan `ErrNoRows`. Hasil kosong adalah slice kosong. Mengecek `ErrNoRows` di sana adalah dead code.
3. **Mengembalikan 404 saat seharusnya 403.** Kadang memang disengaja untuk tidak membocorkan keberadaan resource milik orang lain. Putuskan secara eksplisit dan konsisten.
4. **Validasi yang mengembalikan typed nil.** `func Validate() *ValidationError` lalu `var err error = Validate()` selalu non-nil. Kembalikan `error`, bukan pointer konkret.
5. **Membocorkan error mentah ke body.** `http.Error(w, err.Error(), 500)` mengirim nama tabel, constraint, bahkan potongan query ke klien. Ini masalah keamanan, bukan hanya estetika.
6. **Menganggap `context.Canceled` sebagai 500.** Klien yang menutup tab atau load balancer yang timeout menghasilkan banjir error 500 palsu. Perlakukan terpisah.

---

## 9. Checklist best practice

1. **Error domain di package domain**, bukan di package implementasi (postgres, redis).
2. **Repository menerjemahkan** error driver: `ErrNoRows` → `ErrNotFound`, constraint → `ErrConflict`, sisanya opaque.
3. **Pertahankan error context** (`%w`) melewati semua lapisan.
4. **Service menambah konteks bisnis** dengan `%w`, tidak menerjemahkan ulang error domain.
5. **Satu `writeError`** untuk semua handler: status, body, log.
6. **Log sekali**, di lapisan paling atas, hanya untuk 5xx (atau yang benar-benar perlu perhatian).
7. **Body 5xx generik**, detail hanya di log.
8. **Validasi multi-field** dengan satu tipe yang bisa dirender ke JSON, kembalikan `nil` literal jika valid.
9. **Periksa perilaku** (`Timeout()`, `Retryable()`) untuk keputusan lintas package. Ingat `errors.As` hanya mengambil simpul pertama.
10. **Kode error stabil** untuk klien yang perlu bercabang, jangan suruh klien membaca pesan.

---

## Ringkasan

- **Sentinel** untuk kondisi diskrit (dicek dengan `errors.Is`), **custom type** untuk membawa data (`errors.As`), **opaque + perilaku** untuk keputusan generik dengan coupling minimal.
- `io.EOF` adalah sinyal, bukan kegagalan, dan `Read` harus mengembalikannya tanpa dibungkus. `sql.ErrNoRows` hanya dari `QueryRow`.
- Error berjalan repository → service → handler. Repository menerjemahkan detail teknologi ke error domain. Service menambah konteks bisnis. Handler menerjemahkan ke HTTP di satu tempat.
- Status HTTP tidak tinggal di error domain. Klien yang perlu bercabang diberi kode stabil, bukan teks pesan.
- Tangani error tepat sekali: kembalikan, atau log, atau jadikan respons. Log sekali di atas, hanya 5xx, tanpa membocorkan detail ke klien.
- `Temporary()` sudah deprecated. `errors.As` dengan target interface berhenti di simpul pertama yang cocok tipenya.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
