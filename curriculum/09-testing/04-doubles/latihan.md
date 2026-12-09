# Latihan: Test Double Tanpa Library Mock

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/09-testing/04-doubles/`.

**Struktur soal:** di Pemanasan dan Soal 1–2 kamu **menulis test double** (stub, spy, fake repository, fake clock). Test memakai double-mu untuk menguji kode di `pendukung.go` (`Konversi`, `KirimMassal`, `Retry`) dan menjalankan contract test terhadapnya. Di Soal 3–4 kamu menulis kode produksi yang diuji dengan double: klien HTTP (diuji dengan `httptest.Server`) dan service pendaftaran (diuji dengan double ber-field fungsi di `soal_test.go`).

File `pendukung.go` berisi interface (`PenyediaKurs`, `Mailer`, `UserRepo`, `Clock`), implementasi asli `SQLUserRepo` (SQLite, driver murni Go), dan fungsi yang memakai interface tersebut. Kamu tidak perlu mengubahnya. Semua test berjalan tanpa jaringan eksternal.

---

## Pemanasan 1 — StubKurs & KursFunc ⭐

**Test:** `TestPemanasan01StubKurs`

Implementasikan dua double untuk `PenyediaKurs`:

- `StubKurs{Rate, Err}`: method `Kurs` mengembalikan `Rate, Err` apa adanya.
- `KursFunc`: tipe fungsi yang method `Kurs`-nya memanggil fungsi itu sendiri (seperti `http.HandlerFunc`).

```go
Konversi(ctx, StubKurs{Rate: 15000}, 2, "USD", "IDR") // 30000, nil
Konversi(ctx, StubKurs{Err: errAPI}, 2, "USD", "IDR") // 0, error yang membungkus errAPI

f := KursFunc(func(ctx context.Context, dari, ke string) (float64, error) { return 0.5, nil })
Konversi(ctx, f, 10, "EUR", "USD")                    // 5, nil
```

<details><summary>Petunjuk</summary>

Masing-masing satu baris: `return s.Rate, s.Err` dan `return f(ctx, dari, ke)`.

</details>

---

## Pemanasan 2 — SpyMailer ⭐

**Test:** `TestPemanasan02SpyMailer`

Tulis spy untuk `Mailer` yang merekam semua email (termasuk yang "gagal"), dan mengembalikan `Gagal[e.Ke]` sebagai error. `Terkirim()` mengembalikan **salinan** rekaman.

Test memakai spy-mu dengan `KirimMassal`, yang mengirim 50 email **dari 50 goroutine sekaligus**. Dengan `-race`, spy tanpa mutex akan ketahuan.

```go
var spy SpyMailer          // zero value siap pakai
spy.Kirim(ctx, Email{Ke: "a@x.id"})
spy.Terkirim()             // [{a@x.id  }]

spy2 := &SpyMailer{Gagal: map[string]error{"c@x.id": errPenuh}}
KirimMassal(ctx, spy2, penerima, "promo") // 1 gagal
```

<details><summary>Petunjuk</summary>

Field `mu sync.Mutex` dan `email []Email`. Membaca map nil (`s.Gagal[...]`) aman. `slices.Clone` untuk salinan.

</details>

---

## Soal 1 — FakeUserRepo + contract test ⭐⭐

**Test:** `TestSoal01FakeUserRepo`

Tulis fake in-memory untuk `UserRepo`. Test menjalankan **contract test yang sama** (`kontrakUserRepo` di `soal_test.go`) terhadap `SQLUserRepo` (asli) dan `FakeUserRepo` (punyamu). Subtest `sql_(implementasi_asli)` sudah lulus sejak awal; tugasmu membuat subtest `fake` ikut lulus.

Kontraknya (baca juga doc comment `UserRepo`):

| Perilaku | Yang diharapkan |
|---|---|
| Simpan email yang sudah ada | `ErrDuplikat`, data lama tidak tertimpa |
| Cari/Hapus email yang tidak ada | `ErrTidakAda` |
| `Daftar` | terurut berdasarkan email; kosong → slice kosong **non-nil** |
| Mengubah hasil `Daftar` | tidak mengubah isi repo |
| ctx sudah dibatalkan | `context.Canceled` dari semua method |
| 20 `Simpan` bersamaan, email sama | tepat 1 sukses, 19 `ErrDuplikat` |

<details><summary>Petunjuk</summary>

`map[string]User` + `sync.Mutex`. Cek `ctx.Err()` di awal setiap method. `User` hanya berisi string dan `time.Time`, jadi menyimpan nilainya (bukan pointer) sudah otomatis menyalin. Untuk `Daftar`: `slices.Sorted(maps.Keys(m))`, lalu `make([]User, 0, len(m))`.

</details>

---

## Soal 2 — FakeClock ⭐⭐

**Test:** `TestSoal02FakeClock`

Tulis jam palsu: `Now()`, `After(d)`, `Advance(d)`, dan `Menunggu()`.

```go
c := NewFakeClock(t0)
ch := c.After(2 * time.Second) // belum menembak
c.Menunggu()                   // 1
c.Advance(time.Second)         // ch masih kosong
c.Advance(time.Second)         // ch menerima t0+2s
c.Menunggu()                   // 0
```

Test juga menjalankan `Retry(ctx, c, 3, time.Hour, f)` dari `pendukung.go` di goroutine terpisah, menunggu sampai `Menunggu() == 1`, lalu `Advance(time.Hour)`, dua kali. Seluruh "tiga jam" retry harus selesai dalam waktu nyata kurang dari 1 detik.

<details><summary>Petunjuk</summary>

- Simpan `now` dan daftar timer `{due time.Time, ch chan time.Time}`, semua di bawah satu mutex.
- `After`: channel **buffer 1**. Jika `d <= 0`, isi langsung. Selain itu tambahkan ke daftar.
- `Advance`: majukan `now`, urutkan timer berdasarkan `due`, kirim ke setiap timer yang `due <= now` (buffer 1 membuat pengiriman tidak memblokir walau mutex dipegang), lalu buang dari daftar.

</details>

---

## Soal 3 — KlienKurs dengan httptest ⭐⭐

**Test:** `TestSoal03KlienKurs`

Tulis klien HTTP untuk API kurs (`GET {BaseURL}/kurs?dari=..&ke=..` → `{"kurs": 15500.5}`). Test menjalankan `httptest.Server` sebagai fake API dengan skenario: sukses, query yang perlu di-encode (`dari="A&B"`, `ke="C D"`), 503, body bukan JSON, kurs 0, 404, dan server lambat dengan ctx timeout 50 ms.

```go
k := &KlienKurs{BaseURL: srv.URL, HTTP: srv.Client()}
k.Kurs(ctx, "USD", "IDR") // 15500.5, nil
k.Kurs(ctx, "ERR", "X")   // error "... 503"
```

<details><summary>Petunjuk</summary>

`url.Values{"dari": {dari}, "ke": {ke}}.Encode()`, `http.NewRequestWithContext`, `defer resp.Body.Close()`, cek `resp.StatusCode`, lalu `json.NewDecoder(resp.Body).Decode(&struct{ Kurs float64 \`json:"kurs"\` }{})`. Menyusun URL dengan `"?dari=" + dari` akan gagal di kasus `A&B`.

</details>

---

## Soal 4 — Layanan.Daftar ⭐⭐

**Test:** `TestSoal04Layanan`

Tulis service pendaftaran (aturan lengkap di doc comment). Test mengujinya dengan **double ber-field fungsi** yang didefinisikan di `soal_test.go` (`repoFunc`, `mailerFunc`, `jamTetap`). Perhatikan `repoFunc` meng-embed `UserRepo` bernilai nil: jika `Daftar` memanggil method selain `Simpan`, test akan panic (dan dilaporkan sebagai gagal). Kontraknya memang hanya butuh `Simpan`.

```go
l.Daftar(ctx, "  Budi@X.ID ", "Budi")
// Repo.Simpan(User{Email: "budi@x.id", Nama: "Budi", DibuatPada: Jam.Now()})
// Mail.Kirim(Email{Ke: "budi@x.id", Subjek: "Selamat datang", Isi: "Halo Budi!"})

l.Daftar(ctx, "bukan-email", "X") // ErrEmailTidakValid, Repo dan Mail tidak disentuh
```

<details><summary>Petunjuk</summary>

Urutan: normalisasi → validasi → `Simpan` (return jika error, dibungkus dengan `%w`) → `Kirim` (return error dibungkus jika gagal). Waktu diambil dari `l.Jam.Now()`, bukan `time.Now()`, supaya test bisa memastikan nilainya.

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Sengaja buat fake-mu "berbohong": hapus pengecekan duplikat. Subtest mana yang gagal? Bayangkan jika contract test itu tidak ada.
2. Tambahkan kasus ke `kontrakUserRepo` (di salinan test): email dengan huruf besar dianggap berbeda atau sama? Jalankan terhadap SQLite dulu untuk menemukan perilaku aslinya, lalu sesuaikan fake.
3. Tulis ulang test `Retry` memakai `testing/synctest` dan `JamAsli` (topik berikutnya), lalu bandingkan panjang kodenya.
