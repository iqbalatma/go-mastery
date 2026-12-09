# Desain Interface: Kecil, di Sisi Konsumen

Di topik sebelumnya kamu belajar *apa* isi interface di memori. Topik ini membahas pertanyaan yang lebih sering muncul di code review: **kapan** membuat interface, **di mana** menaruhnya, dan **seberapa besar**. Banyak codebase Go yang ditulis oleh developer dari Java/C#/PHP penuh dengan `IUserService`, `IUserRepository`, dan mock yang di-generate untuk semuanya. Kode seperti itu berjalan, tapi sulit dibaca dan sulit diubah. Go punya gaya yang berbeda, dan begitu kamu paham alasannya, kode kamu akan jadi lebih sederhana *dan* lebih mudah dites.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menulis fungsi yang menerima interface kecil seperti `io.Reader`, sehingga bisa dipakai untuk file, string, request body, dan lainnya.
- **(Dasar)** Membuat interface di package yang **memakai**-nya, lalu mengetes kode dengan fake sederhana tanpa library mock.
- **(Dasar)** Memahami pola adapter `http.HandlerFunc`: fungsi biasa yang "menjadi" interface.
- Menjelaskan prinsip "accept interfaces, return structs" beserta pengecualiannya.
- Mengenali *interface pollution* dan menghapusnya.
- Memakai embedding interface (di interface dan di struct) tanpa menyembunyikan kemampuan tipe yang dibungkus.
- Merancang dan memakai **interface opsional** (`io.WriterTo`, `http.Flusher`) lewat type assertion.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**. Kalau bagian Pendalaman terasa berat, itu wajar. Kembali lagi setelah beberapa soal selesai.

---

## 🌱 Dasar

### Analogi: lowongan kerja

Bayangkan kamu membuka lowongan **sopir**. Syaratnya: punya SIM A. Itu saja. Kamu tidak mensyaratkan "harus lulusan universitas X, bisa memasak, dan tinggi 175 cm", karena kamu hanya butuh orang yang bisa menyetir. Semakin sedikit syaratnya, semakin banyak orang yang bisa melamar.

Interface di Go adalah **syarat lowongan yang ditulis oleh pihak yang membutuhkan**:

- **Kecil**: hanya meminta kemampuan yang benar-benar dipakai.
- **Ditulis oleh pemakai** (konsumen), bukan oleh penyedia. Perusahaan yang menulis syarat lowongan, bukan para sopir.

Dua ide ini adalah inti seluruh topik.

### Terima interface kecil, kode jadi serbaguna

```go
func HitungBaris(r io.Reader) (int, error) {
    sc := bufio.NewScanner(r)
    n := 0
    for sc.Scan() {
        n++
    }
    return n, sc.Err()
}

n, _ := HitungBaris(strings.NewReader("a\nb\nc"))
fmt.Println(n)

var buf bytes.Buffer
buf.WriteString("satu\ndua")
n, _ = HitungBaris(&buf)
fmt.Println(n)
```

Output:

```
3
2
```

`io.Reader` hanya punya satu method: `Read(p []byte) (n int, err error)`. Karena syaratnya sesederhana itu, `HitungBaris` bisa dipakai untuk `*os.File`, `r.Body` dari request HTTP, `*gzip.Reader`, koneksi TCP, hasil `strings.NewReader` di test, dan ratusan tipe lain. Kalau parameternya `*os.File`, fungsi ini hanya bisa membaca file, dan kamu terpaksa membuat file sungguhan untuk mengetesnya.

### Interface ditulis di sisi pemakai

Misalnya kamu punya package `reminder` yang perlu email user. Data user ada di package `postgres` yang punya 20 method (`GetUser`, `ListUsers`, `UpdateUser`, `DeleteUser`, ...). Package `reminder` cukup mendefinisikan apa yang **ia** butuhkan:

```go
// package reminder
type EmailFinder interface {
    FindEmail(id int) (string, error)
}

type Reminder struct{ users EmailFinder }

func (r Reminder) Pesan(id int) string {
    email, err := r.users.FindEmail(id)
    if err != nil {
        return "gagal: " + err.Error()
    }
    return "kirim pengingat ke " + email
}
```

Di production, `*postgres.Store` otomatis memenuhi `EmailFinder` (karena ia punya method `FindEmail`), tanpa package `postgres` tahu bahwa `reminder` ada.

### Bonus: mengetes jadi mudah, tanpa library mock

Karena interface-nya kecil, membuat versi palsu (**fake**) untuk test hanya butuh beberapa baris:

```go
type fakeFinder map[int]string

func (f fakeFinder) FindEmail(id int) (string, error) {
    e, ok := f[id]
    if !ok {
        return "", errors.New("tidak ada")
    }
    return e, nil
}

r := Reminder{users: fakeFinder{1: "budi@x.id"}}
fmt.Println(r.Pesan(1))
fmt.Println(r.Pesan(2))
```

Output:

```
kirim pengingat ke budi@x.id
gagal: tidak ada
```

Tidak perlu database, tidak perlu Docker, tidak perlu generator mock. Bandingkan kalau `Reminder` meminta interface dengan 20 method: fake-nya juga harus punya 20 method.

### Fungsi yang "menjadi" interface: pola HandlerFunc

Kadang implementasi sebuah interface hanya satu fungsi kecil. Membuat struct baru untuk itu terasa berlebihan. Go punya trik: buat **tipe fungsi** yang punya method:

```go
type Greeter interface{ Greet(name string) string }

type GreeterFunc func(name string) string

func (f GreeterFunc) Greet(name string) string { return f(name) } // method memanggil dirinya sendiri

func Sapa(g Greeter, names ...string) {
    for _, n := range names {
        fmt.Println(g.Greet(n))
    }
}

Sapa(GreeterFunc(func(n string) string { return "Halo, " + n }), "Ani", "Budi")
```

Output:

```
Halo, Ani
Halo, Budi
```

`GreeterFunc(...)` adalah **konversi tipe**, bukan pemanggilan fungsi. Fungsi anonim tadi diberi tipe `GreeterFunc`, sehingga ia punya method `Greet` dan memenuhi `Greeter`.

Inilah persis cara kerja `http.HandlerFunc` yang kamu pakai setiap hari:

```go
// dari net/http
type HandlerFunc func(ResponseWriter, *Request)

func (f HandlerFunc) ServeHTTP(w ResponseWriter, r *Request) { f(w, r) }
```

```go
h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, "pong")
})
rec := httptest.NewRecorder()
h.ServeHTTP(rec, httptest.NewRequest("GET", "/ping", nil))
fmt.Println(rec.Code, rec.Body.String())
```

Output:

```
200 pong
```

### Menggabungkan interface kecil

Interface besar di stdlib biasanya **gabungan** interface kecil, lewat embedding:

```go
type ReadWriter interface {
    Reader
    Writer
}
```

`io.ReadWriter` = semua method `io.Reader` + semua method `io.Writer`. Jadi kamu bisa meminta `io.Reader` saja kalau hanya membaca, dan `io.ReadWriter` kalau butuh keduanya.

```go
var rw io.ReadWriter = &bytes.Buffer{}
rw.Write([]byte("hi"))
b, _ := io.ReadAll(rw)
fmt.Println(string(b)) // hi
```

### Kembalikan struct, bukan interface

Untuk constructor, kembalikan **tipe konkret**:

```go
func NewStore(db *sql.DB) *Store { ... }       // baik
func NewStore(db *sql.DB) StoreInterface { ... } // biasanya tidak perlu
```

Pemanggil yang hanya butuh sebagian method bisa menyimpannya ke interface kecil miliknya sendiri. Pemanggil lain tetap bisa memakai semua method `*Store`. Pengecualiannya dibahas di Pendalaman bagian 2.

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Konsumen (consumer)** | Kode/package yang *memakai* sebuah kemampuan, misalnya service yang memanggil repository. |
| **Produsen (producer)** | Kode/package yang *menyediakan* implementasi, misalnya package `postgres`. |
| **Abstraksi** | Menyembunyikan detail di balik kontrak sederhana. Interface adalah alat abstraksi. |
| **Coupling** | Seberapa erat dua bagian kode saling bergantung. Interface kecil di sisi konsumen mengurangi coupling. |
| **Dependency injection** | Memberikan dependency (repository, klien HTTP) dari luar, misalnya lewat field atau parameter constructor, bukan membuatnya di dalam. |
| **Fake** | Implementasi sederhana sungguhan untuk test, misalnya penyimpanan in-memory berbasis map. |
| **Stub** | Implementasi yang mengembalikan jawaban tetap. |
| **Mock** | Implementasi yang juga *memeriksa* bagaimana ia dipanggil (berapa kali, argumen apa). Sering dibuat dengan generator. |
| **Interface pollution** | Interface yang dibuat tanpa kebutuhan nyata, misalnya interface untuk setiap struct. |
| **Adapter func type** | Tipe fungsi yang punya method, sehingga fungsi biasa bisa memenuhi interface (`http.HandlerFunc`). |
| **Middleware** | Fungsi yang membungkus handler untuk menambah perilaku (logging, auth), biasanya `func(http.Handler) http.Handler`. |
| **Interface opsional** | Interface tambahan yang *mungkin* dipenuhi sebuah nilai, dicek dengan type assertion untuk "upgrade" perilaku. |

### Cek pemahaman

**1.** Fungsi `ParseCSV(f *os.File)` sulit dites. Apa perubahan paling kecil supaya bisa dites dengan `strings.NewReader`?

<details><summary>Jawaban</summary>

Ganti parameternya menjadi `io.Reader`: `ParseCSV(r io.Reader)`. Pemanggil lama yang mengoper `*os.File` tetap jalan, karena `*os.File` memenuhi `io.Reader`.

</details>

**2.** Service `Checkout` hanya memanggil `GetProduct` dari repository yang punya 15 method. Interface seperti apa yang sebaiknya diminta `Checkout`, dan di package mana ia ditulis?

<details><summary>Jawaban</summary>

Interface satu method, misalnya `type ProductGetter interface{ GetProduct(ctx context.Context, id int64) (Product, error) }`, ditulis di package `checkout` (konsumen), bukan di package repository.

</details>

**3.** Apa yang terjadi pada `http.HandlerFunc(f)`? Apakah `f` dipanggil saat itu?

<details><summary>Jawaban</summary>

Tidak dipanggil. Itu konversi tipe: `f` diberi tipe `http.HandlerFunc`, yang punya method `ServeHTTP`. `f` baru dipanggil saat `ServeHTTP` dipanggil (oleh server atau test).

</details>

**4.** Apa beda fake dan mock?

<details><summary>Jawaban</summary>

Fake adalah implementasi sungguhan yang disederhanakan (misalnya store berbasis map). Mock juga memverifikasi interaksi, seperti "method ini harus dipanggil sekali dengan argumen X". Di Go, fake kecil yang ditulis tangan biasanya cukup dan lebih mudah dibaca.

</details>

**5.** Constructor `NewCache()` mengembalikan `CacheInterface`, dan interface itu hanya punya satu implementasi. Apa sarannya?

<details><summary>Jawaban</summary>

Kembalikan tipe konkret `*Cache`. Konsumen yang butuh abstraksi bisa membuat interface kecil sendiri. Interface dengan satu implementasi yang didefinisikan produsen biasanya hanya menambah indireksi.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. "The bigger the interface, the weaker the abstraction"

Kalimat ini salah satu Go Proverbs dari Rob Pike. Interface adalah **kontrak**. Semakin banyak method yang diminta, semakin sedikit tipe yang bisa memenuhinya, dan semakin sulit membuat implementasi alternatif (termasuk fake untuk test).

Lihat bagaimana stdlib membangun ekosistemnya dari interface satu method:

```
              io.Reader  (Read)
                  ▲
   ┌──────────┬───┴──────┬─────────────┬──────────────┐
 *os.File  net.Conn  *gzip.Reader  *bytes.Buffer  http.Request.Body
                         │
                         └─ membungkus io.Reader lain:
                            gzip.NewReader(resp.Body)
```

Karena kontraknya kecil, **komposisi** jadi alami: `bufio.NewReader(gzip.NewReader(tls.Client(conn, cfg)))`. Setiap lapisan hanya tahu "di bawah saya ada sesuatu yang bisa `Read`".

Interface satu method di stdlib yang patut ditiru: `io.Reader`, `io.Writer`, `io.Closer`, `fmt.Stringer`, `error`, `http.Handler`, `sort.Interface` (tiga method, tetap kecil), `context.Context` (empat method, pengecualian yang disengaja).

**Ukuran yang wajar:** 1–3 method. Kalau interface kamu punya 10 method, tanya: apakah semua konsumen benar-benar memakai semuanya? Biasanya tidak.

---

## 2. Accept interfaces, return structs

### Accept interfaces

Parameter berupa interface membuat fungsi **fleksibel untuk pemanggil**: pemanggil bisa mengoper apa saja yang memenuhi kontrak, termasuk fake di test.

### Return structs

Mengembalikan tipe konkret memberi **pemanggil kebebasan penuh**:

- Pemanggil bisa memakai **semua** method dan field yang diekspor, bukan hanya yang ada di interface.
- Pemanggil bisa memilih interface kecil miliknya sendiri.
- Produsen bisa **menambah method** tanpa merusak siapa pun. Menambah method ke interface yang diekspor akan merusak semua implementasi di luar package.
- Dokumentasi dan "go to definition" langsung menuju kode sebenarnya, bukan ke interface.

```go
// Produsen: package storage
type Store struct{ db *sql.DB }
func NewStore(db *sql.DB) *Store              { return &Store{db: db} }
func (s *Store) GetUser(ctx context.Context, id int64) (User, error)
func (s *Store) ListUsers(ctx context.Context) ([]User, error)
// ... 15 method lain

// Konsumen: package billing
type userGetter interface {
    GetUser(ctx context.Context, id int64) (storage.User, error)
}
type Service struct{ users userGetter }

// main.go: perakitan
store := storage.NewStore(db)
billing := &billing.Service{users: store} // *storage.Store otomatis memenuhi userGetter
```

### Pengecualian yang sah

Mengembalikan interface **masuk akal** jika:

1. **`error`.** Selalu kembalikan `error`, bukan `*MyError` (ingat jebakan nil di topik sebelumnya).
2. **Ada beberapa implementasi yang dipilih saat runtime**, dan pemanggil memang tidak boleh tahu yang mana. Contoh stdlib: `sha256.New() hash.Hash`, `gzip`/`flate` yang mengembalikan `io.ReadCloser`, `context.WithCancel` yang mengembalikan `context.Context`.
3. **Menyembunyikan implementasi dengan sengaja** supaya API bisa berubah tanpa memecah pemanggil, misalnya driver yang bisa diganti.

Prinsip ini adalah **panduan**, bukan hukum. Tapi kalau kamu melanggarnya, pastikan ada alasan konkret.

---

## 3. Interface di sisi konsumen

Go Code Review Comments menulis: *"Go interfaces generally belong in the package that uses values of the interface type, not the package that implements those values."*

### Gaya Java (produsen mendefinisikan interface)

```
package repository                      package service
┌───────────────────────────────┐       ┌──────────────────────────┐
│ type UserRepository interface │◄──────│ import "repository"      │
│   { 15 method }               │       │ repo repository.UserRepo │
│ type userRepo struct{...}     │       └──────────────────────────┘
│ func New() UserRepository     │
└───────────────────────────────┘
```

Masalahnya:

- `service` bergantung pada **seluruh** kontrak 15 method, padahal hanya memakai 2.
- Mock untuk test service harus mengimplementasikan 15 method (sehingga orang memakai generator).
- Menambah method ke `UserRepository` merusak semua mock dan implementasi alternatif.

### Gaya Go (konsumen mendefinisikan interface)

```
package postgres                        package service
┌───────────────────────────────┐       ┌──────────────────────────────┐
│ type Store struct{...}        │       │ type userGetter interface {  │
│ func (s *Store) GetUser(...)  │       │     GetUser(...)             │
│ func (s *Store) ... 14 lain   │       │ }                            │
└───────────────────────────────┘       │ type Service struct{         │
             ▲                          │     users userGetter }       │
             │   (tidak saling import)  └──────────────────────────────┘
             └────────── main.go merakit keduanya ──────────┘
```

Keuntungannya:

- `service` bahkan **tidak perlu meng-import** `postgres` (kecuali untuk tipe data bersama). Tidak ada import cycle.
- Interface-nya hanya berisi method yang dipakai. Fake untuk test hanya beberapa baris.
- Setiap konsumen bisa punya interface berbeda atas tipe yang sama. Service laporan butuh `ListUsers`, service auth butuh `GetUserByEmail`.
- Interface sering bisa **tidak diekspor** (`userGetter`), karena hanya dipakai di dalam package itu.

### Kapan produsen boleh mendefinisikan interface?

Ketika interface itu adalah **produk** dari package tersebut, yaitu kontrak yang ingin dipenuhi banyak pihak luar: `io.Reader` di `io`, `http.Handler` di `net/http`, `driver.Conn` di `database/sql/driver`, `slog.Handler` di `log/slog`. Di sini package-lah yang *memakai* nilai interface itu (misalnya `http.Server` memanggil `ServeHTTP`), jadi sebenarnya ia juga konsumen.

---

## 4. Interface pollution: tanda-tanda dan obatnya

**Interface pollution** adalah interface yang dibuat sebelum ada kebutuhan nyata. Tanda-tandanya:

- Setiap struct punya pasangan interface: `UserService` + `UserServiceImpl`, atau `IUserRepo` + `userRepo`.
- Interface hanya punya **satu implementasi**, dan tidak ada test yang memakai fake.
- Interface adalah salinan persis semua method struct (biasanya hasil "extract interface" di IDE).
- Constructor mengembalikan interface padahal hanya ada satu tipe di baliknya.
- Interface didefinisikan di package produsen "supaya nanti mudah di-mock".

Biayanya nyata:

- **Navigasi lebih sulit**: "go to definition" berhenti di interface, bukan di kode yang benar-benar dijalankan.
- **Perubahan lebih mahal**: menambah satu method berarti mengubah interface, implementasi, dan semua mock.
- **Dynamic dispatch** di mana-mana (biasanya tidak penting secara performa, tapi menghalangi inlining).
- **Kontrak yang terlalu besar**, sehingga konsumen bergantung pada hal yang tidak mereka pakai.

**Obatnya: "Don't design with interfaces, discover them."** Tulis kode dengan tipe konkret dulu. Buat interface ketika muncul kebutuhan nyata:

1. Ada **dua implementasi atau lebih** (Postgres dan in-memory, S3 dan disk lokal).
2. Kamu perlu **memutus dependency** antar package (mencegah import cycle, atau supaya domain tidak bergantung pada infrastruktur).
3. Kamu perlu **mengganti dependency di test** karena yang asli lambat, tidak deterministik, atau punya efek samping (mengirim email, memanggil API pembayaran, waktu sekarang).

Refactor dari konkret ke interface di sisi konsumen itu murah di Go, karena pemenuhan implisit: kamu tidak perlu menyentuh tipe produsen sama sekali.

---

## 5. Embedding interface

### Di dalam interface: menyusun kontrak

```go
type ReadCloser interface {
    Reader
    Closer
}
```

Sejak Go 1.14, method yang sama dari dua interface yang di-embed boleh tumpang tindih (misalnya dua interface sama-sama punya `Close() error`), asalkan signature-nya identik.

### Di dalam struct: override sebagian

Meng-embed **interface** di dalam struct membuat struct itu otomatis memenuhi interface tersebut. Semua method diteruskan ke nilai yang di-embed, dan kamu cukup menulis method yang ingin diubah:

```go
type countingConn struct {
    net.Conn          // semua method net.Conn diteruskan
    read atomic.Int64
}

func (c *countingConn) Read(p []byte) (int, error) { // hanya Read yang di-override
    n, err := c.Conn.Read(p)
    c.read.Add(int64(n))
    return n, err
}
```

`*countingConn` adalah `net.Conn` yang utuh (`Close`, `SetDeadline`, `LocalAddr`, ... semua jalan), padahal kamu hanya menulis satu method. Pola ini dipakai untuk metrics, logging, dan rate limiting.

Dua jebakan:

1. **Interface yang di-embed bernilai nil.** `countingConn{}` tanpa `Conn` lolos compile, tapi memanggil `Close()` akan panic dengan nil pointer dereference. Isi field-nya lewat constructor.
2. **Kemampuan tersembunyi hilang.** Struct pembungkus hanya punya method dari interface yang di-embed. Kalau nilai aslinya juga memenuhi interface lain (misalnya `*net.TCPConn` punya `ReadFrom` untuk zero-copy, atau `ResponseWriter` asli punya `Flush`), pembungkusnya **tidak**. Ini dibahas di bagian 8.

### Embed interface di struct untuk fake parsial di test

```go
type fakeStore struct {
    storage.Store // interface besar dari library; nil
    user User
}

func (f fakeStore) GetUser(ctx context.Context, id int64) (User, error) { return f.user, nil }
```

Fake ini memenuhi interface besar dengan satu method saja. Method lain akan panic kalau terpanggil, yang justru berguna: test langsung gagal kalau kode memanggil sesuatu yang tidak kamu duga. Gunakan seperlunya; kalau sering butuh ini, mungkin interface konsumennya terlalu besar.

---

## 6. Adapter func type dan middleware

`http.HandlerFunc` menunjukkan pola umum: **interface satu method + tipe fungsi dengan method yang memanggil dirinya sendiri**. Dengan pola ini, kedua bentuk bisa dipakai:

```go
mux.Handle("/a", &myHandler{db: db})                  // struct (punya state)
mux.Handle("/b", http.HandlerFunc(func(w, r) { ... })) // fungsi (ringan)
mux.HandleFunc("/c", func(w, r) { ... })               // helper yang melakukan konversi
```

Kamu akan menemukan pola yang sama di banyak library: adapter `RoundTripperFunc` untuk `http.RoundTripper` (sering ditulis sendiri di test untuk memalsukan klien HTTP), `xxx.HandlerFunc` di router pihak ketiga, dan sebagainya. Kebalikannya juga ada: `sort.Slice` menerima fungsi `less` alih-alih meminta kamu mengimplementasikan `sort.Interface`.

### Middleware

Middleware HTTP adalah fungsi `func(http.Handler) http.Handler`: menerima handler, mengembalikan handler baru yang membungkusnya.

```go
func Logging(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        start := time.Now()
        next.ServeHTTP(w, r)
        log.Printf("%s %s %v", r.Method, r.URL.Path, time.Since(start))
    })
}
```

Urutan pembungkusan penting:

```
Chain(h, A, B, C)  =  A(B(C(h)))

request ──► A ──► B ──► C ──► h
response ◄── A ◄── B ◄── C ◄──┘
```

Middleware pertama di daftar adalah lapisan **terluar**: ia melihat request paling awal dan response paling akhir. Recovery dan logging biasanya paling luar; auth di dalamnya.

### Kapan cukup pakai tipe fungsi saja?

Jika "interface" kamu hanya punya satu method dan tidak ada implementasi yang butuh state, sering lebih sederhana meminta **tipe fungsi** langsung: `func(ctx context.Context) time.Time` alih-alih interface `Clock`. Pemanggil cukup mengoper `time.Now`. Pilih interface jika implementasinya cenderung punya state atau jika kamu ingin bisa menambah interface opsional nanti.

---

## 7. Testability tanpa library mock

Dengan interface kecil di sisi konsumen, ada beberapa cara membuat test double yang semuanya hanya stdlib:

### a. Fake berbasis map/slice

```go
type memStore struct {
    mu    sync.Mutex
    users map[int64]User
}

func (m *memStore) GetUser(_ context.Context, id int64) (User, error) {
    m.mu.Lock()
    defer m.mu.Unlock()
    u, ok := m.users[id]
    if !ok {
        return User{}, ErrNotFound
    }
    return u, nil
}
```

Cocok untuk test yang butuh perilaku realistis (simpan lalu baca).

### b. Func field: satu tipe untuk semua skenario

```go
type senderFunc func(ctx context.Context, to, subject, body string) error

func (f senderFunc) Send(ctx context.Context, to, subject, body string) error {
    return f(ctx, to, subject, body)
}

// di test:
var got []string
s := senderFunc(func(_ context.Context, to, _, _ string) error {
    got = append(got, to)
    return nil
})
```

Setiap test menentukan perilakunya sendiri (sukses, gagal, mencatat argumen) tanpa membuat tipe baru. Ini adapter func type dari bagian 6, dipakai di test.

### c. httptest untuk dependency HTTP

Untuk klien API eksternal, jangan mock `http.Client`. Jalankan server palsu sungguhan dengan `httptest.NewServer` dan arahkan base URL klien ke sana. Yang dites adalah perilaku HTTP yang sebenarnya.

### Kenapa tidak generator mock?

Boleh, dan di tim besar kadang berguna. Tapi mock hasil generate cenderung membuat test **mengunci implementasi** ("harus memanggil `GetUser` tepat sekali dengan argumen ini, lalu `Save`"), sehingga refactor kecil membuat banyak test merah walau perilakunya benar. Fake menguji **hasil**; mock menguji **langkah**. Mulai dari fake.

---

## 8. Interface opsional: upgrade lewat type assertion

Bagaimana menambah kemampuan baru ke interface yang sudah dipakai ribuan tipe, tanpa merusak mereka? Go menjawab dengan **interface opsional**: fungsi menerima interface kecil, lalu **mengecek** apakah nilainya juga memenuhi interface lain yang lebih kuat.

### Contoh stdlib: `io.Copy`

Di `io/io.go`:

```go
if wt, ok := src.(WriterTo); ok {
    return wt.WriteTo(dst)       // sumber tahu cara menulis dirinya dengan efisien
}
if rf, ok := dst.(ReaderFrom); ok {
    return rf.ReadFrom(src)      // tujuan tahu cara membaca dengan efisien
}
// fallback: loop Read/Write dengan buffer 32 KB
```

Karena itu `io.Copy(tcpConn, file)` di Linux bisa memakai `sendfile` (zero-copy di kernel): `*net.TCPConn` mengimplementasikan `ReaderFrom`. Kode pemanggil tidak berubah sama sekali.

```go
type sumber struct{ s string }

func (s sumber) Read(p []byte) (int, error) { return 0, io.EOF }
func (s sumber) WriteTo(w io.Writer) (int64, error) {
    fmt.Println("WriteTo dipakai")
    n, err := io.WriteString(w, s.s)
    return int64(n), err
}

n, _ := io.Copy(os.Stdout, sumber{"halo\n"})
fmt.Println(n)
```

Output:

```
WriteTo dipakai
halo
5
```

Contoh lain di stdlib:

| Interface dasar | Interface opsional | Dipakai oleh |
|---|---|---|
| `http.ResponseWriter` | `http.Flusher`, `http.Hijacker` | SSE/streaming, WebSocket |
| `io.Reader` | `io.WriterTo` | `io.Copy` |
| `io.Writer` | `io.ReaderFrom`, `io.StringWriter` | `io.Copy`, `io.WriteString` |
| `fs.FS` | `fs.ReadFileFS`, `fs.StatFS`, `fs.ReadDirFS` | `fs.ReadFile`, `fs.Stat` |
| `driver.Conn` | `driver.ConnBeginTx`, `driver.QueryerContext` | `database/sql` |
| `error` | `Unwrap() error`, `Is(error) bool` | `errors.Is`, `errors.As` |

(Catatan: `http.NewRequest` mengisi `ContentLength` dengan type switch ke tipe **konkret** `*bytes.Buffer`, `*bytes.Reader`, `*strings.Reader`, bukan lewat interface. Jadi reader buatanmu tidak akan mendapat `ContentLength` otomatis.)

### Jebakan besar: pembungkus menyembunyikan kemampuan

Middleware logging yang umum ditulis seperti ini:

```go
type logRW struct {
    http.ResponseWriter
    status int
}

func (l *logRW) WriteHeader(c int) { l.status = c; l.ResponseWriter.WriteHeader(c) }
```

`logRW` hanya punya method `http.ResponseWriter`. Walaupun `ResponseWriter` asli mendukung `Flush`, pembungkusnya tidak:

```go
var w http.ResponseWriter = &logRW{ResponseWriter: httptest.NewRecorder()}
_, ok := w.(http.Flusher)
fmt.Println(ok)
fmt.Println(http.NewResponseController(w).Flush())
```

Output:

```
false
feature not supported
```

Gejala di production: endpoint Server-Sent Events atau streaming tidak pernah mengirim data sampai handler selesai, **hanya ketika middleware logging dipasang**. WebSocket gagal upgrade karena `Hijacker` hilang.

Dua perbaikan:

1. **Teruskan interface opsional secara eksplisit**:

   ```go
   func (l *logRW) Flush() {
       if f, ok := l.ResponseWriter.(http.Flusher); ok {
           f.Flush()
       }
   }
   ```

2. **Sediakan `Unwrap()`** (Go 1.20+). `http.ResponseController` akan membuka lapisan pembungkus sampai menemukan yang mendukung fitur:

   ```go
   func (l *logRW) Unwrap() http.ResponseWriter { return l.ResponseWriter }

   http.NewResponseController(w).Flush() // sekarang <nil>
   ```

   Handler modern sebaiknya memakai `http.NewResponseController(w)` daripada type assertion langsung `w.(http.Flusher)`.

Masalahnya: meneruskan `Flush` dengan cara pertama membuat pembungkus **selalu** terlihat seperti `Flusher`, walaupun yang asli tidak. Untuk kombinasi lengkap (Flusher × Hijacker × ReaderFrom ...), library seperti `httpsnoop` membuat tipe pembungkus untuk setiap kombinasi. Dengan `Unwrap` + `ResponseController`, masalah ini jauh lebih sederhana.

### Merancang interface opsional sendiri

Pola ini juga cara terbaik **mengembangkan** interface publik milikmu tanpa breaking change:

```go
type Storage interface {
    Get(ctx context.Context, key string) ([]byte, error)
}

// Ditambahkan di v1.3. Implementasi lama tetap valid.
type BatchGetter interface {
    GetMany(ctx context.Context, keys []string) (map[string][]byte, error)
}

func GetMany(ctx context.Context, s Storage, keys []string) (map[string][]byte, error) {
    if bg, ok := s.(BatchGetter); ok {
        return bg.GetMany(ctx, keys) // jalur cepat
    }
    out := make(map[string][]byte, len(keys)) // fallback lambat tapi benar
    for _, k := range keys {
        v, err := s.Get(ctx, k)
        if err != nil {
            return nil, err
        }
        out[k] = v
    }
    return out, nil
}
```

Aturannya: jalur opsional dan fallback harus memberi **hasil yang sama**. Interface opsional hanya boleh mengubah performa atau efisiensi, bukan makna.

---

## 9. Rangkuman jebakan production

| Gejala | Penyebab | Solusi |
|---|---|---|
| Test butuh database/Docker untuk logika sederhana | Fungsi menerima tipe konkret | Terima interface kecil di sisi konsumen |
| Mock dengan 20 method, test rapuh saat refactor | Interface besar di sisi produsen + mock generator | Interface 1–3 method di konsumen + fake |
| "Go to definition" selalu berhenti di interface | Interface pollution, satu implementasi | Kembalikan struct; hapus interface yang tidak perlu |
| Import cycle antar package | Konsumen meng-import produsen untuk interface-nya | Definisikan interface di konsumen |
| Menambah method merusak pengguna library | Mengubah interface publik | Tambah interface opsional baru |
| SSE/streaming tidak flush, WebSocket gagal | Pembungkus `ResponseWriter` menyembunyikan `Flusher`/`Hijacker` | `Unwrap()` + `http.NewResponseController` |
| Panic nil pointer di method yang tidak di-override | Interface di-embed di struct tapi tidak diisi | Isi lewat constructor; validasi |
| Urutan middleware tidak sesuai harapan | Salah memahami urutan pembungkusan | Ingat: pertama di daftar = lapisan terluar |

---

## 10. Checklist best practice

1. **Terima interface, kembalikan struct.** Pengecualian: `error`, dan beberapa implementasi yang dipilih saat runtime.
2. **Definisikan interface di package konsumen**, sering kali tidak diekspor.
3. **Kecil**: 1–3 method. Gabungkan lewat embedding bila perlu.
4. **Temukan, jangan rancang di awal.** Buat interface saat ada implementasi kedua, kebutuhan memutus dependency, atau kebutuhan test.
5. **Fake sebelum mock.** Pakai map, func adapter, dan `httptest`.
6. **Pakai adapter func type** (`XxxFunc`) untuk interface satu method yang sering diimplementasikan dengan fungsi.
7. **Pembungkus wajib sadar interface opsional.** Sediakan `Unwrap()` untuk `ResponseWriter`; teruskan `Flush`/`ReadFrom` bila relevan.
8. **Kembangkan interface publik dengan interface opsional**, bukan menambah method.
9. **Tambahkan `var _ I = (*T)(nil)`** untuk tipe yang sengaja memenuhi interface penting (topik sebelumnya).

---

## Ringkasan

- Interface yang baik itu **kecil** dan ditulis oleh **pihak yang memakainya**.
- "Accept interfaces, return structs" memberi fleksibilitas ke pemanggil sekaligus kebebasan ke produsen untuk berkembang.
- Interface pollution (interface untuk setiap struct, satu implementasi) menambah biaya tanpa manfaat. Temukan interface saat dibutuhkan, jangan merancangnya di awal.
- Embedding interface di interface menyusun kontrak; di struct, ia memungkinkan override sebagian, tapi menyembunyikan interface opsional milik nilai yang dibungkus.
- Adapter func type (`http.HandlerFunc`) membuat fungsi biasa memenuhi interface. Middleware adalah `func(Handler) Handler`, dan yang pertama di daftar adalah lapisan terluar.
- Interface kecil membuat test mudah: fake berbasis map, func adapter, `httptest`, tanpa library mock.
- Interface opsional (`io.WriterTo`, `http.Flusher`, `fs.ReadFileFS`) memungkinkan upgrade perilaku lewat type assertion, dan menjadi cara aman mengembangkan interface publik.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
