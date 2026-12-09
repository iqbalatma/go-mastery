package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// App adalah backend yang di-bind ke frontend (window.go.main.App).
type App struct {
	root string // folder proyek, berisi curriculum/ dan progress.json
	md   goldmark.Markdown
	mu   sync.Mutex // menjaga progress.json
}

func NewApp() *App {
	return &App{
		root: findRoot(),
		md: goldmark.New(
			goldmark.WithExtensions(extension.GFM, highlighting.NewHighlighting(
				highlighting.WithStyle("github-dark"),
				highlighting.WithFormatOptions(chromahtml.TabWidth(4)),
			)),
			goldmark.WithParserOptions(parser.WithAutoHeadingID()),
			goldmark.WithRendererOptions(html.WithUnsafe()), // konten milik kita sendiri; perlu <details>
		),
	}
}

// findRoot mencari folder yang berisi curriculum/index.json: dari env, cwd, lalu naik dari lokasi binary
// (build/bin/go-mastery.app/Contents/MacOS/... ada di dalam repo).
func findRoot() string {
	if r := os.Getenv("GOMASTERY_ROOT"); r != "" {
		return r
	}
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, dir := range starts {
		for d := dir; ; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, "curriculum", "index.json")); err == nil {
				return d
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	wd, _ := os.Getwd()
	return wd
}

// topicDir memvalidasi id topik ("01-internals/01-slice") dan mengembalikan path absolutnya.
func (a *App) topicDir(topic string) (string, error) {
	clean := filepath.Clean(topic)
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") || strings.Count(clean, string(filepath.Separator)) != 1 {
		return "", errors.New("topik tidak valid: " + topic)
	}
	return filepath.Join(a.root, "curriculum", clean), nil
}

type Topic struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Ready bool   `json:"ready"` // true jika materi.md sudah ada
}

type Module struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Desc   string  `json:"desc"`
	Topics []Topic `json:"topics"`
}

// Curriculum mengembalikan daftar modul dari curriculum/index.json, dengan status ready per topik.
func (a *App) Curriculum() ([]Module, error) {
	b, err := os.ReadFile(filepath.Join(a.root, "curriculum", "index.json"))
	if err != nil {
		return nil, err
	}
	var idx struct{ Modules []Module }
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, err
	}
	for _, m := range idx.Modules {
		for i := range m.Topics {
			_, err := os.Stat(filepath.Join(a.root, "curriculum", m.ID, m.Topics[i].ID, "materi.md"))
			m.Topics[i].Ready = err == nil
		}
	}
	return idx.Modules, nil
}

// Doc me-render materi.md / latihan.md / interview.md sebuah topik menjadi HTML.
func (a *App) Doc(topic, kind string) (string, error) {
	switch kind {
	case "materi", "latihan", "interview":
	default:
		return "", errors.New("jenis dokumen tidak dikenal: " + kind)
	}
	dir, err := a.topicDir(topic)
	if err != nil {
		return "", err
	}
	src, err := os.ReadFile(filepath.Join(dir, kind+".md"))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	err = a.md.Convert(src, &buf)
	return buf.String(), err
}

type TestResult struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Output string `json:"output"`
}

type TestRun struct {
	OK    bool         `json:"ok"`
	Tests []TestResult `json:"tests"`
	Raw   string       `json:"raw"` // output di luar test: error compile, panic, dll.
}

// RunTests menjalankan `go test -json -race` untuk satu topik dan mencatat hasilnya ke progress.
func (a *App) RunTests(topic string) (TestRun, error) {
	dir, err := a.topicDir(topic)
	if err != nil {
		return TestRun{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-json", "-race", "-count=1", "./"+filepath.ToSlash(mustRel(a.root, dir))+"/")
	cmd.Dir = a.root
	out, runErr := cmd.CombinedOutput()

	run := parseTestJSON(out)
	run.OK = runErr == nil
	if ctx.Err() != nil {
		run.Raw += "\n⏱ Test dihentikan setelah 2 menit (ada yang hang? cek deadlock / goroutine yang menunggu selamanya)."
	}

	results := map[string]bool{}
	for _, t := range run.Tests {
		results[t.Name] = t.Passed
	}
	return run, a.update(topic, func(p map[string]any) { p["tests"] = results })
}

func mustRel(base, p string) string {
	r, err := filepath.Rel(base, p)
	if err != nil {
		return p
	}
	return r
}

// parseTestJSON mengubah stream `go test -json` menjadi hasil per test top-level.
// Output subtest digabung ke test induknya.
func parseTestJSON(out []byte) TestRun {
	var run TestRun
	idx := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var ev struct{ Action, Test, Output string }
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			run.Raw += sc.Text() + "\n"
			continue
		}
		if ev.Test == "" {
			if ev.Action == "output" || ev.Action == "build-output" {
				run.Raw += ev.Output
			}
			continue
		}
		top, _, sub := strings.Cut(ev.Test, "/")
		i, ok := idx[top]
		if !ok {
			i = len(run.Tests)
			idx[top] = i
			run.Tests = append(run.Tests, TestResult{Name: top})
		}
		switch {
		case ev.Action == "output":
			run.Tests[i].Output += ev.Output
		case !sub && ev.Action == "pass":
			run.Tests[i].Passed = true
		}
	}
	// Output paket ("PASS", "ok ...", "FAIL") tidak berguna kalau semua test terbaca.
	if len(run.Tests) > 0 {
		var keep []string
		for _, l := range strings.Split(run.Raw, "\n") {
			if l != "" && l != "PASS" && l != "FAIL" && !strings.HasPrefix(l, "ok ") && !strings.HasPrefix(l, "FAIL\t") && !strings.HasPrefix(l, "coverage:") {
				keep = append(keep, l)
			}
		}
		run.Raw = strings.Join(keep, "\n")
	}
	return run
}

// Progress mengembalikan seluruh progres: {"01-internals/01-slice": {"materi": true, "tests": {...}}}.
func (a *App) Progress() (map[string]map[string]any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.load()
}

// MarkDone menandai bagian "materi" atau "interview" sebuah topik.
func (a *App) MarkDone(topic, part string, done bool) error {
	if part != "materi" && part != "interview" {
		return errors.New("bagian tidak dikenal: " + part)
	}
	return a.update(topic, func(p map[string]any) { p[part] = done })
}

func (a *App) update(topic string, fn func(map[string]any)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	all, err := a.load()
	if err != nil {
		return err
	}
	if all[topic] == nil {
		all[topic] = map[string]any{}
	}
	fn(all[topic])
	b, _ := json.MarshalIndent(all, "", "  ")
	return os.WriteFile(filepath.Join(a.root, "progress.json"), b, 0o644)
}

func (a *App) load() (map[string]map[string]any, error) {
	all := map[string]map[string]any{}
	b, err := os.ReadFile(filepath.Join(a.root, "progress.json"))
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	return all, json.Unmarshal(b, &all)
}

// ReadSoal mengembalikan isi soal.go sebuah topik untuk editor di aplikasi.
func (a *App) ReadSoal(topic string) (string, error) {
	dir, err := a.topicDir(topic)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(dir, "soal.go"))
	return string(b), err
}

// SaveSoal menulis soal.go setelah di-gofmt dan mengembalikan hasil format.
// Kalau kodenya belum valid, disimpan apa adanya; error compile akan muncul saat test.
func (a *App) SaveSoal(topic, src string) (string, error) {
	dir, err := a.topicDir(topic)
	if err != nil {
		return "", err
	}
	if b, err := format.Source([]byte(src)); err == nil {
		src = string(b)
	}
	return src, os.WriteFile(filepath.Join(dir, "soal.go"), []byte(src), 0o644)
}

// OpenEditor membuka soal.go di editor pertama yang tersedia (GoLand, VS Code, Zed), kalau tidak ada pakai `open`.
func (a *App) OpenEditor(topic string) error {
	dir, err := a.topicDir(topic)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "soal.go")
	for _, ed := range []string{"goland", "code", "zed"} {
		if p, err := exec.LookPath(ed); err == nil {
			return exec.Command(p, a.root, file).Start()
		}
	}
	return exec.Command("open", file).Start()
}
