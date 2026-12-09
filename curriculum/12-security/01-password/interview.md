# Interview: Password Hashing & Constant-Time Compare

Pertanyaan tentang penyimpanan password muncul di hampir semua interview backend, biasanya dibungkus dalam pertanyaan desain ("rancang sistem login"). Junior cukup tahu "pakai bcrypt". Senior diharapkan bisa menjelaskan **kenapa**, menyebut trade-off parameter, dan mengenali celah seperti timing attack, user enumeration, dan token reset yang disimpan mentah. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Kenapa password di-hash, bukan dienkripsi?

<details><summary>Lihat jawaban</summary>

Enkripsi bisa dibalik dengan kunci, dan kunci itu harus ada di server. Kalau server dibobol, penyerang mendapat database dan kunci sekaligus. Hashing satu arah: server tidak pernah perlu tahu password asli, hanya perlu mengecek apakah hash dari input sama dengan hash tersimpan.

Poin plus: sebutkan bahwa yang dilindungi adalah skenario **offline** setelah database bocor, dan bahwa reuse password membuat kebocoran ini berdampak ke situs lain.

</details>

### SHA-256 itu hash yang aman. Kenapa tidak boleh dipakai untuk password?

<details><summary>Lihat jawaban</summary>

Karena terlalu **cepat**. SHA-256 dirancang untuk throughput tinggi: belasan juta per detik di satu core CPU, miliaran per detik dengan GPU. Password manusia punya entropi rendah, jadi penyerang bisa mencoba seluruh kamus dan variasinya dengan cepat. Tanpa salt, password yang sama juga menghasilkan hash yang sama (rainbow table, satu crack untuk banyak akun).

Fungsi hash password (bcrypt, scrypt, Argon2id) sengaja lambat dengan cost yang bisa diatur, ber-salt, dan untuk Argon2/scrypt juga memory-hard.

</details>

### Apa itu salt dan apa itu pepper? Mana yang rahasia?

<details><summary>Lihat jawaban</summary>

- **Salt**: acak, unik per password, disimpan **bersama** hash. Tidak rahasia. Tujuannya membuat hash password identik berbeda, mengalahkan rainbow table, dan memaksa penyerang menyerang setiap hash satu per satu.
- **Pepper**: secret milik server, sama untuk semua user, disimpan **di luar** database (secret manager). Kalau yang bocor hanya database, hash tidak bisa di-crack tanpa pepper.

Trade-off pepper: rotasinya sulit (butuh versi), dan kehilangan pepper berarti semua user harus reset password.

</details>

### Jelaskan cost bcrypt. Bagaimana memilih nilainya?

<details><summary>Lihat jawaban</summary>

Cost adalah eksponen: 2^cost putaran. Naik 1 berarti 2× lebih lambat. Rentang di Go 4..31, default 10. Pilih cost tertinggi yang membuat satu hash sekitar 100–300ms di hardware production, dengan mengukur, bukan menebak. Pertimbangkan juga beban: login yang mahal membuat endpoint login rawan DoS, jadi perlu rate limit. Cost bisa dinaikkan seiring waktu dengan rehash saat login.

</details>

### Apa batasan bcrypt yang harus diketahui?

<details><summary>Lihat jawaban</summary>

Hanya 72 **byte** pertama yang diproses. `x/crypto/bcrypt` versi baru mengembalikan `ErrPasswordTooLong` dari `GenerateFromPassword` untuk input > 72 byte, tapi `CompareHashAndPassword` tetap memotong ke 72 byte. Konsekuensinya:

- Validasi panjang harus berbasis byte (karakter non-ASCII bisa 2–4 byte).
- Jangan pernah membentuk input bcrypt dari `prefix + password`, karena prefix panjang membuat password tidak ikut ter-hash.
- Untuk passphrase panjang, pre-hash dengan HMAC(pepper) lalu encode base64 sebelum bcrypt.

Batasan lain: tidak memory-hard (sekitar 4 KiB state), jadi kurang tahan GPU/ASIC dibanding Argon2id.

</details>

### Kenapa Argon2id lebih direkomendasikan, dan apa parameternya?

<details><summary>Lihat jawaban</summary>

Argon2id (pemenang PHC 2015, RFC 9106) bersifat **memory-hard**: setiap tebakan butuh banyak RAM, sehingga keunggulan paralel GPU/ASIC berkurang drastis. Varian "id" menggabungkan ketahanan terhadap side-channel (Argon2i) dan terhadap GPU (Argon2d).

Parameter: `t` (iterasi), `m` (memori KiB), `p` (paralelisme), panjang salt (≥ 16 byte), panjang output. Contoh: RFC 9106 opsi kedua t=3, m=64 MiB, p=4, atau minimum OWASP m=19 MiB, t=2, p=1. Simpan dalam format PHC `$argon2id$v=19$m=..,t=..,p=..$salt$hash` supaya parameter bisa dinaikkan tanpa merusak hash lama.

Poin senior: memori × login bersamaan bisa menghabiskan RAM, jadi batasi konkurensi hashing.

</details>

### Bagaimana cara menaikkan cost/algoritma untuk jutaan user yang sudah ada?

<details><summary>Lihat jawaban</summary>

Rehash saat login, karena hanya saat itu server memegang password plaintext. Setelah verifikasi **berhasil**, cek apakah hash memakai parameter lama (`bcrypt.Cost < target`, parameter PHC lebih kecil, atau prefix `$2a$` saat migrasi ke Argon2id). Jika ya, hash ulang dan simpan. Gagal menyimpan tidak boleh menggagalkan login.

Untuk hash yang sangat lemah dari sistem lama (MD5/SHA1), bungkus semua sekaligus: `argon2(md5hash)`, lalu ganti ke `argon2(pw)` saat user login.

</details>

### Apa itu timing attack? Kenapa `==` berbahaya untuk membandingkan API key?

<details><summary>Lihat jawaban</summary>

Perbandingan biasa berhenti di byte pertama yang berbeda, sehingga waktu eksekusi berkorelasi dengan panjang prefix yang benar. Dengan banyak sampel, penyerang bisa menebak secret byte demi byte (kompleksitas 256 × panjang, bukan 256^panjang).

Solusinya `subtle.ConstantTimeCompare` atau `hmac.Equal`, yang memeriksa semua byte tanpa cabang yang bergantung pada data. Panjang tetap bocor. Kalau perlu disembunyikan, bandingkan hash (SHA-256) kedua nilai.

</details>

### Apakah membandingkan password juga butuh constant-time?

<details><summary>Lihat jawaban</summary>

Perbandingan akhirnya ya, dan `bcrypt.CompareHashAndPassword` sudah memakai `subtle.ConstantTimeCompare` di dalamnya. Tapi risikonya jauh lebih kecil dibanding API key, karena yang dibandingkan adalah hash yang dihitung ulang dari input. Penyerang tidak bisa mengontrol byte hasil hash, jadi tidak bisa menebak byte per byte.

Timing yang lebih relevan di login adalah **user enumeration**: email tidak terdaftar return cepat (tanpa bcrypt), email terdaftar lambat (dengan bcrypt).

</details>

### Bagaimana mencegah user enumeration di endpoint login?

<details><summary>Lihat jawaban</summary>

1. Pesan error yang sama untuk email tidak ada dan password salah ("email atau password salah"), dengan status code dan body yang sama.
2. Waktu yang sama: jika email tidak ada, tetap jalankan bcrypt terhadap **dummy hash yang valid** dengan cost yang sama (dibuat sekali, misalnya `sync.OnceValue`).
3. Terapkan hal yang sama di lupa password ("jika email terdaftar, kami mengirim link") dan rate limit per IP/akun.

</details>

### Rancang alur reset password yang aman.

<details><summary>Lihat jawaban</summary>

- Token ≥ 128 bit dari `crypto/rand` (`rand.Text()`).
- Database menyimpan `sha256(token)`, `user_id`, dan `expires_at` (15–60 menit). Token mentah hanya ada di email.
- Saat dipakai: hapus dan ambil dalam satu operasi atomik (`DELETE ... RETURNING`), cek kadaluarsa, set password baru, lalu cabut semua session user.
- Token baru membatalkan token lama. Respons "lupa password" seragam untuk email terdaftar atau tidak.
- Jangan bocorkan token lewat log, analytics, atau `Referer` (`Referrer-Policy: no-referrer`).

Pertanyaan lanjutan yang sering muncul: "kenapa SHA-256 cukup, tidak perlu bcrypt?" Karena token sudah 128 bit acak, tidak ada dictionary yang bisa dicoba, jadi KDF lambat tidak menambah keamanan.

</details>

### Kenapa `math/rand` tidak boleh dipakai untuk token? Apa yang dipakai di Go?

<details><summary>Lihat jawaban</summary>

`math/rand` bukan CSPRNG. Ia tidak dirancang agar output-nya tidak bisa diprediksi. Untuk token, session ID, salt, dan API key, pakai `crypto/rand`: `rand.Text()` (Go 1.24+, 26 karakter base32, ≥ 128 bit) atau `rand.Read(buf)` lalu encode. Sejak Go 1.24, `crypto/rand.Read` didokumentasikan tidak pernah mengembalikan error (crash jika sumber entropi OS gagal), tapi tetap biasakan menulis kode yang tidak mengabaikan kontraknya.

</details>

---

## Tebak Output

### Soal 1

```go
h, err := bcrypt.GenerateFromPassword([]byte("x"), 2)
c, _ := bcrypt.Cost(h)
fmt.Println(c, err)
```

<details><summary>Lihat jawaban</summary>

`10 <nil>`

Cost di bawah `bcrypt.MinCost` (4) **diam-diam** diganti `DefaultCost` (10), bukan error. Cost di atas 31 baru menghasilkan error. Jebakannya: konfigurasi `BCRYPT_COST=2` di environment test tidak membuat test cepat seperti yang diharapkan.

</details>

### Soal 2

```go
a, _ := bcrypt.GenerateFromPassword([]byte("go"), 4)
b, _ := bcrypt.GenerateFromPassword([]byte("go"), 4)
fmt.Println(string(a) == string(b), len(a), len(b))
fmt.Println(bcrypt.CompareHashAndPassword(a, []byte("go")) == nil,
    bcrypt.CompareHashAndPassword(b, []byte("go")) == nil)
```

<details><summary>Lihat jawaban</summary>

```
false 60 60
true true
```

Salt acak membuat hash berbeda, tapi keduanya valid karena salt tersimpan di dalam string hash. Konsekuensi praktis: kamu tidak bisa mencari user dengan `WHERE password_hash = bcrypt(input)`.

</details>

### Soal 3

```go
pw := strings.Repeat("x", 72)
hh, _ := bcrypt.GenerateFromPassword([]byte(pw), 4)
fmt.Println(bcrypt.CompareHashAndPassword(hh, []byte(pw+"tambahan")))
_, err := bcrypt.GenerateFromPassword([]byte(pw+"tambahan"), 4)
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
<nil>
bcrypt: password length exceeds 72 bytes
```

Tidak simetris: membuat hash dari > 72 byte ditolak, tapi membandingkan > 72 byte dipotong, sehingga `pw+"tambahan"` dianggap cocok. Ini aman untuk hash yang dibuat versi baru (tidak mungkin ada hash dari > 72 byte), tapi berbahaya kalau input bcrypt kamu adalah gabungan prefix + password.

</details>

### Soal 4

```go
fmt.Println(subtle.ConstantTimeCompare([]byte("rahasia"), []byte("rahasia")) == 1,
    subtle.ConstantTimeCompare(nil, []byte{}))
fmt.Println(len(rand.Text())) // crypto/rand
```

<details><summary>Lihat jawaban</summary>

```
true 1
26
```

`ConstantTimeCompare` mengembalikan `int`. `nil` dan slice kosong sama-sama panjang 0, jadi dianggap sama (1). Waspadai ini: kalau konfigurasi API key kosong (`""`) dan request tanpa header, keduanya "sama". Selalu validasi bahwa secret yang diharapkan tidak kosong saat startup. `rand.Text()` menghasilkan 26 karakter base32 (26 × 5 = 130 bit).

</details>

---

## Live Coding

### Tulis middleware yang memeriksa header `X-API-Key` terhadap daftar key yang valid.

<details><summary>Lihat jawaban</summary>

```go
func RequireAPIKey(valid [][]byte, next http.Handler) http.Handler {
    if len(valid) == 0 {
        panic("RequireAPIKey: daftar key kosong")   // fail fast saat startup
    }
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        got := []byte(r.Header.Get("X-API-Key"))
        ok := 0
        for _, k := range valid {
            ok |= subtle.ConstantTimeCompare(got, k)   // jangan break lebih awal
        }
        if len(got) == 0 || ok != 1 {
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return
        }
        next.ServeHTTP(w, r)
    })
}
```

Yang dicari interviewer:

- `subtle.ConstantTimeCompare`, bukan `==` atau map lookup dengan key mentah.
- Tidak `break` saat ketemu, supaya posisi key yang cocok tidak bocor (poin plus, bukan wajib).
- Menolak key kosong dan menolak konfigurasi kosong.
- Bonus: simpan **hash** API key di database (`sha256(key)`), lalu lookup dengan hash. Dengan begitu dump DB tidak memberi key yang bisa dipakai, dan lookup map menjadi aman dari timing.

</details>

### Implementasikan `Login(email, password)` yang aman dari user enumeration, dengan repository yang bisa mengembalikan `ErrNotFound`.

<details><summary>Lihat jawaban</summary>

```go
var ErrLoginGagal = errors.New("email atau password salah")

var dummyHash = sync.OnceValue(func() []byte {
    h, _ := bcrypt.GenerateFromPassword([]byte("dummy"), currentCost)
    return h
})

func (s *Service) Login(ctx context.Context, email, pw string) (User, error) {
    u, err := s.repo.FindByEmail(ctx, email)
    found := err == nil
    if err != nil && !errors.Is(err, ErrNotFound) {
        return User{}, err                       // error DB: 500, bukan 401
    }
    h := u.PasswordHash
    if !found {
        h = dummyHash()
    }
    if bcrypt.CompareHashAndPassword(h, []byte(pw)) != nil || !found {
        return User{}, ErrLoginGagal
    }
    if c, _ := bcrypt.Cost(h); c < currentCost {
        s.rehashAsync(u.ID, pw)                  // gagal → log saja
    }
    return u, nil
}
```

Yang dicari: pesan error tunggal, dummy hash yang valid dan dibuat sekali, error database tidak disamarkan sebagai "password salah", dan rehash setelah verifikasi.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Alasan, bukan merek.** "Pakai bcrypt" itu jawaban junior. "Pakai KDF yang lambat, ber-salt, dan idealnya memory-hard, karena ancamannya tebakan offline setelah DB bocor" itu jawaban senior.
- **Siklus hidup.** Bagaimana parameter dinaikkan (rehash saat login), bagaimana token reset dibuat, disimpan, dan dicabut.
- **Detail yang menunjukkan pengalaman:** batas 72 byte, dummy hash untuk timing, `DELETE ... RETURNING` untuk sekali pakai, mencabut session setelah reset.

**Red flag yang harus dihindari:**

- "Saya enkripsi password dengan AES supaya bisa dikirim ulang ke user." Fitur "kirim password saya" adalah tanda sistem yang salah desain.
- Membuat kriptografi sendiri ("SHA-256 diulang dengan salt buatan saya") padahal ada library standar.
- Menyimpan token reset/API key mentah di database.
- Menyebut `math/rand` untuk token, atau `==` untuk membandingkan secret.
- Pesan error "email tidak ditemukan" di login.

**Cara menjelaskan dengan meyakinkan:**

1. Mulai dari ancaman: "Asumsikan database bocor. Apa yang didapat penyerang?"
2. Jelaskan pertahanan berlapis: KDF lambat + salt, lalu pepper di secret manager, lalu rate limit dan MFA untuk serangan online.
3. Sebutkan parameter konkret dan cara memilihnya (ukur ~200ms).
4. Tutup dengan operasional: rehash saat login, rotasi pepper dengan versi, monitoring percobaan login gagal.

**Pertanyaan balik yang bagus:** "Bagaimana kalian menangani migrasi hash lama dan rotasi secret seperti pepper atau signing key?" Pertanyaan ini menunjukkan kamu memikirkan sistem yang hidup bertahun-tahun, bukan hanya kode hari pertama.
