# Latihan: context.Value: Kapan Boleh, Kapan Dosa

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/05-context/03-values/`.

**Aturan main:** semua key context harus bertipe **unexported** yang kamu definisikan sendiri di `soal.go` (misalnya `type ctxKey int`). Tidak boleh memakai `string` atau tipe bawaan sebagai key. Test Pemanasan 1 sengaja menyisipkan value dengan key string untuk memastikan kodemu tidak membacanya.

**Ketergantungan antar soal:** Soal 1 memakai `DenganRequestID`/`RequestID` dari Pemanasan 1. Soal 4 memakai fungsi dari Pemanasan 1 dan `DenganUser`/`UserDari` dari Soal 2. Kerjakan berurutan.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (key unexported, accessor, immutability). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — RequestID ⭐

**Test:** `TestPemanasan01RequestID`

Tulis pasangan accessor untuk request ID.

```go
ctx := DenganRequestID(context.Background(), "req-42")
RequestID(ctx)                     // "req-42", true
RequestID(context.Background())    // "", false

palsu := context.WithValue(context.Background(), "request_id", "palsu")
RequestID(palsu)                   // "", false — key string milik orang lain tidak terbaca
```

Turunan dengan ID baru harus menutupi ID lama, tanpa mengubah context induk.

<details><summary>Petunjuk</summary>

Definisikan `type ctxKey int` dan konstanta `keyRequestID ctxKey = iota`. `RequestID` cukup satu baris type assertion dua nilai: `id, ok := ctx.Value(keyRequestID).(string)`. Lihat "Pola standar" di bagian Dasar.

</details>

---

## Pemanasan 2 — Langkah ⭐

**Test:** `TestPemanasan02Langkah`

Simpan daftar langkah pemrosesan (berguna untuk debugging) di context.

```go
ab  := TambahLangkah(TambahLangkah(bg, "auth"), "load-user")
abc := TambahLangkah(ab, "cek-stok")
d   := TambahLangkah(abc, "bayar")
e   := TambahLangkah(abc, "batal")   // cabang kedua dari context yang sama

Langkah(d) // [auth load-user cek-stok bayar]
Langkah(e) // [auth load-user cek-stok batal]
```

Dua syarat immutability:

1. Menambah langkah di satu cabang tidak boleh mengubah cabang lain. Ini jebakan `append` dari topik Slice: `append(prev, x)` bisa menulis ke backing array yang sama.
2. `Langkah` mengembalikan **salinan**. Mengubah hasilnya tidak boleh mengubah isi context.

<details><summary>Petunjuk</summary>

Ambil slice lama dengan type assertion (`nil` jika belum ada). Untuk menambah tanpa menyentuh backing array lama: `append(prev[:len(prev):len(prev)], x)` atau `append(slices.Clip(prev), x)`. Untuk salinan: `slices.Clone`.

</details>

---

## Soal 1 — RequestIDMiddleware ⭐

**Test:** `TestSoal01RequestIDMiddleware`

Middleware yang menjamin setiap request punya request ID.

| Header `X-Request-ID` | ID yang dipakai |
|---|---|
| tidak ada | `buatID()` |
| `abc-123_XYZ` | `abc-123_XYZ` |
| `abc\r\nSet-Cookie: x=1` | `buatID()` (karakter tidak valid) |
| `abc def` | `buatID()` (spasi tidak valid) |
| 65 karakter | `buatID()` (terlalu panjang) |
| tepat 64 karakter | dipakai apa adanya |

ID harus tersedia lewat `RequestID(r.Context())` di handler berikutnya, dan dikirim balik di header response `X-Request-ID`.

<details><summary>Petunjuk</summary>

Validasi dengan loop per byte: huruf, angka, `-`, `_`, panjang 1–64. Set header response **sebelum** memanggil `next` (setelah handler menulis body, header tidak bisa diubah lagi). Teruskan `r.WithContext(DenganRequestID(r.Context(), id))`. Kenapa validasi penting? Lihat "Validasi di batas kepercayaan" di bagian 6 materi.

</details>

---

## Soal 2 — AuthMiddleware ⭐⭐

**Test:** `TestSoal02AuthMiddleware`

Middleware autentikasi berbasis token, plus accessor `DenganUser`/`UserDari`.

| Header `Authorization` | Hasil |
|---|---|
| `Bearer tok-budi` (ada di map) | `next` dipanggil, `UserDari` mengembalikan user budi |
| tidak ada | 401 `unauthorized`, `next` tidak dipanggil |
| `Bearer ngarang` | 401 |
| `Basic tok-budi` | 401 |
| `Bearer ` (token kosong) | 401 |

<details><summary>Petunjuk</summary>

`strings.CutPrefix(header, "Bearer ")` memberi token dan apakah prefix-nya cocok. Pakai `http.Error(w, "unauthorized", http.StatusUnauthorized)` lalu `return`. Simpan `User` (bukan pointer) supaya handler tidak bisa mengubah user milik middleware.

</details>

---

## Soal 3 — Key generik ⭐⭐

**Test:** `TestSoal03Key`

Lengkapi `Key[T]`, key context yang type-safe.

```go
k1 := NewKey[string]("user")
k2 := NewKey[string]("user")   // nama dan tipe sama, key BERBEDA
kInt := NewKey[int]("retry")

ctx := kInt.With(k1.With(bg, "budi"), 3)
k1.Get(ctx)   // "budi", true
k2.Get(ctx)   // "", false
kInt.Get(ctx) // 3, true
```

Edge case: menyimpan zero value secara eksplisit (`""`, atau pointer `nil`) tetap dianggap **ada** (`ok == true`).

<details><summary>Petunjuk</summary>

Pakai receiver `k` itu sendiri (pointer) sebagai key: `context.WithValue(ctx, k, v)`. Identitas pointer membuat dua `NewKey` tidak bertabrakan. Ini aman karena struct `Key` punya field `nama`, jadi ukurannya bukan nol. Baca jebakan "pointer ke tipe berukuran nol" di bagian 3 materi. Untuk `Get`, type assertion `ctx.Value(k).(T)` sudah menangani kasus pointer nil dengan benar.

</details>

---

## Soal 4 — ContextHandler untuk slog ⭐⭐

**Test:** `TestSoal04ContextHandler`

Tulis `slog.Handler` yang menambahkan `request_id` dan `user_id` dari context ke setiap log, lalu meneruskannya ke `Inner`.

```go
logger := slog.New(ContextHandler{Inner: slog.NewTextHandler(os.Stdout, nil)})
logger.InfoContext(ctx, "pesanan dibuat", "order", 7)
// level=INFO msg="pesanan dibuat" order=7 request_id=req-9 user_id=42
```

- Tanpa value di ctx, tidak ada atribut tambahan.
- `WithAttrs` dan `WithGroup` harus mengembalikan `ContextHandler` yang membungkus hasil dari `Inner`, supaya `logger.With("svc", "order")` tetap menambahkan atribut context.

Inilah cara yang bersih untuk "logger yang tahu request": logger tetap dependency biasa, context hanya membawa data.

<details><summary>Petunjuk</summary>

Di `Handle`: `r = r.Clone()` (record mungkin dipakai bersama, jangan ubah aslinya), lalu `r.AddAttrs(slog.String("request_id", id))` dan `slog.Int64("user_id", u.ID)` jika ada, lalu `return h.Inner.Handle(ctx, r)`. Tiga method lain hanya meneruskan, dengan `WithAttrs`/`WithGroup` membungkus ulang: `return ContextHandler{h.Inner.WithAttrs(attrs)}`.

</details>

---

## Soal 5 — GabungValue ⭐⭐⭐

**Test:** `TestSoal05GabungValue`

Buat context yang lifetime-nya (Deadline, Done, Err) berasal dari `lifetime`, tapi value-nya dicari di `lifetime` lalu di `values`.

```go
// request sudah selesai (dibatalkan), tapi job masih butuh trace ID-nya
g := GabungValue(workerCtx, reqCtx)
g.Err()               // nil, selama workerCtx hidup
g.Value(traceKey{})   // dari reqCtx
```

Test juga membuat 50 turunan `context.WithCancel(g)` dan memastikan jumlah goroutine **tidak** bertambah 50. Kalau bertambah, berarti package context tidak mengenali induk bawaan di dalam context-mu.

<details><summary>Petunjuk</summary>

Struct yang meng-embed `context.Context` (lifetime) mendapat `Deadline`, `Done`, dan `Err` gratis. Override hanya `Value`. Urutan pencarian menentukan apakah test goroutine lolos. Baca bagian 8 materi, lalu ingat bagaimana `propagateCancel` di topik pertama menemukan induk `*cancelCtx`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan middleware `RequireAdmin` yang memakai `UserDari` dan membalas 403 untuk non-admin. Tulis test bahwa route tanpa `AuthMiddleware` di depannya juga menolak (gagal tertutup).
2. Ganti `RequestID`/`UserDari` dengan `Key[T]` dari Soal 3. Apa yang hilang dari sisi keamanan jika key-nya diekspor?
3. Tulis benchmark `ctx.Value` pada context dengan 1, 10, dan 100 lapisan, lalu bandingkan dengan menyimpan satu struct berisi semua value di bawah satu key.
