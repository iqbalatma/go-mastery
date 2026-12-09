# Interview: context.Value: Kapan Boleh, Kapan Dosa

Pertanyaan tentang `context.Value` jarang menguji sintaks. Yang diuji adalah **penilaian desain**: apakah kamu tahu kapan menolak memakainya. Kandidat junior biasanya menjawab "untuk menyimpan data request". Kandidat senior bisa menjelaskan mekanisme lookup, tabrakan key, dan memberi contoh konkret kapan value di context membuat kode lebih buruk. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kapan context.Value boleh dipakai?

<details><summary>Lihat jawaban</summary>

Untuk data **request-scoped** yang **melintasi batas API dan proses**, dan yang **tidak mengubah hasil** fungsi: request/correlation ID, trace span, principal yang sudah terautentikasi. Ujiannya: kalau value hilang, apakah fungsi tetap melakukan tugas utamanya dengan benar? Untuk request ID, ya (hanya log kurang lengkap). Untuk koneksi database, tidak, berarti itu dependency.

Dokumentasi resmi: "Use context Values only for request-scoped data that transits processes and APIs, not for passing optional parameters to functions."

</details>

### Kenapa key harus bertipe unexported? Kenapa string tidak boleh?

<details><summary>Lihat jawaban</summary>

`Value` membandingkan key dengan `==`, yang memperhitungkan tipe dinamis dan nilai. Key bertipe `string` bisa dibuat oleh package mana pun, sehingga dua package yang sama-sama memakai `"user"` saling menimpa atau membaca value yang bukan miliknya, dan bisa menjadi celah keamanan. Dengan tipe unexported (`type ctxKey int`), hanya package itu yang bisa membuat key yang sama. Staticcheck SA1029 memperingatkan pemakaian tipe bawaan sebagai key.

</details>

### Bagaimana Value mencari key? Berapa biayanya?

<details><summary>Lihat jawaban</summary>

Setiap `WithValue` membuat `valueCtx{parent, key, val}`. Pencarian berjalan dari context paling bawah ke atas, lapis demi lapis, sampai key ditemukan atau sampai Background. Ini linked list, jadi O(kedalaman). Lapisan `WithCancel`/`WithTimeout` ikut dilewati.

Untuk request biasa (kedalaman belasan) biayanya puluhan nanodetik. Masalah muncul jika value ditambahkan di dalam loop (kedalaman tumbuh tanpa batas, loop menjadi O(n²)) atau dibaca di hot path dengan context yang sangat dalam. Untuk banyak value, simpan satu struct di bawah satu key. Setiap `WithValue` juga satu alokasi.

</details>

### Kenapa dependency seperti *sql.DB atau logger tidak boleh di context?

<details><summary>Lihat jawaban</summary>

1. **Signature berbohong.** Fungsi butuh database tapi tidak terlihat di parameter atau struct-nya.
2. **Tanpa type safety.** Kesalahan hanya ketahuan saat runtime (type assertion gagal atau panic).
3. **Test sulit.** Test harus tahu key rahasia untuk menyiapkan context.
4. **Gagal diam-diam.** Middleware yang lupa menyisipkan dependency di satu route baru membuat route itu panic di production.

Dependency diinjeksi lewat constructor ke struct. Untuk logger, pola yang lebih bersih adalah logger sebagai dependency, dan `slog.Handler` yang mengambil atribut (request ID, user ID) dari ctx saat `InfoContext(ctx, ...)`.

</details>

### Apa yang salah dengan memakai context untuk parameter opsional?

<details><summary>Lihat jawaban</summary>

Value yang mengubah perilaku fungsi adalah parameter, dan parameter harus terlihat. `ctx = WithValue(ctx, includeDeletedKey{}, true)` membuat `repo.List(ctx)` mengembalikan data berbeda tanpa ada yang terlihat di pemanggilan. Value itu juga ikut terbawa ke **semua** pemanggilan di bawahnya, termasuk yang tidak dimaksudkan. Tulis sebagai parameter atau struct opsi.

</details>

### Kenapa context tidak disimpan di struct? Apa pengecualiannya?

<details><summary>Lihat jawaban</summary>

Context mewakili lifetime satu operasi, sedangkan struct seperti service hidup lebih lama dan dipakai banyak request bersamaan. Context di field akan dipakai untuk request yang salah atau setelah batal, tidak bisa diberi deadline per pemanggilan, dan menyembunyikan fakta bahwa method bisa dibatalkan.

Pengecualian: struct yang lifetime-nya sama dengan satu operasi. `http.Request` menyimpan context (dan alasan historis: `Request` ada sebelum package context, jadi `WithContext` ditambahkan demi kompatibilitas). Objek seperti iterator/stream per pemanggilan juga boleh memegang context internalnya.

</details>

### Middleware auth menyimpan user di context. Apa yang harus diperhatikan dari sisi keamanan?

<details><summary>Lihat jawaban</summary>

- **Key unexported dan hanya middleware auth yang menulis.** Ekspor fungsi `UserFrom`, jangan ekspor fungsi/key untuk menulis secara bebas (kecuali untuk test, dengan pertimbangan).
- **Gagal tertutup.** `u, ok := UserFrom(ctx); if !ok { deny }`. Jangan pernah memakai zero value `User{}` sebagai user default.
- **Simpan nilai, bukan pointer yang bisa diubah**, atau pastikan tidak ada yang memutasinya.
- **Value dari client harus divalidasi** sebelum masuk context. User ID dari header tanpa verifikasi bukan "user terautentikasi".

</details>

### Handler di bawah middleware menambahkan value ke context. Bisakah middleware membacanya setelah next.ServeHTTP?

<details><summary>Lihat jawaban</summary>

Tidak. Handler membuat context turunan, dan middleware masih memegang induknya. Context immutable: value hanya mengalir ke bawah. Kalau middleware memang butuh informasi dari handler (misalnya logging ingin tahu user ID), polanya adalah middleware menyisipkan **pointer ke struct wadah** sebelum memanggil next, dan handler mengisi wadah itu. Ini pengecualian yang disengaja dan harus didokumentasikan, karena memperkenalkan state yang bisa diubah ke dalam context.

</details>

---

## Tebak Output

### Soal 1

```go
ctx := context.WithValue(context.Background(), "user", "budi (dari package auth)")
ctx = context.WithValue(ctx, "user", "admin (dari package audit)")
fmt.Println(ctx.Value("user"))
```

<details><summary>Lihat jawaban</summary>

`admin (dari package audit)`

Kedua package memakai key string yang sama. Lapisan terdekat yang menang, sehingga package auth "kehilangan" user-nya.

</details>

### Soal 2

```go
type ctxKey int
const keyRequestID ctxKey = 0

ctx := context.WithValue(context.Background(), keyRequestID, "req-1")
fmt.Println(ctx.Value(keyRequestID), ctx.Value(0), ctx.Value(ctxKey(0)))
```

<details><summary>Lihat jawaban</summary>

`req-1 <nil> req-1`

Literal `0` di `ctx.Value(0)` bertipe `int`, berbeda dari `ctxKey`. Key dibandingkan sebagai interface, jadi tipe dinamisnya harus sama.

</details>

### Soal 3

```go
type userKey struct{}
p := context.WithValue(context.Background(), userKey{}, "budi")
c := context.WithValue(p, userKey{}, "citra")
fmt.Println(p.Value(userKey{}), c.Value(userKey{}))
```

<details><summary>Lihat jawaban</summary>

`budi citra`

Turunan menutupi (shadowing) value induk untuk dirinya dan turunannya. Induk tidak berubah.

</details>

### Soal 4

```go
type kosong struct{}

func newKey() any { return new(kosong) }

k1, k2 := newKey(), newKey()
ctx := context.WithValue(context.Background(), k1, "milik k1")
fmt.Println(k1 == k2, ctx.Value(k2))
```

<details><summary>Lihat jawaban</summary>

`true milik k1`

Pointer ke variabel berukuran nol boleh sama menurut spesifikasi Go. Di implementasi saat ini, objek berukuran nol di heap semuanya berada di alamat yang sama (`runtime.zerobase`). Dua key yang tampak berbeda ternyata bertabrakan. Kalau memakai pointer sebagai key, tipenya harus punya ukuran bukan nol.

</details>

### Soal 5

```go
defer func() { fmt.Println("panic:", recover()) }()
ctx := context.WithValue(context.Background(), []string{"a"}, 1)
fmt.Println(ctx.Value("a"))
```

<details><summary>Lihat jawaban</summary>

`panic: key is not comparable`

Key harus comparable karena pencarian memakai `==`. `WithValue` memeriksanya di awal dan langsung panic, sebelum value pernah dicari. Key `nil` juga panic dengan pesan `nil key`.

</details>

---

## Live Coding

### Tulis middleware yang menyimpan user terautentikasi di context, beserta accessor-nya.

<details><summary>Lihat jawaban</summary>

```go
package auth

type ctxKey struct{}

type User struct {
    ID    int64
    Admin bool
}

func UserFrom(ctx context.Context) (User, bool) {
    u, ok := ctx.Value(ctxKey{}).(User)
    return u, ok
}

func Middleware(verify func(token string) (User, error), next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
        if !ok || tok == "" {
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return
        }
        u, err := verify(tok)
        if err != nil {
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return
        }
        ctx := context.WithValue(r.Context(), ctxKey{}, u)
        next.ServeHTTP(w, r.WithContext(ctx))
    })
}
```

Yang dicari interviewer:

- Key unexported, accessor dengan `(User, bool)`.
- Penulisan value hanya di middleware, tidak ada fungsi `WithUser` yang diekspor sembarangan.
- `next.ServeHTTP(w, r.WithContext(ctx))`, bukan lupa meneruskan request baru.
- Gagal tertutup: 401 dan `return`, `next` tidak dipanggil.
- Bonus: verifikasi token adalah dependency (dioper sebagai fungsi/interface), bukan diambil dari context.

</details>

### Review kode berikut. Apa masalahnya dan bagaimana memperbaikinya?

```go
type OrderService struct {
    ctx context.Context
}

func (s *OrderService) Create(o Order) error {
    db := s.ctx.Value("db").(*sql.DB)
    tx, _ := db.BeginTx(s.ctx, nil)
    ...
}
```

<details><summary>Lihat jawaban</summary>

Masalah:

1. **Context disimpan di struct.** Service dipakai banyak request, tapi ctx milik satu request. Setelah request pertama selesai, semua `Create` gagal dengan `context canceled`, atau memakai deadline dan value request yang salah.
2. **Dependency di context**, dengan **key string**, dan **type assertion satu nilai** yang panic jika value tidak ada.
3. Error `BeginTx` diabaikan.

Perbaikan:

```go
type OrderService struct {
    db *sql.DB
}

func NewOrderService(db *sql.DB) *OrderService { return &OrderService{db: db} }

func (s *OrderService) Create(ctx context.Context, o Order) error {
    tx, err := s.db.BeginTx(ctx, nil)
    if err != nil {
        return fmt.Errorf("begin tx: %w", err)
    }
    defer tx.Rollback() // no-op setelah Commit berhasil
    ...
    return tx.Commit()
}
```

Dependency lewat constructor, context lewat parameter pertama per pemanggilan.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Kemampuan berkata "jangan".** Pertanyaan "bagaimana menyimpan X di context?" sering jebakan. Jawaban terbaik kadang "X sebaiknya tidak di context, karena...".
- **Pemahaman mekanisme.** Menyebut linked list, O(kedalaman), dan perbandingan key berbasis tipe dinamis menunjukkan kamu paham kenapa aturan-aturannya ada.
- **Kesadaran keamanan.** Tabrakan key, validasi input sebelum masuk context, dan gagal tertutup.
- **Praktik observability.** Request ID dan trace span lewat context, dihubungkan ke logging dengan `slog` dan `InfoContext`.

**Red flag yang harus dihindari:**

- Memakai `string` sebagai key, atau tidak tahu kenapa itu salah.
- Menyimpan `*sql.DB`, config, atau client di context "supaya tidak perlu dioper".
- `ctx.Value(k).(T)` tanpa `ok` di luar accessor.
- Menyimpan context di field struct service.
- Menganggap context bisa dipakai untuk mengirim data dari handler kembali ke middleware.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari tujuan: "Value untuk data request-scoped yang melintasi API, seperti trace ID, yang tidak bisa ditambahkan sebagai parameter ke setiap library."
2. Beri aturan uji: "Kalau value hilang dan fungsi tetap benar, boleh. Kalau tidak, itu parameter atau dependency."
3. Tunjukkan polanya: "Key unexported, accessor `WithX`/`XFrom`, middleware yang memasang."
4. Tutup dengan biaya: "Lookup linear dan tanpa type safety, jadi gunakan secukupnya."

**Pertanyaan balik yang bagus:** "Bagaimana kalian menghubungkan request ID dengan log dan trace di semua service?" Jawabannya menunjukkan apakah tim memakai context untuk observability dengan disiplin, atau masih meneruskan ID secara manual.
