# Interview: Value vs Pointer, Stack vs Heap & Escape Analysis

Topik ini sangat sering muncul di interview Go level mid–senior. Biasanya muncul sebagai pertanyaan "jebakan" yang menguji apakah kamu benar-benar paham model memori Go atau hanya hafal sintaks. Coba jawab sendiri dulu (keras-keras, seolah sedang interview), baru buka jawabannya.

---

## Pertanyaan Konseptual

### 1. Apakah Go punya pass-by-reference? Kenapa mengubah elemen slice di dalam fungsi terlihat oleh caller?

<details><summary>Lihat jawaban</summary>

**Tidak.** Semua di Go pass-by-value, tanpa pengecualian.

Slice adalah struct kecil (header) berisi tiga field: pointer ke backing array, `len`, dan `cap`. Saat slice dioper ke fungsi, **header-nya yang dicopy** (24 byte di 64-bit). Salinan header itu masih menunjuk backing array yang **sama**, jadi `s[i] = x` di callee terlihat oleh caller.

Tapi perubahan pada header itu sendiri **tidak** terlihat: `s = append(s, x)` (len berubah, atau pointer berubah jika realokasi) dan `s = s[1:]`. Itu sebabnya `append` mengembalikan slice dan idiomnya `s = append(s, x)`.

Hal yang sama berlaku untuk map (nilainya pointer ke struktur runtime), chan, dan func. Perbedaan yang bisa kamu tunjukkan di interview: di dalam fungsi, `m = make(map...)` **tidak** mengganti map milik caller. Andai Go punya pass-by-reference, map caller akan ikut terganti.

**Kalimat kunci:** *"Go selalu pass-by-value; beberapa tipe nilainya mengandung pointer, sehingga copy-nya berbagi data di bawahnya."*

</details>

### 2. Apa beda value receiver dan pointer receiver? Bagaimana kamu memilih?

<details><summary>Lihat jawaban</summary>

Receiver hanyalah parameter pertama. Value receiver menerima **salinan**, sehingga mutasi tidak terlihat oleh caller. Pointer receiver menerima alamat, sehingga mutasi terlihat.

Pilih **pointer receiver** jika:
- method memutasi state,
- struct berisi field yang tidak boleh dicopy (`sync.Mutex`, `atomic.*`, `strings.Builder`),
- struct besar (copy mahal),
- identitas objek penting.

Pilih **value receiver** untuk tipe kecil yang immutable secara semantik (`time.Time`, `netip.Addr`, `Point`). Value receiver juga memberi jaminan bahwa method tidak bisa memutasi receiver, sehingga aman dipanggil dari banyak goroutine.

Tambahkan juga: **konsistensi**. Kalau satu method butuh pointer receiver, jadikan semuanya pointer, karena campuran membingungkan dan merusak method set.

</details>

### 3. Kenapa `Counter{}` tidak mengimplementasikan interface yang method-nya didefinisikan pada `*Counter`, padahal `c.Inc()` bisa dipanggil pada variabel `Counter`?

<details><summary>Lihat jawaban</summary>

`c.Inc()` pada variabel bisa jalan karena **gula sintaksis**: `c` addressable, jadi compiler menulis ulang menjadi `(&c).Inc()`.

Method set `T` hanya berisi method dengan receiver `T`, sedangkan method set `*T` berisi method `T` dan `*T`. Saat kamu menaruh `Counter{}` ke interface, interface menyimpan **salinan** di tempat internal yang **tidak addressable**. Untuk memanggil `Inc()`, runtime butuh alamat. Kalau Go mengizinkan, method akan memutasi salinan tersembunyi dan perubahannya diam-diam hilang.

Go memilih menolaknya di compile time: `Counter does not implement Incrementer (method Inc has pointer receiver)`. Desain ini konsisten dengan filosofi Go: *lebih baik error compile daripada bug senyap.*

Sebaliknya, `*T` boleh memanggil method `T` karena dari pointer kita selalu bisa men-dereference lalu menyalin nilainya.

</details>

### 4. Apa itu escape analysis? Sebutkan situasi yang membuat variabel escape ke heap.

<details><summary>Lihat jawaban</summary>

Escape analysis adalah analisis **compile-time** yang menentukan apakah sebuah variabel bisa dialokasikan di stack frame fungsinya atau harus di heap. Sebuah variabel escape jika compiler **tidak bisa membuktikan** bahwa tidak ada referensi kepadanya yang hidup lebih lama dari frame tersebut.

Pemicu umum:
1. Mengembalikan pointer ke variabel lokal (`return &u`).
2. Menyimpan pointer ke global, ke field objek heap, ke map/slice yang escape, atau mengirimnya lewat channel.
3. Konversi ke interface yang kemudian disimpan atau dioper ke fungsi yang tidak bisa dianalisis, misalnya argumen `fmt.Println(...any)`.
4. Closure meng-capture variabel lalu closure-nya escape (dikembalikan, atau dijalankan sebagai goroutine).
5. Ukuran tidak diketahui di compile time dan nilainya keluar dari fungsi (`make([]byte, n)` yang di-return).
6. Terlalu besar untuk stack (implementasi saat ini: >128 KB untuk variabel eksplisit, >64 KB untuk `new`/`make`).
7. Pemanggilan method lewat interface (dynamic dispatch). Compiler tidak tahu implementasinya, jadi argumen pointer dianggap escape.

Cara melihatnya: `go build -gcflags=-m` (atau `-m=2` untuk alasan detail).

Poin bonus: sebutkan bahwa **inlining** memengaruhi hasilnya. `func New() *T { return &T{} }` yang di-inline ke caller bisa tidak escape sama sekali.

</details>

### 5. Kenapa Go perlu memindahkan variabel ke heap? Bukankah lebih sederhana kalau semua di heap seperti Java?

<details><summary>Lihat jawaban</summary>

Semua di heap itu **benar** secara semantik, tapi mahal:
- Alokasi heap (`mallocgc`) jauh lebih mahal daripada menggeser stack pointer.
- Setiap byte heap menambah tekanan GC. GC lebih sering berjalan dan butuh lebih banyak CPU untuk marking.
- Objek heap tersebar di memori, sehingga lokalitas cache buruk.

Stack dibersihkan **gratis** saat fungsi return, tanpa kerja GC.

Di sisi lain, Go tidak bisa menaruh semua di stack karena dua hal: variabel bisa hidup lebih lama dari fungsinya, dan **stack goroutine bisa pindah**. Stack tumbuh dengan cara menyalin seluruhnya ke lokasi baru, dan runtime hanya bisa memperbarui pointer yang ada di stack itu sendiri. Maka ada invarian: **tidak boleh ada pointer dari heap ke stack**. Apa pun yang dirujuk dari heap atau dari goroutine lain harus hidup di heap.

Escape analysis memberi yang terbaik dari keduanya. Programmer menulis kode yang aman tanpa memikirkan lokasi memori, dan compiler menaruh sebanyak mungkin di stack.

(Java sendiri juga punya escape analysis di JIT, tapi model memorinya berbeda. Go melakukannya di compile time.)

</details>

### 6. Bagaimana goroutine bisa mulai dengan stack sekecil 2 KB tapi tetap bisa melakukan rekursi dalam?

<details><summary>Lihat jawaban</summary>

Go memakai **contiguous growable stack**:

1. Prolog setiap fungsi (kecuali `nosplit`) membandingkan stack pointer dengan *stack guard*.
2. Kalau ruang tidak cukup, fungsi memanggil `runtime.morestack`.
3. Runtime mengalokasikan stack baru **2× lebih besar**, **menyalin** seluruh isi stack lama, lalu **menyesuaikan pointer** yang menunjuk ke dalam stack (runtime tahu lokasi pointer berkat stack map dari compiler).
4. Eksekusi berlanjut di stack baru. GC juga bisa mengecilkan stack yang jarang dipakai.

Batas maksimum default 1 GB di 64-bit. Lebih dari itu terjadi `fatal error: stack overflow`, yang tidak bisa di-recover.

Sebelum Go 1.4, Go memakai *segmented stack*, yang punya masalah "hot split": loop yang memanggil fungsi tepat di batas segmen terus-menerus mengalokasi/membebaskan segmen. Contiguous stack menghilangkan masalah itu.

Sejak Go 1.19, ukuran stack awal adaptif berdasarkan rata-rata pemakaian historis.

</details>

### 7. Apa bahayanya menyalin struct yang berisi `sync.Mutex`? Bagaimana mendeteksinya?

<details><summary>Lihat jawaban</summary>

Mutex adalah nilai berisi state. Menyalinnya menghasilkan **mutex independen**. Akibatnya:
- Value receiver `func (s Store) Get()` mengunci **salinan**, sehingga tidak melindungi field asli. Hasilnya data race.
- Menyalin mutex yang sedang terkunci menghasilkan salinan yang sudah terkunci, sehingga `Lock()` berikutnya bisa deadlock.

Deteksi: `go vet` (analyzer `copylocks`) melaporkan `passes lock by value`, `assignment copies lock value`, dan `range var copies lock`. Di runtime, `go test -race` menangkap data race yang dihasilkannya.

Pencegahan: struct bermutex selalu pakai pointer receiver dan dibuat lewat konstruktor yang mengembalikan `*T`. Untuk tipe sendiri yang tidak boleh dicopy, tanam field `noCopy` (struct dengan method `Lock`/`Unlock` kosong) agar vet ikut mengeceknya. Pola ini dipakai di `sync.WaitGroup`.

</details>

### 8. Kenapa elemen map tidak addressable, sedangkan elemen slice addressable?

<details><summary>Lihat jawaban</summary>

Map **memindahkan** elemen-elemennya saat tumbuh: rehash/evakuasi bucket pada implementasi lama, atau split tabel pada Swiss table sejak Go 1.24. Kalau `&m[k]` diizinkan, pointer itu bisa menunjuk lokasi yang sudah tidak dipakai, sehingga pembacaannya basi. Go melarangnya di compile time: `cannot assign to struct field m[k].f in map`, `cannot call pointer method on m[k]`.

Backing array slice **tidak pernah dipindah**. `append` yang butuh ruang membuat array **baru**, sedangkan array lama tetap utuh dan valid selama ada yang merujuknya. Jadi `&s[i]` selalu menunjuk memori yang sah. Pointer itu hanya bisa menjadi *basi secara logika* setelah append yang realokasi.

Solusi untuk map: `map[K]*V`, atau pola baca-ubah-tulis `v := m[k]; v.f = x; m[k] = v`.

</details>

### 9. Kapan kamu memilih `[]T` dan kapan `[]*T`?

<details><summary>Lihat jawaban</summary>

**`[]T`** (default yang baik):
- Satu alokasi untuk semua elemen, dan data contiguous sehingga cache-friendly.
- Kalau `T` tidak berisi pointer, memori dialokasikan sebagai **noscan**: GC tidak perlu menelusuri isinya.
- Kelemahannya: `for _, v := range` menyalin elemen, `&s[i]` bisa basi setelah append, dan memindahkan elemen besar (sort, insert) mahal.

**`[]*T`**:
- Butuh identitas atau alamat stabil (elemen di-share ke struktur lain, disimpan di index/map, dimodifikasi lewat pointer jangka panjang).
- `T` sangat besar sehingga sort/swap pointer jauh lebih murah.
- Kelemahannya: N+1 alokasi, GC harus menelusuri N pointer, akses tersebar, dan kemungkinan elemen nil.

Jawaban bagus menyebut bahwa ini trade-off yang **diukur**: benchmark dengan `-benchmem`, lalu lihat profil heap.

</details>

---

## Tebak Output

### 10. Method value dengan value receiver vs pointer receiver

```go
type Counter struct{ n int }

func (c Counter) Value() int { return c.n }
func (c *Counter) Inc()      { c.n++ }

func main() {
	var c Counter
	f := c.Value
	g := c.Inc
	g()
	g()
	fmt.Println(f(), c.Value())
}
```

<details><summary>Lihat jawaban</summary>

Output: `0 2`

Method value (`c.Value` tanpa dipanggil) **mengevaluasi receiver saat itu juga**:
- `f := c.Value`: receiver value, jadi `c` **disalin** saat `f` dibuat (n=0). `f` selamanya membaca salinan itu.
- `g := c.Inc`: receiver pointer, jadi yang diikat adalah `&c`. Setiap `g()` menambah `c.n` asli.

Jebakan yang sama muncul pada `defer c.Method()` dan `go c.Method()`. Receiver value dicopy saat statement `defer`/`go` dieksekusi, bukan saat method akhirnya berjalan.

</details>

### 11. Defer dengan dua jenis receiver

```go
type Counter struct{ n int }

func (c Counter) Show()   { fmt.Println("show:", c.n) }
func (c *Counter) ShowP() { fmt.Println("showP:", c.n) }
func (c *Counter) Inc()   { c.n++ }

func main() {
	var d Counter
	defer d.Show()
	defer d.ShowP()
	d.Inc()
}
```

<details><summary>Lihat jawaban</summary>

```
showP: 1
show: 0
```

- Defer dieksekusi LIFO, jadi `ShowP` lebih dulu.
- Argumen dan receiver defer dievaluasi **saat statement defer dijalankan**. `d.Show()` menyalin `d` saat n=0. `d.ShowP()` mengikat `&d`, sehingga melihat n=1 saat akhirnya dijalankan.

</details>

### 12. Pointer ke variabel range (Go 1.22+)

```go
xs := []int{1, 2, 3}
var ps []*int
for _, v := range xs {
	ps = append(ps, &v)
}
*ps[0] = 100
fmt.Println(*ps[0], *ps[1], *ps[2], xs)
```

<details><summary>Lihat jawaban</summary>

Go 1.22+: `100 2 3 [1 2 3]`

- Sejak 1.22, `v` adalah variabel **baru per iterasi**, jadi tiga pointer berbeda. (Go ≤1.21 akan mencetak `100 100 100 [1 2 3]` karena hanya ada satu `v`, dan nilai terakhirnya 3 kemudian ditimpa 100.)
- `xs` **tidak** berubah, karena `v` adalah **salinan** elemen, bukan elemen itu sendiri.
- Bonus: setiap `v` escape ke heap (3 alokasi). `&xs[i]` tidak mengalokasi apa pun dan menunjuk elemen asli.

Catatan: semantik ini mengikuti versi `go` di `go.mod` modulmu, bukan versi toolchain.

</details>

### 13. Array vs slice

```go
a := [3]int{1, 2, 3}
b := a
b[0] = 9
s := a[:]
s[1] = 8
fmt.Println(a, b)
```

<details><summary>Lihat jawaban</summary>

`[1 8 3] [9 2 3]`

- Array adalah **value**. `b := a` menyalin ketiga elemen, jadi `b[0] = 9` tidak menyentuh `a`.
- `a[:]` membuat slice yang **backing array-nya adalah `a` sendiri** (sehingga `a` jadi escape kalau slice-nya keluar fungsi), jadi `s[1] = 8` mengubah `a`.

</details>

### 14. Struct yang berisi slice disalin

```go
type Bag struct {
	Items []string
	Count int
}

b1 := Bag{Items: []string{"x"}, Count: 1}
b2 := b1
b2.Items[0] = "y"
b2.Count = 2
b2.Items = append(b2.Items, "z")
fmt.Println(b1, b2)
```

<details><summary>Lihat jawaban</summary>

`{[y] 1} {[y z] 2}`

Copy struct itu **shallow**:
- `Count` dicopy, sehingga independen.
- `Items` header-nya dicopy tapi berbagi backing array, jadi `b2.Items[0] = "y"` terlihat di `b1`.
- `append` pada slice `len=1, cap=1` memicu realokasi, sehingga `b2.Items` sekarang menunjuk array baru, sedangkan `b1.Items` tetap `[y]`. Seandainya cap-nya lebih besar, `b1` tetap tidak melihat "z" (len-nya 1), tapi backing array-nya berbagi. Ini sumber bug aliasing yang licin.

Pelajaran: "copy struct" tidak sama dengan "deep copy". Untuk deep copy, clone field-field referensinya secara eksplisit (`slices.Clone`, `maps.Clone`).

</details>

### 15. Nil pointer di dalam interface

```go
type MyErr struct{}

func (*MyErr) Error() string { return "x" }

func find() *MyErr { return nil }
func get() error   { return find() }

func main() {
	err := get()
	fmt.Println(err == nil)
}
```

<details><summary>Lihat jawaban</summary>

`false`

Interface terdiri dari dua word: (tipe dinamis, data). `get()` mengembalikan interface berisi `(*MyErr, nil)`. Tipenya **tidak** nil, sehingga interface-nya tidak sama dengan `nil`.

Perbaikan: fungsi yang mengembalikan `error` harus menulis `return nil` secara eksplisit, dan jangan mengembalikan variabel pointer bertipe konkret.

Ini juga menunjukkan bahwa method dengan nil receiver tetap bisa dipanggil: `err.Error()` di sini **tidak** panic karena `Error()` tidak men-dereference receiver.

</details>

---

## Live Coding

### 16. "Implementasikan `FindByID(users []User, id int) *User` yang mengembalikan pointer supaya caller bisa mengupdate user. Lalu jelaskan risikonya."

<details><summary>Lihat jawaban</summary>

```go
func FindByID(users []User, id int) *User {
	for i := range users {
		if users[i].ID == id {
			return &users[i] // pointer ke elemen asli, 0 alokasi
		}
	}
	return nil
}
```

Yang dicari interviewer:
1. **Tidak** menulis `for _, u := range users { return &u }`. Itu pointer ke salinan: mutasi tidak tersimpan dan ada alokasi tambahan. Kalau kamu menulisnya lalu memperbaikinya sendiri sambil menjelaskan alasannya, itu juga nilai plus.
2. Menyebut risikonya: pointer menjadi **basi** jika slice nanti di-`append` dan terjadi realokasi. Juga bukan thread-safe kalau slice dipakai bersama goroutine lain.
3. Alternatif: kembalikan **index** `(int, bool)`, atau ubah penyimpanan menjadi `map[int]*User` jika lookup sering dilakukan.

</details>

### 17. "Buat cache in-memory `Get/Set` yang aman dipakai konkuren, plus method `Snapshot()` untuk debugging."

<details><summary>Lihat jawaban</summary>

```go
type Cache struct {
	mu sync.RWMutex
	m  map[string][]byte
}

func NewCache() *Cache { return &Cache{m: make(map[string][]byte)} }

func (c *Cache) Set(k string, v []byte) {
	c.mu.Lock()
	c.m[k] = slices.Clone(v) // defensive copy: caller bisa memakai ulang buffer-nya
	c.mu.Unlock()
}

func (c *Cache) Get(k string) ([]byte, bool) {
	c.mu.RLock()
	v, ok := c.m[k]
	c.mu.RUnlock()
	return slices.Clone(v), ok // caller tidak bisa merusak isi cache
}

func (c *Cache) Snapshot() map[string][]byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string][]byte, len(c.m))
	for k, v := range c.m {
		out[k] = slices.Clone(v)
	}
	return out
}
```

Poin yang dinilai:
- **Pointer receiver** di semua method, karena struct berisi mutex. Konstruktor mengembalikan `*Cache`.
- **Defensive copy** di `Set` dan `Get`. Sebutkan trade-off-nya: ada biaya alokasi. Kalau datanya besar dan dijamin immutable oleh kontrak, copy bisa dilewati asalkan didokumentasikan.
- `Snapshot` mengembalikan map baru, bukan `c.m`. Mengembalikan `c.m` membuat caller membaca map tanpa lock, yang berujung `concurrent map read and map write` (fatal, tidak bisa di-recover).
- Jalankan dengan `-race` untuk membuktikannya.

</details>

### 18. "Fungsi ini dipanggil 50.000 kali/detik dan muncul paling atas di profil alokasi. Optimalkan."

```go
func FormatEvent(id int, name string) string {
	return fmt.Sprintf("event id=%d name=%q", id, name)
}
```

<details><summary>Lihat jawaban</summary>

Langkah yang diharapkan (pikirkan dengan suara keras):

1. **Ukur dulu.** Tulis benchmark dengan `b.ReportAllocs()` untuk baseline (misalnya 2–3 alokasi/op).
2. **Identifikasi sumbernya.** `Sprintf` mem-box argumen ke `any`, lalu string hasil adalah alokasi baru. `go build -gcflags=-m` memperlihatkan `id escapes to heap`.
3. **Ubah API** agar caller memiliki memori:

```go
func AppendEvent(dst []byte, id int, name string) []byte {
	dst = append(dst, "event id="...)
	dst = strconv.AppendInt(dst, int64(id), 10)
	dst = append(dst, " name="...)
	return strconv.AppendQuote(dst, name)
}

// caller (misal di loop writer):
buf = AppendEvent(buf[:0], id, name)
w.Write(buf)
```

4. **Ukur ulang**, lalu kunci hasilnya dengan test `testing.AllocsPerRun(...) == 0` agar tidak regresi.
5. Sebutkan alternatif: `sync.Pool` untuk buffer jika caller tidak bisa memegang buffer sendiri, atau `slog` dengan attribute bertipe.

Red flag: langsung "pakai `unsafe` untuk konversi `[]byte` ke string" tanpa mengukur, atau mengoptimasi tanpa benchmark.

</details>

---

## Tips Interview

### Apa yang sebenarnya dicari interviewer

- **Model mental yang benar, bukan hafalan.** Interviewer ingin mendengar "header dicopy, backing array dibagi", bukan "slice itu reference type".
- **Bisa memprediksi lalu membuktikan.** Sebut tools-nya: `go build -gcflags=-m`, `go vet` (copylocks), `go test -race`, `-benchmem`, `testing.AllocsPerRun`, `pprof`.
- **Paham trade-off, bukan dogma.** "Pointer itu cepat" adalah dogma. "Pointer menghindari copy tapi bisa memaksa alokasi heap dan menambah kerja GC; untuk struct kecil value biasanya lebih cepat, dan saya akan benchmark" adalah jawaban senior.
- **Kesadaran bug production.** Ceritakan kasus nyata, misalnya mutex dicopy oleh value receiver, getter yang membocorkan slice internal, atau update yang hilang di `range`. Pengalaman konkret lebih meyakinkan daripada teori.

### Red flag yang harus dihindari

- Mengatakan Go punya pass-by-reference, atau bahwa map/slice "dioper by reference".
- "`new()` selalu alokasi di heap" / "variabel lokal selalu di stack". Lokasi ditentukan escape analysis, bukan sintaks.
- Mengoptimasi alokasi tanpa menyebut **pengukuran**.
- Memakai pointer di semua tempat "biar konsisten", termasuk `*string`, `*[]T`, dan `*map`.
- Mencampur value dan pointer receiver tanpa alasan, atau value receiver pada struct bermutex.
- Tidak tahu perubahan semantik loop variable di Go 1.22. Ini sinyal pengetahuan yang tidak di-update.

### Cara menjelaskan dengan meyakinkan

1. **Mulai dari aturan umum**, lalu turunkan ke kasus: "Semua di Go pass-by-value. Jadi pertanyaannya, nilai ini isinya apa?"
2. **Gambar diagram.** Kalau ada whiteboard/editor, gambar header slice (ptr/len/cap) dengan panah ke backing array. Satu diagram bisa menggantikan lima menit penjelasan.
3. **Sebut cara verifikasi** setelah klaim: "...dan ini bisa saya cek dengan `-gcflags=-m`, outputnya akan bilang `moved to heap: u`."
4. **Akui nuansa versi.** "Sejak Go 1.22...", "di Go 1.25 compiler bisa menaruh `make` berukuran variabel kecil di stack...". Ini menunjukkan kamu mengikuti perkembangan bahasa.
5. **Tutup dengan trade-off dan rekomendasi**, bukan hanya fakta: "Jadi untuk tipe ini saya pilih value receiver karena kecil dan immutable, kecuali profil menunjukkan sebaliknya."
