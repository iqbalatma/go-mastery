# Interview: Idempotency Key & Exactly-Once Semantik

Idempotency adalah topik wajib untuk posisi backend di fintech, e-commerce, dan apa pun yang memindahkan uang atau barang. Pertanyaan klasiknya: "Client mengirim pembayaran, lalu timeout. Bagaimana memastikan pelanggan tidak ditagih dua kali?" Junior diharapkan menyebut idempotency key. Senior diharapkan membahas race request bersamaan, fingerprint, kebijakan menyimpan response, TTL, dual write, outbox, dan consumer yang idempotent. Jawab dulu di kepala, baru buka jawabannya.

---

## Pertanyaan Konseptual

### Jelaskan at-most-once, at-least-once, dan exactly-once.

<details><summary>Lihat jawaban</summary>

- **At-most-once**: kirim sekali tanpa retry. Tidak pernah ganda, tapi bisa hilang.
- **At-least-once**: retry sampai ada konfirmasi. Tidak hilang, tapi bisa ganda.
- **Exactly-once**: efek terjadi tepat sekali.

Poin senior: exactly-once **delivery** di jaringan yang tidak andal praktis tidak mungkin, karena pengirim tidak pernah tahu pasti apakah pesan terakhirnya sampai. Yang dicapai sistem nyata (termasuk Kafka "exactly-once semantics") adalah at-least-once + deduplikasi/transaksi di penerima, sehingga **efeknya** tepat sekali.

</details>

### Bagaimana idempotency key bekerja end-to-end?

<details><summary>Lihat jawaban</summary>

1. Client membuat key unik (UUID) **sekali** per operasi logis, sebelum percobaan pertama, dan memakainya di semua retry.
2. Server, saat request datang, mencoba mencatat key dengan status in-progress secara atomik (unique constraint). Pemenang memproses request; yang lain mendapat 409 jika masih diproses.
3. Setelah selesai, server menyimpan response (status, header, body) bersama key.
4. Request berikutnya dengan key sama mendapat response tersimpan, ditandai sebagai replay.
5. Key kedaluwarsa setelah TTL (misalnya 24 jam).

</details>

### Kenapa server perlu menyimpan fingerprint isi request?

<details><summary>Lihat jawaban</summary>

Untuk mendeteksi client yang (karena bug) memakai key yang sama untuk operasi berbeda. Tanpa fingerprint, pembayaran 999 dengan key milik pembayaran 100 akan mendapat replay "sukses 100", dan client mengira pembayaran 999 berhasil. Dengan fingerprint (hash method + path + body), server membalas 422. Catatan: JSON yang sama maknanya tapi berbeda urutan field menghasilkan hash berbeda, jadi client harus mengirim ulang byte yang identik, atau server menghitung fingerprint dari bentuk kanonik.

</details>

### Dua request dengan key sama tiba di dua instance berbeda dalam milidetik yang sama. Bagaimana memastikan hanya satu yang diproses?

<details><summary>Lihat jawaban</summary>

Biarkan database memilih pemenang lewat **unique constraint**: `INSERT INTO idempotency_keys(key, ...) ON CONFLICT (key) DO NOTHING`, lalu cek `RowsAffected`. Hanya satu insert yang berhasil. Yang kalah membaca baris yang ada dan membalas 409 (in-progress) atau replay. "SELECT dulu lalu INSERT" salah karena ada celah check-then-act. Mutex di memori tidak membantu karena instance berbeda. Alternatif: `SET key NX` di Redis.

</details>

### Response apa yang disimpan, dan bagaimana dengan 5xx?

<details><summary>Lihat jawaban</summary>

2xx dan 4xx dari logika bisnis disimpan, karena hasilnya pasti. Untuk 5xx ada dua kebijakan: Stripe menyimpan hasil apa pun begitu endpoint mulai dieksekusi (server tidak tahu efek samping mana yang sudah terjadi, jadi tidak pernah menjalankan ulang); banyak implementasi lain menghapus key agar client bisa retry dengan key yang sama. Kebijakan kedua hanya aman jika langkah-langkah di dalam handler juga idempotent (misalnya key diteruskan ke payment gateway, atau progres disimpan per langkah). Panic diperlakukan seperti 5xx.

</details>

### Proses crash saat key berstatus in-progress. Apa yang terjadi?

<details><summary>Lihat jawaban</summary>

Tanpa penanganan khusus, key terkunci sampai TTL habis dan setiap retry mendapat 409. Solusinya, lock in-progress punya batas waktu sendiri (`locked_at`), misalnya 2× timeout request. Setelah itu request berikutnya boleh mengambil alih. Jika handler sudah melakukan sebagian efek sebelum crash, pengambilalihan harus melanjutkan dari recovery point terakhir, bukan mengulang dari awal.

</details>

### Apa itu dual write, dan bagaimana outbox pattern menyelesaikannya?

<details><summary>Lihat jawaban</summary>

Dual write adalah menulis ke dua sistem (database dan message broker) tanpa transaksi bersama. Crash di antara keduanya membuat data tidak konsisten: order tersimpan tapi event hilang, atau event terkirim tapi order tidak ada. Outbox menulis event ke tabel di database yang sama, **dalam transaksi yang sama** dengan data bisnis. Proses relay terpisah membaca outbox dan mempublikasikannya, lalu menandai terkirim. Hasilnya at-least-once: event tidak pernah hilang, tapi bisa terkirim lebih dari sekali jika relay crash setelah publish dan sebelum menandai.

</details>

### Bagaimana membuat consumer idempotent?

<details><summary>Lihat jawaban</summary>

Catat ID event yang sudah diproses dalam tabel dengan primary key `(consumer, event_id)`, **dalam transaksi yang sama** dengan efeknya. Insert dengan `ON CONFLICT DO NOTHING`; jika tidak ada baris yang masuk, lewati. Jika efeknya gagal, rollback sehingga event belum tercatat dan redelivery memprosesnya. Mencatat di luar transaksi selalu punya celah: catat dulu bisa kehilangan efek, efek dulu bisa menggandakannya. Jika efeknya di sistem eksternal, teruskan event ID sebagai idempotency key ke sistem tersebut, atau rancang efeknya agar aman diulang (set nilai, upsert).

</details>

### Kenapa idempotency key harus di-scope per user?

<details><summary>Lihat jawaban</summary>

Jika key global, user B yang mengirim key milik user A (karena bocor, ditebak, atau tabrakan generator yang buruk) akan menerima replay response milik user A, termasuk data pribadinya. Simpan dengan kunci gabungan `tenant/user + key`. Ini juga mencegah dua tenant saling mengunci (409) secara tidak sengaja.

</details>

---

## Tebak Output

### Soal 1

```go
saldo := 1000
hasil := map[string]int{}
bayarIdem := func(key string, amount int) int {
    if r, ok := hasil[key]; ok {
        return r
    }
    saldo -= amount
    hasil[key] = saldo
    return saldo
}
fmt.Println(bayarIdem("pay-7f3a", 100), bayarIdem("pay-7f3a", 100))
fmt.Println("saldo:", saldo)
```

<details><summary>Lihat jawaban</summary>

```
900 900
saldo: 900
```

Panggilan pertama memproses pembayaran, panggilan kedua memutar ulang hasilnya, jadi saldo hanya berkurang sekali. Tanpa key, saldo akan menjadi 800. (Saldo sengaja dicetak di baris terpisah: spesifikasi Go tidak menjamin urutan evaluasi variabel biasa relatif terhadap pemanggilan fungsi di dalam satu daftar argumen.)

</details>

### Soal 2

```go
a := fp("POST", "/payments", []byte(`{"amount":100,"currency":"IDR"}`))
b := fp("POST", "/payments", []byte(`{"currency":"IDR","amount":100}`))
fmt.Println(a == b)
```

dengan `fp` = SHA-256 dari `method + " " + path + "\n" + body`.

<details><summary>Lihat jawaban</summary>

`false`

Hash bekerja pada byte, bukan makna JSON. Jika client membangun ulang body dari map di setiap retry (urutan field bisa berubah), server akan membalas 422 untuk retry yang sebenarnya sah. Solusi: client mengirim ulang byte yang sama, atau server mengkanonikalisasi body sebelum di-hash.

</details>

### Soal 3

```go
// tabel: CREATE TABLE idempotency_keys (key TEXT PRIMARY KEY, fingerprint TEXT NOT NULL)
for range 2 {
    res, err := db.ExecContext(ctx, `INSERT INTO idempotency_keys(key, fingerprint)
        VALUES ('k1', 'abc') ON CONFLICT(key) DO NOTHING`)
    n, _ := res.RowsAffected()
    fmt.Println("rows:", n, "err:", err)
}
_, err := db.ExecContext(ctx, `INSERT INTO idempotency_keys(key, fingerprint) VALUES ('k1', 'abc')`)
fmt.Println(err)
```

<details><summary>Lihat jawaban</summary>

```
rows: 1 err: <nil>
rows: 0 err: <nil>
constraint failed: UNIQUE constraint failed: idempotency_keys.key (1555)
```

(Driver `modernc.org/sqlite`.) `ON CONFLICT DO NOTHING` mengubah tabrakan menjadi "0 baris" tanpa error, sehingga mudah membedakan pemenang (1) dan yang kalah (0). Insert biasa menghasilkan error constraint yang harus kamu kenali dan bedakan dari error lain.

</details>

### Soal 4

```go
h := http.Header{}
h.Set("idempotency-key", "x")
fmt.Println(h, h.Get("IDEMPOTENCY-KEY"))
```

<details><summary>Lihat jawaban</summary>

`map[Idempotency-Key:[x]] x`

`Set` dan `Get` menormalkan nama header ke bentuk kanonik (`Idempotency-Key`), sehingga pembacaan tidak peka huruf besar-kecil. Tapi akses langsung ke map (`h["idempotency-key"]`) tidak dinormalkan dan akan kosong. Selalu pakai `Get`/`Set`.

</details>

---

## Live Coding

### Tulis `Begin` untuk store idempotency berbasis SQL yang aman untuk request bersamaan.

<details><summary>Lihat jawaban</summary>

```go
func (s *Store) Begin(ctx context.Context, key, fp string, now time.Time) (BeginStatus, *Response, error) {
    // buang key kedaluwarsa agar bisa dipakai lagi
    if _, err := s.db.ExecContext(ctx,
        `DELETE FROM idempotency_keys WHERE key = ? AND created_at <= ?`,
        key, now.Add(-s.ttl).UnixNano()); err != nil {
        return 0, nil, err
    }
    // constraint memilih satu pemenang
    res, err := s.db.ExecContext(ctx, `
        INSERT INTO idempotency_keys(key, fingerprint, created_at) VALUES (?, ?, ?)
        ON CONFLICT(key) DO NOTHING`, key, fp, now.UnixNano())
    if err != nil {
        return 0, nil, err
    }
    if n, _ := res.RowsAffected(); n == 1 {
        return BeginNew, nil, nil
    }
    var gotFP string
    var done bool
    var status sql.NullInt64
    var header sql.NullString
    var body []byte
    if err := s.db.QueryRowContext(ctx, `
        SELECT fingerprint, done, status, header, body FROM idempotency_keys WHERE key = ?`, key).
        Scan(&gotFP, &done, &status, &header, &body); err != nil {
        return 0, nil, err
    }
    switch {
    case gotFP != fp:
        return BeginMismatch, nil, nil
    case !done:
        return BeginInProgress, nil, nil
    }
    r := &Response{Status: int(status.Int64), Body: body}
    if err := json.Unmarshal([]byte(header.String), &r.Header); err != nil {
        return 0, nil, err
    }
    return BeginReplay, r, nil
}
```

Yang dicari interviewer: insert-first dengan constraint (bukan select-first), tiga cabang hasil, TTL, dan diskusi lanjutan: apa yang terjadi jika baris dihapus di antara INSERT gagal dan SELECT (kembalikan error/409 dan biarkan client retry), lock in-progress yang basi, dan scope per user.

</details>

### Rancang alur "checkout → kurangi stok → kirim email" yang tahan crash dan retry.

<details><summary>Lihat jawaban</summary>

1. **API checkout** menerima `Idempotency-Key`. Dalam satu transaksi: insert order (status `pending`), insert event `order.created` ke **outbox**, simpan key + response. Commit.
2. **Relay** mengirim event outbox ke broker secara at-least-once, urut per order.
3. **Service stok** mengonsumsi `order.created` dengan `ProcessOnce`: dalam satu transaksi catat `(stok, event_id)` dan kurangi stok dengan kunci alami (`INSERT INTO reservations(order_id, ...) ON CONFLICT DO NOTHING`). Tulis event `stock.reserved` ke outbox miliknya sendiri.
4. **Service email** mengonsumsi event dan mencatat `(email, event_id)` sebelum memanggil provider email, meneruskan event ID sebagai idempotency key provider jika didukung. Jika tidak didukung, terima kemungkinan kecil email ganda (efek yang relatif aman).
5. **Observabilitas**: umur event tertua di outbox (relay macet?), jumlah duplikat yang diabaikan consumer, jumlah 409/422 di API.

Kuncinya: setiap batas antar sistem dijembatani oleh at-least-once + dedup, bukan oleh harapan bahwa jaringan tidak pernah gagal.

</details>

---

## Tips Interview

**Yang sebenarnya dicari interviewer:**

- **Mengakui ketidakpastian timeout.** Jawaban yang baik dimulai dengan "setelah timeout, client tidak tahu apakah server sudah memproses", lalu baru solusi.
- **Atomisitas.** Di mana pun ada "cek lalu tulis", interviewer akan menanyakan race. Jawab dengan unique constraint atau transaksi.
- **Pemahaman batas transaksi.** Outbox dan consumer idempotent pada dasarnya adalah tentang memindahkan dua efek ke dalam satu transaksi lokal.
- **Pragmatisme.** Tahu bahwa exactly-once delivery adalah mitos, dan bahwa efek eksternal (email, SMS) kadang hanya bisa "hampir sekali".

**Red flag yang harus dihindari:**

- "Cek dulu apakah order sudah ada, kalau belum insert" tanpa menyebut race.
- Menyimpan key hanya setelah selesai (tanpa status in-progress).
- Tidak menyebut fingerprint atau scope per user.
- Publish ke broker langsung setelah commit dan menganggapnya aman.
- Mengklaim Kafka/RabbitMQ "menjamin exactly-once" tanpa syarat.

**Cara menjelaskan dengan meyakinkan:**

1. "Masalahnya: timeout itu ambigu. Jadi retry harus aman, dan itu tugas server."
2. "Client membuat key sekali; server memilih satu pemenang lewat unique constraint, menyimpan response, dan memutarnya ulang."
3. "Kasus tepi: request bersamaan → 409, isi beda → 422, 5xx → kebijakan eksplisit, TTL 24 jam, scope per user."
4. "Untuk event: outbox di transaksi yang sama, relay at-least-once, consumer dedup di transaksi yang sama dengan efeknya."

**Pertanyaan balik yang bagus:** "Untuk endpoint yang memanggil payment gateway, apakah kalian meneruskan idempotency key ke gateway, dan bagaimana rekonsiliasi dilakukan jika status pembayaran tidak pasti?" Ini menunjukkan kamu tahu idempotency harus dijaga di setiap lompatan, bukan hanya di pintu depan API.
