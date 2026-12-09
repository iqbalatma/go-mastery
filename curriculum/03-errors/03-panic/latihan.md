# Latihan: panic, recover & Batas Aplikasi

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/03-errors/03-panic/`.

**File pendukung:** `pendukung.go` berisi `PanicError` (nilai panic + stack, dengan `Unwrap`), interface `Tx`, dan tipe `Selesai` beserta konstantanya. Kamu tidak perlu mengubahnya.

**Catatan Soal 4:** test-nya menjalankan pemeriksaan di **proses terpisah**. Alasannya, panic yang tidak di-recover di goroutine akan mematikan seluruh proses test, termasuk test lain. Jika kamu lupa me-recover di dalam goroutine, test akan melaporkan "proses test MATI karena panic di goroutine task" beserta potongan stack trace-nya.

**Mulai dari sini:** dua soal **Pemanasan** melatih konsep di bagian 🌱 Dasar (`recover` dengan named return, pola `Must`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — AmanBagi ⭐

**Test:** `TestPemanasan01AmanBagi`

Kembalikan `a / b`. **Jangan** mengecek `b == 0` lebih dulu: biarkan runtime panic, lalu tangkap di fungsi deferred dan ubah menjadi error.

```go
AmanBagi(10, 2) // 5, nil
AmanBagi(10, 0) // 0, "pembagian gagal: runtime error: integer divide by zero"
```

Tentu di kode nyata kamu cukup mengecek `b == 0`. Soal ini sengaja melatih mekanismenya.

<details><summary>Petunjuk</summary>

Signature-nya sudah memakai named return `(hasil int, err error)`. Di awal fungsi: `defer func() { if r := recover(); r != nil { hasil, err = 0, fmt.Errorf("pembagian gagal: %v", r) } }()`. Lalu `return a / b, nil`.

</details>

---

## Pemanasan 2 — MustPort ⭐

**Test:** `TestPemanasan02MustPort`

Fungsi gaya `Must` untuk nilai yang ditulis programmer. Port valid (1–65535) dikembalikan. Selain itu, **panic** dengan nilai string `port tidak valid: <s>`.

```go
MustPort("8080") // 8080
MustPort("abc")  // panic("port tidak valid: abc")
MustPort("0")    // panic("port tidak valid: 0")
```

<details><summary>Petunjuk</summary>

`strconv.Atoi`, lalu cek rentang. Test membandingkan nilai panic dengan `==`, jadi panic dengan **string**, bukan error.

</details>

---

## Soal 1 — Coba ⭐⭐

**Test:** `TestSoal01Coba`

Jalankan `f`. Jika `f` panic, kembalikan `*PanicError{Value, Stack}`. Jika tidak, kembalikan `nil` literal.

```go
err := Coba(func() { panic("rusak") })
var pe *PanicError
errors.As(err, &pe) // true, pe.Value == "rusak"

err = Coba(func() { panic(fmt.Errorf("w: %w", errSentinel)) })
errors.Is(err, errSentinel) // true, lewat PanicError.Unwrap

err = Coba(func() { panic(nil) })
// pe.Value bertipe *runtime.PanicNilError (Go 1.21+)
```

Test memeriksa bahwa `Stack` memuat nama fungsi yang panic. Artinya `debug.Stack()` harus diambil **di dalam** fungsi deferred, saat stack goroutine yang panic masih utuh.

<details><summary>Petunjuk</summary>

Pakai named return `(err error)` dan pola yang sama dengan Pemanasan 1. Setelah `f()` selesai normal, `return nil`.

</details>

---

## Soal 2 — RecoverMiddleware ⭐⭐

**Test:** `TestSoal02RecoverMiddleware`

Middleware jaring pengaman untuk handler HTTP:

- Tanpa panic: perilaku `next` tidak berubah sama sekali.
- Panic: `http.Error(w, http.StatusText(500), 500)` dan `log.Error` **tepat sekali** dengan atribut `"panic"` (`fmt.Sprint(p)`), `"path"`, dan `"stack"` (`string(debug.Stack())`).
- `panic(http.ErrAbortHandler)`: **panic ulang** dengan nilai yang sama, tanpa log dan tanpa menulis respons.

```go
h := RecoverMiddleware(http.HandlerFunc(handlerPanik), logger)
// GET /boom → 500 "Internal Server Error\n"
// log: level=ERROR msg=... panic="assignment to entry in nil map" path=/boom stack="goroutine ..."
```

<details><summary>Petunjuk</summary>

Kembalikan `http.HandlerFunc` yang memasang `defer func() { p := recover(); ... }()` lalu memanggil `next.ServeHTTP(w, r)`. Cek `p == nil` (tidak ada panic) dan `p == http.ErrAbortHandler` sebelum menulis log. Lihat materi bagian 10.

</details>

---

## Soal 3 — DenganTransaksi ⭐⭐⭐

**Test:** `TestSoal03DenganTransaksi`

Helper transaksi yang menangani empat jalur:

| Kejadian | Aksi | Hasil |
|---|---|---|
| `begin` gagal | `fn` tidak dipanggil | error `begin: <pesan>` (membungkus) |
| `fn` → `nil` | `Commit` | error dari `Commit` |
| `fn` → `err` | `Rollback` | `errors.Join(err, errRollback)` |
| `fn` panic | `Rollback` (sekali) | **panic ulang** dengan nilai yang sama |

```go
err := DenganTransaksi(db.Begin, func(tx Tx) error {
    return kurangiSaldo(tx, 100)
})
```

Jalur panic adalah inti soal ini: transaksi harus di-rollback, tapi panic **tidak boleh ditelan**, karena keputusan "apa yang dilakukan dengan bug ini" milik lapisan atas (middleware).

<details><summary>Petunjuk</summary>

Named return `(err error)`. Setelah `begin` sukses, pasang satu `defer` yang: (1) `if p := recover(); p != nil { tx.Rollback(); panic(p) }`, (2) `if err != nil { err = errors.Join(err, tx.Rollback()); return }`, (3) `err = tx.Commit()`. Lalu `return fn(tx)`. Ingat, `return fn(tx)` mengisi `err` **sebelum** defer berjalan.

</details>

---

## Soal 4 — JalankanSemua ⭐⭐⭐

**Test:** `TestSoal04JalankanSemua` (berjalan di proses terpisah)

Jalankan semua task **bersamaan**, tunggu semuanya, lalu kembalikan `errors.Join` dari error mereka **sesuai urutan index**. Task yang panic tidak boleh mematikan proses: ubah menjadi `*PanicError` di posisinya.

```go
err := JalankanSemua(
    func() error { return nil },
    func() error { return errA },
    func() error { panic("rusak") },
)
// err.(interface{ Unwrap() []error }).Unwrap() → [errA, *PanicError{Value: "rusak"}]
```

Test juga memastikan task benar-benar berjalan bersamaan (dua task saling menunggu), dan bahwa urutan hasil mengikuti index, bukan urutan selesai.

Ingat bahwa `errgroup` tidak me-recover panic (materi bagian 7). Di soal ini kamu menulis versi yang melakukannya.

<details><summary>Petunjuk</summary>

Siapkan `errs := make([]error, len(tasks))`. Setiap goroutine menulis ke `errs[i]` miliknya sendiri, sehingga tidak perlu mutex. `recover` harus berada **di dalam** goroutine itu, misalnya dengan fungsi kecil bernamed return seperti `Coba`. `sync.WaitGroup` (atau `wg.Go` di Go 1.25+) untuk menunggu, lalu `errors.Join(errs...)` yang otomatis membuang nil.

</details>

---

## Soal 5 — CaraSelesai ⭐⭐⭐

**Test:** `TestSoal05CaraSelesai`

Laporkan bagaimana `f` berakhir: `SelesaiNormal`, `SelesaiPanik` (beserta nilainya), atau `SelesaiGoexit`. `CaraSelesai` sendiri harus kembali normal di ketiga kasus.

```go
CaraSelesai(func() {})                 // SelesaiNormal, nil
CaraSelesai(func() { panic("aduh") })  // SelesaiPanik, "aduh"
CaraSelesai(func() { panic(nil) })     // SelesaiPanik, *runtime.PanicNilError
CaraSelesai(func() { runtime.Goexit() })// SelesaiGoexit, nil
```

Ini teknik yang dipakai `singleflight` di `x/sync` dan oleh `testing` untuk membedakan `t.FailNow()` dari panic.

<details><summary>Petunjuk</summary>

Goexit menghentikan goroutine tempat ia dipanggil, jadi jalankan `f` di goroutine baru dan tunggu lewat channel yang ditutup di `defer` **terluar** goroutine itu. Di dalamnya, pakai dua flag (`normal`, `recovered`) seperti di materi bagian 8: fungsi dalam memanggil `f()` lalu `normal = true`, dengan defer yang me-recover. Defer terluar menyimpulkan Goexit jika kedua flag false.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan ke `RecoverMiddleware` pengecekan apakah header sudah terkirim (bungkus `ResponseWriter` untuk mencatat `WriteHeader`). Jika sudah, jangan panggil `http.Error`, cukup log.
2. Ubah `JalankanSemua` agar menerima `context.Context`, membatalkan task lain saat satu task gagal (seperti `errgroup.WithContext`), dan membatasi jumlah goroutine bersamaan.
3. Jalankan `go test -bench` untuk membandingkan biaya `Coba(f)` dengan memanggil `f()` langsung. Berapa biaya `defer` + `recover` saat **tidak** ada panic?
