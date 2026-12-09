# Interview: Sentinel vs Custom Type vs Opaque Error

Pertanyaan desain error biasanya muncul di interview backend tingkat mid ke atas, sering dalam bentuk "ceritakan bagaimana kamu menangani error di service terakhirmu" atau "review handler ini". Interviewer ingin melihat apakah kamu punya **sistem**: di mana error lahir, bagaimana ia diterjemahkan, siapa yang mencatatnya, dan apa yang dilihat klien. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan perbedaan sentinel error, custom error type, dan opaque error. Kapan memakai masing-masing?

<details><summary>Lihat jawaban</summary>

- **Sentinel**: variabel tetap (`io.EOF`, `sql.ErrNoRows`, `ErrNotFound`), dicek dengan `errors.Is`. Untuk kondisi diskrit yang sering dicek pemanggil. Tidak membawa data.
- **Custom type**: struct yang mengimplementasikan `error` (`*fs.PathError`, `*ValidationError`), dicek dengan `errors.As`. Untuk saat pemanggil butuh data. Coupling paling tinggi karena tipe dan field-nya jadi API.
- **Opaque**: pemanggil tidak diberi akses ke detail, hanya tahu "gagal", atau menanyakan perilaku lewat interface kecil (`Timeout() bool`). Coupling paling rendah.

Poin senior: semuanya adalah API publik begitu diekspor. Mulai dari opaque, naik ke sentinel atau tipe hanya jika ada pemanggil yang benar-benar perlu bercabang.

</details>

### Kenapa `io.EOF` tidak boleh dibungkus oleh implementasi `io.Reader`?

<details><summary>Lihat jawaban</summary>

Kontrak `io.Reader` menyatakan `Read` mengembalikan `io.EOF` itu sendiri saat input habis. Banyak kode (termasuk di stdlib dan library lama) memeriksanya dengan `err == io.EOF`, bukan `errors.Is`. Membungkusnya akan membuat loop baca menganggap EOF sebagai kegagalan. Di luar implementasi `Reader`, pemeriksa sebaiknya tetap memakai `errors.Is`.

Tambahan: `io.EOF` adalah **sinyal**, bukan kegagalan, jadi tidak perlu di-log. Dan `Read` boleh mengembalikan `n > 0` bersamaan dengan `io.EOF`, jadi proses byte-nya dulu sebelum memeriksa error.

</details>

### Di lapisan mana error diterjemahkan menjadi status HTTP? Bagaimana dengan `sql.ErrNoRows`?

<details><summary>Lihat jawaban</summary>

Dua terjemahan di dua tempat:

1. **Repository** menerjemahkan error teknologi ke error domain: `sql.ErrNoRows` → `ErrNotFound`, unique violation → `ErrConflict`, sisanya dibungkus opaque. Tujuannya supaya lapisan atas tidak bergantung pada `database/sql` atau driver tertentu.
2. **Handler** (lewat satu fungsi `writeError`) menerjemahkan error domain ke status HTTP, body, dan log.

Service tidak menerjemahkan ulang. Ia menambah konteks bisnis dengan `%w` dan melahirkan error domain baru jika aturan bisnis dilanggar. Karena service tidak tahu HTTP, ia bisa dipakai ulang dari gRPC, CLI, atau worker.

</details>

### Apa masalahnya "log lalu return" di setiap lapisan?

<details><summary>Lihat jawaban</summary>

Satu kegagalan tercatat N kali. Akibatnya: alert error rate menggelembung, korelasi sulit karena baris-baris itu tersebar di antara log request lain, dan biaya log naik. Prinsipnya: tangani error **tepat sekali**. Kembalikan, **atau** log dan telan, **atau** ubah jadi respons. Log di lapisan paling atas sudah memuat seluruh rantai konteks karena setiap lapisan membungkus.

Pengecualian yang sah: lapisan yang **menelan** error (misalnya gagal kirim email notifikasi yang tidak boleh menggagalkan checkout) wajib me-log-nya, karena setelah itu tidak ada yang tahu.

</details>

### Bolehkah error domain menyimpan status code HTTP?

<details><summary>Lihat jawaban</summary>

Bisa, dan untuk aplikasi kecil sering praktis. Tapi itu membuat logika bisnis tahu tentang satu transport. Begitu service dipakai dari gRPC atau consumer antrean, angka 404/409 tidak relevan. Alternatif yang lebih tahan lama: error domain membawa **kategori** (`KindNotFound`, `KindConflict`, `KindInvalid`) atau sentinel, lalu setiap transport punya tabel terjemahannya sendiri. Jawaban yang baik menyebut trade-off ini, bukan dogma.

</details>

### Apa itu "memeriksa perilaku, bukan tipe"? Beri contoh.

<details><summary>Lihat jawaban</summary>

Alih-alih `errors.As(err, &urlErr)` lalu `errors.As(err, &pgErr)` lalu `errors.As(err, &redisErr)`, cukup tanyakan `interface{ Timeout() bool }`. Karena Go memakai structural typing, interface ini tidak perlu diimpor dari package mana pun. `*url.Error`, `*net.OpError`, dan `context.DeadlineExceeded` semuanya memenuhinya. Package retry jadi tidak bergantung pada semua library itu.

Catatan: `net.Error.Temporary()` deprecated sejak Go 1.18 karena maknanya ambigu. Untuk error sendiri, definisikan perilaku yang eksplisit seperti `Retryable() bool`.

</details>

### Bagaimana merancang error validasi untuk form dengan banyak field?

<details><summary>Lihat jawaban</summary>

Satu tipe pengumpul, misalnya `*ValidationError{Fields []FieldViolation}`, dengan `Add(field, pesan)` dan `Err() error` yang mengembalikan `nil` literal jika kosong. Handler memeriksa dengan `errors.As`, mengembalikan 400/422, dan merender `Fields` ke JSON. Pesan per field ditujukan untuk pengguna akhir, jadi boleh lebih ramah daripada pesan error internal.

Alternatifnya `errors.Join` dari banyak `*FieldError`. Lebih ringan, tapi handler harus menelusuri pohon untuk mengumpulkan semua field, karena `errors.As` hanya mengambil yang pertama.

</details>

### Kenapa body respons 500 tidak boleh berisi `err.Error()`?

<details><summary>Lihat jawaban</summary>

Pesan error internal sering memuat nama tabel, nama constraint, potongan query, host internal, bahkan data pengguna lain. Itu kebocoran informasi yang membantu penyerang. Klien juga tidak bisa melakukan apa pun dengan informasi itu. Body 5xx cukup generik (plus request ID untuk korelasi), dan detailnya hanya di log.

Untuk 4xx, pesan yang ditujukan ke pengguna boleh dikirim, tapi sebaiknya pesan yang **sengaja** ditulis untuk klien (field validasi, kode stabil), bukan `err.Error()` mentah dari rantai wrapping.

</details>

### Bagaimana memperlakukan `context.Canceled` di handler?

<details><summary>Lihat jawaban</summary>

Biasanya berarti klien menutup koneksi (tab ditutup, timeout di load balancer). Itu bukan kegagalan server, jadi jangan dihitung sebagai 500 dan jangan di-log di level error. Banyak tim memakai status 499 (konvensi nginx) untuk metrik. `context.DeadlineExceeded` berbeda: deadline yang ditetapkan server terlewati, biasanya karena dependensi lambat, jadi 504 dan layak diperhatikan. Syaratnya, setiap lapisan mempertahankan identitas error context dengan `%w`.

</details>

---

## Tebak Output

### Soal 1

```go
type ValidationError struct{ Fields []string }
func (e *ValidationError) Error() string { return "validasi gagal" }

func Validate(nama string) *ValidationError {
    if nama == "" {
        return &ValidationError{Fields: []string{"nama"}}
    }
    return nil
}

var err error = Validate("Budi")
fmt.Println(err != nil, err)
```

<details><summary>Lihat jawaban</summary>

```
true validasi gagal
```

`Validate` mengembalikan `*ValidationError` nil. Saat di-assign ke `error`, interface-nya bertipe `*ValidationError` dengan nilai nil, sehingga tidak sama dengan `nil`. `fmt.Println` memanggil `Error()` yang kebetulan tidak menyentuh field, jadi tidak panic. Perbaikan: kembalikan `error`, bukan pointer konkret.

</details>

### Soal 2

```go
type tmo bool
func (t tmo) Error() string { return "tmo" }
func (t tmo) Timeout() bool { return bool(t) }

var to interface{ Timeout() bool }
j := errors.Join(tmo(false), tmo(true))
fmt.Println(errors.As(j, &to), to.Timeout())
```

<details><summary>Lihat jawaban</summary>

```
true false
```

`errors.As` berhenti di simpul **pertama** yang tipenya memenuhi interface, yaitu `tmo(false)`. Simpul kedua yang timeout sungguhan tidak pernah dilihat. Untuk keputusan "adakah yang timeout?", telusuri semua simpul.

</details>

### Soal 3

```go
rows, err := db.Query("SELECT 1 WHERE 1 = 0")
fmt.Println(err, rows.Next(), rows.Err())

var n int
err = db.QueryRow("SELECT 1 WHERE 1 = 0").Scan(&n)
fmt.Println(err == sql.ErrNoRows)
```

<details><summary>Lihat jawaban</summary>

```
<nil> false <nil>
true
```

`Query` untuk hasil kosong **tidak** mengembalikan error: kamu hanya mendapat `rows` yang langsung habis. `sql.ErrNoRows` hanya dikembalikan oleh `Scan` pada `QueryRow`. Mengecek `ErrNoRows` setelah `Query` adalah dead code yang sering ditemukan di code review.

</details>

### Soal 4

```go
var ErrA = errors.New("not found")
var ErrB = errors.New("not found")
fmt.Println(ErrA == ErrB, errors.Is(ErrA, ErrB), ErrA.Error() == ErrB.Error())
```

<details><summary>Lihat jawaban</summary>

```
false false true
```

Setiap `errors.New` membuat pointer baru, jadi identitasnya berbeda walau pesannya sama. Ini jebakan sentinel terduplikasi: `repo.ErrNotFound` dan `service.ErrNotFound` yang tidak saling mengenal, sehingga handler yang hanya mengecek salah satunya mengembalikan 500 untuk sebagian endpoint.

</details>

---

## Live Coding

### Review dan perbaiki handler ini

```go
func (h *Handler) GetUser(w http.ResponseWriter, r *http.Request) {
    id, _ := strconv.Atoi(r.PathValue("id"))
    u, err := h.repo.ByID(r.Context(), id)
    if err != nil {
        log.Printf("error: %v", err)
        if err == sql.ErrNoRows {
            http.Error(w, "user not found", 404)
        }
        http.Error(w, err.Error(), 500)
    }
    json.NewEncoder(w).Encode(u)
}
```

<details><summary>Lihat jawaban</summary>

Masalah yang perlu disebut:

1. Error `Atoi` diabaikan, jadi `id=abc` menjadi 0 dan query tetap jalan.
2. `err == sql.ErrNoRows` gagal jika repository membungkus. Lebih penting lagi, handler bergantung pada `database/sql`.
3. Tidak ada `return` setelah `http.Error`, sehingga untuk 404 ada **dua** penulisan respons (superfluous `WriteHeader`), lalu `Encode` menulis lagi.
4. `err.Error()` bocor ke klien di 500.
5. Log untuk semua error termasuk 404, dan tanpa konteks request.
6. Tidak ada `Content-Type: application/json`.

Versi perbaikan:

```go
func (h *Handler) GetUser(w http.ResponseWriter, r *http.Request) {
    id, err := strconv.Atoi(r.PathValue("id"))
    if err != nil || id <= 0 {
        var v ValidationError
        v.Add("id", "harus bilangan bulat positif")
        h.writeError(w, r, v.Err())
        return
    }
    u, err := h.users.ByID(r.Context(), id) // repo sudah menerjemahkan ke ErrNotFound
    if err != nil {
        h.writeError(w, r, err)
        return
    }
    writeJSON(w, http.StatusOK, u)
}

func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
    code := StatusHTTP(err)
    resp := ErrorResponse{Error: http.StatusText(code)}
    var ve *ValidationError
    if errors.As(err, &ve) {
        resp.Fields = ve.Fields
    }
    if code >= 500 {
        h.log.ErrorContext(r.Context(), "request gagal",
            "method", r.Method, "path", r.URL.Path, "err", err)
    }
    writeJSON(w, code, resp)
}
```

</details>

### Tulis fungsi retry dengan backoff yang hanya mengulang error yang bisa diulang dan menghormati context

<details><summary>Lihat jawaban</summary>

```go
func Retry(ctx context.Context, attempts int, base time.Duration, op func(context.Context) error) error {
    var err error
    for i := range attempts {
        if err = op(ctx); err == nil {
            return nil
        }
        if !BisaDiulang(err) {
            return err // permanen: jangan buang waktu
        }
        if i == attempts-1 {
            break
        }
        delay := base << i // 1x, 2x, 4x, ...
        select {
        case <-time.After(delay):
        case <-ctx.Done():
            return errors.Join(err, ctx.Err())
        }
    }
    return fmt.Errorf("menyerah setelah %d percobaan: %w", attempts, err)
}
```

Yang dicari interviewer:

- Keputusan retry berbasis **perilaku** (`BisaDiulang`), bukan daftar tipe konkret.
- Menghormati `ctx.Done()` saat menunggu, dan tidak menunggu setelah percobaan terakhir.
- Error terakhir tetap bisa diperiksa (`%w`), dan error context digabung, bukan menggantikan.
- Bonus: menyebut jitter (acak sebagian delay) untuk menghindari thundering herd, dan batas maksimum delay.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Arsitektur, bukan sintaks.** Gambar tiga kotak (handler, service, repository) dan tunjukkan di mana error lahir, diterjemahkan, dan dicatat. Ini lebih meyakinkan daripada hafalan API.
- **Kesadaran coupling.** Sebutkan bahwa setiap sentinel dan tipe yang diekspor adalah API, dan bahwa `sql.ErrNoRows` tidak boleh sampai ke handler.
- **Operasional.** Kandidat senior bicara tentang log yang tidak duplikat, metrik error yang jujur (499 bukan 500), dan body yang tidak membocorkan detail.

**Red flag yang harus dihindari:**

- Membandingkan `err.Error()` dengan string, atau `strings.Contains(err.Error(), "duplicate key")` di handler.
- Status code di-hardcode di repository.
- "Saya log di setiap lapisan supaya aman."
- `http.Error(w, err.Error(), 500)`.
- Mengembalikan pointer konkret (`*ValidationError`) dari fungsi validasi.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari klasifikasi: "Ada tiga gaya: sentinel, tipe, opaque. Saya pilih berdasarkan apa yang dibutuhkan pemanggil."
2. Tunjukkan alurnya: "Repository menerjemahkan, service menambah konteks, handler memetakan ke HTTP di satu fungsi."
3. Tutup dengan operasional: "Log sekali di handler untuk 5xx, body generik, `context.Canceled` jadi 499."

**Pertanyaan balik yang bagus:** "Apakah API kalian punya kode error stabil untuk klien, atau klien membaca pesan?" dan "Bagaimana kalian membedakan error yang di-alert dari yang sekadar dicatat?" Keduanya menunjukkan kamu memikirkan error sebagai bagian dari kontrak dan operasional, bukan hanya kode.
