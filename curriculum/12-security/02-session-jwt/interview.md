# Interview: Session vs JWT: Trade-off & Implementasi

"Bagaimana kamu mengimplementasikan autentikasi?" adalah salah satu pertanyaan desain paling umum untuk backend engineer. Jawaban yang lemah langsung menyebut "pakai JWT". Jawaban yang kuat dimulai dari kebutuhan (perlu logout seketika? banyak service?), memilih mekanisme, lalu menjelaskan detail yang membuatnya aman: flag cookie, validasi claim, rotasi, dan pencabutan. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Apa beda session-based auth dan JWT?

<details><summary>Lihat jawaban</summary>

- **Session:** browser membawa ID acak (biasanya di cookie). Data session disimpan di server (DB/Redis). Setiap request melakukan lookup. Pencabutan mudah: hapus record.
- **JWT:** token berisi claim yang ditandatangani. Server memverifikasi signature tanpa lookup. Pencabutan sulit karena token valid sampai `exp`.

Poin plus: keduanya bisa dibawa lewat cookie atau header `Authorization`. "Cookie vs header" dan "session vs JWT" adalah dua pertanyaan yang berbeda.

</details>

### Apa yang dimaksud "JWT itu stateless", dan kenapa itu pedang bermata dua?

<details><summary>Lihat jawaban</summary>

Server tidak perlu menyimpan apa pun untuk memverifikasi token: cukup key dan jam. Keuntungannya skala horizontal tanpa shared store, dan verifikasi bisa dilakukan oleh service mana pun yang punya key. Kerugiannya: tidak ada tempat untuk mencatat "token ini sudah dicabut". Logout, ganti password, dan blokir user tidak berlaku sampai `exp`. Begitu kamu menambahkan denylist atau versi token, kamu kembali punya state, hanya bentuknya berbeda.

</details>

### Jelaskan struktur JWT dan apa yang dijamin oleh signature.

<details><summary>Lihat jawaban</summary>

`base64url(header).base64url(payload).base64url(signature)`. Header berisi `alg` dan `typ`, payload berisi claim, signature = MAC/signature atas `header.payload` (string base64-nya).

Signature menjamin **integritas dan asal** (dibuat oleh pemegang key, tidak diubah), **bukan kerahasiaan**. Payload bisa dibaca siapa pun. Untuk kerahasiaan, ada JWE, tapi jarang dibutuhkan. Lebih baik jangan taruh data sensitif di token.

</details>

### Apa itu serangan `alg: none` dan algorithm confusion? Bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

- **`alg: none`:** token tanpa signature dengan header `{"alg":"none"}`. Library yang mengikuti header menerimanya.
- **Algorithm confusion:** server memakai RS256 dengan public key. Penyerang mengirim token `alg: HS256` yang di-HMAC dengan public key sebagai secret. Library naif memakai "key" yang sama untuk HMAC, sehingga signature cocok.

Pencegahan: algoritma ditentukan oleh **konfigurasi server**, bukan header. Allowlist persis (`alg == "HS256"`), satu key untuk satu algoritma, dan di library pakai opsi seperti `jwt.WithValidMethods([]string{"ES256"})`.

</details>

### Claim apa saja yang wajib divalidasi?

<details><summary>Lihat jawaban</summary>

- `exp` (wajib ada, dan belum lewat),
- `nbf` jika ada,
- `iss` sama dengan penerbit yang dipercaya,
- `aud` memuat identitas service ini (mencegah token untuk service lain dipakai di sini),
- opsional `iat` (tolak token yang terlalu tua) dan `jti` (denylist/replay).

Semua dengan leeway kecil (30–60 detik) untuk clock skew. Leeway besar sama saja memperpanjang umur token.

</details>

### Bagaimana menangani logout dan pencabutan jika memakai JWT?

<details><summary>Lihat jawaban</summary>

Kombinasi:

1. Access token pendek (5–15 menit), sehingga jendela risikonya kecil.
2. Refresh token opaque yang disimpan (sebagai hash) di server. Logout = hapus refresh token.
3. Jika butuh pencabutan seketika: denylist `jti` sampai `exp` (bisa di Redis dengan TTL), atau claim `token_version` yang dibandingkan dengan nilai di DB/cache.

Jawaban jujur: pencabutan seketika butuh state di server.

</details>

### Apa itu refresh token rotation dan reuse detection?

<details><summary>Lihat jawaban</summary>

Setiap kali refresh token dipakai, ia diganti dengan yang baru dan yang lama ditandai terpakai. Semua token dari satu login membentuk "keluarga". Jika token yang sudah terpakai muncul lagi, berarti token itu dipegang dua pihak (salah satunya pencuri). Server mencabut seluruh keluarga, dan user harus login ulang.

Detail senior: operasi harus atomik, simpan hash token, beri absolute lifetime, dan pertimbangkan grace period singkat untuk retry jaringan yang sah.

</details>

### Flag cookie apa saja yang penting untuk session, dan apa fungsinya?

<details><summary>Lihat jawaban</summary>

- `HttpOnly`: tidak bisa dibaca JavaScript, mengurangi dampak XSS.
- `Secure`: hanya lewat HTTPS.
- `SameSite=Lax/Strict`: tidak dikirim di sebagian besar request lintas situs, pertahanan CSRF.
- `Path=/`, tanpa `Domain` (host-only), dan prefix `__Host-` agar subdomain tidak bisa menimpanya.
- `Max-Age`/`Expires`: hanya instruksi ke browser. Kadaluarsa yang sebenarnya harus ditegakkan di server.

</details>

### Apa itu session fixation dan bagaimana mencegahnya?

<details><summary>Lihat jawaban</summary>

Penyerang membuat korban memakai session ID yang sudah diketahui penyerang (misalnya lewat subdomain yang bisa menulis cookie, atau aplikasi yang menerima session ID dari URL). Setelah korban login, session itu terautentikasi dan penyerang ikut masuk. Pencegahan: regenerasi session ID setiap kali login atau hak akses naik, jangan pernah menerima session ID dari URL, dan pakai prefix `__Host-`.

</details>

### Di mana sebaiknya SPA menyimpan token: localStorage atau cookie?

<details><summary>Lihat jawaban</summary>

`localStorage` bisa dibaca oleh script apa pun di origin itu, sehingga satu XSS (termasuk dari dependency npm yang disusupi) bisa mencuri token dan memakainya dari mana saja. Cookie `HttpOnly; Secure; SameSite` tidak bisa dibaca script. Risikonya CSRF, tapi itu bisa dimitigasi dengan SameSite dan proteksi CSRF. Rekomendasi umum: cookie HttpOnly, atau pola BFF (backend memegang token, browser memegang session cookie).

</details>

### HS256 vs RS256/ES256: kapan memilih yang mana?

<details><summary>Lihat jawaban</summary>

HS256 memakai satu secret simetris. Siapa pun yang bisa memverifikasi juga bisa menerbitkan token. Cocok jika penerbit dan pemeriksa adalah service yang sama atau sangat dipercaya. RS256/ES256/EdDSA asimetris: auth server memegang private key, dan service lain hanya public key (sering dipublikasikan lewat JWKS). Cocok untuk banyak service, pihak ketiga, dan OIDC. ES256/EdDSA menghasilkan signature yang lebih kecil dari RS256.

</details>

### Kenapa membandingkan signature harus dengan `hmac.Equal`?

<details><summary>Lihat jawaban</summary>

Karena perbandingan biasa berhenti di byte pertama yang berbeda. Penyerang yang bisa mengukur waktu respons bisa menebak signature HMAC yang valid untuk payload pilihannya, byte demi byte. `hmac.Equal` membandingkan dalam waktu konstan. Ini berlaku untuk semua MAC: JWT, signed cookie, webhook signature.

</details>

---

## Tebak Output

### Soal 1

```go
type Claims struct {
    Sub string `json:"sub,omitempty"`
    Exp int64  `json:"exp,omitempty"`
}
b, _ := json.Marshal(Claims{Sub: "x", Exp: 0})
fmt.Println(string(b))
```

<details><summary>Lihat jawaban</summary>

`{"sub":"x"}`

`omitempty` membuang `exp` bernilai 0. Token ini **tidak punya kadaluarsa**. Kalau verifier tidak mewajibkan `exp`, token ini berlaku selamanya. Itu sebabnya `VerifyHS256` di latihan menolak `exp == 0`.

</details>

### Soal 2

```go
fmt.Println(time.Unix(1767225600000, 0).Year())
```

<details><summary>Lihat jawaban</summary>

`57971`

Nilai itu adalah milidetik (`UnixMilli()`) yang diperlakukan sebagai detik. JWT `exp` memakai **detik**. Bug ini membuat token berlaku sampai tahun 57.971, dan tidak ada test yang gagal karena semua token "valid".

</details>

### Soal 3

```go
fmt.Println((&http.Cookie{Name: "a", Value: "halo dunia"}).String())
fmt.Println((&http.Cookie{Name: "a", Value: "x;y"}).String())
```

<details><summary>Lihat jawaban</summary>

```
a="halo dunia"
a=xy
```

Untuk yang kedua, Go juga mencetak log `net/http: invalid byte ';' in Cookie.Value; dropping invalid bytes`. Spasi membuat nilai dibungkus tanda kutip, sedangkan `;` **dibuang diam-diam**. Kalau kamu menaruh data mentah di cookie (bukan base64url), nilai yang sampai di browser bisa berbeda dari yang kamu kira, dan signature-nya tidak cocok lagi.

</details>

### Soal 4

```go
_, err := base64.RawURLEncoding.DecodeString("YWI=")
fmt.Println(err)
v, err := base64.RawURLEncoding.DecodeString("YWI")
fmt.Println(string(v), err)
```

<details><summary>Lihat jawaban</summary>

```
illegal base64 data at input byte 3
ab <nil>
```

`RawURLEncoding` tidak menerima padding. JWT yang dibuat library lain dengan padding (tidak sesuai spesifikasi) akan gagal di-decode. Sebaliknya, memakai `StdEncoding` untuk JWT akan gagal pada token yang memuat `-` atau `_`.

</details>

---

## Live Coding

### Tulis middleware yang memverifikasi `Authorization: Bearer <jwt>` dan menaruh `sub` di context.

<details><summary>Lihat jawaban</summary>

```go
type ctxKey struct{}

func RequireJWT(key []byte, iss, aud string, next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
        if !ok || raw == "" {
            w.Header().Set("WWW-Authenticate", `Bearer`)
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return
        }
        c, err := VerifyHS256(raw, key, Validasi{
            Sekarang: time.Now(), Leeway: 30 * time.Second, Issuer: iss, Audience: aud,
        })
        if err != nil {
            w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
            http.Error(w, "unauthorized", http.StatusUnauthorized)
            return
        }
        next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, c.Sub)))
    })
}
```

Yang dicari: key/iss/aud dari konfigurasi, bukan dari token; error detail tidak dikirim ke client (cukup di log); key context bertipe privat; status 401 dengan `WWW-Authenticate`.

</details>

### Implementasikan logout yang benar untuk session berbasis cookie.

<details><summary>Lihat jawaban</summary>

```go
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
    if c, err := r.Cookie("__Host-sid"); err == nil {
        h.store.Hapus(c.Value)                 // yang penting: hapus di SERVER
    }
    http.SetCookie(w, &http.Cookie{
        Name: "__Host-sid", Value: "", Path: "/", MaxAge: -1,
        HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
    })
    http.Redirect(w, r, "/", http.StatusSeeOther)
}
```

Logout harus lewat **POST** (dengan proteksi CSRF), bukan GET, supaya `<img src="/logout">` di situs lain tidak bisa mengeluarkan user. Menghapus cookie saja tidak cukup: session ID yang sudah disalin masih berlaku kalau server tidak menghapusnya.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mulai dari kebutuhan.** "Untuk web app satu domain saya pilih session di cookie, karena butuh logout yang efektif. Untuk komunikasi antar service, token pendek bertanda tangan asimetris."
- **Tahu cara JWT gagal:** `alg:none`, confusion, tanpa `exp`, `aud` tidak dicek, secret lemah, data sensitif di payload.
- **Siklus hidup kredensial:** penerbitan, rotasi, pencabutan, kadaluarsa, dan apa yang terjadi saat ganti password.

**Red flag yang harus dihindari:**

- "JWT lebih aman karena terenkripsi." JWT standar (JWS) tidak terenkripsi.
- "Logout di JWT cukup hapus token di client."
- Menyimpan token di `localStorage` tanpa menyebut risiko XSS.
- Menulis verifikasi JWT sendiri di production tanpa alasan kuat. Tunjukkan bahwa kamu paham cara kerjanya, tapi pakai library yang terawat.

**Cara menjelaskan dengan meyakinkan:**

1. Gambar alur: login → apa yang disimpan di mana → request berikutnya → logout.
2. Sebutkan trade-off: lookup per request vs pencabutan.
3. Sebutkan detail keamanan konkret: flag cookie, allowlist alg, `exp` wajib, rotasi refresh token.
4. Tutup dengan operasional: rotasi key (`kid`), monitoring reuse detection sebagai sinyal pencurian token.

**Pertanyaan balik yang bagus:** "Apakah kalian butuh pencabutan seketika, misalnya untuk blokir akun atau kepatuhan regulasi? Itu sangat memengaruhi pilihan antara session dan JWT."
