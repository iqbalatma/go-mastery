# Interview: Slice: Header, Backing Array & append

Pertanyaan slice muncul di hampir semua interview Go, dari junior sampai senior. Bedanya di kedalaman: junior cukup tahu `len` vs `cap`, senior diharapkan bisa menjelaskan aliasing, growth, dan implikasinya ke GC dan concurrency. Jawab dulu di kepala (atau di kertas), baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda array dan slice di Go?

<details><summary>Lihat jawaban</summary>

- **Array** `[N]T` adalah value: ukurannya bagian dari tipe, di-assign atau dioper dengan menyalin seluruh isinya, comparable dengan `==`, dan bisa jadi key map.
- **Slice** `[]T` adalah descriptor 24 byte `{pointer, len, cap}` yang menunjuk ke backing array. Meng-assign slice menyalin header-nya saja, jadi kedua slice berbagi data. Slice tidak comparable (kecuali dengan `nil`).

Poin plus: sebutkan kapan array lebih tepat, misalnya data berukuran tetap seperti hash `[32]byte` sebagai key map, atau buffer kecil yang tidak perlu alokasi heap.

</details>

### Jelaskan len dan cap. Kapan keduanya berbeda?

<details><summary>Lihat jawaban</summary>

`len` adalah jumlah elemen yang bisa diakses lewat index. `cap` adalah jumlah elemen dari pointer slice sampai akhir backing array. Keduanya berbeda setelah `make([]T, n, m)` dengan m > n, setelah re-slicing (`s[1:3]` dari slice 5 elemen punya len 2, cap 4), dan setelah `append` mengalokasi dengan cadangan.

`s[i]` dibatasi oleh len, sedangkan re-slice `s[a:b]` dibatasi oleh cap. Jadi `s[:cap(s)]` bisa "membuka" elemen tersembunyi.

</details>

### Apa yang terjadi saat kita memanggil append?

<details><summary>Lihat jawaban</summary>

Jika `len < cap`, elemen ditulis ke backing array yang sama dan dikembalikan header dengan len+1, tanpa alokasi. Jika penuh, runtime (`growslice`) mengalokasi array baru, menyalin elemen lama, menulis elemen baru, dan mengembalikan header yang menunjuk ke array baru.

Karena pemanggil tidak tahu kasus mana yang terjadi, hasil `append` harus di-assign dan tidak boleh diasumsikan berbagi atau tidak berbagi memori dengan slice lama. Biayanya teramortisasi O(1).

</details>

### Bagaimana slice tumbuh ketika penuh?

<details><summary>Lihat jawaban</summary>

Jika kebutuhan melebihi 2× cap lama, cap baru = kebutuhan. Jika cap lama < 256, cap digandakan. Di atas 256, cap tumbuh dengan rumus `newcap += (newcap + 768) / 4`, transisi halus dari ~2× menuju ~1.25×. Hasilnya kemudian dibulatkan ke size class memory allocator, sehingga cap akhir sering lebih besar (misalnya 512 → 848 untuk `[]int`).

Jawaban senior: tekankan bahwa ini **detail implementasi** yang berubah antar versi (sebelum Go 1.18 ambangnya 1024 dengan faktor 1.25 yang tajam), jadi kode tidak boleh bergantung padanya. Yang penting adalah amortized O(1) dan pentingnya pre-allocation.

</details>

### Kenapa fungsi yang memodifikasi slice biasanya mengembalikan slice baru?

<details><summary>Lihat jawaban</summary>

Karena slice dioper by value: fungsi menerima salinan header. Mengubah elemen (`s[0] = x`) terlihat oleh pemanggil karena backing array-nya sama, tapi mengubah len/cap/pointer (lewat `append` atau re-slice) hanya mengubah header lokal. Dengan mengembalikan slice (`s = f(s)`), pemanggil mendapat header terbaru. Ini konvensi yang sama dengan `append`. Alternatifnya `*[]T`, tapi itu jarang idiomatik.

</details>

### Apa beda nil slice dan empty slice? Kapan perbedaannya penting?

<details><summary>Lihat jawaban</summary>

`var s []T` adalah nil (pointer nil, len 0, cap 0). `[]T{}` atau `make([]T, 0)` punya pointer non-nil, len 0. Hampir semua operasi (`len`, `range`, `append`, re-slice `[0:0]`) memperlakukan keduanya sama.

Perbedaannya terlihat di `s == nil`, `reflect.DeepEqual(nilSlice, emptySlice)` (false), dan `encoding/json` (`null` vs `[]`). Di API web ini penting: klien sering crash menerima `null` padahal mengharapkan array. Best practice: cek dengan `len(s) == 0`, dan inisialisasi eksplisit di batas serialisasi.

</details>

### Bagaimana sebuah sub-slice bisa menyebabkan memory leak?

<details><summary>Lihat jawaban</summary>

GC bekerja per objek. Selama ada slice yang menunjuk ke bagian mana pun dari sebuah backing array, **seluruh** array tetap hidup. Contoh: membaca file 100 MB lalu menyimpan `data[:20]` di cache global akan menahan 100 MB. Solusinya `slices.Clone`/`bytes.Clone` sebelum disimpan.

Varian kedua: setelah memotong slice berisi pointer (`s = s[:n-1]`), elemen di luar len masih mereferensikan objek, sehingga objek itu tidak bisa di-GC. Solusinya nol-kan elemen tersebut atau pakai `clear`. `slices.Delete` sudah melakukannya sejak Go 1.22.

</details>

### Apakah aman beberapa goroutine menulis ke satu slice?

<details><summary>Lihat jawaban</summary>

`append` dari banyak goroutine **tidak aman**: itu data race pada header dan backing array, dan elemen bisa hilang. Tapi menulis ke **index yang berbeda** dari slice yang sudah dialokasikan (`results[i] = ...`) aman, karena setiap goroutine menyentuh lokasi memori yang berbeda dan header tidak berubah. Sinkronisasi tetap diperlukan sebelum *membaca* hasilnya (misalnya `wg.Wait()`), yang memberi relasi happens-before.

Poin plus: sebutkan false sharing. Goroutine yang menulis ke index bersebelahan dengan sangat sering bisa saling memperlambat karena berbagi cache line, meski secara logika benar.

</details>

---

## Tebak Output

### Soal 1

```go
a := []int{1, 2, 3, 4, 5}
b := a[1:3]
b = append(b, 99)
fmt.Println(a)
```

<details><summary>Lihat jawaban</summary>

`[1 2 3 99 5]`

`b` adalah `[2 3]` dengan cap 4 (dari index 1 sampai akhir `a`). `append` masih punya ruang, jadi ia menulis ke posisi berikutnya di backing array yang sama, yaitu `a[3]`. Untuk mencegahnya: `b := a[1:3:3]`.

</details>

### Soal 2

```go
func add(s []int) {
    s = append(s, 4)
    s[0] = 100
}

func main() {
    s1 := []int{1, 2, 3}
    add(s1)
    s2 := make([]int, 3, 10)
    add(s2)
    fmt.Println(s1, s2)
}
```

<details><summary>Lihat jawaban</summary>

`[1 2 3] [100 0 0]`

- `s1` punya cap 3: `append` mengalokasi array baru, lalu `s[0] = 100` menulis ke array **baru**. Pemanggil tidak melihat apa pun.
- `s2` punya cap 10: `append` menulis 4 ke backing array yang sama (di index 3, tak terlihat karena len pemanggil tetap 3), lalu `s[0] = 100` menulis ke array yang **sama**, sehingga terlihat.

Jebakannya: perilaku fungsi yang sama bergantung pada cap input. Inilah alasan kenapa kontrak "jangan menulis ke slice milik pemanggil" penting.

</details>

### Soal 3

```go
s := []int{1, 2, 3}
for i, v := range s {
    if i == 0 {
        s = append(s, 4)
        s[2] = 30
    }
    fmt.Print(v, " ")
}
```

<details><summary>Lihat jawaban</summary>

`1 2 3`

Range mengevaluasi `s` **sekali** dan menyimpan header aslinya (len 3, menunjuk array lama). `append` pada cap 3 mengalokasi array baru, dan `s[2] = 30` menulis ke array baru itu. Loop tetap membaca array lama, jadi tetap 3 iterasi dengan nilai lama. Jika cap awal lebih besar, outputnya akan `1 2 30`. Ini kombinasi dua jebakan sekaligus.

</details>

### Soal 4

```go
var a []int
b := []int{}
fmt.Println(a == nil, b == nil, len(a) == len(b))
out, _ := json.Marshal(map[string][]int{"a": a, "b": b})
fmt.Println(string(out))
```

<details><summary>Lihat jawaban</summary>

```
true false true
{"a":null,"b":[]}
```

</details>

### Soal 5

```go
s := make([]int, 0, 1)
p := func() *int { s = append(s, 1); return &s[0] }()
s = append(s, 2)
*p = 100
fmt.Println(s)
```

<details><summary>Lihat jawaban</summary>

`[1 2]`

Setelah `append` pertama, len 1 dan cap 1, dan `p` menunjuk ke `s[0]` di array A. `append(s, 2)` penuh, jadi data disalin ke array B. `*p = 100` menulis ke array A yang sudah tidak dipakai `s`. Pointer ke elemen slice menjadi basi setelah realokasi.

</details>

---

## Live Coding

### Hapus semua elemen yang memenuhi predikat, in-place, tanpa alokasi.

<details><summary>Lihat jawaban</summary>

```go
func DeleteFunc[T any](s []T, del func(T) bool) []T {
    w := 0
    for _, v := range s {
        if !del(v) {
            s[w] = v
            w++
        }
    }
    clear(s[w:]) // lepaskan referensi untuk GC
    return s[:w]
}
```

Yang dicari interviewer:

- Teknik dua pointer, O(n), satu kali lewat.
- **Tidak** memakai `append` ke slice baru (O(n) alokasi), dan **tidak** memakai `copy` per penghapusan (O(n²)).
- Bonus `clear` di ekor, lalu sebutkan bahwa ini sama dengan `slices.DeleteFunc`.
- Sebutkan kontraknya: slice input tidak boleh dipakai lagi oleh pemanggil.

</details>

### Implementasikan antrian (queue) berbasis slice. Apa masalahnya jika Dequeue memakai `q = q[1:]`?

<details><summary>Lihat jawaban</summary>

`q = q[1:]` itu O(1), tapi pointer slice terus maju sehingga **ruang di depan tidak pernah dipakai ulang**. Saat `append` berikutnya penuh, Go menyalin hanya elemen yang terlihat ke array baru. Jadi secara amortisasi memori tidak bocor tanpa batas, tapi:

1. Elemen pointer di depan masih ditahan sampai realokasi (perlu dinolkan dulu: `q[0] = zero`).
2. Untuk antrian panjang dengan arus stabil, terjadi realokasi berulang.

Solusi yang lebih baik adalah **ring buffer**: array berukuran tetap dengan index `head` dan `tail` modulo kapasitas, lalu tumbuh dengan menyalin ke array dua kali lebih besar saat penuh.

```go
type Queue[T any] struct {
    buf        []T
    head, size int
}

func (q *Queue[T]) Push(v T) {
    if q.size == len(q.buf) {
        nb := make([]T, max(4, 2*len(q.buf)))
        for i := range q.size {
            nb[i] = q.buf[(q.head+i)%len(q.buf)]
        }
        q.buf, q.head = nb, 0
    }
    q.buf[(q.head+q.size)%len(q.buf)] = v
    q.size++
}

func (q *Queue[T]) Pop() (T, bool) {
    var zero T
    if q.size == 0 {
        return zero, false
    }
    v := q.buf[q.head]
    q.buf[q.head] = zero
    q.head = (q.head + 1) % len(q.buf)
    q.size--
    return v, true
}
```

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Model mental, bukan hafalan.** Saat ditanya soal tebak output, gambar header dan backing array di papan/kertas. Menggambar `ptr/len/cap` dengan panah ke array langsung menunjukkan kamu paham, bahkan sebelum menjawab.
- **Kaitan ke production.** Setiap fakta teknis sebaiknya diikuti "...dan ini pernah/bisa menyebabkan bug X". Contoh: aliasing yang menimpa data antar request, JSON `null`, cache yang menahan buffer besar.
- **Tahu batas pengetahuanmu.** "Angka growth persisnya detail implementasi dan berubah antar versi, tapi pola besarnya begini..." terdengar jauh lebih senior daripada hafalan angka yang salah.

**Red flag yang harus dihindari:**

- Mengatakan "slice itu pass by reference". Yang benar: semua di Go pass by value. Yang disalin adalah header yang *berisi* pointer.
- Mengatakan "append selalu membuat slice baru" atau "append selalu memodifikasi slice asli". Keduanya salah: itu bergantung pada cap.
- Memakai `s == nil` untuk cek kosong, atau tidak tahu bedanya dengan `len(s) == 0`.
- Menjawab soal concurrency dengan "pakai mutex saja" tanpa menyebut bahwa menulis ke index berbeda sudah aman.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari struktur: "Slice itu header 24 byte berisi pointer, len, dan cap."
2. Jelaskan aturan: "Slicing berbagi; append menulis di tempat kalau masih ada cap."
3. Tunjukkan konsekuensi lewat contoh kecil, lalu sebutkan cara pencegahannya (`s[a:b:b]`, `slices.Clone`).
4. Tutup dengan trade-off: "Pre-allocate jika ukurannya diketahui; clone jika data akan hidup lebih lama dari buffer sumbernya."

**Pertanyaan balik yang bagus** (jika diberi kesempatan): "Di codebase kalian, apakah ada konvensi untuk fungsi yang menerima slice, misalnya boleh dimutasi atau tidak?" Pertanyaan ini menunjukkan kamu memikirkan kontrak API, bukan sekadar sintaks.
