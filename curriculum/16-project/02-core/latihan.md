# Latihan: Domain, Storage & HTTP API

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/16-project/02-core/`.

**Belum menyelesaikan Tahap 1? Tetap bisa lanjut.** Semua kode jadi dari Tahap 1 yang dibutuhkan di sini ada di `pendukung.go`: tipe `Link`/`User`/`CreateLinkInput`, error domain (`ErrNotFound`, `ErrConflict`, `ErrUnauthorized`, `ErrForbidden`, `*ValidationError`), `ValidateTargetURL`, `ValidCode`, `IsReserved`, `GenerateCode`, pemetaan error ke HTTP (`ToAPIError`, `WriteError`), `LinkResponse`/`ToResponse`, dan daftar migrasi `Migrations`. Kamu **tidak perlu** mengubah file itu, tapi bacalah sekali supaya tahu apa yang tersedia.

**Database:** semua test memakai SQLite sungguhan (`modernc.org/sqlite`, driver `"sqlite"`, placeholder `?`) di file sementara `t.TempDir()`. Tidak ada mock. Struct `Store` dan `ClickCounter` di `soal.go` sengaja kosong: tambahkan field yang kamu butuhkan.

**Urutan dan ketergantungan:** Pemanasan 1–2 dan Soal 4, 6 bisa dikerjakan mandiri (test-nya membuat skema sendiri). Soal 2 hanya butuh `NewStore` dari Soal 1, Soal 3 butuh `Store.Create` dari Soal 1. Soal 5 adalah test end-to-end yang butuh Soal 1–4 dan Pemanasan.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (respons JSON dan input query). Soal 1–6 memakai bagian 🔬 Pendalaman.

---

## Pemanasan 1 — WriteJSON ⭐

**Test:** `TestPemanasan01WriteJSON`

Tulis helper yang dipakai semua endpoint untuk mengirim JSON.

```go
WriteJSON(w, 201, map[string]any{"code": "abc", "n": 1})
// status 201
// Content-Type: application/json; charset=utf-8
// body: {"code":"abc","n":1}\n
```

Syarat penting: jika `v` **tidak bisa** di-encode (misalnya berisi `chan`), kembalikan error dan **jangan menulis apa pun** ke `w`: tidak ada header, status, atau body. Test memastikan pemanggil masih bisa menulis 500 lewat `WriteError` setelahnya.

<details><summary>Petunjuk</summary>

`json.Marshal(v)` dulu ke `[]byte`. Hanya kalau berhasil: set header, `w.WriteHeader(status)`, lalu `w.Write(append(b, '\n'))`. Urutan "header → WriteHeader → Write" tidak boleh dibalik (Modul 6 › Handler).

</details>

---

## Pemanasan 2 — ParseLimit ⭐

**Test:** `TestPemanasan02ParseLimit`

Baca query parameter `limit` untuk `GET /api/links`.

```go
ParseLimit("")      // 20, nil       (default)
ParseLimit("50")    // 50, nil
ParseLimit("500")   // 100, nil      (dipotong ke maksimum)
ParseLimit("0")     // *ValidationError{Fields: {"limit": "..."}}
ParseLimit("abc")   // *ValidationError{Fields: {"limit": "..."}}
```

Kenapa nilai terlalu besar dipotong, bukan ditolak? Karena klien yang meminta 500 tidak salah input, ia hanya meminta lebih banyak dari yang kita izinkan. Sebaliknya `0`, `-5`, atau `abc` jelas salah, dan pesan 400 membantu developer klien menemukan bug-nya.

<details><summary>Petunjuk</summary>

`strconv.Atoi`, lalu `min(n, 100)`. Untuk error, buat `&ValidationError{Fields: map[string]string{"limit": "..."}}` (atau helper `invalid` di `pendukung.go`).

</details>

---

## Soal 1 — Migrate & Store ⭐⭐

**Test:** `TestSoal01MigrateDanStore`

**a. `Migrate(ctx, db)`** menerapkan `Migrations` dari `pendukung.go` yang belum diterapkan:

- Buat tabel `schema_migrations (version INTEGER PRIMARY KEY)` jika belum ada.
- Versi migrasi = index + 1. Jalankan hanya yang lebih besar dari `MAX(version)`.
- Setiap migrasi **dan** pencatatan versinya dalam satu transaksi.
- Idempotent: dipanggil tiga kali berturut-turut tetap sukses. Test juga menyiapkan database yang sudah di versi 1 dan memastikan migrasi 1 tidak dijalankan ulang.

**b. `NewStore`, `Store.Create`, `Store.GetByCode`:**

```go
l, err := st.Create(ctx, Link{Code: "promo", TargetURL: "https://example.com/promo", OwnerID: 7, CreatedAt: t0})
// l.ID > 0, l.Clicks == 0
st.Create(ctx, Link{Code: "promo", ...})   // errors.Is(err, ErrConflict)
st.GetByCode(ctx, "promo")                 // Link yang sama, CreatedAt.Equal(t0), lokasi UTC
st.GetByCode(ctx, "tidakada")              // errors.Is(err, ErrNotFound)
```

`created_at` disimpan sebagai unix nanodetik. Test memakai waktu dengan nanodetik tidak nol, jadi presisinya harus utuh.

<details><summary>Petunjuk</summary>

- `COALESCE(MAX(version), 0)` menghindari NULL saat tabel kosong.
- Simpan `l.CreatedAt.UnixNano()`, baca dengan `time.Unix(0, n).UTC()`.
- Deteksi UNIQUE dengan `strings.Contains(err.Error(), "UNIQUE constraint failed")` (atau versi bertipe di materi bagian 3), lalu `fmt.Errorf("...: %w", ErrConflict)`.
- `sql.ErrNoRows` → `fmt.Errorf("...: %w", ErrNotFound)`.

</details>

---

## Soal 2 — List (keyset) & Delete ⭐⭐

**Test:** `TestSoal02ListDanDelete`

**a. Cursor opak.** `EncodeCursor(42)` → base64 URL-safe tanpa padding dari `"id:42"` (yaitu `"aWQ6NDI"`). `DecodeCursor` adalah kebalikannya. Cursor rusak, prefix salah, atau id < 1 → `*ValidationError` dengan field `"cursor"`.

**b. `Store.List(ctx, ownerID, cursor, limit)`** mengembalikan link milik `ownerID`, id menurun, maksimal `limit`:

- `cursor == ""` → halaman pertama. Selain itu, hanya `id < id-di-cursor`.
- `next` berisi cursor halaman berikutnya, atau `""` jika habis. Owner dengan tepat 5 link dan `limit=5` harus mendapat `next == ""`.
- `items` tidak pernah nil.
- Test menyisipkan link baru **di tengah** pagination dan memastikan halaman berikutnya tidak berisi duplikat. Ini yang membedakan keyset dari OFFSET.

**c. `Store.Delete(ctx, code, ownerID)`:** hapus hanya jika milik `ownerID`. Tidak ada atau milik orang lain → `ErrNotFound`. Lakukan dalam **satu** query.

<details><summary>Petunjuk</summary>

- `WHERE owner_id = ? AND id < ? ORDER BY id DESC LIMIT ?` dengan `limit+1`. Untuk halaman pertama, pakai id maksimum `1<<63 - 1`.
- Jika hasil > limit: potong ke `limit`, cursor dari `items[limit-1].ID`.
- `strings.CutPrefix(s, "id:")` dan `strconv.ParseInt`.
- Delete: `DELETE ... WHERE code = ? AND owner_id = ?`, lalu `RowsAffected() == 0` → `ErrNotFound`.

</details>

---

## Soal 3 — Service.Create ⭐⭐

**Test:** `TestSoal03Service`

`Service` punya dependency yang di-inject: `Store`, `NewCode func() (string, error)`, `Now func() time.Time`, dan `MaxAttempts` (0 berarti 5).

```go
svc.Create(ctx, 7, CreateLinkInput{URL: "  HTTPS://Example.COM/Path?q=1 "})
// Link{Code: <dari NewCode>, TargetURL: "https://example.com/Path?q=1", OwnerID: 7, CreatedAt: Now()}

svc.Create(ctx, 1, CreateLinkInput{URL: "ftp://x", Code: "a!"})
// *ValidationError dengan field "url" DAN "code" sekaligus; DB dan NewCode tidak disentuh
```

Aturan:

- Alias kustom (`in.Code != ""`) harus `ValidCode` dan bukan `IsReserved`. Alias yang sudah dipakai → `ErrConflict`, **tanpa retry** dan tanpa memanggil `NewCode`.
- Tanpa alias: panggil `NewCode`, coba `Store.Create`; jika `ErrConflict`, ulangi dengan kode baru. Maksimal `MaxAttempts` percobaan total.
- Habis percobaan → error yang `errors.Is(err, ErrCodeSpaceExhausted)` dan **bukan** `ErrConflict` (ini masalah server, 500).
- Error dari `NewCode` diteruskan.

<details><summary>Petunjuk</summary>

Kumpulkan pesan di `map[string]string`, kembalikan `&ValidationError{Fields: m}` jika tidak kosong. Loop `for range attempts`, dan keluar dari loop untuk semua hasil yang **bukan** `ErrConflict` (termasuk sukses). Setelah loop: `fmt.Errorf("%w setelah %d percobaan", ErrCodeSpaceExhausted, attempts)`.

</details>

---

## Soal 4 — DecodeJSON ⭐⭐

**Test:** `TestSoal04DecodeJSON`

Baca body JSON dengan aturan ketat. Semua pelanggaran → `*ValidationError` dengan field `"body"`.

| Input | Hasil |
|---|---|
| `Content-Type: application/json; charset=utf-8`, body valid | nil |
| tanpa Content-Type, atau `text/plain` | ditolak |
| body kosong, JSON rusak, tipe salah (`{"url":123}`) | ditolak |
| field tak dikenal (`{"url":"x","admin":true}`) | ditolak |
| `{"url":"x"} {"url":"y"}` atau `{"url":"x"}}` | ditolak |
| `{...}` diikuti spasi/newline saja | nil |

<details><summary>Petunjuk</summary>

`mime.ParseMediaType` menormalisasi huruf besar dan memisahkan parameter `charset`. `dec.DisallowUnknownFields()`. Untuk sampah di belakang, `Decode` sekali lagi ke `&struct{}{}` dan pastikan hasilnya `io.EOF`. `dec.More()` tidak menangkap `}}` (lihat materi bagian 5).

</details>

---

## Soal 5 — NewHandler (end-to-end) ⭐⭐⭐

**Test:** `TestSoal05Handler`

Rakit semua route dengan `http.NewServeMux()` dan pattern Go 1.22+:

| Route | Sukses | Catatan |
|---|---|---|
| `POST /api/links` | 201 `LinkResponse` | body lewat `DecodeJSON`, logika lewat `svc.Create` |
| `GET /api/links?limit=&cursor=` | 200 `{"items":[...],"next_cursor":"..."}` | `ParseLimit`, `svc.Store.List`; `items` selalu `[]` |
| `GET /api/links/{code}` | 200 `LinkResponse` | bukan milik owner → **404**, bukan 403 |
| `DELETE /api/links/{code}` | 204 tanpa body | `svc.Store.Delete` |
| `GET /{code}` | 302, `Location` = URL tujuan | tidak ada → 404 JSON; panggil `onClick(code)` setelah sukses |

- Owner dibaca dari header `X-User-ID` (bilangan bulat > 0). Kosong atau tidak valid → 401 `unauthorized`. Route redirect tidak butuh owner.
- Semua error lewat `WriteError`, sukses lewat `WriteJSON`, dan `short_url` lewat `ToResponse(l, baseURL)`.
- `PUT /api/links` → 405 (ini gratis dari ServeMux).

Test memakai SQLite sungguhan, `Now` tetap, dan generator yang menghasilkan `k000001`, `k000002`, dan seterusnya.

<details><summary>Petunjuk</summary>

Buat closure `owner(r) (int64, error)` yang mengembalikan `ErrUnauthorized`. Untuk `GET /api/links/{code}`: `GetByCode`, lalu `if !l.OwnedBy(uid) { err = ErrNotFound }`. Untuk list, `make([]LinkResponse, len(items))` menjamin `[]`. Redirect: `http.Redirect(w, r, l.TargetURL, http.StatusFound)`.

</details>

---

## Soal 6 — ClickCounter ⭐⭐⭐

**Test:** `TestSoal06ClickCounter`

Kumpulkan klik di memori dan tulis per batch.

- `Inc(code)`: aman dari banyak goroutine, tidak menyentuh DB. Test: 50 goroutine × 100 `Inc` dengan `-race`.
- `Flush(ctx)`: tulis semua klik tertunda dalam **satu transaksi** dengan `UPDATE links SET clicks = clicks + ? WHERE code = ?`. Tidak ada klik → `nil` tanpa menyentuh DB (test memakai DB yang sudah ditutup). Jangan tahan lock selama query.
- **Gagal tidak boleh menghilangkan klik.** Test membuat Flush gagal (tabel di-rename), menambah 2 klik, memulihkan tabel, lalu Flush lagi: hasilnya harus 3 + 2 = 5.
- `Run(ctx, interval)`: Flush setiap interval. Saat `ctx` selesai, lakukan satu Flush terakhir dengan context yang **tidak** ter-cancel, lalu kembali.

<details><summary>Petunjuk</summary>

- Field: `db *sql.DB`, `mu sync.Mutex`, `pending map[string]int64`.
- Flush: di bawah lock, `batch := c.pending; c.pending = map[string]int64{}`. Lepas lock. Tulis dalam tx (`defer tx.Rollback()`, lalu `Commit`). Jika gagal: lock lagi dan `c.pending[k] += v` untuk setiap isi batch.
- Run: `time.NewTicker`, `select` pada `t.C` dan `ctx.Done()`. Flush terakhir: `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Buat `main.go` kecil di luar folder kurikulum yang merakit semuanya (lihat materi bagian 9), jalankan, lalu coba `curl -i -X POST -H 'X-User-ID: 1' -H 'Content-Type: application/json' -d '{"url":"https://go.dev"}' localhost:8080/api/links`, dan buka short URL-nya di browser.
2. Ubah redirect menjadi 301, buka link di browser, hapus link-nya lewat API, lalu buka lagi. Apa yang terjadi, dan apakah klik bertambah?
3. Tulis benchmark yang membandingkan `UPDATE ... clicks = clicks + 1` per redirect dengan `ClickCounter` untuk 10.000 klik ke satu link (Modul 9 › Benchmark yang Benar).
