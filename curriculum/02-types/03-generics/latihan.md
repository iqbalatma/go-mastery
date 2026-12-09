# Latihan: Generics: Constraint, Type Set & Kapan Tidak Memakainya

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/02-types/03-generics/`.

**Aturan main:** jangan pakai `slices`/`maps` untuk fungsi yang diminta, supaya kamu menulis logikanya sendiri. Pengecualian: `slices.Sort` boleh dipakai di `Sorted`. Built-in `min`, `max`, `clear` boleh. Jangan ubah `soal_test.go`.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (type parameter, `any`, `cmp.Ordered`, zero value). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — Filter ⭐

**Test:** `TestPemanasan01Filter`

Kembalikan slice **baru** berisi elemen yang membuat `keep` bernilai `true`, dengan urutan tetap. Slice input tidak boleh berubah sama sekali.

```go
Filter([]int{1, 2, 3, 4, 5, 6}, func(x int) bool { return x%2 == 0 }) // [2 4 6]
Filter([]string{"go", "", "rust"}, func(s string) bool { return s != "" }) // [go rust]
```

Test memeriksa bahwa input tetap `[1 2 3 4 5 6]`. Teknik "filter in-place" dengan `xs[:0]` dari topik Slice akan menimpa input, jadi tidak boleh dipakai di sini.

<details><summary>Petunjuk</summary>

`var out []T`, lalu `append` elemen yang lolos. Constraint `any` cukup, karena kamu tidak membandingkan elemen sama sekali.

</details>

---

## Pemanasan 2 — MaxOf ⭐

**Test:** `TestPemanasan02MaxOf`

Kembalikan elemen terbesar dan `true`. Untuk slice kosong, kembalikan zero value dan `false`.

```go
MaxOf([]int{3, 9, -2})              // 9, true
MaxOf([]int{-5, -3, -8})            // -3, true
MaxOf([]string{"apel", "zebra"})    // "zebra", true
MaxOf([]int{})                      // 0, false
```

<details><summary>Petunjuk</summary>

Mulai dari `xs[0]`, **bukan** dari `0`. Kalau mulai dari 0, slice berisi angka negatif semua akan salah. Built-in `max(a, b)` bekerja untuk tipe `cmp.Ordered`. Zero value: `var zero T`.

</details>

---

## Soal 1 — GroupBy ⭐

**Test:** `TestSoal01GroupBy`

Fungsi dengan **dua** type parameter: `T` untuk elemen dan `K` untuk key.

```go
GroupBy(users, func(u User) string { return u.Kota })
// map[bdg:[ani citra eka] jkt:[budi] sby:[dodi]]

GroupBy([]string{"go", "c", "js"}, func(s string) int { return len(s) })
// map[1:[c] 2:[go js]]
```

- Urutan di dalam setiap grup sama dengan urutan input.
- Selalu kembalikan map **non-nil**.

<details><summary>Petunjuk</summary>

`K` harus `comparable` karena dipakai sebagai key map; `T` cukup `any`. Isi map dengan `out[k] = append(out[k], x)`.

</details>

---

## Soal 2 — Dedup yang mempertahankan tipe ⭐⭐

**Test:** `TestSoal02Dedup`

Signature-nya meniru `slices.Clone` dan kawan-kawan: `func Dedup[S ~[]E, E comparable](s S) S`.

```go
type IDs []int64
func (ids IDs) Total() int64 { ... }

got := Dedup(IDs{3, 1, 3, 2, 1}) // IDs{3, 1, 2}  ← bertipe IDs, bukan []int64
got.Total()                      // 6: method IDs tetap bisa dipanggil
```

- Pertahankan kemunculan **pertama** dan urutannya.
- Hasil adalah slice **baru**; input tidak boleh berubah dan tidak boleh berbagi backing array.

Kalau signature-nya `func Dedup[E comparable](s []E) []E`, hasil `Dedup(IDs{...})` akan bertipe `[]int64` dan `got.Total()` tidak bisa dikompilasi. Itulah gunanya `S ~[]E`.

<details><summary>Petunjuk</summary>

Buat slice hasil dengan `make(S, 0, len(s))` (ya, `make` bisa dipakai dengan type parameter `S`), dan `map[E]struct{}` untuk menandai elemen yang sudah terlihat.

</details>

---

## Soal 3 — Set generik ⭐⭐

**Test:** `TestSoal03Set`

Lengkapi `Set[T comparable]`, sebuah struct dengan method `Add(vs ...T)`, `Has`, `Remove`, `Len`, dan dua **fungsi**:

- `Intersect(a, b *Set[T]) *Set[T]`: Set **baru** berisi elemen di `a` dan `b`.
- `Sorted[T cmp.Ordered](s *Set[T]) []T`: elemen terurut menaik, slice non-nil.

```go
var s Set[string]   // zero value siap pakai
s.Add("go", "rust", "go")
s.Len()             // 2
Sorted(&s)          // [go rust]
```

Kenapa `Sorted` bukan method? Method `Set[T]` hanya mengenal constraint `comparable`, sedangkan pengurutan butuh `cmp.Ordered`. Method juga tidak boleh punya type parameter sendiri (Pendalaman bagian 5). Fungsi biasa bisa memperketat constraint.

<details><summary>Petunjuk</summary>

- Field `m map[T]struct{}`. Lazy init di `Add` (receiver pointer). `Has`, `Len`, dan `delete` pada map nil aman, jadi method lain tidak perlu init.
- `Intersect`: iterasi set yang lebih kecil, cek `Has` di set lain.
- `Sorted`: kumpulkan ke `make([]T, 0, len(s.m))`, lalu `slices.Sort`.

</details>

---

## Soal 4 — DecodeAll dengan constraint pointer ⭐⭐⭐

**Test:** `TestSoal04DecodeAll`

```go
type TextUnmarshaler[T any] interface {
    *T
    UnmarshalText(text []byte) error
}

func DecodeAll[T any, PT TextUnmarshaler[T]](raw []string) ([]T, error)
```

Ubah setiap string menjadi `T` dengan `UnmarshalText`. Pemanggil cukup menulis satu type argument; `PT` disimpulkan dari constraint:

```go
DecodeAll[netip.Addr]([]string{"10.0.0.1", "::1"})       // []netip.Addr
DecodeAll[time.Time]([]string{"2024-01-02T03:04:05Z"})   // []time.Time
DecodeAll[netip.Addr]([]string{"1.1.1.1", "bukan-ip"})   // nil, "elemen 1: ..."
```

- Jika elemen ke-`i` gagal, kembalikan `nil` dan `fmt.Errorf("elemen %d: %w", i, err)`.

Kenapa butuh dua type parameter? `UnmarshalText` didefinisikan pada **pointer** (`*netip.Addr`), tapi hasil yang diinginkan adalah slice **nilai** (`[]netip.Addr`). Dengan `T any` saja kamu tidak bisa memanggil method; dengan `T` yang dibatasi `UnmarshalText` saja, `T` harus pointer dan `var x T` akan bernilai nil.

<details><summary>Petunjuk</summary>

Alokasikan `out := make([]T, len(raw))`, lalu untuk setiap elemen konversi alamatnya ke `PT`: `PT(&out[i]).UnmarshalText([]byte(r))`. Konversi `*T → PT` sah karena type set `PT` hanya berisi `*T`.

</details>

---

## Soal 5 — Cache generik dengan TTL ⭐⭐⭐

**Test:** `TestSoal05Cache`

Cache yang dipakai di banyak service: konfigurasi, profil user, token. Lengkapi `Cache[K comparable, V any]`:

| Fungsi/method | Perilaku |
|---|---|
| `NewCache[K, V](ttl, now)` | `now == nil` → pakai `time.Now` |
| `Set(k, v)` | simpan, reset waktu |
| `Get(k)` | `(v, true)` jika ada dan `now() - waktuSet < ttl`; entri kadaluarsa dihapus |
| `GetOrLoad(k, load)` | hit → nilai cache; miss → `load(k)`; sukses disimpan, error **tidak** disimpan |
| `Len()` | jumlah entri yang belum kadaluarsa |

Syarat concurrency: aman dipakai banyak goroutine, dan untuk key yang belum ada, 50 goroutine yang memanggil `GetOrLoad` bersamaan hanya boleh memicu **satu** pemanggilan `load`.

Test memakai jam palsu (`now func() time.Time`) supaya TTL bisa dites tanpa `time.Sleep`. Ini contoh lain dependency injection dengan tipe fungsi.

<details><summary>Petunjuk</summary>

- Field: `sync.Mutex`, `ttl`, `now`, dan `map[K]entry[V]` dengan `type entry[V any] struct{ v V; at time.Time }`. Tipe pembantu juga boleh generik.
- Buat helper `get(k)` tanpa lock yang dipakai bersama oleh `Get` dan `GetOrLoad`. Memanggil `Get` (yang mengunci) dari dalam `GetOrLoad` (yang sudah mengunci) akan **deadlock**, karena `sync.Mutex` tidak reentrant.
- Cara paling sederhana memenuhi "satu load per key": tahan lock selama `load` berjalan. Ini menahan semua key lain juga. Versi yang lebih baik ada di tantangan lanjutan.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Perbaiki `GetOrLoad` supaya `load` untuk key berbeda bisa berjalan paralel (petunjuk: simpan "panggilan yang sedang berjalan" per key, mirip `golang.org/x/sync/singleflight`).
2. Jalankan `go build -gcflags=-m` dan `go tool nm` pada test binary paket ini. Berapa banyak salinan `Dedup` dan `Filter` yang dibuat? Shape apa saja yang muncul?
3. Tulis benchmark `Sum` generik vs `Sum` untuk `[]int` biasa vs versi `[]any` dengan type switch. Bandingkan ns/op dan allocs/op.
