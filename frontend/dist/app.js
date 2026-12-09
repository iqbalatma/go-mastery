const api = () => window.go.main.App;
const $ = (s) => document.querySelector(s);
const TABS = ["materi", "latihan", "interview"];

let index, progress = {};
let cur = { topic: null, tab: "materi" };
const lastRun = {}; // topic -> TestRun, hanya untuk sesi ini

// ---------- Editor ----------
const cm = CodeMirror($("#editor"), {
  mode: "go",
  theme: "material-darker",
  lineNumbers: true,
  indentUnit: 4,
  tabSize: 4,
  indentWithTabs: true,
  matchBrackets: true,
  autoCloseBrackets: true,
  extraKeys: {
    "Cmd-S": () => save(), "Ctrl-S": () => save(),
    "Cmd-Enter": () => runTests(), "Ctrl-Enter": () => runTests(),
  },
});
let editorTopic = null; // topik yang isinya sedang ada di editor

function setSaveState() {
  const el = $("#save-state");
  const dirty = !cm.isClean();
  el.textContent = dirty ? "● belum disimpan" : "tersimpan";
  el.className = dirty ? "dirty" : "";
}
cm.on("change", setSaveState);
cm.on("blur", () => save()); // autosave saat fokus pindah (klik tab, sidebar, aplikasi lain)

async function loadEditor(topic) {
  if (editorTopic === topic) return;
  await save(); // jangan sampai perubahan di topik sebelumnya hilang
  cm.setValue(await api().ReadSoal(topic));
  cm.clearHistory();
  cm.markClean();
  editorTopic = topic;
  setSaveState();
}

async function save() {
  if (!editorTopic || cm.isClean()) return;
  const formatted = await api().SaveSoal(editorTopic, cm.getValue());
  if (formatted !== cm.getValue()) {
    const cursor = cm.getCursor(), scroll = cm.getScrollInfo();
    cm.setValue(formatted); // hasil gofmt
    cm.setCursor(cursor);
    cm.scrollTo(scroll.left, scroll.top);
  }
  cm.markClean();
  setSaveState();
}

// ---------- Kurikulum & progres ----------
const topics = () =>
  index.flatMap((m) => m.topics.filter((t) => t.ready).map((t) => ({ key: `${m.id}/${t.id}`, mod: m, ...t })));

function partsDone(key) {
  const p = progress[key] || {};
  const tests = Object.values(p.tests || {});
  return {
    materi: !!p.materi,
    latihan: tests.length > 0 && tests.every(Boolean),
    interview: !!p.interview,
  };
}

function renderSidebar() {
  const nav = $("#nav");
  nav.innerHTML = "";
  index.forEach((m, i) => {
    const ready = m.topics.some((t) => t.ready);
    const d = document.createElement("details");
    d.className = "module" + (ready ? "" : " locked");
    d.open = ready && m.topics.some((t) => `${m.id}/${t.id}` === cur.topic);
    d.innerHTML = `<summary><span class="num">${String(i + 1).padStart(2, "0")}</span><span>${m.title}</span>${ready ? "" : '<span class="soon">segera</span>'}</summary><p class="desc">${m.desc}</p>`;
    m.topics.forEach((t) => {
      const key = `${m.id}/${t.id}`;
      const b = document.createElement("button");
      b.className = "topic" + (key === cur.topic ? " active" : "");
      b.disabled = !t.ready;
      const done = partsDone(key);
      b.innerHTML = `<span class="t"></span>${t.ready ? `<span class="dots" title="Materi · Latihan · Interview">${TABS.map((p) => `<i class="${done[p] ? "on" : ""}"></i>`).join("")}</span>` : ""}`;
      b.querySelector(".t").textContent = t.title;
      b.onclick = () => open(key, "materi");
      d.appendChild(b);
    });
    nav.appendChild(d);
  });

  const all = topics();
  const done = all.reduce((n, t) => n + Object.values(partsDone(t.key)).filter(Boolean).length, 0);
  const pct = all.length ? Math.round((done / (all.length * 3)) * 100) : 0;
  $("#overall-fill").style.width = pct + "%";
  $("#overall-text").textContent = `${pct}%`;
}

async function open(topic, tab) {
  cur = { topic, tab };
  localStorage.setItem("last", JSON.stringify(cur));
  const t = topics().find((x) => x.key === topic);
  $("#crumb").textContent = t.mod.title;
  $("#title").textContent = t.title;
  document.querySelectorAll(".tabs button").forEach((b) =>
    b.setAttribute("aria-selected", b.dataset.tab === tab));

  const lab = tab === "latihan";
  document.body.classList.toggle("lab", lab);
  $("#workbench").hidden = !lab;
  if (lab) {
    await loadEditor(topic);
    cm.refresh(); // CodeMirror perlu ukur ulang setelah elemen terlihat
    cm.focus();
  }
  renderResults();

  try {
    $("#doc").innerHTML = await api().Doc(topic, tab);
  } catch (e) {
    $("#doc").innerHTML = `<p class="empty">Konten belum tersedia (${e}).</p>`;
  }
  renderFooter();
  renderSidebar();
  $("#scroller").scrollTop = 0;
}

function renderFooter() {
  const { topic, tab } = cur;
  const list = topics();
  const i = list.findIndex((x) => x.key === topic);
  const ti = TABS.indexOf(tab);
  const next = ti < 2 ? { topic, tab: TABS[ti + 1] } : list[i + 1] && { topic: list[i + 1].key, tab: "materi" };
  const label = { materi: "Materi", latihan: "Latihan", interview: "Interview" };

  const mark = $("#mark");
  if (tab === "latihan") {
    mark.hidden = true;
  } else {
    mark.hidden = false;
    const done = partsDone(topic)[tab];
    mark.textContent = done ? "✓ Sudah selesai" : "Tandai selesai";
    mark.className = done ? "done" : "";
    mark.onclick = async () => {
      await api().MarkDone(topic, tab, !done);
      progress = await api().Progress();
      renderFooter();
      renderSidebar();
    };
  }
  const nb = $("#next");
  nb.hidden = !next;
  if (next) {
    nb.textContent = next.topic === topic ? `Lanjut ke ${label[next.tab]} →` : `Topik berikutnya →`;
    nb.onclick = () => open(next.topic, next.tab);
  }
  $("#doc-footer").hidden = false;
}

function renderResults() {
  const box = $("#results");
  const run = lastRun[cur.topic];
  if (cur.tab !== "latihan" || !run) { box.hidden = true; cm.refresh(); return; }
  box.hidden = false;
  box.innerHTML = "";

  const passed = run.tests.filter((t) => t.passed).length;
  const sum = document.createElement("div");
  const allOk = run.ok && run.tests.length > 0;
  sum.className = "summary " + (allOk ? "ok" : "bad");
  sum.innerHTML = `<span>${allOk ? "Semua test lulus 🎉" : run.tests.length ? "Belum semua lulus" : "Gagal compile / error"}</span><span>${passed}/${run.tests.length}</span>`;
  box.appendChild(sum);

  for (const t of run.tests) {
    const d = document.createElement("details");
    d.className = "test " + (t.passed ? "pass" : "fail");
    d.innerHTML = `<summary><span class="s">${t.passed ? "PASS" : "FAIL"}</span><span></span></summary><pre class="out"></pre>`;
    d.querySelector("summary span:last-child").textContent = t.name;
    d.querySelector("pre").textContent = t.output.trim();
    box.appendChild(d);
  }
  // Buka otomatis test gagal pertama supaya pesan errornya langsung terlihat.
  box.querySelector(".test.fail")?.setAttribute("open", "");
  if (run.raw && run.raw.trim()) {
    const pre = document.createElement("pre");
    pre.className = "out";
    pre.textContent = run.raw.trim();
    box.appendChild(pre);
  }
  cm.refresh();
}

async function runTests() {
  const btn = $("#run");
  if (btn.disabled || cur.tab !== "latihan") return;
  const topic = cur.topic;
  btn.disabled = true;
  btn.textContent = "Menjalankan…";
  try {
    await save();
    lastRun[topic] = await api().RunTests(topic);
  } catch (e) {
    lastRun[topic] = { ok: false, tests: [], raw: String(e) };
  }
  btn.disabled = false;
  btn.textContent = "▶ Jalankan Test";
  progress = await api().Progress();
  if (cur.topic === topic) renderResults();
  renderSidebar();
}

$("#run").onclick = runTests;
$("#save").onclick = () => save();
$("#external").onclick = async () => { await save(); api().OpenEditor(cur.topic).catch(alert); };
document.querySelectorAll(".tabs button").forEach((b) => (b.onclick = () => open(cur.topic, b.dataset.tab)));

// Kalau soal.go diubah dari editor eksternal, muat ulang saat jendela kembali fokus (jika editor bersih).
window.addEventListener("focus", async () => {
  [index, progress] = await Promise.all([api().Curriculum(), api().Progress()]); // topik baru langsung muncul
  renderSidebar();
  if (cur.tab !== "latihan" || !editorTopic || !cm.isClean()) return;
  const disk = await api().ReadSoal(editorTopic);
  if (disk !== cm.getValue()) { cm.setValue(disk); cm.markClean(); setSaveState(); }
});

(async function init() {
  // Wails menyuntikkan window.go setelah halaman dimuat; tunggu sebentar bila belum ada.
  while (!window.go?.main?.App) await new Promise((r) => setTimeout(r, 20));
  [index, progress] = await Promise.all([api().Curriculum(), api().Progress()]);
  const last = JSON.parse(localStorage.getItem("last") || "null");
  const valid = last && topics().some((t) => t.key === last.topic);
  open(valid ? last.topic : topics()[0].key, valid ? last.tab : "materi");
})();
