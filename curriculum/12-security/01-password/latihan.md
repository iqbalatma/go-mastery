# Latihan: Password Hashing & Constant-Time Compare

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/12-security/01-password/`.

**Aturan main:** pakai `crypto/rand` untuk semua keacakan, jangan `math/rand`. Paket `golang.org/x/crypto/bcrypt` dan `golang.org/x/crypto/argon2` sudah tersedia. Test memakai `bcrypt.MinCost` (4) dan parameter Argon2 kecil supaya cepat. Di production, cost-nya jauh lebih tinggi (lihat materi). Jangan ubah `soal_test.go`. Konstruktor `NewResetStore` sudah jadi.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (bcrypt dan `crypto/subtle`). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — HashPassword & CekPassword ⭐

**Test:** `TestPemanasan01HashPassword`

Bungkus `bcrypt` menjadi dua fungsi berbasis `string`.

```go
h, _ := HashPassword("rahasia123", 10)   // "$2a$10$..." (60 karakter)
CekPassword(h, "rahasia123")             // true
CekPassword(h, "rahasia124")             // false
CekPassword("bukan-hash", "x")           // false, tidak panic

HashPassword(strings.Repeat("a", 73), 10) // "", ErrPasswordTerlaluPanjang
HashPassword(strings.Repeat("🔒", 19), 10) // ErrPasswordTerlaluPanjang (76 byte!)
HashPassword("x", 99)                     // error dari bcrypt (cost di luar 4..31)
```

Test juga memastikan dua hash untuk password yang sama **berbeda** (salt acak).

<details><summary>Petunjuk</summary>

Cek `len(password) > 72` sendiri sebelum memanggil `bcrypt.GenerateFromPassword`, supaya error-nya bisa dicek dengan `errors.Is(err, ErrPasswordTerlaluPanjang)`. Untuk `CekPassword`, `bcrypt.CompareHashAndPassword(...) == nil` sudah cukup. Ia mengembalikan error (bukan panic) untuk hash rusak.

</details>

---

## Pemanasan 2 — SamaKonstan ⭐

**Test:** `TestPemanasan02SamaKonstan`

Bandingkan dua rahasia (misalnya API key) tanpa membocorkan posisi byte pertama yang berbeda.

```go
SamaKonstan("sk_live_abc123", "sk_live_abc123") // true
SamaKonstan("sk_live_abc123", "sk_live_abc124") // false
SamaKonstan("sk_live_abc123", "sk_live_abc12")  // false
SamaKonstan("", "")                             // true
```

Test tidak bisa mengukur waktu secara andal, jadi ini soal kejujuran: jangan pakai `==` atau `bytes.Equal`.

<details><summary>Petunjuk</summary>

`subtle.ConstantTimeCompare` mengembalikan `int`, bukan `bool`. Bandingkan hasilnya dengan `1`.

</details>

---

## Soal 1 — Argon2id dengan format PHC ⭐⭐

**Test:** `TestSoal01Argon2id`

Implementasikan `HashArgon2id` dan `VerifikasiArgon2id` dengan format:

```
$argon2id$v=19$m=8192,t=1,p=1$<salt base64>$<hash base64>
```

- Salt acak sepanjang `p.SaltLen` dari `crypto/rand`.
- Hash = `argon2.IDKey(password, salt, p.Time, p.MemoryKiB, p.Threads, p.KeyLen)`.
- Encode salt dan hash dengan `base64.RawStdEncoding` (tanpa `=`).
- Verifikasi harus membaca m, t, p, salt, dan **panjang hash** dari string, bukan dari konfigurasi. Test memverifikasi hash dengan `m=4096,t=2,p=2` dan hash 24 byte.
- Bandingkan dengan `subtle.ConstantTimeCompare`.
- String rusak, varian `argon2i`, versi selain 19, parameter bukan angka, base64 rusak, atau hash bcrypt → `(false, err)` dengan `errors.Is(err, ErrFormatHash)`.

```go
enc, _ := HashArgon2id("kopi-pahit", Argon2Params{Time: 1, MemoryKiB: 8192, Threads: 1, SaltLen: 16, KeyLen: 32})
VerifikasiArgon2id(enc, "kopi-pahit") // true, nil
VerifikasiArgon2id(enc, "kopi-manis") // false, nil
VerifikasiArgon2id("$2a$10$...", "x") // false, ErrFormatHash
```

<details><summary>Petunjuk</summary>

`strings.Split(enc, "$")` menghasilkan 6 bagian, dan bagian pertama kosong. Untuk parameter, `fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p)` cukup, dan `fmt.Sscanf(parts[2], "v=%d", &v)` untuk versi. Konstanta `argon2.Version` bernilai 19 (0x13). Tolak `t == 0` atau `p == 0`, karena `argon2.IDKey` akan panic. Bungkus error dengan `fmt.Errorf("%w: ...", ErrFormatHash)`.

</details>

---

## Soal 2 — VerifikasiDanUpgrade ⭐⭐

**Test:** `TestSoal02VerifikasiDanUpgrade`

Saat login, verifikasi password lalu, **jika berhasil** dan cost hash lebih rendah dari kebijakan sekarang, buat hash baru.

| Kondisi | Hasil |
|---|---|
| Hash rusak | `false, "", err` |
| Password salah | `false, "", nil` |
| Benar, `cost < targetCost` | `true, hashBaru, nil` |
| Benar, `cost >= targetCost` | `true, "", nil` (jangan pernah menurunkan cost) |

```go
lama, _ := bcrypt.GenerateFromPassword([]byte("nasi-goreng"), 4)
VerifikasiDanUpgrade(string(lama), "nasi-goreng", 5) // true, "$2a$05$...", nil
VerifikasiDanUpgrade(string(lama), "mie-goreng", 5)  // false, "", nil
```

<details><summary>Petunjuk</summary>

Bedakan error "tidak cocok" dari error "hash rusak" dengan `errors.Is(err, bcrypt.ErrMismatchedHashAndPassword)`. Cost hash lama didapat dari `bcrypt.Cost`.

</details>

---

## Soal 3 — Pepper dengan HMAC ⭐⭐

**Test:** `TestSoal03Pepper`

Tambahkan pepper (secret server) sebelum bcrypt:

```
pre  = base64.StdEncoding( HMAC-SHA256(key = pepper, msg = password) )   // 44 karakter
hash = bcrypt(pre, cost)
```

Efek bonusnya: password lebih dari 72 byte tetap dibedakan **seluruhnya**. Test membuat dua password 89 byte yang sama di 72 byte pertama, dan hanya yang benar yang boleh lolos. Test juga memastikan hash tidak cocok dengan `bcrypt(password)` polos dan tidak cocok dengan pepper lain.

<details><summary>Petunjuk</summary>

Buat helper `prehash(password, pepper) []byte` yang dipakai oleh kedua fungsi: `m := hmac.New(sha256.New, pepper); m.Write([]byte(password)); base64.StdEncoding.EncodeToString(m.Sum(nil))`. Kenapa base64 dan bukan byte mentah? Baca materi bagian 3.

</details>

---

## Soal 4 — Login tanpa user enumeration ⭐⭐

**Test:** `TestSoal04LoginTanpaEnumerasi`

`Autentikator.Login(email, password)`:

- Sukses → `nil`. Email tidak ada atau password salah → **`ErrLoginGagal` persis** (test memakai `==`).
- `Compare` (atau `bcrypt.CompareHashAndPassword` jika `Compare` nil) dipanggil **tepat sekali** di setiap Login, termasuk saat email tidak terdaftar.
- Saat email tidak terdaftar, hash yang dibandingkan harus **hash bcrypt yang valid** (test memeriksa dengan `bcrypt.Cost`). Kalau hash-nya rusak, bcrypt langsung return dan waktunya bocor.
- Login dipanggil paralel dari 8 goroutine (`-race`).

```go
a := &Autentikator{Users: map[string]string{"ani@contoh.id": hashAni}}
a.Login("ani@contoh.id", "ani-123")    // nil
a.Login("ani@contoh.id", "salah")      // ErrLoginGagal
a.Login("tidak-ada@contoh.id", "x")    // ErrLoginGagal, setelah bcrypt dummy
```

<details><summary>Petunjuk</summary>

Buat dummy hash **sekali** dengan `sync.OnceValue(func() []byte { ... })` di level package. Membuatnya di setiap Login akan menggandakan waktu (hash + compare), sehingga timing-nya bocor ke arah sebaliknya. Pastikan dummy tidak bisa membuat login "sukses": `if err != nil || !ada { return ErrLoginGagal }`.

</details>

---

## Soal 5 — ResetStore: token reset password ⭐⭐⭐

**Test:** `TestSoal05ResetToken`

Implementasikan `Buat` dan `Pakai` pada `ResetStore`. Anggap `data` adalah tabel database.

- `Buat(userID)`: token ≥ 128 bit dari `crypto/rand` (`rand.Text()` cukup). Simpan `data[hex(sha256(token))] = {userID, now()+ttl}`. Hapus token lama milik user yang sama. Kembalikan token mentah.
- `Pakai(token)`:
  - Tidak ada → `ErrTokenTidakValid`.
  - `now() >= Kadaluarsa` → `ErrTokenKadaluarsa`, dan entry dihapus (pemakaian berikutnya `ErrTokenTidakValid`).
  - Berhasil → `userID, nil`, dan entry dihapus (sekali pakai).
- Aman dipanggil paralel. Test memakai token yang sama dari 10 goroutine: **tepat satu** yang boleh berhasil.

```go
s := NewResetStore(30*time.Minute, jam.Now)
tok, _ := s.Buat("user-1")
s.Pakai(tok)              // "user-1", nil
s.Pakai(tok)              // "", ErrTokenTidakValid
```

Test memakai jam palsu: token yang dibuat jam 10:00 dengan ttl 30 menit masih berlaku jam 10:29:59.999999999 dan kadaluarsa tepat jam 10:30.

<details><summary>Petunjuk</summary>

Pakai `s.now()`, bukan `time.Now()`. Cek dan hapus di bawah **satu** `s.mu.Lock()`. Kalau kamu mengunci untuk membaca, melepas, lalu mengunci lagi untuk menghapus, dua goroutine bisa sama-sama lolos. Batas kadaluarsa: `!s.now().Before(e.Kadaluarsa)` berarti "sudah sama atau lewat".

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tulis benchmark `HashPassword` untuk cost 10, 11, 12 di mesinmu, lalu pilih cost yang menghasilkan sekitar 200ms.
2. Tambahkan `PerluRehashArgon2(encoded string, p Argon2Params) bool` yang membandingkan m/t/p di string dengan kebijakan sekarang, lalu gabungkan dengan Soal 2 untuk migrasi bcrypt → Argon2id saat login.
3. Ubah `ResetStore` agar memakai tabel SQLite (`modernc.org/sqlite`) dengan `DELETE ... RETURNING` supaya sekali pakai tetap atomik.
