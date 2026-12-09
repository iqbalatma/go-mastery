// Package schedlab berisi latihan untuk topik "Goroutine & Scheduler G-M-P".
//
// Semua test dijalankan dengan -race. Fungsi yang menjalankan goroutine
// WAJIB menunggu semua goroutine-nya selesai sebelum return (jangan bocor).
package schedlab

// ===== Pemanasan 1 =====

// JalankanSemua menjalankan setiap fungsi di fns pada goroutine-nya sendiri
// (semuanya BERSAMAAN, bukan satu per satu), lalu menunggu sampai semuanya
// selesai sebelum return. fns kosong/nil → langsung return.
func JalankanSemua(fns []func()) {
	// TODO: implementasikan
}

// ===== Pemanasan 2 =====

// KuadratParalel mengembalikan slice baru berisi kuadrat setiap elemen nums,
// dengan urutan yang sama. Hitung setiap elemen di goroutine terpisah.
// Input kosong/nil → slice kosong (len 0).
func KuadratParalel(nums []int) []int {
	// TODO: implementasikan
	return nil
}

// ===== Soal 1 =====

// SumParalel menjumlahkan nums dengan membaginya menjadi `workers` potongan
// yang dijumlahkan paralel, masing-masing oleh satu goroutine.
//
//   - workers <= 0 → pakai runtime.GOMAXPROCS(0).
//   - workers > len(nums) → cukup len(nums) goroutine (jangan spawn goroutine
//     yang tidak punya pekerjaan).
//   - nums kosong → 0.
func SumParalel(nums []int, workers int) int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 2 =====

// HitungSampaiBerhenti menjalankan loop CPU-bound yang terus menambah sebuah
// penghitung, dan berhenti segera setelah stop ditutup. Kembalikan nilai
// penghitung terakhir.
//
// Loop harus memeriksa stop TANPA blocking (stop belum ditutup → lanjut
// menghitung). Jika stop sudah ditutup sebelum fungsi dipanggil, boleh
// mengembalikan 0.
func HitungSampaiBerhenti(stop <-chan struct{}) int {
	// TODO: implementasikan
	return 0
}

// ===== Soal 3 =====

// AmbilSemua memanggil fetch(id) untuk setiap id SECARA BERSAMAAN (satu
// goroutine per id) dan mengembalikan hasilnya dengan urutan yang sama dengan
// ids. fetch adalah operasi blocking (anggap saja HTTP call yang lambat).
// ids kosong/nil → slice kosong (len 0).
func AmbilSemua(ids []int, fetch func(id int) string) []string {
	// TODO: implementasikan
	return nil
}

// ===== Soal 4 =====

// SchedStat adalah isi satu baris output GODEBUG=schedtrace=X.
type SchedStat struct {
	WaktuMs     int   // angka setelah "SCHED ", tanpa "ms"
	GOMAXPROCS  int   // gomaxprocs=
	IdleProcs   int   // idleprocs=
	Threads     int   // threads=
	GlobalQueue int   // runqueue= (antrian global)
	LocalQueues []int // isi kurung siku pertama: panjang run queue lokal tiap P
}

// ParseSchedTrace mem-parse satu baris schedtrace, misalnya:
//
//	SCHED 1001ms: gomaxprocs=4 idleprocs=0 threads=6 spinningthreads=0 needspinning=1 idlethreads=1 runqueue=2 [ 0 1 0 1 ] schedticks=[ 44 43 45 46 ]
//
// Field lain yang tidak ada di SchedStat diabaikan. Kembalikan error jika
// baris tidak diawali "SCHED ", jika salah satu field wajib (gomaxprocs,
// idleprocs, threads, runqueue) tidak ada atau bukan angka, atau jika jumlah
// angka di kurung siku pertama tidak sama dengan gomaxprocs.
func ParseSchedTrace(line string) (SchedStat, error) {
	// TODO: implementasikan
	return SchedStat{}, nil
}

// ===== Soal 5 =====

// KapasitasLokal adalah kapasitas run queue lokal tiap P (sama dengan runtime Go).
const KapasitasLokal = 256

// Proc adalah simulasi sebuah P. Goroutine diwakili angka > 0; 0 berarti kosong.
type Proc struct {
	RunNext int   // slot "berikutnya": goroutine yang baru dibuat oleh P ini
	Local   []int // run queue lokal, index 0 = kepala (diambil duluan)
	Tick    int   // berapa kali FindRunnable dipanggil untuk P ini
}

// Sched adalah simulasi scheduler: satu antrian global + beberapa P.
type Sched struct {
	Global []int // antrian global, index 0 = kepala
	P      []*Proc
}

// Spawn mensimulasikan `go f()` yang dijalankan oleh P ke-p, untuk goroutine g:
//
//  1. g masuk ke RunNext milik P tersebut.
//  2. Jika RunNext sebelumnya terisi, goroutine lama itu ditendang ke EKOR Local.
//  3. Jika Local sudah berisi KapasitasLokal elemen saat akan ditambah,
//     pindahkan SETENGAH Local dari kepala (KapasitasLokal/2 elemen) ditambah
//     goroutine yang ditendang tadi ke ekor Global (urutan dipertahankan:
//     setengah kepala dulu, lalu goroutine yang ditendang).
func (s *Sched) Spawn(p int, g int) {
	// TODO: implementasikan
}

// FindRunnable mensimulasikan P ke-p mencari goroutine berikutnya untuk
// dijalankan. Urutan (versi sederhana runtime.findRunnable):
//
//  1. Tick++. Jika Tick%61 == 0 dan Global tidak kosong → ambil kepala Global.
//  2. Jika RunNext != 0 → kembalikan itu (dan kosongkan RunNext).
//  3. Jika Local tidak kosong → ambil kepala Local.
//  4. Jika Global tidak kosong → ambil kepala Global.
//  5. Work stealing: periksa P lain mulai dari p+1, p+2, ... (memutar, tanpa
//     dirinya sendiri). P korban pertama yang Local-nya tidak kosong dicuri
//     ceil(n/2) elemen dari KEPALA Local-nya. Elemen curian pertama
//     dikembalikan untuk dijalankan; sisanya ditambahkan ke ekor Local milik
//     pencuri. RunNext korban tidak ikut dicuri.
//  6. Tidak ada apa-apa → (0, false).
func (s *Sched) FindRunnable(p int) (int, bool) {
	// TODO: implementasikan
	return 0, false
}
