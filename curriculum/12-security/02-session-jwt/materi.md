# Session vs JWT: Trade-off & Implementasi

Setelah user login, server harus mengenalinya di request berikutnya. HTTP tidak punya ingatan, jadi setiap request harus membawa sesuatu yang membuktikan "aku user 42 yang tadi login". Ada dua keluarga besar: **session** (server menyimpan data, browser hanya membawa ID acak) dan **token bertanda tangan** seperti JWT (data dibawa di token, server hanya memeriksa tanda tangannya). Keduanya sah. Yang membedakan sistem yang aman dari yang bocor adalah detailnya: flag cookie, validasi claim, pencabutan, dan rotasi.

Setelah topik ini kamu harus bisa:

- **(Dasar)** Menjelaskan beda session opaque dan JWT, dengan analogi yang jelas.
- **(Dasar)** Membuat cookie session dengan `HttpOnly`, `Secure`, dan `SameSite`.
- **(Dasar)** Membaca struktur JWT (header.payload.signature) dan base64url.
- Mengimplementasikan session store dengan idle timeout, absolute timeout, regenerasi ID, dan logout semua perangkat.
- Menulis JWT HS256 dari nol dengan stdlib, dan memverifikasinya dengan benar: alg, signature, exp/nbf/iss/aud, clock skew.
- Menjelaskan masalah revocation pada JWT dan cara menguranginya (access token pendek + refresh token rotation).
- Membuat signed cookie dengan HMAC, dan memilih tempat menyimpan token di browser.

> **Cara membaca topik ini:** mulai dari bagian **🌱 Dasar**, kerjakan soal **Pemanasan** di tab Latihan, baru lanjut ke **🔬 Pendalaman**.

---

## 🌱 Dasar

### Analogi: nomor loker vs kartu identitas

**Session** itu seperti **penitipan barang**. Kamu menitipkan tas, petugas memberimu kartu bernomor `0451`. Kartu itu sendiri tidak berisi apa-apa. Isinya ada di loker milik petugas. Kalau kartu hilang, petugas bisa mengosongkan loker `0451`, dan kartu itu langsung tidak berguna.

**JWT** itu seperti **kartu identitas berhologram**. Semua informasi tertulis di kartunya: nama, peran, tanggal kadaluarsa. Petugas tidak perlu mencatat apa pun. Ia cukup memeriksa hologramnya (tanda tangan). Kelemahannya: kalau kartu dicuri sebelum kadaluarsa, petugas tidak punya daftar untuk "membatalkan" kartu itu, karena memang tidak ada yang dicatat.

| | Session (opaque) | JWT (stateless) |
|---|---|---|
| Yang dibawa browser | ID acak, misalnya `MHBNJK...` | token berisi data + tanda tangan |
| Data user disimpan di | server (DB/Redis/memori) | di dalam token |
| Cek setiap request | lookup ke store | verifikasi tanda tangan (tanpa lookup) |
| Logout / cabut akses | hapus dari store, langsung efektif | sulit sebelum token kadaluarsa |
| Cocok untuk | aplikasi web biasa (server-rendered, SPA satu domain) | antar service, API publik, token berumur pendek |

### Cookie: cara browser membawa session

Server memberi cookie lewat header `Set-Cookie`. Browser otomatis mengirimnya kembali di setiap request ke situs yang sama.

```go
c := &http.Cookie{
    Name:     "sid",
    Value:    "MHBNJKN2Y6CUQG5CUP5GPSVRSR",   // dari crypto/rand
    Path:     "/",
    MaxAge:   3600,                           // detik
    HttpOnly: true,
    Secure:   true,
    SameSite: http.SameSiteLaxMode,
}
http.SetCookie(w, c)
fmt.Println(c.String())
```

Output:

```
sid=MHBNJKN2Y6CUQG5CUP5GPSVRSR; Path=/; Max-Age=3600; HttpOnly; Secure; SameSite=Lax
```

Tiga flag yang wajib kamu hafal:

- **`HttpOnly`**: JavaScript tidak bisa membaca cookie ini (`document.cookie`). Kalau ada celah XSS, penyerang tidak bisa mencuri session ID.
- **`Secure`**: cookie hanya dikirim lewat HTTPS, tidak bocor di Wi-Fi publik.
- **`SameSite=Lax`**: cookie tidak ikut dikirim di request lintas situs seperti form POST dari situs lain. Ini pertahanan utama terhadap CSRF (topik 03).

Membaca cookie di handler:

```go
r.Header.Set("Cookie", "sid=abc; tema=gelap")   // seolah dikirim browser
ck, err := r.Cookie("sid")
fmt.Println(ck.Value, err)
_, err = r.Cookie("tidak")
fmt.Println(err)
```

Output:

```
abc <nil>
http: named cookie not present
```

Untuk logout, hapus session di server, lalu suruh browser menghapus cookie dengan `MaxAge: -1`. Go menuliskannya sebagai `Max-Age=0`:

```
sid=x; Max-Age=0
```

### JWT: tiga bagian dipisah titik

JWT (JSON Web Token, RFC 7519) terlihat seperti ini:

```
eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyLTQyIiwiZXhwIjoxNzY3MjI1NjAwfQ.vIWT0kY_59rQzUv4g8XQv7wCQXPWop-qRtS4A4c3gOU
└────────────── header ─────────────┘└──────────────── payload ────────────────┘└─────────────── signature ────────────────┘
```

Setiap bagian di-encode dengan **base64url**. Kalau di-decode:

```
header:  {"alg":"HS256","typ":"JWT"}
payload: {"sub":"user-42","exp":1767225600}
```

Hal paling penting tentang JWT: **payload tidak dienkripsi.** Siapa pun yang memegang token bisa membacanya. Tanda tangan hanya menjamin isinya **tidak diubah**, bukan **tidak dibaca**. Jangan pernah menaruh password, nomor KTP, atau data rahasia di payload.

### base64url

base64 biasa memakai `+`, `/`, dan padding `=`. Ketiganya punya arti khusus di URL dan cookie. base64url mengganti `+` → `-`, `/` → `_`, dan JWT membuang padding:

```go
x := []byte{0xfb, 0xff, 0xbf}
fmt.Println(base64.StdEncoding.EncodeToString(x),
    base64.URLEncoding.EncodeToString(x),
    base64.RawURLEncoding.EncodeToString([]byte("ab")),
    base64.URLEncoding.EncodeToString([]byte("ab")))
```

Output:

```
+/+/ -_-_ YWI YWI=
```

Untuk JWT, pakai `base64.RawURLEncoding` (URL-safe, tanpa padding).

### Claim standar

| Claim | Arti |
|---|---|
| `sub` | subject, biasanya user ID |
| `iss` | issuer, siapa yang menerbitkan (misalnya `auth.contoh.id`) |
| `aud` | audience, untuk siapa token ini (misalnya `api`) |
| `exp` | expiration, detik Unix. Setelah ini token tidak berlaku |
| `nbf` | not before, belum berlaku sebelum waktu ini |
| `iat` | issued at, kapan diterbitkan |
| `jti` | ID unik token, berguna untuk denylist |

`1767225600` adalah `2026-01-01 00:00:00 +0000 UTC` (`time.Unix(1767225600, 0).UTC()`).

### Istilah yang perlu dikenal

| Istilah | Arti singkat |
|---|---|
| **Session ID** | String acak yang menunjuk ke data session di server. |
| **Opaque token** | Token yang tidak bermakna bagi pemegangnya, hanya server yang tahu artinya. |
| **Stateless** | Server tidak menyimpan apa pun per user untuk memverifikasi token. |
| **JWT** | JSON Web Token, format token bertanda tangan `header.payload.signature`. |
| **HS256** | HMAC-SHA256: tanda tangan dengan satu secret yang sama untuk sign dan verify. |
| **RS256 / ES256** | Tanda tangan asimetris: private key untuk sign, public key untuk verify. |
| **Claim** | Satu field di payload JWT (`sub`, `exp`, ...). |
| **Access token** | Token berumur pendek untuk mengakses API. |
| **Refresh token** | Token berumur panjang untuk mendapatkan access token baru. |
| **Revocation** | Mencabut token/session sebelum waktunya habis. |
| **Clock skew** | Selisih jam antar server. Diatasi dengan *leeway* beberapa detik. |
| **Session fixation** | Penyerang memaksa korban memakai session ID yang sudah diketahui penyerang. |
| **HMAC** | Kode autentikasi pesan berbasis hash dan secret key. |

### Cek pemahaman

**1.** Payload JWT berisi `{"role":"user"}`. Apa yang terjadi kalau user mengubahnya menjadi `"admin"` lalu mengirim token itu?

<details><summary>Jawaban</summary>

Kalau server memverifikasi tanda tangan dengan benar, token ditolak, karena signature dihitung dari header dan payload asli. User bisa **membaca** dan **mengubah** payload, tapi tidak bisa membuat signature yang cocok tanpa secret key.

</details>

**2.** Kenapa session ID di cookie harus `HttpOnly`?

<details><summary>Jawaban</summary>

Supaya JavaScript tidak bisa membacanya. Jika halaman punya celah XSS, script penyerang tidak bisa mengirim `document.cookie` ke servernya. XSS tetap berbahaya (script bisa melakukan request atas nama user), tapi session ID tidak bisa dibawa kabur dan dipakai dari tempat lain.

</details>

**3.** Admin memblokir user yang sedang login. Dengan session, berapa lama sampai user benar-benar keluar? Dengan JWT yang `exp`-nya 24 jam?

<details><summary>Jawaban</summary>

Session: segera, karena hapus session di store dan request berikutnya gagal. JWT tanpa mekanisme tambahan: sampai 24 jam, karena token tetap valid secara kriptografis sampai `exp`. Inilah *revocation problem*.

</details>

**4.** Kenapa JWT memakai base64url, bukan base64 biasa?

<details><summary>Jawaban</summary>

Karena token dikirim di URL, header, dan cookie. Karakter `+`, `/`, dan `=` dari base64 biasa punya arti khusus di URL dan harus di-escape. base64url memakai `-` dan `_`, dan JWT membuang padding `=`.

</details>

---

## 🔬 Pendalaman

> Bagian ini membahas cara kerja di dalam. Boleh dilewati dulu, kerjakan soal Pemanasan, lalu kembali ke sini.

---

## 1. Trade-off yang sebenarnya

Perdebatan "session vs JWT" sering salah fokus. Pertanyaannya bukan mana yang lebih modern, tapi **di mana state disimpan** dan **berapa lama sebuah kredensial boleh tetap berlaku tanpa bisa dicabut**.

```
Session                                     JWT
browser ── sid=abc ──► app ──► Redis        browser ── Bearer eyJ.. ──► app
                         ◄── {user:42} ─┘                               └─ verify HMAC/RSA
         + cabut: DEL abc                           + tanpa I/O
         - 1 lookup per request                     - cabut: tunggu exp / denylist
```

Pilih **session** jika:

- Aplikasimu web biasa (satu backend, frontend satu domain). Ini kasus mayoritas.
- Kamu butuh logout yang benar-benar efektif, "logout dari semua perangkat", atau blokir user seketika.
- Satu lookup Redis per request (sub-milidetik) bukan masalah.

Pilih **JWT** (atau token bertanda tangan lain) jika:

- Token harus diverifikasi oleh **banyak service** tanpa semuanya mengakses session store (misalnya gateway ke microservice).
- Penerbit dan pemeriksa berbeda organisasi (OIDC, ID token dari Google), sehingga memerlukan public key (RS256/ES256).
- Umur token bisa dibuat **pendek** (5–15 menit).

Pola yang paling sering di production adalah gabungan keduanya: **access token JWT pendek** + **refresh token opaque** yang disimpan di server (bisa dicabut). Kamu mendapatkan verifikasi tanpa lookup untuk sebagian besar request, dan pencabutan dalam hitungan menit.

---

## 2. Session store yang benar

Session sederhana itu `map[id]userID`. Session yang benar butuh beberapa aturan lagi.

### ID harus acak dan panjang

```go
id := rand.Text()   // crypto/rand, ≥128 bit
```

Jangan pakai auto-increment, UUIDv1 (berbasis waktu dan MAC), atau `math/rand`. Penyerang yang bisa menebak ID bisa membajak session.

Bonus defense in depth: simpan `sha256(id)` sebagai key di database, seperti token reset di topik 01. Dengan begitu, dump tabel sessions tidak memberi session ID yang bisa dipakai.

### Dua timeout

```
        Dibuat                                          Dibuat + absolut (8 jam)
          │                                                     │
          ▼   ◄─idle─►    ◄─idle─►    ◄─idle─►                   ▼
 waktu ───●────●─────────●──────────●──────────●────── ... ──────┤ mati walau aktif
              request    request    request
                         (TerakhirDi diperbarui: sliding)
```

- **Idle timeout** (misalnya 30 menit): tidak ada aktivitas → mati. Melindungi komputer bersama yang lupa logout.
- **Absolute timeout** (misalnya 8–24 jam): mati setelah umur tertentu, walaupun aktif. Membatasi umur session yang dicuri.

```go
func (s *SessionStore) hidup(id string) *sesi {     // dipanggil di bawah lock
    e, ok := s.data[id]
    if !ok {
        return nil
    }
    now := s.now()
    if now.Sub(e.TerakhirDi) >= s.idle || now.Sub(e.Dibuat) >= s.absolut {
        delete(s.data, id)
        return nil
    }
    return e
}
```

Di Redis, idle timeout biasanya dibuat dengan `EXPIRE` yang diperbarui di setiap request, sedangkan absolute timeout disimpan sebagai field `created_at` dan dicek di aplikasi.

### Regenerasi ID: cegah session fixation

```
1. Penyerang membuka situs, mendapat sid=AAA (belum login).
2. Penyerang membuat korban memakai sid=AAA (link, subdomain yang dikuasai, dll).
3. Korban login. Server menandai session AAA sebagai "user korban".
4. Penyerang memakai sid=AAA → masuk sebagai korban.
```

Perbaikannya: **ganti session ID setiap kali hak akses berubah** (login, sudo mode, ganti password). ID lama dihapus, data dipindah ke ID baru. Waktu `Dibuat` tetap dipertahankan, supaya regenerasi tidak bisa dipakai untuk memperpanjang absolute timeout.

### Logout semua perangkat

Butuh index `userID → []sessionID` (di Redis: set per user). Dipakai setelah ganti password, reset password, atau saat akun dicurigai dibajak. Ini fitur yang hampir mustahil dibuat dengan JWT murni.

---

## 3. JWT HS256 dari nol

Library JWT ada banyak, tapi menulisnya sekali secara manual membuat kamu paham apa yang sebenarnya diverifikasi.

```go
var b64u = base64.RawURLEncoding

func SignHS256(c Claims, key []byte) (string, error) {
    p, err := json.Marshal(c)
    if err != nil {
        return "", err
    }
    signingInput := b64u.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) +
        "." + b64u.EncodeToString(p)
    m := hmac.New(sha256.New, key)
    m.Write([]byte(signingInput))
    return signingInput + "." + b64u.EncodeToString(m.Sum(nil)), nil
}
```

```
signingInput = base64url(header) + "." + base64url(payload)
signature    = HMAC-SHA256(key, signingInput)
token        = signingInput + "." + base64url(signature)
```

Perhatikan bahwa signature dihitung atas **string base64-nya**, bukan atas JSON. Jadi saat verifikasi, jangan decode lalu encode ulang payload. Bandingkan atas bagian token apa adanya.

### Key untuk HS256

HS256 memakai satu secret. Secret itu harus **acak dan panjang**, minimal 32 byte dari `crypto/rand`, bukan `"secret"` atau nama aplikasi. Secret pendek bisa di-brute force offline dari satu token saja, karena penyerang punya input dan output HMAC-nya. Siapa pun yang memegang secret HS256 bisa **membuat** token, jadi setiap service yang memverifikasi juga bisa memalsukan. Kalau verifier banyak dan tidak semuanya dipercaya penuh, pakai algoritma asimetris (ES256/RS256/EdDSA): service hanya memegang public key.

---

## 4. Verifikasi: tempat kebanyakan bug terjadi

Urutan yang aman:

```
token ──► split 3 bagian ──► decode header ──► alg == "HS256"? ──► hmac.Equal(sig) ──► decode claims
                                                                                        │
                    ┌────────────────────────────────────────────────────────────────────┘
                    ▼
           exp ada? now < exp+leeway? ──► nbf-leeway <= now? ──► iss cocok? ──► aud cocok? ──► OK
```

### Serangan `alg: none`

Spesifikasi JWT (JWS) mengizinkan `"alg":"none"`, yaitu token tanpa tanda tangan. Library lama yang membaca `alg` dari header lalu "mengikuti" isinya akan menerima:

```
eyJhbGciOiJub25lIn0.eyJzdWIiOiJhZG1pbiJ9.
{"alg":"none"}      {"sub":"admin"}       (signature kosong)
```

Pertahanan: **server menentukan algoritma, bukan token.** Terima hanya alg yang kamu harapkan, dengan perbandingan persis (`"none"`, `"None"`, `"NONE"`, dan `"hs256"` semuanya ditolak).

### Algorithm confusion (RS256 → HS256)

Server memakai RS256 dan memverifikasi dengan public key. Library yang naif punya fungsi `Verify(token, key)` yang memilih algoritma dari header. Penyerang membuat token dengan `"alg":"HS256"` dan menandatanganinya dengan HMAC memakai **public key** (yang memang publik) sebagai secret. Library melihat HS256, lalu memakai `key` (public key tadi) sebagai secret HMAC, dan signature-nya cocok.

Pertahanan sama: **algoritma dan key dikonfigurasi di server**, dan satu key hanya untuk satu algoritma. Library modern (`github.com/golang-jwt/jwt/v5` dengan `jwt.WithValidMethods`) mendukung ini, tapi kamu harus memakainya.

### Signature: hmac.Equal

```go
sig, err := b64u.DecodeString(parts[2])
if err != nil || !hmac.Equal(sig, expected) {
    return Claims{}, ErrSignature
}
```

Bandingkan constant-time (topik 01). Verifikasi signature **sebelum** mempercayai isi payload.

### exp, nbf, dan clock skew

Server penerbit dan server pemeriksa punya jam yang berbeda beberapa detik. Leeway kecil (30–60 detik) mencegah token yang baru diterbitkan ditolak karena `nbf` "di masa depan".

```go
if !now.Before(time.Unix(c.Exp, 0).Add(leeway)) {          // now >= exp + leeway
    return ErrKadaluarsa
}
if c.Nbf != 0 && now.Before(time.Unix(c.Nbf, 0).Add(-leeway)) {
    return ErrBelumBerlaku
}
```

Jebakan nyata:

- **Token tanpa `exp` diterima selamanya.** Wajibkan `exp`.
- **Leeway berjam-jam** "karena ada bug jam" mengubah token 15 menit menjadi token berjam-jam.
- **`exp` dalam milidetik.** JWT memakai detik. `time.Now().UnixMilli()` di `exp` berarti token berlaku sampai tahun 57.000-an.

### iss dan aud

Kalau satu auth server menerbitkan token untuk beberapa API, token untuk `billing` tidak boleh diterima oleh `admin-api`. Cek `aud` sama dengan identitas service-mu, dan `iss` sama dengan penerbit yang kamu percaya. Di spesifikasi, `aud` boleh berupa string **atau** array string. Versi latihan ini hanya string. Library sungguhan harus menangani keduanya.

### Jangan percaya `kid` dan `jku` begitu saja

Header bisa berisi `kid` (key ID) untuk memilih key saat rotasi (topik 04). Pakai `kid` hanya sebagai **key lookup ke daftar yang kamu konfigurasi**, jangan sebagai path file atau query SQL. `jku`/`x5u` (URL ke key) jangan pernah diikuti, karena itu SSRF sekaligus bypass verifikasi.

---

## 5. Revocation problem dan solusinya

JWT valid sampai `exp`. Bagaimana kalau user logout, ganti password, atau token dicuri?

| Strategi | Cara | Biaya |
|---|---|---|
| Access token pendek | `exp` 5–15 menit | Pencabutan tertunda maksimal sepanjang umur token |
| Denylist `jti` | Simpan `jti` token yang dicabut sampai `exp`-nya | Kembali butuh lookup per request (tapi kecil) |
| Versi token per user | Claim `ver`. Naikkan `users.token_version` saat logout semua | Lookup versi per user, bisa di-cache |
| Refresh token di server | Cabut refresh token → access token tidak bisa diperpanjang | Pola standar |

Kesimpulan jujur: begitu kamu butuh pencabutan seketika, kamu butuh state di server. JWT tidak menghilangkan state, hanya memindahkan kapan kamu memeriksanya.

---

## 6. Refresh token rotation

```
login ──► access(15m) + refresh R1 (30 hari, keluarga F)
...15 menit...
POST /refresh R1 ──► access baru + R2   (R1 ditandai "dipakai")
POST /refresh R2 ──► access baru + R3   (R2 ditandai "dipakai")

Pencuri menyalin R1 dan memakainya:
POST /refresh R1 ──► R1 sudah dipakai! ──► cabut SELURUH keluarga F
                                            (R3 milik user asli ikut mati → user harus login ulang)
```

Ide utamanya: refresh token sekali pakai. Kalau token yang sudah dipakai muncul lagi, berarti ada **dua pihak** yang memegang token dari keluarga yang sama. Server tidak tahu mana yang asli, jadi semua dicabut. Ini direkomendasikan di OAuth 2.0 Security Best Current Practice (RFC 9700) untuk client publik seperti SPA dan aplikasi mobile.

Detail implementasi:

- Simpan **hash** refresh token, bukan token mentah (topik 01).
- Cek dan tandai "dipakai" secara atomik. Dua request bersamaan dengan token yang sama harus menghasilkan tepat satu sukses.
- Masalah nyata: aplikasi mobile kadang mengirim refresh dua kali (retry jaringan, dua tab). Dengan aturan ketat, user terlempar keluar. Banyak sistem memberi **grace period** beberapa detik: pemakaian ulang token yang baru saja dirotasi mengembalikan token baru yang sama, bukan mencabut keluarga. Ini trade-off antara keamanan dan UX.
- Refresh token juga butuh absolute lifetime. Rotasi tidak boleh memperpanjang umur keluarga tanpa batas.

---

## 7. Signed cookie

Kadang kamu ingin menyimpan data kecil di cookie (preferensi, flash message, state OAuth) tanpa tabel di server, tapi tidak boleh dipalsukan. Tandatangani dengan HMAC:

```
nilai cookie = base64url(value) + "." + base64url(HMAC(key, name + "=" + value))
```

- **Nama ikut ditandatangani.** Kalau tidak, penyerang bisa menyalin nilai sah dari cookie `prefs` ke cookie `role`, dan signature-nya tetap cocok.
- **base64url untuk value**, karena cookie tidak boleh memuat spasi, `;`, `,`, atau `"`.
- **Signed ≠ encrypted.** Isinya masih bisa dibaca. Untuk data rahasia, pakai enkripsi terautentikasi (AES-GCM, misalnya lewat `crypto/cipher`).
- **Tambahkan waktu kadaluarsa di dalam value** jika nilai itu dipakai untuk otorisasi. `MaxAge` hanya instruksi ke browser. Penyerang yang menyimpan cookie lama tetap bisa mengirimnya.

Signed cookie yang berisi `user_id` + `exp` sebenarnya adalah "JWT versi kecil" dengan masalah revocation yang sama.

---

## 8. Di mana menyimpan token di browser

| Tempat | XSS bisa mencuri? | Ikut terkirim otomatis (risiko CSRF)? | Catatan |
|---|---|---|---|
| Cookie `HttpOnly; Secure; SameSite` | Tidak | Ya, tapi dibatasi SameSite | Pilihan default untuk web app |
| `localStorage` / `sessionStorage` | **Ya** | Tidak | Satu XSS = token dibawa kabur, bisa dipakai dari mana saja |
| Memori JS (variabel) | Lebih sulit, hilang saat reload | Tidak | Sering dipadukan dengan refresh token di cookie HttpOnly |

Argumen "localStorage aman dari CSRF" benar, tapi XSS jauh lebih sering terjadi dan dampaknya lebih besar ketika token bisa dicuri. Rekomendasi umum untuk SPA di domain sendiri: **session atau token di cookie HttpOnly**, dengan SameSite dan proteksi CSRF (topik 03). Pola *Backend for Frontend* (BFF) mengikuti prinsip ini: browser hanya memegang cookie session, sedangkan token OAuth disimpan oleh backend.

Prefix cookie memberi jaminan tambahan dari browser:

- `__Host-sid`: wajib `Secure`, `Path=/`, tanpa `Domain`. Subdomain lain tidak bisa menimpanya. Ini mencegah salah satu cara session fixation.
- `__Secure-sid`: wajib `Secure`.

---

## 9. Bug production yang sering terjadi

| Bug | Akibat | Perbaikan |
|---|---|---|
| Decode payload JWT tanpa verifikasi lalu memakai `sub`/`role` | Siapa pun bisa jadi admin | Verifikasi dulu, selalu |
| Menerima `alg` dari header | `alg:none` dan algorithm confusion | Allowlist alg di server |
| Secret HS256 `"secret"` / di repo | Token bisa dipalsukan | 32+ byte acak dari secret manager |
| Tidak cek `exp` / `aud` | Token abadi, token service A dipakai di service B | Wajibkan dan cek |
| Data sensitif di payload JWT | Bocor ke siapa pun yang melihat token | Payload hanya ID dan klaim minimal |
| Cookie tanpa `HttpOnly`/`Secure` | Session dicuri lewat XSS atau jaringan | Set semua flag |
| Session ID tidak diganti setelah login | Session fixation | Regenerasi |
| Logout hanya menghapus cookie di browser | Session/token tetap valid jika sudah disalin | Hapus di server |
| Ganti password tidak mencabut session lain | Penyerang tetap login | Cabut semua session/refresh token user |
| Refresh token tidak dirotasi, berumur 1 tahun | Pencurian sekali = akses setahun | Rotasi + deteksi reuse + absolute lifetime |

---

## 10. Checklist

1. Web app biasa: **session opaque di cookie** sudah cukup dan paling mudah benar.
2. Session ID ≥ 128 bit dari `crypto/rand`, idealnya disimpan sebagai hash.
3. Cookie: `HttpOnly`, `Secure`, `SameSite=Lax` (atau `Strict`), `Path=/`, prefix `__Host-`.
4. Idle dan absolute timeout. Regenerasi ID saat login. Logout menghapus di server.
5. JWT: allowlist algoritma, key dari konfigurasi (bukan header), `hmac.Equal`, wajib `exp`, cek `iss`/`aud`, leeway kecil.
6. Access token pendek (≤ 15 menit) + refresh token opaque dengan rotasi dan deteksi reuse.
7. Payload JWT bukan tempat rahasia.
8. Signed cookie: tandatangani nama + nilai, tambahkan kadaluarsa jika dipakai untuk otorisasi.
9. Jangan simpan token di `localStorage` jika bisa memakai cookie HttpOnly.
10. Di production, pakai library JWT yang terawat. Implementasi manual di topik ini untuk memahami cara kerjanya.

---

## Ringkasan

- Session: ID acak di cookie, data di server, mudah dicabut. JWT: data di token bertanda tangan, tanpa lookup, sulit dicabut.
- Cookie session wajib `HttpOnly`, `Secure`, `SameSite`.
- JWT = `base64url(header).base64url(payload).base64url(HMAC(signingInput))`. Payload bisa dibaca siapa pun.
- Verifikasi: alg ditentukan server, signature dengan `hmac.Equal`, lalu `exp` (wajib), `nbf`, `iss`, `aud`, dengan leeway kecil.
- `alg:none` dan algorithm confusion terjadi karena memercayai header.
- Revocation: access token pendek, refresh token di server dengan rotasi dan deteksi reuse.
- Session store yang benar punya idle dan absolute timeout, regenerasi ID, dan logout semua perangkat.
- Signed cookie: HMAC atas nama + nilai. Signed bukan berarti terenkripsi.

Lanjut ke tab **Latihan** untuk mempraktikkan semua ini.
