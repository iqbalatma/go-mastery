# Interview: Domain, Storage & HTTP API

Di interview backend level mid ke atas, pertanyaan "desain URL shortener" adalah klasik. Interviewer jarang peduli kamu hafal sintaks; mereka ingin melihat apakah kamu bisa menjelaskan **di mana** sebuah keputusan dibuat (handler, service, atau database), **kenapa**, dan apa trade-off-nya. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Bagaimana kamu membagi kode sebuah layanan HTTP di Go? Apakah selalu perlu handler, service, dan repository?

<details><summary>Lihat jawaban</summary>

Handler menerjemahkan HTTP ↔ domain (decode, auth, status code). Service berisi aturan bisnis. Repository/store berisi SQL dan menerjemahkan error database ke error domain. Dependensi hanya mengalir ke bawah, dan semua lapisan berbagi tipe domain.

Tapi lapisan hanya dibuat jika ada isinya. Method service yang hanya `return s.store.List(...)` adalah boilerplate. Di Linkpendek, `Create` lewat service (ada validasi dan retry), sedangkan `List` langsung ke store. Poin plus: sebutkan bahwa interface repository baru dibuat ketika ada konsumen yang butuh, misalnya implementasi kedua atau test double, bukan "karena clean architecture".

</details>

### Kenapa keunikan kode pendek harus dijamin oleh constraint UNIQUE, bukan oleh pengecekan di aplikasi?

<details><summary>Lihat jawaban</summary>

Pola "SELECT dulu, kalau tidak ada lalu INSERT" punya celah waktu (TOCTOU). Dua request bersamaan bisa sama-sama melihat "belum ada" lalu sama-sama INSERT. Hanya database yang melihat semua tulisan secara serial. Jadi: langsung INSERT, tangkap pelanggaran UNIQUE, dan terjemahkan menjadi `ErrConflict`. Prinsip yang sama berlaku untuk otorisasi: `DELETE ... WHERE code = ? AND owner_id = ?` dalam satu query.

</details>

### Bagaimana kamu memetakan error database ke HTTP status tanpa membuat handler bergantung pada driver database?

<details><summary>Lihat jawaban</summary>

Store menerjemahkan error driver ke error domain (`sql.ErrNoRows` → `ErrNotFound`, kode 2067/23505 → `ErrConflict`) dengan `%w`. Handler hanya mengenal error domain dan memetakannya di **satu** fungsi (`WriteError`) dengan `errors.Is`/`errors.As`. Error yang tidak dikenal menjadi 500 dengan pesan generik, dan detailnya dicatat di log, bukan dikirim ke klien. Dengan begitu mengganti SQLite ke Postgres hanya mengubah store.

</details>

### Kode pendek: acak atau berurutan dari ID? Bagaimana menangani tabrakan?

<details><summary>Lihat jawaban</summary>

- **Dari ID** (`base62(id)`): tidak pernah bentrok dan pendek, tapi bisa ditebak dan dienumerasi, serta membocorkan jumlah link.
- **Acak** (crypto/rand, base62, tanpa bias modulo): tidak bisa ditebak, tapi bisa bentrok. Dengan 7 karakter ada `62^7 ≈ 3,5 triliun` kemungkinan, jadi tabrakan jarang tapi pasti terjadi di skala besar.

Tangani tabrakan dengan retry terbatas: generate, INSERT, jika `ErrConflict` ulangi (misalnya maksimal 5 kali). Habis percobaan adalah masalah server (500 + alert), bukan 409. Alias kustom yang bentrok tidak di-retry: kembalikan 409 karena pengguna meminta nilai spesifik.

</details>

### 301 atau 302 untuk redirect URL shortener? Kapan 307/308?

<details><summary>Lihat jawaban</summary>

301 dan 308 di-cache browser secara default. Setelah itu klik tidak sampai ke server (analitik hilang) dan link tidak bisa diubah atau dihapus bagi browser yang sudah meng-cache. Ini fatal untuk link phishing yang harus segera dimatikan. 302 tidak di-cache kecuali ada header cache eksplisit, jadi pilihan aman default.

307/308 mempertahankan method dan body, penting untuk redirect POST/PUT (misalnya API yang pindah alamat). Link pendek selalu dibuka dengan GET, jadi perbedaan 302 vs 307 praktis tidak terasa. Jawaban yang matang menyebut jalan tengah: 301 dengan `Cache-Control: max-age` pendek.

</details>

### Kenapa OFFSET pagination bermasalah, dan bagaimana keyset pagination memperbaikinya?

<details><summary>Lihat jawaban</summary>

OFFSET N memaksa database berjalan melewati N baris (lambat di halaman jauh) dan tidak stabil: insert/delete di antara dua request membuat item tergeser, sehingga ada yang muncul dua kali atau terlewat.

Keyset memakai "lanjutkan setelah key terakhir": `WHERE id < ? ORDER BY id DESC LIMIT n`. Dengan index yang cocok (`(owner_id, id)`), database langsung melompat ke posisinya, dan data baru tidak menggeser halaman. Kekurangannya: tidak bisa lompat ke "halaman 37", dan urutan harus berdasarkan kolom (atau kombinasi kolom) yang unik.

</details>

### Kenapa cursor pagination sebaiknya opak? Apakah base64 cukup?

<details><summary>Lihat jawaban</summary>

Cursor opak mencegah klien membangun cursor sendiri, sehingga server bebas mengubah isinya (misalnya dari `id` ke `(created_at, id)`) tanpa merusak klien. Base64 hanya menyembunyikan secara kosmetik, bukan keamanan. Cukup jika isinya tidak sensitif dan tidak memberi akses baru (query tetap difilter `owner_id`). Jika cursor berisi data yang tidak boleh dipalsukan, tandatangani dengan HMAC. Cursor rusak adalah input tidak valid: 400, bukan 500.

</details>

### Bagaimana kamu menghitung klik di endpoint redirect yang menerima ribuan request per detik?

<details><summary>Lihat jawaban</summary>

Pertama, hindari *lost update*: jangan baca-tambah-tulis, pakai `UPDATE ... SET clicks = clicks + ?` yang atomik. Kedua, jangan membuat redirect menunggu satu tulisan per klik: kumpulkan di memori (map + mutex, atau atomic counter per kode), lalu flush per interval dalam satu transaksi. Flush harus swap map di bawah lock lalu menulis tanpa lock, mengembalikan batch ke antrian jika gagal, dan melakukan flush terakhir saat shutdown dengan context yang tidak ter-cancel.

Trade-off: crash mendadak kehilangan klik sejak flush terakhir. Untuk skala lebih besar: event ke antrian (Kafka/NATS) dan agregasi terpisah.

</details>

### Kenapa test end-to-end dengan SQLite file di t.TempDir() lebih disukai daripada mock repository di proyek seperti ini?

<details><summary>Lihat jawaban</summary>

Mock hanya menguji bahwa kode memanggil method tertentu, bukan bahwa SQL-nya benar, constraint-nya bekerja, atau pemetaan error-nya tepat. Bug paling umum (typo kolom, `rows.Close` lupa, UNIQUE tidak terdeteksi) lolos dari test dengan mock. SQLite di file sementara cepat (milidetik), terisolasi per test, dan dibersihkan otomatis. `:memory:` biasa dihindari karena setiap koneksi di pool mendapat database kosong yang berbeda.

Catatan jujur: jika production memakai Postgres, perilaku SQLite tidak identik (tipe, locking, pesan error). Untuk itu jalankan juga suite yang sama terhadap Postgres sungguhan di CI.

</details>

---

## Tebak Output

### Soal 1

```go
mux := http.NewServeMux()
mux.HandleFunc("GET /{code}", func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, "redirect:", r.PathValue("code"))
})
mux.HandleFunc("GET /api/links", func(w http.ResponseWriter, r *http.Request) {
    fmt.Fprint(w, "list")
})
for _, x := range [][2]string{{"GET", "/api"}, {"GET", "/api/links/"}, {"HEAD", "/api/links"}, {"GET", "/"}} {
    rec := httptest.NewRecorder()
    mux.ServeHTTP(rec, httptest.NewRequest(x[0], x[1], nil))
    fmt.Printf("%s %s → %d %q\n", x[0], x[1], rec.Code, rec.Body.String())
}
```

<details><summary>Lihat jawaban</summary>

```
GET /api → 200 "redirect:api"
GET /api/links/ → 404 "404 page not found\n"
HEAD /api/links → 200 "list"
GET / → 404 "404 page not found\n"
```

- `/api` hanya satu segmen, jadi cocok dengan `/{code}`. Inilah alasan `api` masuk daftar kata tercadang.
- `/api/links/` (dengan trailing slash) adalah tiga segmen, segmen terakhir kosong. Tidak ada pattern yang cocok.
- `GET` otomatis melayani `HEAD`. Recorder tetap merekam body yang ditulis handler; server sungguhan tidak mengirimkannya untuk HEAD.
- `/{code}` tidak cocok dengan `/` karena wildcard butuh segmen yang tidak kosong.

</details>

### Soal 2

```go
type Page struct {
    Items      []string `json:"items"`
    NextCursor string   `json:"next_cursor,omitempty"`
}
b, _ := json.Marshal(Page{})
fmt.Println(string(b))
```

<details><summary>Lihat jawaban</summary>

```
{"items":null}
```

`Items` nil menjadi `null`, dan `next_cursor` hilang karena `omitempty`. Dua kejutan untuk klien: `items.length` crash, dan field `next_cursor` kadang ada kadang tidak. Perbaiki dengan `Items: []string{}` dan tanpa `omitempty` (kirim `""` untuk "tidak ada halaman lagi"), sesuai kontrak di SPEC.

</details>

### Soal 3

```go
var ErrNotFound = errors.New("not found")

e1 := fmt.Errorf("kode %q: %v", "abc", ErrNotFound)
e2 := fmt.Errorf("kode %q: %w", "abc", ErrNotFound)
fmt.Println(errors.Is(e1, ErrNotFound), errors.Is(e2, ErrNotFound), e1.Error() == e2.Error())
```

<details><summary>Lihat jawaban</summary>

```
false true true
```

Pesannya identik, tapi hanya `%w` yang menyimpan rantai error. Store yang memakai `%v` akan membuat setiap "link tidak ditemukan" menjadi 500 di handler. Bug ini tidak terlihat di log (pesannya sama persis), hanya di status code.

</details>

### Soal 4

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    w.WriteHeader(201)
    w.Header().Set("Content-Type", "application/json")
    w.Write([]byte(`{"ok":true}`))
}))
defer srv.Close()
resp, _ := http.Get(srv.URL)
fmt.Println(resp.StatusCode, resp.Header.Get("Content-Type"))
```

<details><summary>Lihat jawaban</summary>

```
201 text/plain; charset=utf-8
```

Header sudah terkirim saat `WriteHeader` dipanggil. `Set` setelahnya tidak berpengaruh, dan `net/http` mengisi Content-Type lewat content sniffing. Klien yang ketat terhadap Content-Type akan menolak respons ini. Itu sebabnya helper `WriteJSON` menangani urutan ini di satu tempat.

</details>

### Soal 5

```go
db, _ := sql.Open("sqlite", ":memory:")
db.Exec(`CREATE TABLE t (x INTEGER)`)
tx, _ := db.Begin() // memegang koneksi yang tadi
_, err := db.Exec(`INSERT INTO t VALUES (1)`)
fmt.Println(err)
tx.Rollback()
```

<details><summary>Lihat jawaban</summary>

```
SQL logic error: no such table: t (1)
```

`:memory:` adalah database milik satu koneksi. `CREATE TABLE` berjalan di koneksi A. `Begin` mengambil koneksi A dari pool, sehingga `db.Exec` membuka koneksi B, yang melihat database kosong lain. Di test, bug ini muncul acak tergantung pool. Pakai file di `t.TempDir()`.

</details>

---

## Live Coding

### Tulis Store.List dengan keyset pagination yang mengembalikan cursor berikutnya hanya jika memang ada halaman lagi.

<details><summary>Lihat jawaban</summary>

```go
func (s *Store) List(ctx context.Context, ownerID int64, cursor string, limit int) ([]Link, string, error) {
    after := int64(math.MaxInt64)
    if cursor != "" {
        id, err := DecodeCursor(cursor)
        if err != nil {
            return nil, "", err // *ValidationError → 400
        }
        after = id
    }
    rows, err := s.db.QueryContext(ctx, `
        SELECT id, code, target_url, owner_id, clicks, created_at
        FROM links WHERE owner_id = ? AND id < ?
        ORDER BY id DESC LIMIT ?`, ownerID, after, limit+1)
    if err != nil {
        return nil, "", err
    }
    defer rows.Close()

    items := []Link{}
    for rows.Next() {
        l, err := scanLink(rows)
        if err != nil {
            return nil, "", err
        }
        items = append(items, l)
    }
    if err := rows.Err(); err != nil {
        return nil, "", err
    }
    next := ""
    if len(items) > limit {
        items = items[:limit]
        next = EncodeCursor(items[limit-1].ID)
    }
    return items, next, nil
}
```

Yang dinilai: `limit+1` (bukan `COUNT(*)`), `defer rows.Close()`, `rows.Err()`, slice non-nil, filter `owner_id` di query, dan menyebut index `(owner_id, id)`.

</details>

### Implementasikan penghitung klik batch yang aman dipakai konkuren dan tidak kehilangan klik saat flush gagal.

<details><summary>Lihat jawaban</summary>

```go
type ClickCounter struct {
    db      *sql.DB
    mu      sync.Mutex
    pending map[string]int64
}

func (c *ClickCounter) Inc(code string) {
    c.mu.Lock()
    c.pending[code]++
    c.mu.Unlock()
}

func (c *ClickCounter) Flush(ctx context.Context) error {
    c.mu.Lock()
    batch := c.pending
    c.pending = map[string]int64{}
    c.mu.Unlock()
    if len(batch) == 0 {
        return nil
    }
    if err := c.write(ctx, batch); err != nil {
        c.mu.Lock()
        for k, v := range batch {
            c.pending[k] += v // gabung dengan klik baru yang masuk sementara itu
        }
        c.mu.Unlock()
        return err
    }
    return nil
}

func (c *ClickCounter) write(ctx context.Context, batch map[string]int64) error {
    tx, err := c.db.BeginTx(ctx, nil)
    if err != nil {
        return err
    }
    defer tx.Rollback()
    for code, n := range batch {
        if _, err := tx.ExecContext(ctx, `UPDATE links SET clicks = clicks + ? WHERE code = ?`, n, code); err != nil {
            return err
        }
    }
    return tx.Commit()
}
```

Pertanyaan lanjutan yang biasanya muncul: "Bagaimana saat shutdown?" Jawab: loop `Run` dengan ticker, dan saat `ctx.Done()` lakukan flush terakhir dengan `context.WithoutCancel(ctx)` plus timeout. "Bagaimana kalau proses di-kill -9?" Jawab: klik sejak flush terakhir hilang; jika itu tidak bisa diterima, tulis event ke log/antrian yang durable.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Keputusan di tempat yang tepat.** Keunikan di constraint database, aturan bisnis di service, status code di satu fungsi pemetaan. Kalau kamu bisa menunjuk "ini tanggung jawab lapisan X karena Y", itu sinyal senior.
- **Trade-off yang diucapkan.** 301 vs 302, kode acak vs berurutan, UPDATE per klik vs batch. Tidak ada jawaban tunggal; yang dinilai adalah apakah kamu tahu apa yang kamu korbankan.
- **Kesadaran production.** Menyebut lost update, `rows.Close`, kebocoran pesan error, link phishing yang harus bisa dimatikan, dan shutdown yang tidak kehilangan data.

**Red flag yang harus dihindari:**

- "SELECT dulu untuk cek apakah kode sudah ada" tanpa menyebut race condition.
- Mengembalikan `err.Error()` mentah ke klien di respons 500.
- Memakai OFFSET tanpa menyebut masalah stabilitas dan performa, atau cursor berupa angka polos.
- Langsung mengusulkan Redis, Kafka, dan microservice untuk layanan yang belum punya pengguna. Mulai sederhana, sebutkan kapan kamu akan menambahkannya.
- Membuat interface untuk setiap struct "supaya bisa di-mock", padahal test bisa memakai database sungguhan.

**Cara menjelaskan dengan meyakinkan:**

1. Gambar alur request: handler → service → store → database, dan tunjukkan ke mana error mengalir balik.
2. Sebutkan kontrak API dulu (endpoint, status, bentuk error), baru implementasinya.
3. Untuk setiap komponen, sebutkan satu jebakan dan cara mencegahnya: TOCTOU → constraint, OFFSET → keyset, lost update → `clicks = clicks + n`.
4. Tutup dengan rencana skala: "Untuk sekarang SQLite + batch di memori. Jika trafik naik, Postgres, cache redirect di memori, lalu event queue untuk analitik."

**Pertanyaan balik yang bagus:** "Seberapa penting akurasi analitik klik dibanding latency redirect di produk kalian?" Pertanyaan ini menunjukkan kamu tahu desain counter bergantung pada kebutuhan bisnis, bukan pada selera teknis.
