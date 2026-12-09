# Interview: Struct: Zero Value, Layout Memori & Embedding

Coba jawab setiap pertanyaan dengan suara keras atau tulis di kertas **sebelum** membuka jawabannya. Di interview sungguhan, cara kamu menjelaskan sama pentingnya dengan isi jawabanmu.

---

## Pertanyaan Konseptual

### Apa arti "make the zero value useful"? Beri contoh dari standard library dan dari desainmu sendiri.

<details><summary>Lihat jawaban</summary>

Setiap variabel Go selalu diinisialisasi ke zero value. Prinsip ini meminta kita merancang tipe supaya `var x T` sudah **siap dipakai dengan benar** tanpa constructor.

Contoh dari stdlib: `sync.Mutex` (zero value berarti unlocked), `bytes.Buffer` dan `strings.Builder` (buffer kosong siap ditulis), `sync.WaitGroup`, `sync.Once`.

Manfaatnya:
- Tipe bisa jadi field atau di-embed tanpa ritual inisialisasi.
- Tidak ada state "lupa memanggil constructor" yang bisa panic.

Teknik utamanya **lazy initialization**: map atau buffer dibuat di method pointer receiver saat pertama kali dibutuhkan.

Nuansa yang menunjukkan senioritas: zero value harus berarti **default yang aman**, bukan sekadar "tidak panic". `http.Client{}` berguna, tapi tidak punya timeout, dan itu jebakan production. Tipe dengan dependency wajib (misalnya repository yang butuh `*sql.DB`) memang sebaiknya punya constructor.

</details>

### Kenapa struct berisi field yang sama bisa punya ukuran berbeda?

<details><summary>Lihat jawaban</summary>

Karena **alignment dan padding**. Setiap field harus berada di offset yang merupakan kelipatan alignment tipenya (di 64-bit: `int64` 8, `int32` 4, `bool` 1). Compiler menyisipkan padding agar syarat itu terpenuhi. Ukuran total juga dibulatkan ke kelipatan alignment terbesar, supaya elemen array berikutnya tetap sejajar.

Contoh: `{bool; int64; bool}` berukuran 24 byte (7 byte padding setelah bool pertama, 7 byte trailing), sedangkan `{int64; bool; bool}` hanya 16 byte.

Alasan adanya alignment: CPU membaca memori per word. Akses tidak sejajar butuh dua kali baca, atau di beberapa arsitektur menyebabkan fault. Operasi atomic 64-bit wajib sejajar.

Poin bonus: sebutkan `unsafe.Sizeof/Alignof/Offsetof` untuk mengukur, tool `fieldalignment`, dan bahwa optimasi ini hanya berarti untuk struct dengan banyak instance.

</details>

### Apa beda embedding di Go dengan inheritance?

<details><summary>Lihat jawaban</summary>

Embedding adalah **komposisi**: field tanpa nama, ditambah **promosi selector**. `s.Log()` hanyalah gula sintaks untuk `s.Logger.Log()`.

Perbedaan kunci:
1. **Tidak ada dynamic dispatch.** Kalau method di tipe yang di-embed memanggil method lain, yang dipanggil adalah versi milik tipe yang di-embed, bukan versi "override" di struct luar. Receiver-nya tetap tipe embedded, dan ia tidak tahu dirinya sedang di-embed.
2. **Tidak ada hubungan is-a.** `Derived` tidak bisa dipakai di tempat yang meminta `Base`. Satu-satunya polymorphism adalah lewat interface.
3. **Tidak ada `super`.** Untuk memanggil versi asli, tulis eksplisit `d.Base.Method()`.

Embedding paling tepat untuk: menggabungkan implementasi agar memenuhi interface, decorator/wrapper yang hanya override sebagian method, dan menggabungkan interface (`io.ReadWriter`).

</details>

### Kapan struct bisa dipakai sebagai map key? Apa jebakannya?

<details><summary>Lihat jawaban</summary>

Struct bisa jadi map key bila **comparable**, yaitu semua field-nya comparable. Yang membuatnya tidak comparable: slice, map, func (termasuk bila ada di dalam struct atau array bersarang). Pelanggaran ini terdeteksi **saat compile**.

Jebakannya ada di **field interface**. Interface selalu dianggap comparable oleh compiler, tapi kalau dynamic type di dalamnya tidak comparable (misalnya `[]int`), hashing atau `==` akan **panic saat runtime**: `hash of unhashable type []int`.

Kelebihan struct sebagai key komposit dibanding `fmt.Sprintf("%d:%s")`: type-safe, tanpa alokasi string, dan tanpa risiko tabrakan akibat separator.

</details>

### `==` vs `reflect.DeepEqual`: kapan pakai yang mana?

<details><summary>Lihat jawaban</summary>

- `==` dicek saat compile, cepat, dan hanya untuk tipe comparable. Pointer dibandingkan berdasarkan **alamat**.
- `reflect.DeepEqual` bekerja saat runtime lewat reflection, lambat, bisa membandingkan slice/map secara rekursif, dan **mengikuti pointer**.

Semantik DeepEqual yang mengejutkan:
- `[]int{}` tidak sama dengan `[]int(nil)`.
- Nilai func hanya sama kalau keduanya nil.
- Field unexported ikut dibandingkan.
- `NaN` tidak sama dengan dirinya sendiri.

Di production, pakai `==`, `slices.Equal`, `maps.Equal`, atau method `Equal` yang eksplisit. `DeepEqual` atau `go-cmp` cocoknya di test.

</details>

### Kenapa embed `sync.Mutex` di struct exported dianggap code smell?

<details><summary>Lihat jawaban</summary>

Embedding mempromosikan **seluruh method set**. `type Cache struct{ sync.Mutex; ... }` membuat `Cache` punya method **publik** `Lock()` dan `Unlock()`. Akibatnya:
- Kode di luar package bisa mengunci atau membuka cache, sehingga invariant sinkronisasi bisa rusak.
- Detail implementasi (strategi locking) bocor menjadi bagian dari API publik. Mengganti ke `RWMutex` atau sharding nanti menjadi breaking change.

Solusinya field bernama unexported: `mu sync.Mutex`. Untuk tipe unexported internal, embedding masih bisa diterima.

</details>

### Apa itu pola `noCopy` dan kenapa dibutuhkan?

<details><summary>Lihat jawaban</summary>

Struct di Go disalin saat assignment, pemanggilan fungsi, dan range. Tipe yang menyimpan state sinkronisasi atau identitas (mutex, WaitGroup, koneksi) **rusak kalau disalin**, karena salinannya punya state terpisah.

`go vet` (analyzer `copylocks`) memperingatkan saat sebuah nilai yang mengandung tipe ber-method `Lock()` dan `Unlock()` disalin. Pola `noCopy` memanfaatkan hal itu:

```go
type noCopy struct{}
func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type T struct {
	noCopy noCopy
	// ...
}
```

Ukurannya 0 byte dan tidak ada biaya runtime. Murni sinyal untuk vet. Dipakai oleh `sync.WaitGroup`, `sync.Cond`, dan `sync.Pool`. `strings.Builder` memakai cara lain: pengecekan runtime lewat self-pointer.

</details>

### Apa beda `omitempty` dan `omitzero`?

<details><summary>Lihat jawaban</summary>

`omitempty` membuang `false`, `0`, `""`, `nil` pointer/interface, serta slice/map/array dengan **panjang 0**. Kelemahannya: **tidak pernah membuang struct**, termasuk `time.Time{}`, yang tetap tercetak sebagai `"0001-01-01T00:00:00Z"`.

`omitzero` (Go 1.24) membuang field yang **zero value**. Kalau tipenya punya method `IsZero() bool`, method itu yang dipakai, sehingga `time.Time` kosong ikut dibuang.

Perbedaan halus: `[]int{}` dibuang oleh `omitempty` (panjang 0), tapi **tidak** dibuang oleh `omitzero`, karena slice non-nil bukan zero value. Keduanya boleh digabung.

</details>

### Config struct atau functional options: bagaimana kamu memilih?

<details><summary>Lihat jawaban</summary>

**Config struct:** sederhana, mudah dibaca, mudah di-load dari file atau env, dan mudah diinspeksi. Kelemahannya: zero value harus berarti "default", sehingga sulit membedakan "tidak diisi" dari "sengaja 0" (kecuali pakai pointer). Validasi juga terpusat di constructor.

**Functional options:** default ditentukan di satu tempat, ada perbedaan nyata antara "tidak di-set" dan "di-set 0", tiap option memvalidasi inputnya sendiri, dan **menambah option tidak mengubah signature** (backward compatible). Kelemahannya: kodenya lebih banyak, option sulit diserialisasi, dan sulit melihat konfigurasi akhir.

Aturan praktis saya: aplikasi internal dengan konfigurasi dari env atau file memakai config struct. Library publik dengan API yang harus stabil (SDK client, gRPC, logger) memakai functional options. Keduanya juga bisa digabung, misalnya `WithConfig(cfg)`.

</details>

---

## Tebak Output

### Apa output program berikut?

```go
type Base struct{}
func (Base) Name() string   { return "base" }
func (b Base) Hello() string { return "hello " + b.Name() }

type Derived struct{ Base }
func (Derived) Name() string { return "derived" }

func main() {
	d := Derived{}
	fmt.Println(d.Name())
	fmt.Println(d.Hello())
}
```

<details><summary>Lihat jawaban</summary>

```
derived
hello base
```

`d.Name()` memakai method `Derived` yang menutupi (shadow) method promosi. Tapi `d.Hello()` adalah `d.Base.Hello()`, dengan receiver bertipe `Base`, sehingga di dalamnya `b.Name()` memanggil `Base.Name`. Tidak ada virtual dispatch. Ini bukti klasik bahwa embedding bukan inheritance.

</details>

### Berapa nilai yang dicetak?

```go
type A struct {
	x int64
	e struct{}
}
type B struct {
	e struct{}
	x int64
}

fmt.Println(unsafe.Sizeof(A{}), unsafe.Sizeof(B{}))
```

<details><summary>Lihat jawaban</summary>

`16 8`

Field zero-size di **akhir** struct mendapat padding. Tanpa padding, `&a.e` akan menunjuk ke byte setelah objek, yang bisa jadi milik objek lain di memori, dan itu membingungkan garbage collector. Kalau diletakkan di awal, tidak ada masalah, sehingga ukurannya tetap 8.

</details>

### Apa yang terjadi?

```go
type Counter struct {
	mu sync.Mutex
	n  int
}

func (c Counter) Inc() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

func main() {
	var c Counter
	for range 3 {
		c.Inc()
	}
	fmt.Println(c.n)
}
```

<details><summary>Lihat jawaban</summary>

Mencetak `0`. Value receiver berarti `Inc` bekerja pada **salinan** `Counter`, termasuk salinan mutex-nya. `c.n++` mengubah salinan yang lalu dibuang. `go vet` akan memperingatkan `Inc passes lock by value: Counter contains sync.Mutex`.

Perbaikannya: pointer receiver `func (c *Counter) Inc()`. Aturan umum: kalau satu method butuh pointer receiver (atau tipe berisi mutex), buat **semua** method memakai pointer receiver agar konsisten.

</details>

### Compile atau tidak? Kalau compile, apa yang terjadi saat dijalankan?

```go
type Key struct {
	ID   int
	Meta any
}

func main() {
	m := map[Key]string{}
	m[Key{1, "a"}] = "ok"
	m[Key{2, []string{"b"}}] = "boom"
	fmt.Println(len(m))
}
```

<details><summary>Lihat jawaban</summary>

**Compile**, karena `any` adalah tipe comparable dari sudut pandang compiler. Baris pertama berjalan normal. Baris kedua **panic saat runtime**: `runtime error: hash of unhashable type []string`, karena dynamic type di dalam interface tidak bisa di-hash.

Pelajarannya: field interface di struct yang dipakai sebagai key atau dibandingkan dengan `==` adalah bom waktu. Pakai tipe konkret.

</details>

---

## Live Coding

### Rancang tipe `Counter` per-key yang aman concurrent dengan zero value berguna.

<details><summary>Lihat jawaban</summary>

```go
type KeyCounter struct {
	mu sync.Mutex
	m  map[string]int
}

func (k *KeyCounter) Inc(key string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = make(map[string]int)
	}
	k.m[key]++
	return k.m[key]
}

func (k *KeyCounter) Get(key string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[key] // baca nil map aman
}
```

Poin yang dicari interviewer:
- Mutex sebagai **field unexported**, bukan embedding.
- Lazy init **di dalam** lock.
- Pointer receiver.
- Bisa menjelaskan kapan `RWMutex` lebih baik (read-heavy), lalu sharding atau `sync.Map` untuk contention tinggi, dan **mengukur dulu** sebelum memilih.

</details>

### Implementasikan decorator `Store` yang mencatat latency hanya untuk method `Get`, tanpa menulis ulang method lain.

```go
type Store interface {
	Get(ctx context.Context, id string) ([]byte, error)
	Put(ctx context.Context, id string, v []byte) error
	Delete(ctx context.Context, id string) error
}
```

<details><summary>Lihat jawaban</summary>

```go
type timedStore struct {
	Store // embed interface: Put & Delete dipromosikan otomatis
	observe func(time.Duration)
}

func (s timedStore) Get(ctx context.Context, id string) ([]byte, error) {
	start := time.Now()
	defer func() { s.observe(time.Since(start)) }()
	return s.Store.Get(ctx, id) // eksplisit ke yang dibungkus
}

func WithTiming(s Store, observe func(time.Duration)) Store {
	return timedStore{Store: s, observe: observe}
}
```

Yang perlu disebutkan:
- Embedding interface membuat `timedStore` otomatis memenuhi `Store`.
- Override hanya `Get`, dan memanggil versi asli lewat `s.Store.Get`.
- Risiko: kalau `Store` yang dibungkus nil, method promosi akan panic. Validasi di `WithTiming`.
- Kalau interface `Store` bertambah method, decorator ini tetap compile dan otomatis meneruskan method baru. Itu bisa jadi keuntungan, bisa juga jebakan (misalnya kalau method baru seharusnya juga dicatat).

</details>

---

## Tips Interview

**Apa yang dicari interviewer di topik ini:**
- Kamu paham **kenapa** Go mendesain struct seperti ini (zero value, komposisi lebih dipilih daripada inheritance), bukan cuma hafal aturannya.
- Kamu bisa **menghitung** layout memori di whiteboard dan tahu kapan optimasi itu relevan.
- Kamu sadar bug production nyata: `http.Client` tanpa timeout, mutex yang tersalin karena value receiver, embed mutex yang membocorkan API, nil embedded pointer, dan interface di map key.
- Kamu bisa menimbang trade-off desain API (config struct vs functional options) sesuai konteks.

**Red flag yang harus dihindari:**
- Menyebut embedding sebagai "inheritance di Go", atau menjelaskannya dengan istilah `super`/override virtual.
- Menyarankan menyusun field untuk alignment di **semua** struct, karena itu optimasi prematur tanpa data.
- Memakai `reflect.DeepEqual` di hot path production.
- Membuat constructor `NewX()` tanpa argumen hanya untuk `make(map)`, padahal lazy init bisa membuat zero value berguna.
- Tidak tahu bahwa method dengan value receiver bekerja pada salinan.

**Cara menjelaskan dengan meyakinkan:**
1. **Mulai dari prinsip, lalu mekanisme, lalu contoh, lalu trade-off.** Misalnya: "Go tidak punya inheritance; embedding adalah komposisi dengan promosi selector. Buktinya, method base yang memanggil method lain tidak akan memanggil versi override. Karena itu, polymorphism saya taruh di interface."
2. **Gambar.** Untuk alignment, gambar kotak offset seperti di materi. Interviewer menghargai kandidat yang bisa memvisualisasikan memori.
3. **Sebut tool.** `go vet copylocks`, `fieldalignment`, `-race`, `unsafe.Sizeof`. Itu menunjukkan pengalaman nyata, bukan cuma teori.
4. **Kaitkan dengan production.** "Saya pernah lihat service hang karena `http.DefaultClient` tanpa timeout" jauh lebih berbobot daripada definisi buku teks.
5. **Akui batasan.** "Enkapsulasi Go ada di level package, jadi field unexported tidak melindungi dari kode di package yang sama." Kejujuran soal batasan menunjukkan kedalaman.
