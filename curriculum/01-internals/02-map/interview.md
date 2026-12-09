# Interview: Map: Hash Table, Iterasi & Concurrency

Map adalah topik favorit interviewer Go. Kelihatannya sederhana, tapi jawaban kandidat langsung menunjukkan apakah mereka paham runtime dan concurrency, atau sekadar pernah memakainya.

---

## Pertanyaan Konseptual

### Bagaimana map diimplementasikan di Go?

<details><summary>Lihat jawaban</summary>

Map adalah hash table. Variabel map sendiri hanya pointer ke struktur runtime.

**Sejak Go 1.24** implementasinya adalah **Swiss Table**:

- Data disimpan dalam **group** berisi 8 slot, masing-masing group punya **control word** (8 control byte, satu per slot).
- Hash dipecah menjadi **H1** (bit atas, menentukan group awal) dan **H2** (7 bit, disimpan di control byte sebagai sidik jari).
- Lookup membandingkan H2 dengan 8 control byte sekaligus (bit-paralel), lalu hanya slot kandidat yang key-nya dibandingkan penuh. Kalau group penuh, probing ke group berikutnya.
- Load factor maksimum 7/8.
- Map besar dipecah menjadi beberapa **table** (maks 1024 slot) lewat **extendible hashing**. Saat penuh, hanya satu table yang di-split, sehingga biaya growth per insert tetap kecil.

**Sebelum 1.24**: array bucket, tiap bucket berisi 8 slot + `tophash` + pointer ke **overflow bucket**. Load factor 6.5. Growth 2x dengan **evakuasi inkremental**.

Poin plus: sebutkan bahwa semantik bahasa tidak berubah. Ini detail implementasi, dan kode yang benar tidak boleh bergantung padanya.

</details>

### Kenapa urutan iterasi map acak? Apakah itu hanya efek samping hash?

<details><summary>Lihat jawaban</summary>

Bukan hanya efek samping. Spesifikasi menyatakan urutannya tidak dispesifikasikan, dan runtime **sengaja mengacak titik awal** iterasi setiap kali `range` dimulai.

Alasannya: di versi awal Go, urutan map kecil terlihat stabil, dan programmer tanpa sadar bergantung padanya. Saat implementasi berubah, kode mereka rusak. Dengan pengacakan aktif, bug ini muncul saat development dan testing, bukan saat upgrade Go. Ini juga memberi tim Go kebebasan mengganti implementasi, seperti pindah ke Swiss Table di 1.24 tanpa merusak kode orang.

Seed hash acak per map juga melindungi dari serangan hash-flooding.

Kalau butuh urutan: `slices.Sorted(maps.Keys(m))`.

</details>

### Kenapa `m["k"].Field = 1` tidak bisa dikompilasi?

<details><summary>Lihat jawaban</summary>

Karena elemen map **tidak addressable**. Runtime bisa memindahkan elemen ke lokasi memori lain saat map tumbuh (rehash/split table). Kalau `&m["k"]` diizinkan, pointer tersebut bisa menjadi dangling setelah growth. Go memilih melarangnya di level bahasa.

Solusinya:

1. **Copy-modify-store**: `v := m[k]; v.Field = 1; m[k] = v`. Ini default yang aman.
2. **`map[K]*V`**: memodifikasi lewat pointer diperbolehkan. Trade-off-nya: alokasi per elemen, beban GC, aliasing, dan risiko nil pointer.
3. **Map ke index slice**, untuk data besar yang sering diiterasi.

</details>

### Apa yang terjadi saat dua goroutine menulis ke map yang sama tanpa lock? Bisa di-recover?

<details><summary>Lihat jawaban</summary>

Perilakunya **undefined**. Runtime mendeteksi sebagian kasus lewat flag internal "sedang ditulis", lalu memanggil `fatal`:

```
fatal error: concurrent map writes
fatal error: concurrent map read and map write
```

Ini **bukan panic**. Tidak bisa ditangkap dengan `recover()`, dan **seluruh proses mati**, termasuk semua request lain di server. Go sengaja membuatnya fatal karena struktur internal map mungkin sudah korup.

Deteksinya juga best-effort, jadi tidak selalu tertangkap. Cara yang benar adalah menjalankan `go test -race` di CI dan melindungi map dengan sinkronisasi.

Baca concurrent dari banyak goroutine **tanpa penulis** aman.

</details>

### Kapan memakai `sync.Map` dan kapan `map` + `sync.Mutex`?

<details><summary>Lihat jawaban</summary>

**Default: `map` + `Mutex`**, karena type-safe, ada `len`, invariant lintas key mudah dijaga, dan cepat untuk sebagian besar beban.

`sync.Map` dioptimalkan (menurut dokumentasinya) untuk:

1. key yang **ditulis sekali dan dibaca berkali-kali** (cache append-only), atau
2. banyak goroutine yang membaca/menulis **set key yang saling lepas**.

Kekurangan `sync.Map`: API `any` (butuh type assertion), tidak ada `Len`, dan `Range` bukan snapshot konsisten. Sejak Go 1.24 implementasinya berbasis concurrent hash-trie, sehingga lebih baik untuk beban campuran, tapi kekurangan API-nya tetap ada.

Alternatif lain yang patut disebut: **RWMutex** kalau baca jauh lebih dominan (ukur dulu, karena di critical section pendek bisa lebih lambat dari Mutex), **sharding** untuk contention tinggi, dan **copy-on-write** dengan `atomic.Pointer` untuk data yang jarang berubah.

</details>

### Apakah map menyusut setelah `delete`?

<details><summary>Lihat jawaban</summary>

Tidak. `delete` hanya mengosongkan slot (atau menandainya sebagai tombstone). Struktur internal yang sudah dialokasikan tetap dipegang. `clear(m)` juga menghapus semua entry tapi mempertahankan kapasitas.

Dampaknya di production: cache atau map session yang pernah melonjak besar tetap memakan memori meskipun sudah hampir kosong.

Solusinya: buat map baru dengan ukuran sesuai isi saat ini, salin entry yang masih hidup, lalu lepaskan map lama untuk di-GC. Alternatifnya rotasi generasi secara periodik.

</details>

### Tipe apa saja yang boleh menjadi key map? Adakah jebakan saat runtime?

<details><summary>Lihat jawaban</summary>

Key harus **comparable**: bool, angka, string, pointer, channel, interface, array dari tipe comparable, dan struct yang semua field-nya comparable. Slice, map, dan func tidak boleh. Ini dicek saat compile.

Jebakan runtime:

- **Key interface** (`map[any]V`): kalau tipe dinamisnya tidak hashable, misalnya `[]int`, terjadi panic `hash of unhashable type []int` **saat runtime**.
- **NaN**: karena `NaN != NaN`, setiap `m[NaN] = x` membuat entry baru yang tidak bisa di-lookup maupun di-`delete`. Hanya `clear(m)` yang bisa menghapusnya.
- Struct key berisi pointer membandingkan **alamat**, bukan isi.

</details>

### Kenapa `map[T]struct{}` lebih disukai daripada `map[T]bool` untuk set?

<details><summary>Lihat jawaban</summary>

`struct{}` berukuran **0 byte**, sehingga slot value tidak memakan memori. Selain itu, maksudnya jelas: yang penting hanya keberadaan key, tidak ada state "false" yang ambigu.

`map[T]bool` tetap sah dan kadang lebih enak dibaca (`if seen[x]`), terutama untuk set kecil. Jawaban yang baik menyebut trade-off ini, bukan sekadar "struct{} selalu benar".

</details>

---

## Tebak Output

### Apa output program ini?

```go
func fill(m map[string]int) {
	m["a"] = 1
	m = map[string]int{"b": 2}
	m["c"] = 3
}

func main() {
	m := map[string]int{}
	fill(m)
	fmt.Println(m)
}
```

<details><summary>Lihat jawaban</summary>

```
map[a:1]
```

`m["a"] = 1` mengubah map milik caller, karena yang disalin hanya pointer ke struktur yang sama. Lalu `m = map[...]{...}` mengganti **salinan lokal** pointer ke map baru, sehingga `"b"` dan `"c"` masuk ke map baru yang tidak terlihat oleh caller. Go selalu pass-by-value; value sebuah map adalah pointer.

</details>

### Apa yang terjadi?

```go
type Server struct {
	routes map[string]string
}

func main() {
	var s Server
	fmt.Println(s.routes["/"], len(s.routes))
	s.routes["/"] = "home"
	fmt.Println("ok")
}
```

<details><summary>Lihat jawaban</summary>

Baris pertama mencetak string kosong dan `0`. Membaca dari nil map aman dan mengembalikan zero value. Baris berikutnya **panic**: `assignment to entry in nil map`, sehingga `"ok"` tidak pernah dicetak.

Perbaikannya: lazy init di method (`if s.routes == nil { s.routes = make(...) }`) atau sediakan constructor.

</details>

### Berapa output `len(m)` dan `m[nan]`?

```go
m := map[float64]string{}
nan := math.NaN()
m[nan] = "a"
m[nan] = "b"
m[1.0] = "c"
delete(m, nan)
fmt.Println(len(m), m[nan] == "")
```

<details><summary>Lihat jawaban</summary>

```
3 true
```

Setiap insert NaN membuat entry baru karena `NaN != NaN`, jadi ada 2 entry NaN + 1 entry `1.0`. `delete(m, nan)` tidak menemukan apa pun. Lookup `m[nan]` juga tidak pernah ketemu, sehingga mengembalikan zero value `""`. Hanya `clear(m)` yang bisa membuang entry NaN.

</details>

### Apakah kode ini aman?

```go
cache := map[string]int{}
var wg sync.WaitGroup
for i := range 10 {
	wg.Add(1)
	go func() {
		defer wg.Done()
		cache[strconv.Itoa(i)] = i
	}()
}
wg.Wait()
fmt.Println(len(cache))
```

<details><summary>Lihat jawaban</summary>

**Tidak aman.** Sepuluh goroutine menulis map tanpa sinkronisasi. Program ini bisa:

- mencetak `10` (kebetulan tidak bertabrakan),
- crash dengan `fatal error: concurrent map writes` (tidak bisa di-recover),
- atau gagal dengan cara lain, karena perilakunya undefined.

`go run -race` hampir pasti melaporkan data race. Perbaikannya: lindungi dengan `sync.Mutex`, atau kumpulkan hasil lewat channel lalu tulis ke map dari satu goroutine.

Catatan: sejak Go 1.22, variabel `i` di loop sudah per-iterasi, jadi masalah capture loop variable **tidak** ada di sini. Masalahnya murni race pada map.

</details>

---

## Live Coding

### Implementasikan cache TTL sederhana yang aman untuk concurrency

<details><summary>Lihat jawaban</summary>

```go
type entry[V any] struct {
	val     V
	expires time.Time
}

type TTLCache[K comparable, V any] struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[K]entry[V]
	now func() time.Time // bisa diganti di test
}

func NewTTLCache[K comparable, V any](ttl time.Duration) *TTLCache[K, V] {
	return &TTLCache[K, V]{ttl: ttl, m: make(map[K]entry[V]), now: time.Now}
}

func (c *TTLCache[K, V]) Set(k K, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = entry[V]{v, c.now().Add(c.ttl)}
}

func (c *TTLCache[K, V]) Get(k K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || c.now().After(e.expires) {
		delete(c.m, k) // lazy expiration
		var zero V
		return zero, false
	}
	return e.val, true
}
```

Hal yang biasanya ingin didengar interviewer:

- **Kenapa Mutex, bukan RWMutex?** `Get` juga menulis (lazy delete).
- **Bagaimana entry yang tidak pernah dibaca lagi dibersihkan?** Dengan janitor goroutine periodik yang bisa dihentikan lewat `context`/`Close`. Sebutkan juga bahwa map tidak menyusut, jadi untuk cache besar perlu rotasi atau batas ukuran (LRU).
- **Testability**: `now` bisa diinjeksi, sehingga test tidak perlu `time.Sleep`.
- **Thundering herd**: kalau banyak goroutine miss pada key yang sama dan masing-masing mengisi ulang, gunakan `singleflight`.

</details>

### Diberikan slice transaksi `{UserID, Amount}`, kembalikan total per user terurut dari terbesar. Jika total sama, urutkan berdasarkan UserID menaik.

<details><summary>Lihat jawaban</summary>

```go
type Tx struct {
	UserID int64
	Amount int64
}

type Total struct {
	UserID int64
	Sum    int64
}

func TotalsByUser(txs []Tx) []Total {
	sums := make(map[int64]int64)
	for _, t := range txs {
		sums[t.UserID] += t.Amount
	}
	out := make([]Total, 0, len(sums))
	for id, s := range sums {
		out = append(out, Total{id, s})
	}
	slices.SortFunc(out, func(a, b Total) int {
		if c := cmp.Compare(b.Sum, a.Sum); c != 0 {
			return c
		}
		return cmp.Compare(a.UserID, b.UserID)
	})
	return out
}
```

Poin yang dinilai:

- **Tie-breaker** wajib ada, karena tanpanya hasil bergantung pada urutan iterasi map yang acak.
- **Pre-size** slice dengan `len(sums)`.
- **Kompleksitas**: O(n + u log u), dengan u = jumlah user unik.
- Kalau hanya butuh top-k dari u yang sangat besar, sebutkan **min-heap** berukuran k (`container/heap`), O(u log k).

</details>

---

## Tips Interview

**Apa yang dicari interviewer**

- Kamu tahu map adalah **pointer** ke struktur runtime, dan bisa menjelaskan akibatnya saat di-pass ke fungsi.
- Kamu bisa menjelaskan internals **di level yang tepat**: Swiss Table (group, control byte, H1/H2, extendible hashing) untuk Go 1.24+, dan bucket + overflow untuk versi lama. Kamu juga sadar bahwa ini detail implementasi.
- Kamu **refleks memikirkan concurrency**. Begitu melihat map global di HTTP handler, kamu langsung bertanya "siapa saja yang menulis ke sini?".
- Kamu bisa memilih **Mutex vs RWMutex vs sync.Map vs sharding** dengan alasan, bukan hafalan.
- Kamu menulis kode yang **deterministik**: mengurutkan key, memberi tie-breaker.

**Red flag yang harus dihindari**

- Bilang "map di Go itu thread-safe", atau "pakai `sync.Map` saja biar aman" tanpa menyebut trade-off.
- Mengira `fatal error: concurrent map writes` bisa ditangani dengan `recover`.
- Bergantung pada urutan iterasi map di output atau test.
- Mengembalikan map internal dari struct yang dilindungi mutex.
- Lazy init map **di luar** lock.
- Tidak tahu bahwa map tidak menyusut, lalu menyarankan `delete` sebagai cara "membebaskan memori".

**Cara menjelaskan dengan meyakinkan**

- Mulai dari **konsep** (hash table, O(1) rata-rata), lalu **mekanisme** (group/control byte, probing, growth), lalu **konsekuensi praktis** (urutan acak, tidak addressable, tidak menyusut).
- Kaitkan dengan **pengalaman production**: "Saya pernah melihat service crash karena `concurrent map writes` di handler. Sejak itu `-race` wajib di CI."
- Saat memilih sinkronisasi, katakan "default saya Mutex. Saya baru pindah ke RWMutex atau sync.Map kalau profil atau benchmark menunjukkan contention". Ini menunjukkan kamu mengukur, bukan menebak.
- Kalau ditanya detail versi yang kamu tidak yakin, katakan dengan jujur, lalu jelaskan prinsip yang tetap berlaku. Interviewer lebih menghargai itu daripada jawaban yang dikarang.
