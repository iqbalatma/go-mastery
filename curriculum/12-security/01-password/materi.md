# Password Hashing & Constant-Time Compare

Hampir setiap aplikasi web punya tabel `users` dengan kolom password. Kolom itu adalah target utama saat database bocor, entah lewat SQL injection, backup yang tercecer di bucket publik, atau akses orang dalam. Topik ini membahas cara menyimpan password supaya kebocoran database **tidak** langsung berarti kebocoran password, dan cara membandingkan rahasia tanpa membocorkannya lewat **waktu**. Kita juga membahas token acak untuk reset password, karena di situ kesalahan yang sama sering terulang.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan beda enkripsi dan hashing, dan kenapa password harus di-hash.
- **(Dasar)** Meng-hash dan memverifikasi password dengan `bcrypt` dari `golang.org/x/crypto`.
- **(Dasar)** Membandingkan API key/token dengan `crypto/subtle`, bukan `==`.
- **(Dasar)** Membuat token acak dengan `crypto/rand`, bukan `math/rand`.
- Menjelaskan kenapa SHA-256 "terlalu cepat" untuk password, dan apa arti cost/work factor.
- Memakai Argon2id dengan parameter yang masuk akal dan format hash yang bisa di-upgrade.
- Menangani batas 72 byte bcrypt, pepper, dan rehash saat cost dinaikkan.
- Mendesain alur reset password yang aman: token di-hash, kadaluarsa, sekali pakai.
- Mencegah user enumeration lewat pesan error dan lewat timing.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: blender, bukan brankas

**Enkripsi** itu seperti brankas: data dikunci, dan siapa pun yang punya kuncinya bisa membuka dan mendapatkan isi aslinya. **Hashing** itu seperti blender: kamu memasukkan buah, keluar jus. Dari jus kamu tidak bisa mendapatkan buahnya kembali, tapi kalau kamu memblender buah yang sama dengan cara yang sama, jusnya identik.

Untuk password, kita **tidak perlu** tahu password aslinya. Kita hanya perlu mengecek "apakah yang diketik user sekarang sama dengan yang dulu didaftarkan". Jadi yang disimpan adalah jusnya (hash). Saat login, password yang diketik diblender lagi, lalu jusnya dibandingkan.

Kenapa tidak dienkripsi saja? Karena kunci enkripsinya harus disimpan di server. Kalau server dibobol, penyerang mendapat database **dan** kuncinya, lalu semua password terbuka. Dengan hashing, tidak ada kunci yang bisa dicuri.

### Hash biasa: deterministik

```go
for _, pw := range []string{"rahasia123", "rahasia124"} {
    h := sha256.Sum256([]byte(pw))
    fmt.Println(pw, hex.EncodeToString(h[:])[:16])
}
```

Output:

```
rahasia123 bee5688aea66a474
rahasia124 a2bc97f1f321c567
```

Beda satu karakter, hasilnya beda total. Input yang sama selalu menghasilkan hash yang sama. Kedengarannya sempurna untuk password, tapi ada dua masalah besar:

1. **Terlalu cepat.** Laptop biasa bisa menghitung belasan juta SHA-256 per detik di satu core. Penyerang yang mencuri database bisa mencoba miliaran tebakan password dengan GPU.
2. **Sama untuk semua orang.** Semua user dengan password `rahasia123` punya hash yang sama, jadi penyerang cukup memecahkan satu kali, dan bisa memakai tabel hash siap pakai (*rainbow table*).

Solusinya: pakai fungsi yang **sengaja lambat** dan **menambahkan salt acak** per password. `bcrypt` melakukan keduanya.

### bcrypt: hash password yang benar

```go
import "golang.org/x/crypto/bcrypt"

h1, _ := bcrypt.GenerateFromPassword([]byte("rahasia123"), bcrypt.DefaultCost)
h2, _ := bcrypt.GenerateFromPassword([]byte("rahasia123"), bcrypt.DefaultCost)
fmt.Println(string(h1), len(h1))
fmt.Println(string(h2))
fmt.Println(bcrypt.CompareHashAndPassword(h1, []byte("rahasia123")))
fmt.Println(bcrypt.CompareHashAndPassword(h1, []byte("salah")))
```

Output (salt-nya acak, jadi hash di mesinmu akan berbeda):

```
$2a$10$7Vy4UVgBVmJjDvkE55e8ROzPE09PiSDjO87BvEFVN8y9OCBnwW3Ia 60
$2a$10$IYoZ7sMdWn3g75oKCoh7Bup04anm8xNDUYXfG2rZc1DP/Pw1cOFGS
<nil>
crypto/bcrypt: hashedPassword is not the hash of the given password
```

Perhatikan:

- Password yang sama menghasilkan hash **berbeda**, karena setiap hash punya salt acak sendiri.
- Hash selalu 60 karakter. Salt dan cost **ikut tersimpan di dalam string hash**, jadi kamu cukup menyimpan satu kolom.
- Untuk mengecek, jangan hash ulang lalu bandingkan dengan `==` (hasilnya pasti beda karena salt baru). Pakai `CompareHashAndPassword`, yang membaca salt dari hash lama.

Bentuk string-nya:

```
$2a$10$7Vy4UVgBVmJjDvkE55e8RO zPE09PiSDjO87BvEFVN8y9OCBnwW3Ia
 │   │  └──── salt (22) ────┘└────── hash (31) ──────┘
 │   └─ cost (2^10 putaran)
 └─ versi algoritma
```

### Batas 72 byte

bcrypt hanya memproses 72 **byte** pertama. Versi terbaru `x/crypto/bcrypt` menolak password yang lebih panjang daripada diam-diam memotongnya:

```go
_, err := bcrypt.GenerateFromPassword([]byte(strings.Repeat("a", 73)), 4)
fmt.Println(err)
fmt.Println(len("🔒"), len("kata sandi"))
```

Output:

```
bcrypt: password length exceeds 72 bytes
4 10
```

Ingat, batasnya **byte**, bukan karakter. Satu emoji bisa 4 byte, jadi 19 emoji sudah melewati batas. Validasi panjang password di form harus memakai `len(pw)`, bukan `utf8.RuneCountInString`. Di bagian Pendalaman kita lihat cara mengatasinya kalau kamu ingin mengizinkan passphrase panjang.

### Membandingkan rahasia: jangan pakai ==

Untuk API key atau token, kamu memang membandingkan string. Tapi `==` berhenti di byte pertama yang berbeda. Kalau tebakan penyerang benar 10 karakter pertama, perbandingannya sedikit lebih lama daripada kalau salah di karakter pertama. Dengan mengukur waktu respons ribuan kali, penyerang bisa menebak rahasia **satu karakter demi satu karakter**. Ini disebut **timing attack**.

```go
import "crypto/subtle"

fmt.Println(subtle.ConstantTimeCompare([]byte("abc"), []byte("abc")))
fmt.Println(subtle.ConstantTimeCompare([]byte("abc"), []byte("abd")))
fmt.Println(subtle.ConstantTimeCompare([]byte("abc"), []byte("ab")))
```

Output:

```
1 0 0
```

`ConstantTimeCompare` selalu memeriksa semua byte, jadi waktunya tidak bergantung pada **di mana** perbedaannya. Ia mengembalikan `int` (1 atau 0), bukan `bool`. Kalau panjangnya beda, ia langsung mengembalikan 0. Panjang memang bocor, tapi panjang API key biasanya bukan rahasia.

### Token acak: crypto/rand, bukan math/rand

Token reset password, session ID, dan API key harus **tidak bisa ditebak**. `math/rand` dirancang untuk simulasi dan game, bukan keamanan. Pakai `crypto/rand`. Sejak Go 1.24 ada jalan pintas:

```go
import "crypto/rand"

fmt.Println(rand.Text(), len(rand.Text()))
```

Output (acak):

```
MHBNJKN2Y6CUQG5CUP5GPSVRSR 26
```

`rand.Text()` mengembalikan 26 karakter base32 dengan minimal 128 bit keacakan. Itu cukup untuk token apa pun. Kalau butuh format lain, isi `[]byte` dengan `rand.Read` lalu encode sendiri (misalnya `base64.RawURLEncoding`).

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Hash** | Fungsi satu arah: mudah dihitung, tidak bisa dibalik. Input sama → output sama. |
| **Enkripsi** | Dua arah: bisa dibuka lagi dengan kunci. |
| **Salt** | Nilai acak unik per password, disimpan bersama hash. Membuat hash password yang sama jadi berbeda. |
| **Pepper** | Secret tambahan milik server, **tidak** disimpan di database. |
| **Cost / work factor** | Seberapa lambat fungsi hash sengaja dibuat. bcrypt cost 10 = 2¹⁰ putaran. |
| **KDF** (key derivation function) | Fungsi yang mengubah password menjadi kunci/hash dengan sengaja mahal: bcrypt, scrypt, Argon2. |
| **Brute force** | Mencoba semua kemungkinan tebakan. |
| **Dictionary attack** | Mencoba daftar password umum (hasil bocoran situs lain). |
| **Rainbow table** | Tabel hash siap pakai untuk password umum. Dikalahkan oleh salt. |
| **Credential stuffing** | Mencoba pasangan email/password bocoran situs lain ke situsmu. |
| **Timing attack** | Menebak rahasia dari perbedaan waktu respons. |
| **Constant-time** | Kode yang waktunya tidak bergantung pada nilai rahasia. |
| **CSPRNG** | Generator angka acak yang aman untuk kriptografi (`crypto/rand`). |
| **User enumeration** | Celah yang membuat penyerang bisa tahu email mana yang terdaftar. |
| **PHC string** | Format standar menyimpan hash + algoritma + parameter + salt dalam satu string. |

### Cek pemahaman

**1.** Kenapa dua hash bcrypt untuk password yang sama bisa berbeda, tapi `CompareHashAndPassword` tetap berhasil?

<details><summary>Jawaban</summary>

Setiap pemanggilan `GenerateFromPassword` membuat salt acak baru. Salt itu disimpan di dalam string hash (22 karakter setelah cost). `CompareHashAndPassword` membaca salt dan cost dari hash lama, meng-hash password yang diketik dengan salt yang sama, lalu membandingkan hasilnya.

</details>

**2.** Apa salahnya `if apiKey == r.Header.Get("X-API-Key")`?

<details><summary>Jawaban</summary>

`==` pada string berhenti di byte pertama yang berbeda, sehingga waktu eksekusinya membocorkan berapa banyak prefix yang benar. Pakai `subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1`.

</details>

**3.** Validasi form mengizinkan password sampai 72 karakter. User memasukkan 30 karakter huruf Jepang. Apa yang terjadi saat registrasi?

<details><summary>Jawaban</summary>

Huruf Jepang umumnya 3 byte di UTF-8, jadi 30 karakter = 90 byte. `bcrypt.GenerateFromPassword` mengembalikan `ErrPasswordTooLong`. Validasinya harus berbasis byte (`len(pw) <= 72`), atau pakai teknik pre-hash di bagian Pendalaman.

</details>

**4.** Kenapa `math/rand` tidak boleh dipakai untuk token reset password?

<details><summary>Jawaban</summary>

`math/rand` bukan CSPRNG. Keluarannya dirancang cepat dan cukup "acak" secara statistik, bukan tidak bisa diprediksi. Untuk apa pun yang menjadi bukti identitas (token, session ID, API key), pakai `crypto/rand` (`rand.Text()` atau `rand.Read`).

</details>

**5.** Database bocor. Mana yang lebih parah: password di-hash dengan SHA-256 tanpa salt, atau dengan bcrypt cost 10?

<details><summary>Jawaban</summary>

SHA-256 tanpa salt jauh lebih parah: sangat cepat (jutaan tebakan per detik per core, miliaran dengan GPU), dan password yang sama punya hash yang sama sehingga rainbow table langsung bekerja. bcrypt cost 10 butuh puluhan milidetik per tebakan dan setiap hash punya salt sendiri.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Model ancaman: apa yang kita lindungi

Password hashing **tidak** melindungi login online. Untuk itu ada rate limit, lockout, dan MFA. Hashing melindungi skenario **setelah database bocor**: penyerang punya salinan tabel `users` dan bisa mencoba tebakan **offline**, sebanyak hardware-nya mampu, tanpa terlihat di log kamu.

```
 Online attack                         Offline attack
 ┌──────────┐  POST /login  ┌──────┐   ┌──────────────┐
 │ penyerang├──────────────►│ app  │   │ dump tabel   │──► GPU/ASIC
 └──────────┘  (dibatasi    └──────┘   │ users.sql    │    miliaran
               rate limit)             └──────────────┘    tebakan/detik
```

Yang menentukan nasib user di skenario offline:

| Faktor | Efek |
|---|---|
| Kecepatan hash | Makin lambat, makin sedikit tebakan per detik. |
| Salt unik | Memaksa penyerang menyerang setiap hash satu per satu. |
| Memory-hard | Membuat GPU/ASIC kehilangan keunggulan paralelnya. |
| Pepper | Kalau hanya DB yang bocor (bukan server), hash tidak bisa diserang sama sekali. |
| Kekuatan password | Tidak ada KDF yang menyelamatkan `123456`. |

---

## 2. Kenapa SHA-256 buruk: cepat itu musuh

SHA-256 dirancang untuk **cepat**: memverifikasi file, menandatangani data, membangun blockchain. Ukuran di mesin penulis (Apple Silicon, satu goroutine, Go 1.26):

```
sha256/detik: 18721963      ← ~18,7 juta per detik, satu core
bcrypt cost 10: ~49ms       ← ~20 per detik
bcrypt cost 12: ~195ms
bcrypt cost 14: ~784ms
```

Angka persisnya akan berbeda di mesinmu, tapi rasionya yang penting: satu tebakan bcrypt cost 10 setara hampir **satu juta** tebakan SHA-256. GPU membuat selisih ini lebih ekstrem lagi untuk SHA-256.

"Bagaimana kalau SHA-256 diulang 100.000 kali?" Itu pada dasarnya PBKDF2. Masih lebih baik daripada SHA-256 sekali, tapi tetap ringan memori, jadi GPU dan ASIC bisa memparalelkannya dengan murah. Pilihan modern: **Argon2id** (memory-hard), **bcrypt** (masih sangat layak), atau **scrypt**.

Salt juga wajib. Tanpa salt:

```
users
id │ email       │ password_hash (sha256)
───┼─────────────┼──────────────────────
 1 │ ani@...     │ bee5688aea66a474...   ← "rahasia123"
 2 │ budi@...    │ bee5688aea66a474...   ← sama! satu kali crack, dua akun
 3 │ caca@...    │ 8d969eef6ecad3c2...   ← "123456", ada di rainbow table mana pun
```

---

## 3. bcrypt lebih dalam

### Cost adalah eksponen

Cost `c` berarti 2^c putaran key setup. Naik 1 = **dua kali** lebih lambat (lihat angka di atas: 49ms → 195ms untuk +2). `bcrypt.MinCost` = 4, `DefaultCost` = 10, `MaxCost` = 31. Cost di bawah `MinCost` diam-diam diganti 10, dan cost di atas 31 menghasilkan error:

```
crypto/bcrypt: cost 32 is outside allowed inclusive range 4..31
```

Pedoman praktis: pilih cost tertinggi yang membuat satu hash memakan sekitar **100–300ms** di hardware production. Ukur, jangan menebak. Ingat juga bahwa endpoint login yang lambat bisa jadi sasaran DoS. Login perlu rate limit (lihat modul HTTP).

### Batas 72 byte: hash vs compare tidak simetris

Ini detail yang sering terlewat. `GenerateFromPassword` menolak > 72 byte (versi x/crypto yang lama memotong diam-diam, jadi cek versi di `go.mod` kamu). Tapi `CompareHashAndPassword` **tidak** menolak, ia memotong ke 72 byte. Di x/crypto v0.60.0:

```go
h72, _ := bcrypt.GenerateFromPassword([]byte(strings.Repeat("a", 72)), 4)
err := bcrypt.CompareHashAndPassword(h72, []byte(strings.Repeat("a", 73)))
fmt.Println("compare 73 vs hash72:", err)
```

Output:

```
compare 73 vs hash72: <nil>
```

Password 73 byte dianggap **cocok** dengan hash 72 byte. Kenapa tidak berbahaya untuk hash baru? Karena hash baru tidak mungkin dibuat dari password > 72 byte. Tapi kalau database kamu berisi hash lama dari library lain (atau versi x/crypto lama) yang memotong diam-diam, password `<72 byte sama> + apa pun` akan diterima.

Kasus nyata: beberapa sistem membentuk input bcrypt dari `userID + username + password`. Kalau prefix-nya sudah 72 byte, password tidak ikut ter-hash sama sekali, sehingga password apa pun lolos. Pelajaran: **jangan pernah menggabungkan data lain ke input bcrypt**, dan tolak password > 72 byte secara eksplisit di layer aplikasi.

### Pre-hash untuk passphrase panjang

Kalau kamu ingin mengizinkan password panjang, hash dulu ke ukuran tetap, lalu bcrypt hasilnya. Hati-hati dengan dua jebakan:

1. **Jangan berikan byte mentah hasil SHA-256 ke bcrypt.** Beberapa implementasi bcrypt (bukan Go) berhenti di byte NUL (`0x00`), dan 32 byte acak sering mengandung NUL. Encode dulu ke base64 (44 karakter, aman di bawah 72).
2. **Pakai HMAC dengan key (pepper), bukan SHA-256 polos.** SHA-256 polos membuka celah *password shucking*: kalau hash SHA-256 polos user ini bocor dari situs lain, penyerang bisa memasukkan hash itu langsung sebagai "password" tanpa tahu password aslinya.

```go
func prehash(password string, pepper []byte) []byte {
    m := hmac.New(sha256.New, pepper)
    m.Write([]byte(password))
    return []byte(base64.StdEncoding.EncodeToString(m.Sum(nil))) // 44 byte
}

hash, err := bcrypt.GenerateFromPassword(prehash(pw, pepper), cost)
```

Ini persis Soal 3 di Latihan.

---

## 4. Argon2id: pilihan modern

Argon2 memenangkan Password Hashing Competition (2015) dan distandarkan di RFC 9106. Varian yang direkomendasikan untuk password adalah **Argon2id**. Keunggulan utamanya: **memory-hard**. Setiap tebakan butuh, misalnya, 64 MiB RAM. GPU punya ribuan core tapi memori per core sedikit, jadi paralelismenya terbatas.

```go
import "golang.org/x/crypto/argon2"

key := argon2.IDKey(password, salt, time, memoryKiB, threads, keyLen)
```

| Parameter | Arti | Contoh |
|---|---|---|
| `time` (t) | jumlah pass atas memori | 1–3 |
| `memory` (m) | memori dalam **KiB** | `64*1024` = 64 MiB |
| `threads` (p) | paralelisme | 1–4 |
| `keyLen` | panjang output | 32 |
| salt | acak, ≥ 16 byte | `rand.Read` |

Rekomendasi:

- RFC 9106 opsi pertama: t=1, m=2 GiB, p=4. Terlalu berat untuk kebanyakan server web.
- RFC 9106 opsi kedua (memori terbatas): t=3, m=64 MiB, p=4.
- OWASP Password Storage Cheat Sheet: minimal m=19 MiB, t=2, p=1 (atau kombinasi setara).

Ukuran di mesin penulis: `t=1, m=64MiB, p=4` sekitar **10ms**, `t=3, m=64MiB, p=4` sekitar **30ms**. Perhatikan bahwa yang "mahal" di sini termasuk **RAM**: 100 login bersamaan × 64 MiB = 6,4 GB. Batasi jumlah hashing paralel (semaphore) atau turunkan memori sambil menaikkan `time`.

### Format PHC: simpan parameter bersama hash

`argon2.IDKey` hanya mengembalikan byte. Kamu yang harus menyimpan salt dan parameternya. Konvensi standar (dipakai juga oleh library C referensi dan PHP):

```
$argon2id$v=19$m=65536,t=3,p=4$Sj4QDPCfmeDCM8FXjZv57Q$XEJnDsO+znOEyISVhq28L37jIRpQ3/pjCvkCpctCkuI
 └─algo──┘└ver┘└──parameter──┘ └──salt (b64 raw)───┘ └─────────── hash (b64 raw) ───────────┘
```

Kenapa penting: suatu hari kamu akan menaikkan parameter. Dengan format ini, hash lama tetap bisa diverifikasi (parameter dibaca dari string), dan kamu bisa mendeteksi hash mana yang perlu di-upgrade.

```go
func Verify(encoded, password string) (bool, error) {
    parts := strings.Split(encoded, "$")   // ["", "argon2id", "v=19", "m=..,t=..,p=..", salt, hash]
    if len(parts) != 6 || parts[1] != "argon2id" {
        return false, ErrFormatHash
    }
    // ... parse v, m/t/p, decode salt & hash ...
    got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
    return subtle.ConstantTimeCompare(got, want) == 1, nil
}
```

Jebakan saat parsing:

- Pakai `base64.RawStdEncoding` (tanpa `=`), bukan `StdEncoding`.
- `keyLen` diambil dari panjang hash yang tersimpan, bukan dari konfigurasi sekarang.
- Validasi `t > 0` dan `p > 0`. `argon2.IDKey` **panic** kalau `time` atau `threads` nol, dan string hash bisa saja datang dari data yang rusak.
- Batasi nilai `m` yang masuk akal. Hash yang dimanipulasi dengan `m=4194304` (4 GiB) bisa membuat server kehabisan memori.

### bcrypt atau Argon2id?

| | bcrypt | Argon2id |
|---|---|---|
| Kematangan | sejak 1999, ada di mana-mana | sejak 2015, standar RFC |
| Memory-hard | tidak (4 KiB) | ya, bisa diatur |
| Batas input | 72 byte | praktis tak terbatas |
| API Go | `GenerateFromPassword` lengkap dengan format | `IDKey` mentah, format buatan sendiri |
| Rekomendasi OWASP | layak untuk sistem lama | pilihan pertama |

Untuk proyek baru, Argon2id. Untuk sistem yang sudah memakai bcrypt dengan cost yang wajar, tidak ada keharusan migrasi besar-besaran. Kalau mau, lakukan bertahap lewat rehash saat login (bagian 6).

---

## 5. Salt dan pepper

**Salt**: acak, unik per password, **disimpan** bersama hash. Tujuannya bukan rahasia, tapi keunikan: mengalahkan rainbow table dan memaksa penyerang meng-crack setiap hash secara terpisah. bcrypt membuat salt sendiri. Untuk Argon2, buat dengan `crypto/rand`, minimal 16 byte.

**Pepper**: secret milik server, **sama** untuk semua user, **tidak** disimpan di database. Tempatnya di secret manager/env (topik 04). Kalau yang bocor hanya database (kasus SQL injection), hash tidak bisa di-crack karena penyerang tidak tahu pepper-nya.

```
                     ┌─────────── server (env / secret manager) ───┐
password ──► HMAC(pepper, ·) ──► base64 ──► bcrypt/argon2 ──► DB  │
                     └──────────────────────────────────────────────┘
```

Biaya pepper yang harus kamu terima:

- **Rotasi sulit.** Mengganti pepper membuat semua hash lama tidak bisa diverifikasi. Simpan versi pepper (misalnya prefix `p1:` di kolom hash) supaya bisa memakai pepper lama untuk hash lama dan memperbarui hash saat login.
- **Pepper hilang = semua user harus reset password.** Backup-nya sama pentingnya dengan backup database.

Pepper itu *defense in depth*. Ia bagus, tapi bukan pengganti KDF yang lambat.

---

## 6. Rehash saat login: upgrade tanpa downtime

Kamu tidak bisa meng-hash ulang semua password secara massal, karena password aslinya tidak kamu ketahui. Satu-satunya momen kamu memegang password plaintext adalah **saat user login**. Gunakan momen itu:

```
login(email, pw):
    hash := db.GetHash(email)
    if !verify(hash, pw)            → gagal
    if needsRehash(hash, kebijakanSekarang):
        db.UpdateHash(email, newHash(pw))   ← hanya SETELAH verifikasi berhasil
    → sukses
```

Dengan bcrypt, `needsRehash` cukup `bcrypt.Cost(hash) < targetCost`. Dengan format PHC, bandingkan m/t/p. Saat bermigrasi dari bcrypt ke Argon2id, deteksi dari prefix (`$2a$` vs `$argon2id$`).

Untuk user yang tidak pernah login lagi, hash lama tetap di database. Kalau hash lama itu benar-benar lemah (misalnya MD5 dari sistem warisan), pilihan yang sering dipakai adalah **membungkusnya**: `newHash = argon2(md5hash)` untuk semua baris sekaligus, lalu saat login verifikasi `argon2(md5(pw))` dan ganti dengan `argon2(pw)`.

Jebakan production:

- Melakukan upgrade **sebelum** verifikasi berhasil berarti siapa pun bisa mengganti hash user lain dengan password tebakannya sendiri.
- Kegagalan menyimpan hash baru **tidak boleh** membuat login gagal. Log saja, coba lagi di login berikutnya.
- Jangan pernah menurunkan cost (misalnya karena konfigurasi salah di satu instance).

---

## 7. Timing attack dan crypto/subtle

### Kenapa `==` bocor

Perbandingan string/byte standar kira-kira seperti ini:

```go
func naif(a, b []byte) bool {
    if len(a) != len(b) { return false }
    for i := range a {
        if a[i] != b[i] { return false }   // keluar lebih awal
    }
    return true
}
```

```
rahasia:  s k _ l i v e _ 9 f 3 a
tebakan:  s k _ l i v e _ 0 0 0 0   → 8 iterasi lalu keluar
tebakan:  x x x x x x x x x x x x   → 1 iterasi lalu keluar
```

Selisihnya hanya nanodetik, tapi dengan ribuan sampel per tebakan dan statistik, ia bisa diukur, terutama dari jaringan yang sama (misalnya service lain di cloud yang sama). Penyerang lalu menebak byte per byte: 256 kemungkinan × panjang key, bukan 256^panjang.

### Versi constant-time

`subtle.ConstantTimeCompare` meng-XOR semua byte dan meng-OR hasilnya, tanpa cabang yang bergantung pada data:

```go
var v byte
for i := range a {
    v |= a[i] ^ b[i]
}
return constanttime.ByteEq(v, 0)   // 1 jika v == 0, tanpa if
```

`hmac.Equal(a, b)` melakukan hal yang sama dan mengembalikan `bool`. Pakai salah satu setiap kali membandingkan: API key, token CSRF, signature HMAC, webhook signature, hash token.

### Kapan constant-time tidak relevan

- **Password dengan bcrypt/Argon2**: hash dihitung ulang dari input, jadi penyerang tidak mengontrol byte yang dibandingkan. `bcrypt.CompareHashAndPassword` tetap memakai `subtle` di dalamnya, dan solusi Argon2 juga sebaiknya begitu.
- **Lookup token lewat hash**: kalau kamu menyimpan `sha256(token)` dan mencarinya di map/database, penyerang tidak bisa mengontrol prefix hash yang dicari. Waktu lookup tidak membocorkan token. Ini salah satu alasan token sebaiknya di-hash sebelum disimpan.

### Panjang tetap bocor

`ConstantTimeCompare` langsung mengembalikan 0 jika panjang berbeda. Untuk API key dengan format tetap, ini tidak masalah. Kalau panjang juga harus dirahasiakan, bandingkan hash-nya: `subtle.ConstantTimeCompare(sha256(a), sha256(b))`, karena keduanya selalu 32 byte.

---

## 8. User enumeration: pesan dan waktu

```go
// BURUK
user, err := repo.FindByEmail(email)
if err != nil {
    return errors.New("email tidak terdaftar")        // bocor lewat pesan
}
if bcrypt.CompareHashAndPassword(user.Hash, pw) != nil {
    return errors.New("password salah")
}
```

Dua kebocoran:

1. **Pesan berbeda.** Penyerang langsung tahu email mana yang terdaftar, lalu menargetkan phishing atau credential stuffing.
2. **Waktu berbeda.** Walaupun pesannya disamakan, email tidak terdaftar langsung return (sekitar 1ms), sedangkan email terdaftar menjalankan bcrypt (sekitar 50ms). Perbedaan sebesar ini terlihat jelas bahkan lewat internet.

Perbaikannya: pesan sama, dan **selalu** jalankan perbandingan hash.

```go
var dummyHash = sync.OnceValue(func() []byte {
    h, _ := bcrypt.GenerateFromPassword([]byte("dummy"), bcrypt.DefaultCost)
    return h
})

hash, found := users[email]
h := []byte(hash)
if !found {
    h = dummyHash()                  // cost harus sama dengan hash asli
}
err := bcrypt.CompareHashAndPassword(h, []byte(pw))
if err != nil || !found {            // !found: jangan sampai dummy "cocok"
    return ErrLoginGagal
}
```

Detail penting:

- Dummy hash harus **hash bcrypt yang valid** dengan cost yang sama. Hash rusak membuat `CompareHashAndPassword` gagal parsing dan return dalam mikrodetik.
- `sync.OnceValue` (Go 1.21+) membuat dummy hash sekali saja, aman dipanggil dari banyak goroutine.
- Hal yang sama berlaku di **form lupa password** ("jika email terdaftar, kami mengirim link") dan **registrasi**. Untuk registrasi, pesan "email sudah dipakai" sulit dihindari. Mitigasinya rate limit dan CAPTCHA.

---

## 9. Token reset password

Token reset adalah password sementara yang bisa mengambil alih akun. Perlakukan dengan standar yang sama.

```
1. POST /lupa-password {email}
      token := rand.Text()                          // ≥128 bit
      db.Insert(sha256(token), userID, now+30m)     // simpan HASH-nya
      email.Send(user, "https://app/reset?token="+token)
2. POST /reset {token, passwordBaru}
      row := db.FindAndDelete(sha256(token))        // atomik, sekali pakai
      if row == nil            → "tidak valid"
      if now >= row.expiresAt  → "kadaluarsa"
      db.UpdatePassword(row.userID, hash(passwordBaru))
      db.RevokeAllSessions(row.userID)
```

| Aturan | Alasan |
|---|---|
| Token dari `crypto/rand`, ≥ 128 bit | Tidak bisa ditebak atau di-brute force. |
| Simpan **hash** token, bukan token | DB bocor tidak memberi token yang bisa dipakai. |
| SHA-256 cukup, tidak perlu bcrypt | Token sudah 128 bit acak, tidak ada dictionary untuk diserang. Lambat tidak menambah apa pun. |
| Kadaluarsa pendek (15–60 menit) | Email bisa diteruskan, tersimpan, atau dibaca orang lain. |
| Sekali pakai, hapus secara atomik | Mencegah replay dan race dua request bersamaan. |
| Token baru membatalkan token lama | Hanya link terbaru yang berlaku. |
| Cabut semua session setelah reset | Kalau akun sudah diambil alih, penyerang ikut terlempar keluar. |
| Jangan taruh token di log, analytics, atau header `Referer` | Halaman reset jangan memuat script pihak ketiga. Pakai `Referrer-Policy: no-referrer`. |

"Hapus secara atomik" dalam SQL berarti satu statement, misalnya `DELETE ... WHERE token_hash = ? RETURNING user_id, expires_at`, bukan `SELECT` lalu `DELETE` terpisah. Di memori, berarti cek dan hapus di bawah satu lock. Soal 5 menguji ini dengan 10 goroutine yang memakai token yang sama: tepat satu yang boleh berhasil.

---

## 10. Bug production yang sering terjadi

| Bug | Akibat | Perbaikan |
|---|---|---|
| `md5(password)` atau `sha256(password)` | DB bocor = sebagian besar password ter-crack dalam hitungan jam | bcrypt/Argon2id |
| Membandingkan hash bcrypt dengan `==` setelah hash ulang | Login selalu gagal (salt baru) | `CompareHashAndPassword` |
| Validasi panjang dengan jumlah karakter | Error 500 saat registrasi dengan karakter non-ASCII | Cek `len(pw)` byte |
| Input bcrypt = `prefix + password` | Prefix panjang membuat password terpotong | Jangan gabungkan apa pun ke input |
| Token reset dari `math/rand` atau timestamp | Token bisa ditebak | `crypto/rand` |
| Token reset disimpan apa adanya | Dump DB = ambil alih akun | Simpan `sha256(token)` |
| Token reset tanpa kadaluarsa | Link lama dari email bertahun-tahun lalu masih berlaku | `expires_at` |
| Log request body di endpoint login | Password plaintext di log | Redaksi field sensitif (topik 04) |
| Cost bcrypt 14 di server 1 vCPU | Login 1 detik, mudah di-DoS | Ukur, ~100–300ms, plus rate limit |
| `argon2.IDKey` dengan parameter dari string yang tidak divalidasi | Panic (t=0) atau OOM (m raksasa) | Validasi rentang parameter |

---

## 11. Checklist

1. Hash password dengan **Argon2id** (atau bcrypt cost ≥ 10–12), bukan SHA/MD5.
2. Simpan algoritma + parameter + salt di string hash (format PHC atau format bcrypt bawaan).
3. Tolak password > 72 byte untuk bcrypt, atau pre-hash dengan HMAC + base64.
4. Rehash saat login bila parameter naik, **setelah** verifikasi berhasil.
5. Pertimbangkan pepper di secret manager, dengan versi untuk rotasi.
6. Bandingkan rahasia dengan `subtle.ConstantTimeCompare` / `hmac.Equal`.
7. Token dari `crypto/rand` (`rand.Text()`), minimal 128 bit.
8. Simpan hash token, beri kadaluarsa, buat sekali pakai secara atomik.
9. Pesan error login dan lupa password seragam, dan waktu respons seragam (dummy hash).
10. Rate limit endpoint login dan lupa password. Hashing yang mahal adalah target DoS.

---

## Ringkasan

- Password di-**hash**, bukan dienkripsi. Hash untuk password harus **lambat** dan ber-**salt**.
- SHA-256 cepat (jutaan per detik per core), jadi buruk untuk password. bcrypt cost 10 ≈ 50ms, Argon2id menambahkan biaya memori.
- bcrypt menyimpan versi, cost, dan salt di string 60 karakter. `GenerateFromPassword` menolak > 72 byte, tetapi `CompareHashAndPassword` memotong.
- Argon2id: `argon2.IDKey`, simpan parameter dalam format PHC, validasi parameter saat parsing.
- Pepper = secret server di luar DB. Pre-hash dengan HMAC + base64 juga menyelesaikan batas 72 byte.
- Rehash saat login adalah satu-satunya cara meng-upgrade hash tanpa tahu password.
- `==` membocorkan posisi byte yang berbeda lewat waktu. Pakai `crypto/subtle` atau `hmac.Equal`.
- Token: `crypto/rand`, simpan hash-nya, kadaluarsa, sekali pakai, atomik.
- Cegah user enumeration: pesan sama dan waktu sama (dummy hash).

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
