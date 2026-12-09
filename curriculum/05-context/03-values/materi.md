# context.Value: Kapan Boleh, Kapan Dosa

Dua topik sebelumnya membahas sisi context yang tidak kontroversial: pembatalan dan batas waktu. Topik ini membahas sisi yang paling sering disalahgunakan: `context.WithValue`. Di satu codebase kamu akan menemukan request ID dan trace span di context (benar). Di codebase lain kamu akan menemukan koneksi database, konfigurasi, logger, bahkan parameter fungsi biasa yang diselundupkan lewat context (salah, dan menyakitkan untuk di-debug). Bedanya tidak terlihat dari compiler, karena `Value` menerima dan mengembalikan `any`. Topik ini memberimu aturan yang jelas untuk memutuskan, dan pola kode yang membuat value di context aman dipakai.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menyimpan dan membaca value di context dengan key bertipe unexported dan fungsi accessor.
- **(Dasar)** Menulis middleware HTTP yang menyisipkan value (misalnya request ID) ke context request.
- **(Dasar)** Menjelaskan kenapa context selalu parameter pertama dan tidak disimpan di struct.
- Menjelaskan cara `Value` mencari key (linked list, O(kedalaman)) dan biayanya.
- Memilih tipe key yang benar, dan menghindari jebakan tabrakan key, termasuk pointer ke tipe berukuran nol.
- Membedakan value yang pantas (request ID, user terautentikasi, trace span) dari yang tidak (dependency, parameter opsional, state yang bisa diubah).
- Menghubungkan value di context dengan logging terstruktur (`slog`) dan tracing.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Masalah: data yang dibutuhkan jauh di bawah

Bayangkan setiap request punya **request ID** yang dibuat di middleware paling luar. Kamu ingin ID itu muncul di **setiap baris log**, termasuk log di repository database, lima lapisan di bawah handler:

```
middleware (buat request ID)
  └─ handler
       └─ service.BuatPesanan
            └─ service.cekStok
                 └─ repo.KurangiStok   ← butuh request ID untuk log
```

Pilihan pertama: tambahkan parameter `requestID string` ke setiap fungsi di jalur itu. Itu berarti mengubah puluhan signature fungsi yang **tidak peduli** dengan request ID, hanya untuk meneruskannya. Kalau besok ada trace ID juga, ubah lagi semuanya.

Pilihan kedua: semua fungsi itu toh sudah menerima `ctx context.Context` untuk pembatalan. Titipkan request ID di sana. Itulah gunanya `context.WithValue`.

### Analogi: label bagasi

Saat check-in di bandara, kopermu ditempeli **label bagasi**: kode penerbangan, tujuan, nomor tag. Label itu ikut ke mana pun koper pergi, dan petugas di setiap titik bisa membacanya tanpa harus bertanya ke kamu.

- Label berisi **keterangan tentang perjalanan ini**, bukan barang. Kamu tidak menempelkan laptop ke label koper.
- Label **ditambahkan**, tidak diubah. Di bandara transit, petugas menempel label baru di atas yang lama.
- Petugas hanya membaca label yang **formatnya mereka kenal**.

Value di context sama: **keterangan tentang request ini** (siapa yang meminta, ID-nya apa, bagian dari trace mana), bukan alat untuk bekerja (database, konfigurasi).

### Menyimpan dan membaca

```go
ctx := context.WithValue(context.Background(), userKey{}, "budi")
v, ok := ctx.Value(userKey{}).(string)
fmt.Println(v, ok)
```

Output:

```
budi true
```

- `WithValue(parent, key, val)` mengembalikan context **baru** yang membawa pasangan key-value. Context lama tidak berubah.
- `ctx.Value(key)` mengembalikan `any`, jadi kamu perlu **type assertion** `.(string)`. Bentuk dua nilai `v, ok := ...` aman: kalau key tidak ada (atau tipenya lain), `ok` bernilai `false` dan tidak ada panic.

### Jangan pakai string sebagai key

Ini yang terjadi kalau dua package memakai key `"user"`:

```go
ctx := context.WithValue(context.Background(), "user", "budi (dari package auth)")
ctx = context.WithValue(ctx, "user", "admin (dari package audit)")
fmt.Println(ctx.Value("user"))
```

Output:

```
admin (dari package audit)
```

Package audit tanpa sengaja **menimpa** user yang disimpan package auth. Kalau kode otorisasi membaca `"user"`, ia sekarang melihat `admin`. Bug seperti ini bisa menjadi celah keamanan.

Solusinya: setiap package mendefinisikan **tipe key sendiri yang unexported** (huruf kecil). Dua key hanya sama jika tipe *dan* nilainya sama, dan karena tipenya tidak bisa diakses dari luar package, tidak ada package lain yang bisa membuat key yang sama:

```go
type kunciA string // di package auth
type kunciB string // di package audit

ctx2 := context.WithValue(context.Background(), kunciA("user"), "budi")
ctx2 = context.WithValue(ctx2, kunciB("user"), "admin")
fmt.Println(ctx2.Value(kunciA("user")), ctx2.Value(kunciB("user")), ctx2.Value("user"))
```

Output:

```
budi admin <nil>
```

### Pola standar: key unexported + fungsi accessor

Jangan biarkan kode lain memanggil `ctx.Value(...)` dan melakukan type assertion sendiri. Bungkus dalam dua fungsi:

```go
package requestid

type ctxKey int

const requestIDKey ctxKey = 0

func WithRequestID(ctx context.Context, id string) context.Context {
    return context.WithValue(ctx, requestIDKey, id)
}

func RequestIDFrom(ctx context.Context) (string, bool) {
    id, ok := ctx.Value(requestIDKey).(string)
    return id, ok
}
```

```go
ctx := WithRequestID(context.Background(), "req-42")
id, ok := RequestIDFrom(ctx)
fmt.Println(id, ok)
id, ok = RequestIDFrom(context.Background())
fmt.Printf("%q %v\n", id, ok)
```

Output:

```
req-42 true
"" false
```

Keuntungannya:

- Tipe value terjamin: hanya `WithRequestID` yang bisa menulis, dan ia hanya menerima `string`.
- Satu tempat untuk dokumentasi dan perubahan.
- Package lain tidak bisa membaca atau menimpa value-mu tanpa lewat API-mu.

### Middleware menyisipkan value

Di server HTTP, value biasanya dipasang oleh middleware, lalu dibaca oleh handler dan semua yang dipanggilnya:

```go
func withRequestID(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        id := r.Header.Get("X-Request-ID")
        if id == "" {
            id = "gen-0001" // di kode nyata: ID acak/unik
        }
        ctx := WithRequestID(r.Context(), id)
        next.ServeHTTP(w, r.WithContext(ctx)) // teruskan request dengan context baru
    })
}

h := withRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    id, _ := RequestIDFrom(r.Context())
    fmt.Fprintf(w, "halo dari request %s", id)
}))
```

Dengan request yang membawa header `X-Request-ID: abc-123`, lalu request tanpa header:

```
halo dari request abc-123
halo dari request gen-0001
```

Perhatikan `r.WithContext(ctx)`: request di Go juga immutable dalam hal context. `WithContext` membuat salinan dangkal request dengan context baru. Menulis `r = r.WithContext(ctx)` di dalam middleware lalu lupa meneruskan `r` yang baru adalah bug yang sering terjadi.

### Context selalu parameter pertama, dan tidak disimpan di struct

Konvensi Go yang diikuti hampir semua library:

```go
func (s *OrderService) Buat(ctx context.Context, req BuatPesanan) (Pesanan, error)
```

- Nama parameternya `ctx`, posisinya **pertama**.
- **Jangan** simpan ctx di field struct:

```go
type OrderService struct {
    db  *sql.DB
    ctx context.Context // JANGAN
}
```

Service hidup lama dan dipakai banyak request sekaligus, sedangkan context milik **satu** request. Context yang disimpan di struct akan dipakai untuk request yang salah, atau sudah dibatalkan saat request berikutnya datang. Oper ctx di setiap pemanggilan method.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Value** | Data yang ditempelkan ke context dengan `WithValue` dan dibaca dengan `ctx.Value(key)`. |
| **Key** | Penanda untuk mencari value. Harus *comparable*. Sebaiknya bertipe unexported milik package sendiri. |
| **Unexported** | Nama yang diawali huruf kecil, hanya bisa diakses dari dalam package yang sama. |
| **Accessor** | Fungsi pembungkus untuk menyimpan/membaca value (`WithRequestID`, `RequestIDFrom`). |
| **Type assertion** | `x.(T)`: mengambil nilai bertipe `T` dari `any`. Bentuk `v, ok := x.(T)` tidak panic. |
| **Middleware** | Fungsi yang membungkus `http.Handler` untuk menambah perilaku sebelum/sesudah handler. |
| **Request-scoped** | Hidup sepanjang satu request: request ID, user yang login, trace span. |
| **Dependency** | Sesuatu yang dibutuhkan kode untuk bekerja: database, client HTTP, config. Bukan untuk context. |
| **Shadowing** | Value baru dengan key yang sama menutupi value lama untuk turunan berikutnya. |
| **Trace span** | Satu unit kerja dalam distributed tracing (misalnya OpenTelemetry), dibawa lewat context. |

### Cek pemahaman

**1.** Kenapa `context.WithValue(ctx, "user_id", 42)` dianggap buruk?

<details><summary>Jawaban</summary>

Key bertipe `string` bisa dibuat oleh package mana pun, sehingga package lain bisa membaca atau menimpa value itu tanpa sengaja (tabrakan key). Gunakan tipe key unexported milik package sendiri, misalnya `type ctxKey int`.

</details>

**2.** `v := ctx.Value(userKey{}).(string)` (tanpa `ok`). Apa yang terjadi jika value tidak ada?

<details><summary>Jawaban</summary>

Panic, karena `ctx.Value` mengembalikan `nil` dan type assertion satu nilai pada `nil` gagal. Gunakan bentuk dua nilai `v, ok := ...(string)`, idealnya di dalam fungsi accessor.

</details>

**3.** Middleware menyimpan user di context. Handler di bawahnya menambahkan value baru ke context. Apakah middleware bisa melihat value baru itu setelah `next.ServeHTTP` selesai?

<details><summary>Jawaban</summary>

Tidak. Handler membuat context **turunan**. Middleware masih memegang context induk, yang tidak berubah. Value hanya mengalir ke bawah, sama seperti pembatalan.

</details>

**4.** Bolehkah `*sql.DB` disimpan di context supaya tidak perlu dioper ke repository?

<details><summary>Jawaban</summary>

Jangan. `*sql.DB` adalah dependency, bukan data request. Menyimpannya di context menyembunyikan kebutuhan fungsi (tidak terlihat di signature), menghilangkan pengecekan tipe dari compiler, dan membuat test sulit. Simpan di struct repository dan injeksi lewat constructor.

</details>

**5.** Kenapa context tidak boleh disimpan di field struct service?

<details><summary>Jawaban</summary>

Service dipakai banyak request, sedangkan context milik satu request. Context di field akan terbawa ke request lain, atau sudah dibatalkan saat dipakai lagi. Context harus dioper sebagai parameter pertama setiap method.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Kenapa Value ada, dan kenapa ia sengaja canggung

Dokumentasi resmi package context menulis: *"Use context Values only for request-scoped data that transits processes and APIs, not for passing optional parameters to functions."*

`Value` ada karena ada data yang benar-benar **melintasi batas API**: trace ID harus melewati library HTTP, driver database, dan client gRPC yang tidak kamu tulis. Library itu tidak mungkin menambah parameter `traceID` untuk setiap sistem tracing di dunia, tapi mereka semua menerima `ctx`.

Desain `Value` sengaja tidak nyaman:

- **Tipe `any`**: compiler tidak bisa membantu. Setiap pembacaan butuh type assertion.
- **Tidak bisa di-list**: tidak ada cara melihat "value apa saja yang ada di context ini". Kebutuhan fungsi menjadi tersembunyi.
- **Tidak bisa diubah**: hanya bisa menambah lapisan baru.
- **Lambat untuk banyak value**: pencarian linear (bagian 2).

Ketidaknyamanan ini adalah sinyal: kalau kamu sering memakai `Value`, mungkin ada desain yang lebih baik, yaitu parameter eksplisit atau field struct.

---

## 2. Cara kerja: linked list dari bawah ke atas

`WithValue` membuat `valueCtx` yang membungkus induknya:

```go
type valueCtx struct {
    Context      // induk
    key, val any
}
```

Pencarian dilakukan dengan berjalan **dari context paling bawah ke atas**, satu lapis demi satu lapis (dari `context/context.go`, Go 1.26):

```go
func value(c Context, key any) any {
    for {
        switch ctx := c.(type) {
        case *valueCtx:
            if key == ctx.key {
                return ctx.val
            }
            c = ctx.Context
        case *cancelCtx:
            if key == &cancelCtxKey {
                return c
            }
            c = ctx.Context
        case withoutCancelCtx:
            ...
            c = ctx.c
        case *timerCtx:
            ...
            c = ctx.Context
        case backgroundCtx, todoCtx:
            return nil
        default:
            return c.Value(key) // context kustom: serahkan ke method-nya
        }
    }
}
```

```
ctx.Value(userKey{})
   │
   ▼
[valueCtx traceKey] ─► [timerCtx] ─► [valueCtx userKey ✓] ─► [cancelCtx] ─► [Background]
   bukan                 lewati          KETEMU, berhenti
```

Konsekuensi:

- **Biaya O(kedalaman).** Setiap lapisan `WithCancel`, `WithTimeout`, dan `WithValue` menambah satu langkah. Benchmark di Apple M4, Go 1.26, mencari value yang tersimpan di dasar dengan 1, 10, dan 100 lapisan `WithValue` di atasnya:

  ```
  BenchmarkValue/kedalaman-1-10         	234881060	         5.063 ns/op
  BenchmarkValue/kedalaman-10-10        	55502452	        21.64 ns/op
  BenchmarkValue/kedalaman-100-10       	 6119841	       187.1 ns/op
  BenchmarkWithValue-10                 	81029068	        14.03 ns/op	      48 B/op	       1 allocs/op
  ```

  Untuk request biasa (kedalaman 10 sampai 20), biayanya puluhan nanodetik: tidak masalah. Masalah muncul jika kamu menambah value di dalam **loop** (setiap iterasi menambah lapisan) atau membaca value di hot path jutaan kali per detik. Kalau butuh banyak value, simpan **satu struct** berisi semuanya dengan satu key.

- **Shadowing.** Value terdekat yang menang. Context induk tidak terpengaruh:

  ```go
  p := context.WithValue(context.Background(), userKey{}, "budi")
  c := context.WithValue(p, userKey{}, "citra")
  fmt.Println(p.Value(userKey{}), c.Value(userKey{}))
  fmt.Println(c)
  ```

  Output:

  ```
  budi citra
  context.Background.WithValue(main.userKey, budi).WithValue(main.userKey, citra)
  ```

- **Setiap `WithValue` adalah satu alokasi** (48 byte di benchmark di atas, ditambah alokasi untuk value itu sendiri jika ia harus di-box ke `any`).

- **Context kustom memutus jalur cepat.** Pada cabang `default`, pencarian diserahkan ke method `Value` milik tipe kustom. Ingat dari topik pertama: package context juga memakai `Value(&cancelCtxKey)` untuk menemukan induk `*cancelCtx`. Context kustom yang `Value`-nya tidak meneruskan pencarian ke induknya akan membuat setiap turunan memakai goroutine tambahan.

### Syarat key

```go
context.WithValue(context.Background(), nil, 1)            // panic: nil key
context.WithValue(context.Background(), []string{"a"}, 1)  // panic: key is not comparable
```

Key harus comparable karena pencarian memakai `==`. Key yang bukan comparable (slice, map, func) langsung panic saat `WithValue`, bukan saat pencarian.

---

## 3. Memilih tipe key

### Tiga bentuk yang umum

```go
// 1. Struct kosong, satu tipe per key
type userKey struct{}
ctx = context.WithValue(ctx, userKey{}, u)

// 2. Integer dengan iota, satu tipe untuk banyak key
type ctxKey int
const (
    keyRequestID ctxKey = iota
    keyUser
)

// 3. Pointer ke variabel milik package (bukan tipe berukuran nol!)
var traceKey = &struct{ name string }{"trace"}
```

Semuanya aman selama tipenya **unexported**. Bentuk 1 tidak butuh alokasi saat di-box ke `any` (ukurannya nol). Bentuk 2 praktis untuk package dengan beberapa key.

Ingat, kesamaan key memperhitungkan **tipe dinamis**:

```go
ctx3 := context.WithValue(context.Background(), keyRequestID, "req-1")
fmt.Println(ctx3.Value(keyRequestID), ctx3.Value(0), ctx3.Value(ctxKey(0)))
```

Output:

```
req-1 <nil> req-1
```

`0` (bertipe `int`) tidak sama dengan `ctxKey(0)`. Inilah yang membuat tipe key unexported melindungi dari tabrakan.

### Jebakan: pointer ke tipe berukuran nol

Kamu mungkin berpikir "pointer selalu unik, jadi `new(...)` pasti aman sebagai key". Tidak untuk tipe berukuran nol:

```go
type kosong struct{}

func newKey() any { return new(kosong) }

k1, k2 := newKey(), newKey()
ctx := context.WithValue(context.Background(), k1, "milik k1")
fmt.Println(k1 == k2, ctx.Value(k2))
```

Output:

```
true milik k1
```

Spesifikasi Go menyatakan pointer ke variabel berukuran nol yang berbeda *boleh* sama atau berbeda. Di implementasi saat ini, objek berukuran nol yang lolos ke heap semuanya menunjuk ke alamat yang sama (`runtime.zerobase`), sehingga dua key yang "berbeda" bertabrakan. Kalau memakai pointer sebagai key, pastikan tipenya punya field (ukurannya bukan nol).

### Key generik bertipe

Dengan generics, kamu bisa membuat key yang sekaligus menjamin tipe value:

```go
type Key[T any] struct{ name string }

func NewKey[T any](name string) *Key[T] { return &Key[T]{name: name} }

func (k *Key[T]) With(ctx context.Context, v T) context.Context {
    return context.WithValue(ctx, k, v)
}

func (k *Key[T]) Get(ctx context.Context) (T, bool) {
    v, ok := ctx.Value(k).(T)
    return v, ok
}

var UserKey = NewKey[User]("user")
ctx = UserKey.With(ctx, u)
u, ok := UserKey.Get(ctx) // u bertipe User, tanpa type assertion di pemanggil
```

Identitas key adalah **pointer**, jadi dua `NewKey` dengan nama sama tetap berbeda (dan karena struct-nya punya field `name`, ukurannya bukan nol). Field `name` berguna saat debugging.

Hati-hati: key generik yang **diekspor** (`var UserKey`) berarti package lain bisa menulis value itu. Untuk value yang menyangkut keamanan, seperti user terautentikasi, lebih aman key-nya unexported dan hanya accessor `From` yang diekspor, sedangkan penulisan hanya terjadi di middleware autentikasi.

---

## 4. Yang pantas masuk context

Ujian sederhana: **jika value ini hilang, apakah fungsi tetap bisa melakukan tugas utamanya dengan benar?**

| Value | Pantas? | Alasan |
|---|---|---|
| Request ID / correlation ID | Ya | Hanya untuk observability; tanpa itu log kurang lengkap, tapi logika tetap benar. |
| Trace span (OpenTelemetry) | Ya | Melintasi library pihak ketiga; inilah kasus utama `Value`. |
| User/principal terautentikasi | Ya, dengan hati-hati | Request-scoped dan dibutuhkan di banyak lapisan. Tapi pembacanya harus **gagal tertutup**: tidak ada user berarti ditolak, bukan dianggap admin. |
| Tenant ID (multi-tenant) | Biasanya ya | Sama seperti user. Untuk query database, lebih aman dioper eksplisit agar tidak ada query yang lupa filter tenant. |
| Locale / bahasa | Abu-abu | Request-scoped, tapi kalau memengaruhi output, parameter eksplisit lebih jujur. |
| Deadline / pembatalan | Bukan value | Sudah punya API sendiri (`WithTimeout`). |

Di OpenTelemetry, span disimpan dan dibaca persis dengan pola accessor ini:

```go
ctx, span := tracer.Start(ctx, "BuatPesanan") // menyimpan span baru di context
defer span.End()
...
trace.SpanFromContext(ctx).AddEvent("stok dikurangi")
```

Library seperti `otelhttp` dan driver database yang terinstrumentasi membaca span dari ctx yang kamu oper, sehingga trace terhubung dari handler sampai query tanpa ada parameter tambahan.

---

## 5. Yang tidak pantas: daftar dosa

**Dosa 1: dependency di context.**

```go
func (r *Repo) Simpan(ctx context.Context, p Pesanan) error {
    db := ctx.Value(dbKey{}).(*sql.DB) // dosa
    ...
}
```

Signature tidak lagi jujur: `Simpan` butuh database, tapi tidak ada yang memberitahu. Test harus tahu key rahasia. Kalau middleware lupa menyisipkan DB, kode panic di production. Dependency masuk lewat **struct dan constructor**:

```go
type Repo struct{ db *sql.DB }
func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }
```

Logger adalah kasus yang sering diperdebatkan. Pola yang lebih bersih: logger tetap dependency biasa, dan **atribut** request (request ID, user ID) diambil dari context oleh `slog.Handler` saat log ditulis dengan `InfoContext(ctx, ...)`. Soal 4 di latihan membangun handler seperti ini.

**Dosa 2: parameter opsional lewat context.**

```go
ctx = context.WithValue(ctx, includeDeletedKey{}, true)
users, err := repo.List(ctx) // perilaku berubah diam-diam
```

Kalau sebuah value **mengubah hasil** fungsi, itu parameter. Tulis sebagai parameter atau struct opsi: `repo.List(ctx, ListOpts{IncludeDeleted: true})`.

**Dosa 3: state yang bisa diubah.**

```go
ctx = context.WithValue(ctx, statsKey{}, map[string]int{})
// di banyak goroutine:
ctx.Value(statsKey{}).(map[string]int)["query"]++ // data race
```

Context aman dibagikan ke banyak goroutine **karena immutable**. Value yang bisa diubah menghancurkan jaminan itu. Kalau memang perlu "wadah" yang diisi lapisan bawah dan dibaca lapisan atas (misalnya middleware logging yang ingin tahu user ID yang ditemukan handler), simpan pointer ke struct dengan sinkronisasi yang jelas, dan dokumentasikan dengan baik. Ini pengecualian yang disengaja, bukan pola umum.

**Dosa 4: value yang besar atau banyak.** Menyimpan seluruh body request, atau 30 value terpisah. Setiap `Value` berjalan linear, dan isi context sulit dipahami.

**Dosa 5: key tanpa tipe sendiri.** String, int, atau tipe exported yang bisa dibuat siapa saja. Linter `staticcheck` (aturan SA1029) memperingatkan pemakaian tipe bawaan sebagai key. `go vet` tidak memeriksanya.

---

## 6. Middleware: urutan dan arah aliran

Rantai middleware yang umum:

```go
handler := withRecover(
    withRequestID(
        withLogging(
            withAuth(tokens,
                mux))))
```

```
request ─► recover ─► requestID ─► logging ─► auth ─► mux/handler
                     (+request_id)            (+user)
           value yang dipasang hanya terlihat oleh lapisan di KANAN-nya
```

Akibatnya:

- `withLogging` bisa mencatat `request_id` (dipasang sebelum dia), tapi **tidak** bisa melihat `user` dari context, karena `withAuth` memasangnya di context turunan setelahnya.
- Kalau urutan `withRequestID` dan `withLogging` ditukar, log request tidak punya request ID.

### Validasi di batas kepercayaan

Header `X-Request-ID` berasal dari client, berarti **tidak dipercaya**. Kalau kamu menerima nilainya mentah-mentah dan menuliskannya ke log atau header response, penyerang bisa menyisipkan newline (log injection) atau string sangat panjang. Validasi panjang dan karakter yang diizinkan, dan buat ID baru jika tidak valid. Soal 1 di latihan menguji ini.

### Value untuk keamanan: gagal tertutup

```go
func requireAdmin(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        u, ok := UserFrom(r.Context())
        if !ok || !u.Admin {
            http.Error(w, "forbidden", http.StatusForbidden)
            return
        }
        next.ServeHTTP(w, r)
    })
}
```

Ketiadaan value harus berarti **akses ditolak**. Jangan pernah menulis `u, _ := UserFrom(ctx)` lalu memakai zero value `User{}` seolah-olah user valid.

---

## 7. Context sebagai parameter pertama, dan pengecualian struct

Aturan "jangan simpan context di struct" punya alasan yang konkret:

1. **Lifetime tidak cocok.** Struct biasanya hidup lebih lama dari satu request. Context di dalamnya akan dipakai untuk request lain atau setelah batal.
2. **Tidak bisa per pemanggilan.** Method yang memakai `s.ctx` tidak bisa diberi deadline berbeda per pemanggilan.
3. **Membingungkan pembaca.** Dari signature `func (s *Svc) Do() error`, tidak terlihat bahwa method ini bisa dibatalkan.

Pengecualian yang sah selalu berbentuk **struct yang mewakili satu operasi**, sehingga lifetime struct sama dengan lifetime context:

- `http.Request` menyimpan context, karena satu `Request` memang mewakili satu request. Ini juga alasan kompatibilitas: `Request` sudah ada sebelum package context, sehingga `WithContext` ditambahkan tanpa mengubah semua signature.
- Objek seperti iterator atau stream yang dibuat untuk satu pemanggilan (misalnya `*sql.Rows` memegang context query-nya secara internal).
- Worker yang lifetime-nya memang dikendalikan oleh context miliknya sendiri, misalnya context yang dibatalkan saat worker di-`Stop`. Bahkan di sini, banyak yang lebih memilih mengoper ctx ke method `Run(ctx)`.

Untuk kode aplikasi biasa (service, repository, handler), jawabannya selalu: **oper ctx sebagai parameter pertama.**

---

## 8. Menggabungkan lifetime dan value

Kadang kamu butuh **value** dari satu context dan **lifetime** dari context lain. Contoh: job background yang lifetime-nya dikendalikan oleh worker pool (dibatalkan saat shutdown), tapi log dan trace-nya harus tetap terhubung ke request asal.

Jika lifetime-nya cukup "lepas dari request + timeout", `context.WithoutCancel` (topik pertama) sudah cukup. Jika lifetime-nya harus berasal dari context lain (misalnya context worker pool), kamu perlu context kustom:

```go
type gabung struct {
    context.Context            // lifetime: Deadline, Done, Err
    values context.Context     // sumber value tambahan
}

func (g gabung) Value(k any) any {
    if v := g.Context.Value(k); v != nil { // lifetime dulu
        return v
    }
    return g.values.Value(k)
}
```

Urutan pencarian di `Value` bukan soal selera. Package context mencari induk `*cancelCtx` lewat `Value(&cancelCtxKey)`. Jika kamu mencari di `values` lebih dulu dan `values` adalah context request, yang ditemukan adalah `cancelCtx` milik request (dengan channel `Done` yang berbeda dari lifetime), sehingga package context tidak mengenali induknya dan membuat goroutine untuk setiap turunan. Soal 5 di latihan mengujinya dengan menghitung goroutine.

---

## 9. Bug production yang nyata

**1. Tabrakan key string.** Dua library internal sama-sama memakai `ctx.Value("user")`, satu menyimpan `string` username, satu menyimpan `*User`. Type assertion di salah satunya gagal secara diam-diam (`ok == false`), dan endpoint memperlakukan request sebagai anonim. Ditemukan setelah berminggu-minggu karena tidak ada error.

**2. Middleware yang lupa meneruskan request baru.**

```go
ctx := WithUser(r.Context(), u)
r.WithContext(ctx)     // hasilnya dibuang!
next.ServeHTTP(w, r)   // handler tidak melihat user
```

`WithContext` mengembalikan request **baru**. Polanya harus `next.ServeHTTP(w, r.WithContext(ctx))`.

**3. Value di loop.** Kode batch yang melakukan `ctx = context.WithValue(ctx, itemKey{}, item)` di setiap iterasi untuk 100.000 item. Context menjadi linked list sepanjang 100.000, dan setiap `Value` di dalam loop menjadi O(n): loop berubah O(n²). Gunakan variabel lokal, bukan context.

**4. Context dari request disimpan di cache/struct.** Objek yang di-cache menyimpan `ctx` request pertama. Request berikutnya memakai objek dari cache dan mendapat `context canceled`, atau lebih buruk, log-nya membawa request ID dan user ID milik request **lain**.

**5. Zero value user dianggap valid.** `u, _ := UserFrom(ctx)` lalu `if u.Role == ""` dianggap "role default". Middleware auth tidak terpasang di satu route baru, dan route itu terbuka untuk semua orang.

---

## 10. Checklist best practice

1. **Key bertipe unexported** milik package sendiri. Tidak pernah `string` atau tipe bawaan.
2. **Bungkus dengan accessor** `WithX(ctx, v)` dan `XFrom(ctx) (v, ok)`. Jangan biarkan kode lain melakukan type assertion sendiri.
3. **Hanya data request-scoped yang tidak mengubah hasil fungsi**: request ID, trace span, principal terautentikasi.
4. **Dependency lewat struct/constructor**, parameter lewat parameter. Bukan lewat context.
5. **Value immutable.** Jangan simpan map/slice yang akan diubah. Kalau menyimpan slice, salin saat menambah.
6. **Validasi value yang berasal dari client** sebelum dimasukkan ke context.
7. **Gagal tertutup** saat value keamanan tidak ada.
8. **`ctx context.Context` parameter pertama**, tidak disimpan di struct yang hidup lebih lama dari satu operasi.
9. **Jangan menambah value di loop.** Kalau butuh banyak value, satu struct dengan satu key.
10. **Hubungkan dengan logging**: `slog` handler yang membaca atribut dari ctx, dan selalu log dengan `...Context(ctx, ...)`.

---

## Ringkasan

- `WithValue` membuat lapisan baru di atas induk. `Value` mencari dari bawah ke atas secara linear, jadi biayanya O(kedalaman) dan value terdekat yang menang.
- Key harus comparable dan sebaiknya bertipe unexported. Kesamaan key memperhitungkan tipe dinamis, itulah yang mencegah tabrakan. Pointer ke tipe berukuran nol bukan key yang unik.
- Selalu sediakan accessor. Key generik `*Key[T]` memberi type safety tanpa type assertion di pemanggil.
- Pantas: request ID, trace span, user terautentikasi (gagal tertutup). Tidak pantas: dependency, parameter opsional, state yang bisa diubah.
- Middleware memasang value untuk lapisan setelahnya. Value tidak mengalir ke atas. Selalu `next.ServeHTTP(w, r.WithContext(ctx))`.
- Context adalah parameter pertama dan tidak disimpan di struct, kecuali struct itu sendiri mewakili satu operasi seperti `http.Request`.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
