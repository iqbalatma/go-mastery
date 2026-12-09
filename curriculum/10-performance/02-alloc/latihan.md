# Latihan: Mengurangi Alokasi

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/10-performance/02-alloc/`.

**Aturan main:** hanya stdlib. Setiap soal punya dua lapis pemeriksaan: **hasil harus benar**, dan **jumlah alokasi** diukur dengan `testing.AllocsPerRun`. Tidak ada test yang mengukur waktu, jadi hasilnya sama di mesin mana pun. Solusi yang benar tapi boros akan gagal; itu disengaja.

Tips: untuk melihat keputusan compiler, jalankan `go build -gcflags=-m ./curriculum/10-performance/02-alloc/`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (pre-allocation, `strings.Builder` + `strconv`). Soal 1–5 memakai konsep di 🔬 Pendalaman.

---

## Pemanasan 1 — Squares ⭐

**Test:** `TestPemanasan01Squares`

Kembalikan `[0, 1, 4, ..., (n-1)²]` dengan **tepat satu alokasi**.

```go
Squares(5)    // [0 1 4 9 16]
Squares(0)    // [] (len 0)
Squares(-3)   // [] (len 0)
Squares(1000) // len 1000, cap 1000, 1 alokasi
```

Versi `var s []int; s = append(s, ...)` lolos test kebenaran tapi gagal di test alokasi (sekitar 12 alokasi untuk n = 1000).

<details><summary>Petunjuk</summary>

`s := make([]int, 0, n)` lalu `append`, atau `s := make([]int, n)` lalu `s[i] = i * i`. Tangani `n <= 0` lebih dulu, karena `make` dengan ukuran negatif akan panic.

</details>

---

## Pemanasan 2 — JoinIDs ⭐

**Test:** `TestPemanasan02JoinIDs`

Gabungkan ID dengan koma, maksimal **satu alokasi**.

```go
JoinIDs([]int{1, 2, 3})                    // "1,2,3"
JoinIDs([]int{-7, 0, 9223372036854775807}) // "-7,0,9223372036854775807"
JoinIDs(nil)                               // ""
```

`strings.Join` + `strconv.Itoa` per elemen menghasilkan puluhan alokasi untuk 100 ID (satu string per angka, satu slice, satu hasil).

<details><summary>Petunjuk</summary>

- `var sb strings.Builder` lalu `sb.Grow(len(ids) * 21)`: angka `int64` paling panjang 20 karakter (dengan tanda minus) ditambah koma.
- Ubah angka ke byte tanpa alokasi: `var tmp [24]byte; sb.Write(strconv.AppendInt(tmp[:0], int64(id), 10))`. Array `tmp` ada di stack.
- `sb.String()` tidak menyalin, jadi total hanya alokasi dari `Grow`.

</details>

---

## Soal 1 — AppendUser ⭐

**Test:** `TestSoal01AppendUser`

Tulis fungsi dengan pola `AppendXxx`:

```go
AppendUser(nil, User{42, "Andi", true})
// id=42 name="Andi" active=true

AppendUser([]byte("user: "), User{42, "Andi", true})
// user: id=42 name="Andi" active=true

AppendUser(nil, User{-1, `Budi "B" \ Santoso`, false})
// id=-1 name="Budi \"B\" \\ Santoso" active=false
```

Syarat:

- Hasil sama persis dengan `fmt.Sprintf("id=%d name=%q active=%t", ...)`, tapi **tanpa `fmt`**.
- Isi `dst` yang sudah ada dipertahankan.
- Jika `cap(dst)` cukup, **nol alokasi**, dan hasilnya memakai backing array `dst`.

<details><summary>Petunjuk</summary>

`append(dst, "id="...)`, `strconv.AppendInt`, `strconv.AppendQuote` (sama dengan `%q`), `strconv.AppendBool`. Selalu `dst = ...` setiap langkah, lalu `return dst`.

</details>

---

## Soal 2 — GetField ⭐⭐

**Test:** `TestSoal02GetField`

Ambil nilai sebuah key dari baris `"k1=v1;k2=v2;..."` **tanpa alokasi**.

```go
line := "method=GET;path=/users/7;status=200;xstatus=1;flag;empty="
GetField(line, "path")     // "/users/7", true
GetField(line, "status")   // "200", true   (bukan dari "xstatus")
GetField(line, "empty")    // "", true      (key ada, nilai kosong)
GetField(line, "flag")     // "", false     (tanpa '=' → diabaikan)
GetField(line, "stat")     // "", false     (harus cocok persis)
GetField("a=1;a=2", "a")   // "1", true     (kemunculan pertama)
GetField("a=b=c", "a")     // "b=c", true   (hanya '=' pertama yang memisahkan)
```

`strings.Split(line, ";")` mengalokasi slice hasil; itu yang ingin kita hindari. Fungsi ini mirip yang dibutuhkan saat mem-parse header seperti `Cookie` atau log berformat key=value di hot path.

<details><summary>Petunjuk</summary>

Loop dengan `strings.Cut`:

```go
for line != "" {
    var part string
    part, line, _ = strings.Cut(line, ";")
    k, v, ok := strings.Cut(part, "=")
    ...
}
```

`strings.Cut` hanya mengembalikan substring (tanpa salinan), jadi tidak ada alokasi.

</details>

---

## Soal 3 — BufPool ⭐⭐

**Test:** `TestSoal03BufPool`

Bungkus `sync.Pool` untuk `*bytes.Buffer` dengan aturan aman:

```go
bp := NewBufPool(1024)
b := bp.Get()           // tidak nil, Len() == 0
b.WriteString("data")
bp.Put(b)               // b di-Reset (b.Len() == 0 setelah Put)

big := new(bytes.Buffer)
big.Grow(1 << 20)
bp.Put(big)             // Cap() > 1024 → dibuang, tidak pernah keluar lagi dari Get
bp.Put(nil)             // tidak melakukan apa pun
```

Test juga menjalankan 8 goroutine yang Get/tulis/Put bersamaan di bawah `-race`, dan memeriksa tidak ada buffer "kotor".

Kenapa buffer besar dibuang? Satu request yang menghasilkan response 50 MB tidak boleh membuat pool menahan 50 MB selamanya untuk dipakai request kecil berikutnya. Ini bug nyata yang pernah dilaporkan di stdlib: package `fmt` kini membuang buffer printer yang lebih besar dari 64 KiB sebelum mengembalikannya ke pool (lihat komentar `golang.org/issue/23199` di `fmt/print.go`).

Test **tidak** memeriksa bahwa `Get` mengembalikan buffer yang sama dengan yang di-`Put`: pool boleh membuang objek kapan saja (dan di bawah race detector memang sengaja membuang sebagian secara acak).

<details><summary>Petunjuk</summary>

- Struct: `maxCap int` dan `p sync.Pool`. Di `NewBufPool`, set `p.New = func() any { return new(bytes.Buffer) }`, sehingga `Get` tidak pernah nil.
- `Get`: `return bp.p.Get().(*bytes.Buffer)`.
- `Put`: cek nil, `b.Reset()`, cek `b.Cap() > bp.maxCap` → return, lalu `bp.p.Put(b)`.
- Simpan **pointer** (`*bytes.Buffer`) di pool, bukan nilai, supaya `Put` tidak mengalokasi.

</details>

---

## Soal 4 — IndexByID ⭐

**Test:** `TestSoal04IndexByID`

Buat index `ID → *User` dari slice:

```go
users := []User{{ID: 10}, {ID: 13}, {ID: 16}}
m := IndexByID(users)
m[13] == &users[1] // true: pointer ke elemen slice, bukan salinan baru
IndexByID(nil)     // map kosong non-nil
```

Syarat alokasi: test mengukur `make(map[int]*User, len(users))` yang diisi langsung sebagai **patokan**, dan `IndexByID` tidak boleh mengalokasi lebih banyak. Map tanpa hint untuk 1000 user mengalokasi sekitar 4× lebih banyak (22 vs 6 di Go 1.26).

<details><summary>Petunjuk</summary>

`m := make(map[int]*User, len(users))` lalu `for i := range users { m[users[i].ID] = &users[i] }`. Jangan `for _, u := range users { m[u.ID] = &u }`: `u` adalah salinan (dan sejak Go 1.22 setiap iterasi punya `u` sendiri yang escape ke heap: diukur 1006 alokasi untuk 1000 user, dibanding 6 dengan `&users[i]`).

</details>

---

## Soal 5 — AppendAttrs ⭐⭐⭐

**Test:** `TestSoal05AppendAttrs`

Buat versi mini logger "atribut bertipe" ala `log/slog` / `zap`, tanpa `any`:

```go
Int("status", 200)    // Attr{Key: "status", Kind: KindInt, Num: 200}
String("path", "/x")  // Attr{Key: "path", Kind: KindString, Str: "/x"}
Bool("ok", true)      // Attr{Key: "ok", Kind: KindBool, Num: 1}

AppendAttrs(nil, Int("status", 200), String("path", `/u/"7"`), Bool("ok", true), Bool("cached", false))
// status=200 path="/u/\"7\"" ok=true cached=false

AppendAttrs([]byte("x "))  // "x " (tanpa attr)
```

Syarat utama: test memanggil

```go
buf = AppendAttrs(buf[:0], Int("status", st), String("path", path), Bool("ok", ok))
```

dan mengharapkan **0 alokasi**. Versi dengan `fmt.Appendf(dst, "%s=%v", key, value)` atau `...any` akan gagal karena setiap nilai di-box ke interface.

Menariknya, slice variadic `attrs` pun bisa tetap di stack, selama `AppendAttrs` tidak menyimpannya ke tempat lain. Cek dengan `-gcflags=-m`: kamu ingin melihat `attrs does not escape`.

<details><summary>Petunjuk</summary>

- Konstruktor cukup mengisi field. `Bool` menyimpan 1/0 di `Num`.
- `AppendAttrs`: loop, tambahkan spasi bila `i > 0`, lalu `append(dst, a.Key...)`, `'='`, lalu `switch a.Kind` ke `strconv.AppendInt`, `strconv.AppendQuote`, atau `strconv.AppendBool(dst, a.Num != 0)`.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark `AppendAttrs` vs `fmt.Sprintf("status=%d path=%q ok=%t", ...)` dengan `-benchmem -count=10`, lalu bandingkan dengan `benchstat`.
2. Jalankan `go build -gcflags='-m -m'` di folder ini dan cari alasan setiap `escapes to heap` yang masih tersisa.
3. Tambahkan `KindDuration` ke `Attr` (simpan nanodetik di `Num`) dan cetak dengan format `time.Duration` tanpa alokasi. Petunjuk: `time.Duration.String` mengalokasi; apakah ada cara lain?
