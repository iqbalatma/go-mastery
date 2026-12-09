# Interview: Benchmark yang Benar (b.Loop)

Pertanyaan benchmark muncul di interview senior dan di diskusi desain: "Bagaimana kamu membuktikan optimasi ini bermanfaat?" Interviewer ingin melihat bahwa kamu tidak percaya satu angka, tahu jebakan compiler, dan bisa menjelaskan noise. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Bagaimana package testing menentukan berapa kali benchmark dijalankan?

<details><summary>Lihat jawaban</summary>

Ia menargetkan `-benchtime` (default 1 detik). Dengan gaya `b.N`, fungsi benchmark dipanggil berulang dengan `b.N` yang membesar (dimulai dari 1) sampai satu run cukup lama, lalu hanya run terakhir yang dilaporkan. Dengan `b.Loop` (Go 1.24), fungsi dipanggil sekali dan penambahan iterasi terjadi di dalam `b.Loop`. `-benchtime 1000x` memaksa jumlah iterasi tetap.

</details>

### Apa kelebihan `b.Loop` dibanding `for i := 0; i < b.N; i++`?

<details><summary>Lihat jawaban</summary>

1. Fungsi benchmark (dan setup-nya) dipanggil sekali per pengukuran, bukan berkali-kali.
2. Timer otomatis di-reset saat `b.Loop` pertama dipanggil dan dihentikan saat loop selesai, jadi tidak perlu `ResetTimer`/`StopTimer` untuk setup/cleanup.
3. Argumen dan hasil pemanggilan di dalam badan loop dijaga tetap hidup, sehingga compiler tidak bisa menghapus pekerjaan yang diukur (dead code elimination).

Batasannya: perlindungan hanya untuk statement yang secara sintaksis di dalam loop, dan kondisi harus ditulis persis `for b.Loop()`. Jangan mencampur `b.Loop` dengan loop `b.N`.

</details>

### Apa itu dead code elimination dan bagaimana ia merusak benchmark?

<details><summary>Lihat jawaban</summary>

Compiler menghapus perhitungan yang hasilnya tidak dipakai dan tidak punya efek samping, terutama setelah inlining dan dengan argumen konstan. Benchmark gaya `b.N` yang memanggil `kuadrat(12345)` tanpa memakai hasilnya bisa melaporkan ~0,2 ns/op: waktu loop kosong. Solusi: `b.Loop`, atau di kode lama, simpan hasil ke variabel sink package-level dan ambil input dari variabel, bukan konstanta.

</details>

### Kapan memakai `b.ResetTimer`, `b.StopTimer`, dan `b.StartTimer`?

<details><summary>Lihat jawaban</summary>

`ResetTimer` setelah setup di benchmark gaya `b.N` (tidak perlu dengan `b.Loop`). `StopTimer`/`StartTimer` untuk mengecualikan kerja per iterasi, tapi keduanya punya overhead yang bisa melebihi kode yang diukur pada micro-benchmark. Alternatifnya: siapkan banyak input di setup, atau ukur gabungan lalu kurangi dengan benchmark bagian yang tidak diinginkan.

</details>

### Kenapa ns/op saja tidak cukup? Apa arti B/op dan allocs/op?

<details><summary>Lihat jawaban</summary>

B/op dan allocs/op adalah rata-rata byte dan jumlah alokasi heap per iterasi. Alokasi menambah beban GC untuk **seluruh** program, jadi fungsi yang sedikit lebih cepat tapi banyak alokasi bisa membuat throughput server turun. Di hot path, mengurangi allocs/op sering lebih berdampak daripada memangkas beberapa ns/op. Catatan: B/op dibulatkan ke size class allocator (string 400 byte → 416 B/op).

</details>

### Bagaimana kamu membandingkan dua versi kode secara benar?

<details><summary>Lihat jawaban</summary>

1. Mesin tenang, tanpa `-race`/`-cover`.
2. `-count 10` (minimal 5–6) untuk setiap versi, idealnya bergantian atau dengan urutan diacak.
3. `benchstat lama.txt baru.txt`: median, rentang kepercayaan, dan uji Mann-Whitney U. `~` berarti tidak terbukti beda.
4. Abaikan perbedaan di bawah noise floor yang diketahui dari A/A test.
5. Untuk keputusan besar, konfirmasi dengan benchmark end-to-end atau profil production.

</details>

### Kenapa benchstat memakai Mann-Whitney U, bukan t-test?

<details><summary>Lihat jawaban</summary>

Distribusi waktu benchmark biasanya tidak normal: miring ke kanan dengan outlier (GC, interupsi OS). Mann-Whitney adalah uji non-parametrik berbasis peringkat, tidak mengasumsikan normalitas, dan tahan outlier. Untuk alasan yang sama benchstat melaporkan median, bukan mean.

</details>

### Kenapa `-count 3` tidak bisa menghasilkan perbedaan signifikan di benchstat?

<details><summary>Lihat jawaban</summary>

Dengan 3 vs 3 sampel, ada C(6,3) = 20 susunan peringkat yang sama mungkin. Pemisahan total (semua sampel satu sisi lebih kecil) hanya 2 dari 20 susunan (dua arah), jadi p minimum 0,1 > 0,05. Butuh minimal 4 per sisi (p min ≈ 0,029), dan 5 per sisi memberi p min ≈ 0,008.

</details>

### Bagaimana menulis test performa di CI tanpa flaky?

<details><summary>Lihat jawaban</summary>

Jangan membandingkan waktu dengan ambang batas. Pakai ukuran deterministik: `testing.AllocsPerRun` untuk menjaga jumlah alokasi, hitungan operasi (jumlah query, perbandingan, panggilan), atau kompleksitas (jumlah operasi untuk n dan 2n). Benchmark waktu dijalankan terpisah dengan benchstat, misalnya di job nightly di mesin khusus.

</details>

### Apa yang diukur `b.RunParallel` dan kapan berguna?

<details><summary>Lihat jawaban</summary>

`RunParallel` menjalankan badan benchmark di banyak goroutine (default GOMAXPROCS) yang berbagi total `b.N` iterasi lewat `pb.Next()`. ns/op yang dilaporkan adalah waktu total dibagi total iterasi. Berguna untuk mengukur skalabilitas dan contention struktur data concurrent (mutex vs sharded map vs atomic), dikombinasikan dengan `-cpu 1,4,8`.

</details>

---

## Tebak Output

### Soal 1

```go
func kuadrat(x int) int { return x * x }

func BenchmarkKuadratN(b *testing.B) {
	for i := 0; i < b.N; i++ {
		kuadrat(12345)
	}
}
```

Kira-kira berapa ns/op di CPU modern, dan apa artinya?

<details><summary>Lihat jawaban</summary>

Sangat kecil, di bawah 1 ns. Hasil asli di Apple M4: `0.2294 ns/op`. Itu waktu loop kosong: `kuadrat` di-inline, argumennya konstan, hasilnya dibuang, jadi semuanya dihapus compiler. Dengan `for b.Loop()` hasilnya `1.603 ns/op` karena pekerjaan tetap dilakukan. Angka di bawah ~1 ns/op hampir selalu tanda DCE.

</details>

### Soal 2

```go
calls, setup := 0, 0
flag.Set("test.benchtime", "500x")
testing.Benchmark(func(b *testing.B) {
	calls++
	setup++
	for range b.N {
	}
})
fmt.Println(calls, setup)
```

<details><summary>Lihat jawaban</summary>

`2 2`

Gaya `b.N` selalu dimulai dengan run `b.N = 1`, lalu run dengan `b.N = 500`. Setup ikut berjalan dua kali. Dengan `for b.Loop()`, hasilnya `1 1`. Pada benchtime default (1s), gaya `b.N` bisa memanggil fungsi 6 kali atau lebih.

</details>

### Soal 3

`BenchmarkMutexParalel` (satu `sync.Mutex` global, `RunParallel`, `Lock; counter++; Unlock`) dijalankan dengan `-cpu 1,4,10`. Bagaimana pola ns/op-nya?

<details><summary>Lihat jawaban</summary>

Naik drastis seiring jumlah CPU. Hasil asli: `1.949 ns/op` (1 CPU), `63.01 ns/op` (4), `76.73 ns/op` (10). Tanpa perebutan, lock sangat murah; dengan banyak goroutine berebut satu lock, setiap operasi menunggu dan cache line lock berpindah antar core. Menambah CPU tidak menambah throughput untuk sumber daya yang diserialisasi.

</details>

### Soal 4

Benchmark lama vs baru, masing-masing `-count 3`. Semua sampel baru 50% lebih cepat dari semua sampel lama. Apa yang ditampilkan benchstat untuk kolom perubahan?

<details><summary>Lihat jawaban</summary>

`~` dengan p=0.100. Tiga sampel per sisi tidak pernah cukup untuk p ≤ 0.05, sekuat apa pun perbedaannya. benchstat menolak menyatakan perbedaan tanpa bukti statistik yang cukup. Jalankan ulang dengan `-count 10`.

</details>

### Soal 5

```go
parts := strings.Fields(strings.Repeat("kata ", 100))
// builder: hitung total panjang, Grow, WriteString semua
```

`-benchmem` menunjukkan berapa B/op untuk hasil 400 byte?

<details><summary>Lihat jawaban</summary>

`416 B/op, 1 allocs/op`. Allocator Go membulatkan permintaan 400 byte ke size class 416 byte. B/op adalah ukuran yang benar-benar dialokasikan, bukan panjang data.

</details>

---

## Live Coding

### Tulis benchmark untuk `func Parse(r io.Reader) (*Doc, error)` dengan input file fixture beberapa ukuran.

<details><summary>Lihat jawaban</summary>

```go
func BenchmarkParse(b *testing.B) {
	for _, name := range []string{"kecil.json", "sedang.json", "besar.json"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if _, err := Parse(bytes.NewReader(data)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
```

Poin yang dicari: file dibaca sekali di luar loop (bukan `os.Open` di dalam loop, yang akan mengukur I/O disk), `bytes.NewReader` murah dan memberi reader segar per iterasi, `SetBytes` untuk MB/s, `ReportAllocs`, beberapa ukuran input, dan error tetap dicek (benchmark yang diam-diam gagal mengukur jalur error).

</details>

### Rekanmu mengklaim versi baru 7% lebih cepat berdasarkan ini. Apa responsmu?

```
lama: BenchmarkEncode-10  1000000  1043 ns/op
baru: BenchmarkEncode-10  1000000   971 ns/op
```

<details><summary>Lihat jawaban</summary>

Satu sampel per versi tidak bisa membedakan perubahan 7% dari noise. A/A test di mesin biasa sering menunjukkan variasi 5–10% antar run kode yang sama. Minta: `-count 10` per versi, dijalankan bergantian atau diacak, di mesin tenang, lalu `benchstat`. Tanyakan juga allocs/op (perubahan alokasi lebih bisa dipercaya karena deterministik), dan apakah benchmark-nya memakai `b.Loop` atau sink sehingga tidak terkena dead code elimination. Jika hasil tetap signifikan, tanyakan dampaknya ke metrik end-to-end.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Skeptisisme terhadap angka.** "Satu run tidak berarti" dan "berapa noise floor-nya?" adalah kalimat senior.
- **Pemahaman compiler.** Menyebut inlining, dead code elimination, dan kenapa `b.Loop` ada.
- **Fokus ke dampak.** Allocs/op dan efek ke GC, perbandingan di beberapa ukuran input, dan konfirmasi end-to-end.

**Red flag yang harus dihindari:**

- Melaporkan hasil benchmark tunggal sebagai fakta.
- Benchmark dengan `-race` aktif, atau setup di dalam loop yang terukur.
- Menulis test CI dengan ambang batas waktu.
- Tidak curiga melihat 0,3 ns/op.
- Mengoptimasi berdasarkan micro-benchmark tanpa bukti bahwa kode itu ada di hot path (lihat profil dulu).

**Cara menjelaskan dengan meyakinkan:**

1. "Saya tulis benchmark dengan `b.Loop`, setup di luar, `ReportAllocs`, beberapa ukuran input."
2. "Saya jalankan `-count 10` untuk kedua versi, bergantian, lalu benchstat."
3. "Saya hanya percaya perbedaan yang signifikan dan di atas noise floor mesin saya."
4. "Untuk menjaga regresi, saya tambahkan test `AllocsPerRun` yang deterministik di CI."
