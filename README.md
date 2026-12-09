# Go Mastery

Kurikulum Go tingkat menengah ke advanced untuk web backend, dalam bentuk aplikasi desktop (Wails).
Setiap topik terdiri dari tiga bagian:

1. **📖 Materi**: penjelasan mendalam, cara kerja di dalam, jebakan production, best practice.
2. **🧪 Latihan**: soal bertahap di `soal.go`, diuji dengan `soal_test.go` (`-race`, cek alokasi, dll).
3. **🎯 Interview**: pertanyaan konseptual, tebak output, live coding, dan tips.

## Menjalankan

```bash
wails dev                                   # mode development
wails build && open "build/bin/Go Mastery.app"
```

Aplikasi mencari folder `curriculum/` dari lokasi binary, jadi `.app` harus tetap berada di dalam repo ini
(atau set `GOMASTERY_ROOT=/path/ke/repo`).

## Mengerjakan soal

- Buka `soal.go` di topik terkait (tombol **Buka di Editor**), isi fungsi bertanda `TODO`.
- Klik **▶ Jalankan Test** (`⌘ Enter`), atau dari terminal:
  `go test -race ./curriculum/01-internals/01-slice/`
- Progres tersimpan di `progress.json`.

## Struktur

```
curriculum/
  index.json                  ← daftar modul & topik (ready: true = sudah ada isinya)
  01-internals/
    01-slice/
      materi.md  latihan.md  interview.md
      soal.go    soal_test.go
app.go                        ← backend: render markdown, jalankan go test, simpan progres
frontend/dist/                ← UI (HTML/CSS/JS biasa, tanpa npm)
```

Menambah topik: buat folder dengan 5 file di atas, daftarkan di `index.json`.
