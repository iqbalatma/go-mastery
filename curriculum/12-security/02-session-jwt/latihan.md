# Latihan: Session vs JWT: Trade-off & Implementasi

Cara mengerjakan: buka `soal.go` (tombol **Buka di Editor**), isi setiap fungsi yang bertanda `TODO`, lalu klik **▶ Jalankan Test** (atau tekan `⌘ Enter`). Dari terminal, jalankan `go test -race ./curriculum/12-security/02-session-jwt/`.

**Aturan main:** cukup stdlib (`crypto/hmac`, `crypto/sha256`, `crypto/rand`, `encoding/base64`, `encoding/json`, `net/http`). Jangan pakai library JWT, karena tujuannya memahami formatnya. Konstruktor `NewSessionStore` dan `NewRefreshStore` sudah jadi. Test memakai jam palsu, jadi pakai `s.now()` dan `v.Sekarang`, bukan `time.Now()`. Jangan ubah `soal_test.go`.

**Mulai dari sini:** dua soal **Pemanasan** melatih bagian 🌱 Dasar (cookie dan struktur JWT). Soal 1–5 memakai konsep di bagian 🔬 Pendalaman.

---

## Pemanasan 1 — BuatCookieSesi ⭐

**Test:** `TestPemanasan01CookieSesi`

Kembalikan `*http.Cookie` bernama `sid` dengan `Path "/"`, `MaxAge` dalam detik (dibulatkan ke bawah), `HttpOnly`, `Secure`, dan `SameSite` Lax. Jangan isi `Domain`.

```go
c := BuatCookieSesi("abc123", 90*time.Minute+30*time.Second)
c.String() // sid=abc123; Path=/; Max-Age=5430; HttpOnly; Secure; SameSite=Lax
```

<details><summary>Petunjuk</summary>

`int(umur / time.Second)` memberi jumlah detik bulat. Konstanta SameSite ada di `net/http`: `http.SameSiteLaxMode`.

</details>

---

## Pemanasan 2 — BacaPayload ⭐

**Test:** `TestPemanasan02BacaPayload`

Decode bagian tengah JWT menjadi `map[string]any`, **tanpa** memverifikasi signature.

```go
m, _ := BacaPayload("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ1c2VyLTQyIiwiZXhwIjoxNzY3MjI1NjAwfQ.xxx")
m["sub"] // "user-42"
m["exp"] // float64(1.7672256e+09): angka JSON di map[string]any menjadi float64
```

Error jika jumlah bagian bukan 3, payload bukan base64url tanpa padding (base64 standar dengan `+` atau `=` ditolak), atau bukan JSON object.

Pertanyaan untuk direnungkan: kalau fungsi ini bisa membaca isi token tanpa key, apa artinya bagi data yang kamu taruh di payload?

<details><summary>Petunjuk</summary>

`strings.Split(token, ".")`, lalu `base64.RawURLEncoding.DecodeString(parts[1])`, lalu `json.Unmarshal`.

</details>

---

## Soal 1 — SessionStore ⭐⭐

**Test:** `TestSoal01SessionStore`

Implementasikan `Buat`, `Ambil`, `Regenerasi`, dan `HapusSemuaMilik`.

- `Buat`: ID ≥ 128 bit dari `crypto/rand` (`rand.Text()` cukup). `Dibuat` dan `TerakhirDi` = `now()`.
- `Ambil`: kadaluarsa jika `now - TerakhirDi >= idle` **atau** `now - Dibuat >= absolut`. Session kadaluarsa dihapus. Jika berhasil, `TerakhirDi = now()`.
- `Regenerasi`: ID baru, ID lama tidak berlaku, `Dibuat` **dipertahankan**.
- `HapusSemuaMilik`: hapus semua session user, kembalikan jumlahnya.

```go
s := NewSessionStore(30*time.Minute, 8*time.Hour, jam.Now)
id := s.Buat("ani")
s.Ambil(id)                 // "ani", true
// dipakai tiap 20 menit → tetap hidup, sampai tepat 8 jam → mati
// tidak dipakai 30 menit → mati
baru, _ := s.Regenerasi(id) // id tidak berlaku lagi
```

<details><summary>Petunjuk</summary>

Buat helper `hidup(id) *sesi` yang dipanggil di bawah lock: cek kedua timeout, hapus jika kadaluarsa. `Ambil` dan `Regenerasi` sama-sama memakainya. Untuk `Regenerasi`, pindahkan pointer `*sesi` yang sama ke key baru.

</details>

---

## Soal 2 — SignHS256 ⭐⭐

**Test:** `TestSoal02SignHS256`

Buat JWT HS256 dari `Claims`:

```
header    = base64url(`{"alg":"HS256","typ":"JWT"}`)     // string persis ini
payload   = base64url(json.Marshal(claims))
signature = base64url(HMAC-SHA256(key, header + "." + payload))
```

Test membandingkan dengan token yang dibuat independen, jadi header harus **persis** string di atas dan payload harus `json.Marshal(claims)`.

<details><summary>Petunjuk</summary>

`hmac.New(sha256.New, key)`, `Write([]byte(signingInput))`, `Sum(nil)`. Encoding: `base64.RawURLEncoding`. Test memeriksa bahwa token tidak memuat `=`, `+`, atau `/`.

</details>

---

## Soal 3 — VerifyHS256 ⭐⭐⭐

**Test:** `TestSoal03VerifyHS256`

Verifikasi token dengan urutan yang ada di doc comment `VerifyHS256`. Ringkasnya:

| Kasus | Error |
|---|---|
| bukan 3 bagian, header bukan base64url/JSON | `ErrTokenRusak` |
| `alg` bukan persis `"HS256"` (`none`, `None`, `HS512`, `RS256`, `hs256`) | `ErrAlgTidakDidukung` |
| signature salah/kosong, payload diubah, key lain | `ErrSignature` |
| payload bukan JSON, atau `exp == 0` | `ErrTokenRusak` |
| `Sekarang >= exp + Leeway` | `ErrKadaluarsa` |
| `nbf != 0` dan `Sekarang < nbf - Leeway` | `ErrBelumBerlaku` |
| `Issuer`/`Audience` di Validasi diisi dan tidak cocok | `ErrIssuer` / `ErrAudience` |

Perhatikan test "alg HS512 (ditandatangani benar)": token itu sah secara kriptografis dengan key yang sama, tapi tetap harus ditolak karena server hanya menerima HS256.

<details><summary>Petunjuk</summary>

- Decode header ke ``struct{ Alg string `json:"alg"` }``.
- Hitung HMAC atas `parts[0] + "." + parts[1]` apa adanya, decode `parts[2]`, lalu `hmac.Equal`.
- Waktu: `exp := time.Unix(c.Exp, 0)`, kadaluarsa jika `!v.Sekarang.Before(exp.Add(v.Leeway))`.
- Boleh membungkus error dengan `fmt.Errorf("%w: ...", ErrAlgTidakDidukung)`, karena test memakai `errors.Is`.

</details>

---

## Soal 4 — Signed cookie ⭐⭐

**Test:** `TestSoal04SignedCookie`

```
TandatanganiCookie(name, value, key) = base64url(value) + "." + base64url(HMAC-SHA256(key, name + "=" + value))
```

`VerifikasiCookie(name, signed, key)` mengembalikan value asli, atau `ErrCookieTidakValid` jika:

- tidak ada titik, base64 rusak, atau signature salah/terpotong,
- nilai diganti,
- nilai sah dari cookie `prefs` dipindah ke cookie `role` (karena nama ikut ditandatangani),
- key berbeda.

Value boleh berisi karakter apa pun (`"a.b=c;d"`, emoji, string kosong). Hasil tanda tangan tidak boleh memuat spasi, `;`, `,`, `"`, atau `=`.

<details><summary>Petunjuk</summary>

`strings.Cut(signed, ".")` memisah di titik **pertama**. Aman, karena base64url tidak pernah menghasilkan titik. Bandingkan signature dengan `hmac.Equal`.

</details>

---

## Soal 5 — Refresh token rotation ⭐⭐⭐

**Test:** `TestSoal05RefreshRotation`

- `Terbitkan(userID)`: keluarga baru (ID keluarga acak), token pertama. Simpan `token[hex(sha256(tok))] = &refreshEntry{...}`.
- `Rotasi(tok)`:
  - tidak dikenal atau keluarganya dicabut → `ErrRefreshTidakValid`,
  - sudah `Dipakai` → cabut keluarga (`dicabut[keluarga] = true`), `ErrReuseTerdeteksi`,
  - selain itu tandai `Dipakai`, terbitkan token baru di keluarga yang sama, kembalikan `(baru, userID, nil)`.

```go
r1 := s.Terbitkan("ani")
r2, _, _ := s.Rotasi(r1)
r3, _, _ := s.Rotasi(r2)
s.Rotasi(r1)  // ErrReuseTerdeteksi (pencuri memakai token lama)
s.Rotasi(r3)  // ErrRefreshTidakValid (seluruh keluarga dicabut)
```

Keluarga milik user lain tidak boleh ikut dicabut. Rotasi paralel token yang sama dari 10 goroutine: **tepat satu** sukses.

<details><summary>Petunjuk</summary>

Seluruh `Rotasi` di bawah satu lock. Buat helper internal `terbitkan(userID, keluarga)` yang dipakai oleh `Terbitkan` (keluarga baru) dan `Rotasi` (keluarga lama).

</details>

---

Setelah semua hijau, coba tantang diri sendiri:

1. Tambahkan dukungan `aud` berupa array (`"aud":["api","billing"]`) di `VerifyHS256` dengan tipe kustom yang mengimplementasikan `json.Unmarshaler`.
2. Tambahkan grace period 10 detik di `Rotasi`: pemakaian ulang token yang baru dirotasi kurang dari 10 detik lalu mengembalikan token penggantinya, bukan mencabut keluarga.
3. Tulis middleware `RequireSession(store, next)` yang membaca cookie `sid`, memanggil `Ambil`, menaruh userID di `context`, dan membalas 401 jika gagal. Uji dengan `httptest`.
