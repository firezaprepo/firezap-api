// FireZAP API dashboard. Plain JavaScript, no dependencies. It calls the same REST API with the
// admin key typed by the user. Every value that comes from the API is written with textContent
// (never parsed as HTML), and the server sends a strict Content-Security-Policy.
//
// Views (hash routes): #/instances (list), #/instances/<id> (one instance), #/events (live events,
// #/events/<id> for one instance), #/admin.
"use strict";

const KEY_STORE = "fz.adminKey"; // sessionStorage: forgotten when the tab closes
const LANG_STORE = "fz.lang"; // localStorage: only the language preference
const PRIVACY_STORE = "fz.privacy"; // localStorage: "off" shows full numbers
const REFRESH_MS = 5000;
const PHOTO_TTL_MS = 30 * 60 * 1000;
const REPO = "https://github.com/firezaprepo/firezap-api";

let adminKey = "";
let lang = "en";
let cfg = { defaultLanguage: "en", version: "" };
let refreshTimer = null;
let dialogTimer = null;

// List state, kept across refreshes.
let instances = [];
let loaded = false;
let selectMode = false;
const selected = new Set();
let sortBy = { key: "status", dir: 1 };
let privacy = true; // numbers masked by default, like a screen someone may be looking at
const photos = new Map(); // id -> { phone, url, at }; url null = no photo (initials)
const photoLoading = new Set();

const $ = (id) => document.getElementById(id);

// replaceChildren writes null as the text "null": skip the parts a view leaves out.
const put = (box, ...parts) => box.replaceChildren(...parts.filter((p) => p !== null && p !== undefined && p !== false));

function store(kind, op, key, value) {
  try {
    const s = kind === "session" ? window.sessionStorage : window.localStorage;
    if (op === "get") return s.getItem(key) || "";
    if (op === "set") s.setItem(key, value);
    if (op === "del") s.removeItem(key);
  } catch (_) { /* private mode or blocked storage: the dashboard still works */ }
  return "";
}

// ── Texts ────────────────────────────────────────────────────────────────────
function t(key, vars) {
  const dict = window.I18N[lang] || window.I18N.en;
  let s = dict[key] ?? window.I18N.en[key] ?? key;
  for (const [k, v] of Object.entries(vars || {})) s = s.split("{" + k + "}").join(String(v));
  return s;
}

function applyTexts() {
  document.documentElement.lang = lang;
  for (const node of document.querySelectorAll("[data-i18n]")) node.textContent = t(node.dataset.i18n);
  for (const node of document.querySelectorAll("[data-i18n-ph]")) node.setAttribute("placeholder", t(node.dataset.i18nPh));
  for (const node of document.querySelectorAll("[data-i18n-title]")) node.setAttribute("title", t(node.dataset.i18nTitle));
  $("lang").value = lang;
  $("privacy").textContent = privacy ? t("showNumbers") : t("hideNumbers");
}

// el("button", {class: "primary", onclick: fn}, "text", childNode)
function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
    else if (k === "class") node.className = v;
    else node.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children) {
    if (c === null || c === undefined || c === false) continue;
    node.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return node;
}

function toast(msg) {
  const box = $("toast");
  box.textContent = msg;
  box.hidden = false;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { box.hidden = true; }, 3500);
}

// ── API ──────────────────────────────────────────────────────────────────────
async function api(method, path, body) {
  let res;
  try {
    res = await fetch(path, {
      method,
      headers: Object.assign({ Authorization: "Bearer " + adminKey }, body ? { "Content-Type": "application/json" } : {}),
      body: body ? JSON.stringify(body) : undefined,
      cache: "no-store",
      credentials: "omit",
    });
  } catch (_) {
    throw new Error(t("netError"));
  }
  let data = null;
  if (res.status !== 204) {
    try { data = await res.json(); } catch (_) { data = null; }
  }
  if (res.status === 401 && path === "/instances" && method === "GET") throw Object.assign(new Error(t("badKey")), { status: 401 });
  if (res.status === 401) { signOut(t("badKey")); throw new Error(t("badKey")); }
  if (res.status === 429) throw new Error(t("retryIn", { s: (data && data.retryAfter) || res.headers.get("Retry-After") || "?" }));
  if (!res.ok) throw Object.assign(new Error(t("error", { msg: (data && data.error) || res.status })), { status: res.status });
  return data;
}

const inst = (id) => "/instances/" + encodeURIComponent(id);
const byId = (id) => instances.find((i) => i.id === id);

// ── Sign in / out ────────────────────────────────────────────────────────────
async function signIn(key) {
  adminKey = key;
  await api("GET", "/instances"); // throws on a bad key
  store("session", "set", KEY_STORE, key);
  $("login").hidden = true;
  $("nav").hidden = false;
  $("logout").hidden = false;
  $("server-state").hidden = false;
  if (!location.hash) location.hash = "#/instances";
  await refresh();
  clearInterval(refreshTimer);
  refreshTimer = setInterval(() => { if (!document.hidden && !$("dialog").open) refresh(); }, REFRESH_MS);
}

function signOut(message) {
  adminKey = "";
  instances = [];
  loaded = false;
  selected.clear();
  photos.clear();
  store("session", "del", KEY_STORE);
  clearInterval(refreshTimer);
  closeDialog();
  stopMonitor();
  for (const id of ["view-instances", "view-detail", "view-events", "view-admin", "nav", "logout", "server-state"]) $(id).hidden = true;
  $("login").hidden = false;
  $("admin-key").value = "";
  const err = $("login-error");
  err.textContent = message || "";
  err.hidden = !message;
}

// ── Routing ──────────────────────────────────────────────────────────────────
function currentRoute() {
  const h = location.hash.replace(/^#\/?/, "");
  if (h === "admin") return { view: "admin" };
  const ev = h.match(/^events(?:\/(.+))?$/);
  if (ev) return { view: "events", id: ev[1] ? decodeURIComponent(ev[1]) : "" };
  const m = h.match(/^instances\/(.+)$/);
  if (m) return { view: "detail", id: decodeURIComponent(m[1]) };
  return { view: "instances" };
}

function render() {
  if (!adminKey) return;
  const r = currentRoute();
  $("view-instances").hidden = r.view !== "instances";
  $("view-detail").hidden = r.view !== "detail";
  $("view-admin").hidden = r.view !== "admin";
  $("view-events").hidden = r.view !== "events";
  $("nav-instances").classList.toggle("active", r.view === "instances" || r.view === "detail");
  $("nav-events").classList.toggle("active", r.view === "events");
  $("nav-admin").classList.toggle("active", r.view === "admin");
  renderServerState();
  if (r.view !== "events") stopMonitor();
  if (r.view === "instances") renderList();
  else if (r.view === "detail") renderDetail(r.id);
  else if (r.view === "events") renderEvents(r.id);
  else renderAdmin();
}

async function refresh() {
  let data;
  try { data = await api("GET", "/instances"); } catch (e) { if (adminKey) toast(e.message); return false; }
  instances = (data && data.instances) || [];
  loaded = true;
  for (const id of [...selected]) if (!byId(id)) selected.delete(id);
  render();
  loadPhotos();
  return true;
}

// ── Helpers ──────────────────────────────────────────────────────────────────
const STATUS_ORDER = { connected: 0, qr: 1, connecting: 2, disconnected: 3, logged_out: 4 };

// Shows a phone number the way people read it: +55 (11) 98765-4321. Accepts digits or a JID.
function formatPhone(value) {
  const d = String(value || "").split("@")[0].replace(/\D/g, "");
  if (d.startsWith("55") && (d.length === 12 || d.length === 13)) {
    const area = d.slice(2, 4), rest = d.slice(4);
    return "+55 (" + area + ") " + rest.slice(0, rest.length - 4) + "-" + rest.slice(-4);
  }
  return d ? "+" + d : "";
}

// With privacy on, only the country/area code and the last two digits show: 5511****21.
function shownPhone(value) {
  const d = String(value || "").replace(/\D/g, "");
  if (!d) return "";
  if (!privacy) return formatPhone(d);
  return d.length > 6 ? d.slice(0, 4) + "****" + d.slice(-2) : "****";
}

function initials(name) {
  const words = String(name || "?").replace(/[_-]+/g, " ").trim().split(/\s+/).filter(Boolean);
  const s = words.length > 1 ? words[0][0] + words[1][0] : (words[0] || "?").slice(0, 2);
  return s.toUpperCase();
}

function avatar(i, big) {
  const p = photos.get(i.id);
  const box = el("span", { class: "avatar" + (big ? " big" : "") });
  const fallback = () => box.replaceChildren(el("span", { class: "initials" }, initials(i.name || i.id)));
  if (p && p.url && p.phone === i.phone && !privacy) {
    const img = el("img", { src: p.url, alt: "", loading: "lazy", referrerpolicy: "no-referrer" });
    img.addEventListener("error", fallback);
    box.append(img);
  } else {
    fallback();
  }
  return el("span", { class: "avatar-wrap" }, box, el("span", { class: "dot " + i.status, title: t("status_" + i.status) }));
}

// Profile photos of the linked numbers, one request at a time, cached for 30 minutes. A number
// without a photo (or that hides it) keeps its initials. Hidden while numbers are masked.
async function loadPhotos() {
  if (privacy) return;
  const now = Date.now();
  for (const i of instances) {
    if (i.status !== "connected" || !i.phone || photoLoading.has(i.id)) continue;
    const p = photos.get(i.id);
    if (p && p.phone === i.phone && now - p.at < PHOTO_TTL_MS) continue;
    photoLoading.add(i.id);
    let url = null;
    try {
      const r = await api("GET", inst(i.id) + "/contacts/" + encodeURIComponent(i.phone) + "/photo?preview=1");
      if (r && typeof r.url === "string" && r.url.startsWith("https://")) url = r.url;
    } catch (_) { /* no photo, hidden, or not connected right now */ }
    photoLoading.delete(i.id);
    photos.set(i.id, { phone: i.phone, url, at: Date.now() });
    if (url && adminKey) render();
  }
}

function accountKind(i) {
  if (i.provider === "cloud") return t("waCloud");
  if (!i.phone) return t("notLinked");
  return i.business ? t("waBusiness") : t("waPersonal");
}

function webhookSummary(i) {
  const w = i.webhook || {};
  if (!i.webhookUrl) return el("span", { class: "muted" }, t("whOff"));
  if (w.failed) return el("span", { class: "text-bad" }, t("whFailed", { n: w.failed }));
  if (w.pending) return el("span", { class: "text-warn" }, t("whPending", { n: w.pending }));
  return el("span", { class: "text-ok" }, t("whOk"));
}

function todaySent(i) {
  const d = (i.sending && i.sending.today) || {};
  return d.sent || 0;
}

// ── Header and counters ──────────────────────────────────────────────────────
function renderServerState() {
  const total = instances.length;
  const on = instances.filter((i) => i.status === "connected").length;
  $("server-state").replaceChildren(el("span", { class: "dot connected" }), " ", t("serverOnline", { n: on, total }));
}

function renderStats() {
  const total = instances.length;
  const on = instances.filter((i) => i.status === "connected").length;
  $("st-connected").textContent = String(on);
  $("st-connected-of").textContent = t("statConnectedOf", { total });
  $("st-connected-bar").max = Math.max(total, 1);
  $("st-connected-bar").value = on;
  $("st-sent").textContent = String(instances.reduce((n, i) => n + todaySent(i), 0));
  const queued = instances.reduce((n, i) => n + ((i.sending && i.sending.queued) || 0), 0);
  $("st-sent-hint").textContent = t("statQueued", { n: queued });
  const pending = instances.reduce((n, i) => n + ((i.webhook && i.webhook.pending) || 0), 0);
  const failed = instances.reduce((n, i) => n + ((i.webhook && i.webhook.failed) || 0), 0);
  $("st-webhook").textContent = String(pending);
  $("st-webhook-hint").replaceChildren(failed
    ? el("button", { class: "link text-bad", onclick: () => { $("filter").value = "webhook"; renderList(); } }, t("statFailed", { n: failed }))
    : t("statNoFailures"));
}

// ── List ─────────────────────────────────────────────────────────────────────
function visibleInstances() {
  const q = $("search").value.trim().toLowerCase();
  const qDigits = q.replace(/\D/g, "");
  const f = $("filter").value;
  const list = instances.filter((i) => {
    if (f === "connected" && i.status !== "connected") return false;
    if (f === "waiting" && i.status !== "qr" && i.status !== "connecting") return false;
    if (f === "off" && i.status !== "disconnected" && i.status !== "logged_out") return false;
    if (f === "webhook" && !(i.webhook && (i.webhook.failed || i.webhook.pending))) return false;
    if (!q) return true;
    const text = [i.id, i.name, i.profileName, i.businessName].join(" ").toLowerCase();
    return text.includes(q) || (qDigits.length >= 3 && String(i.phone || "").includes(qDigits));
  });
  const dir = sortBy.dir;
  list.sort((a, b) => {
    if (sortBy.key === "status") {
      const d = (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9);
      if (d) return d * dir;
    }
    return (a.name || a.id).localeCompare(b.name || b.id, lang) * (sortBy.key === "name" ? dir : 1);
  });
  return list;
}

function renderList() {
  renderStats();
  for (const b of document.querySelectorAll("button.sort")) {
    const on = b.dataset.sort === sortBy.key;
    b.classList.toggle("on", on);
    b.textContent = t(b.dataset.i18n) + (on ? (sortBy.dir > 0 ? " ↑" : " ↓") : "");
  }
  $("table").classList.toggle("selecting", selectMode);
  $("select-mode").setAttribute("aria-pressed", String(selectMode));
  $("bulk").hidden = !selectMode;
  $("bulk-count").textContent = t("selectedCount", { n: selected.size });
  const list = visibleInstances();
  $("rows").replaceChildren(...list.map(row));
  const empty = $("empty");
  empty.hidden = list.length > 0 || !loaded;
  empty.textContent = instances.length ? t("noMatches") : t("noInstances");
}

function row(i) {
  const go = () => {
    if (selectMode) { toggleSelected(i.id); return; }
    location.hash = "#/instances/" + encodeURIComponent(i.id);
  };
  const check = el("input", { type: "checkbox", "aria-label": i.id });
  check.checked = selected.has(i.id);
  check.addEventListener("click", (e) => { e.stopPropagation(); toggleSelected(i.id); });
  const sub = i.profileName || i.businessName || i.id;
  const today = (i.sending && i.sending.today) || {};
  return el("tr", { class: "clickable" + (selected.has(i.id) ? " picked" : ""), onclick: go, tabindex: "0",
    onkeydown: (e) => { if (e.key === "Enter") go(); } },
    el("td", { class: "col-check" }, check),
    el("td", {}, el("div", { class: "who" }, avatar(i),
      el("div", { class: "who-text" }, el("div", { class: "who-name" }, i.name || i.id), el("div", { class: "muted small" }, sub)))),
    el("td", {}, el("span", { class: "badge " + i.status }, t("status_" + i.status))),
    el("td", {}, el("div", {}, accountKind(i)), el("div", { class: "muted small mono" }, shownPhone(i.phone) || t("none"))),
    el("td", { class: "hide-sm" }, String(todaySent(i)), today.pausedUntil ? el("span", { class: "text-bad small" }, " · " + t("paused")) : null),
    el("td", { class: "hide-sm" }, webhookSummary(i)),
    el("td", { class: "col-go muted" }, "›"));
}

function toggleSelected(id) {
  if (selected.has(id)) selected.delete(id); else selected.add(id);
  renderList();
}

async function bulkUnlink() {
  const list = [...selected].map(byId).filter((i) => i && (i.phone || i.status === "connected"));
  if (!list.length) { toast(t("bulkNothingToUnlink")); return; }
  if (!window.confirm(t("bulkConfirmUnlink", { n: list.length }))) return;
  let ok = 0;
  for (const i of list) { try { await api("POST", inst(i.id) + "/logout"); ok++; } catch (_) { /* reported in the count */ } }
  toast(t("bulkUnlinked", { n: ok, total: list.length }));
  refresh();
}

function bulkDelete() {
  const ids = [...selected];
  if (!ids.length) return;
  const word = t("bulkDeleteWord");
  const typed = el("input", { id: "f-confirm", autocomplete: "off", spellcheck: "false" });
  openDialog(t("bulkDeleteTitle", { n: ids.length }),
    el("p", {}, t("bulkConfirmDelete", { n: ids.length })),
    el("ul", { class: "plain" }, ...ids.map((id) => el("li", { class: "mono small" }, id))),
    form([field("f-confirm", t("typeToConfirm", { id: word }), typed)], t("remove"), async () => {
      if (typed.value.trim() !== word) throw new Error(t("typeToConfirm", { id: word }));
      let ok = 0;
      for (const id of ids) { try { await api("DELETE", inst(id)); ok++; selected.delete(id); } catch (_) { /* counted */ } }
      closeDialog();
      toast(t("bulkDeleted", { n: ok, total: ids.length }));
      refresh();
    }));
}

// ── One instance ─────────────────────────────────────────────────────────────
function section(title, ...body) {
  return el("div", { class: "card section" }, el("h2", {}, title), ...body);
}

function facts(...pairs) {
  const dl = el("dl", { class: "facts" });
  for (let n = 0; n < pairs.length; n += 2) dl.append(el("dt", {}, pairs[n]), el("dd", {}, pairs[n + 1]));
  return dl;
}

function renderDetail(id) {
  const box = $("view-detail");
  const back = el("a", { href: "#/instances", class: "back" }, "‹ " + t("backToList"));
  const i = byId(id);
  if (!i) {
    put(box, back, loaded ? el("p", { class: "card muted" }, t("instanceNotFound", { id })) : null);
    return;
  }
  const s = i.sending || { lastMinute: 0, lastHour: 0, queued: 0 };
  const linked = i.status === "connected" || !!i.phone;
  const st = i.settings || {};
  const w = i.webhook || {};
  const cloud = i.provider === "cloud";
  const c = i.cloud || {};
  const created = i.createdAt ? new Date(i.createdAt).toLocaleString(lang) : t("none");

  put(box,
    back,
    el("div", { class: "card detail-head" },
      avatar(i, true),
      el("div", { class: "grow" },
        el("h1", {}, i.name || i.id),
        el("div", { class: "muted mono small" }, i.id),
        el("div", { class: "row tight" }, el("span", { class: "badge " + i.status }, t("status_" + i.status)),
          i.profileName ? el("span", { class: "muted small" }, i.profileName) : null)),
      el("div", { class: "actions" },
        i.status !== "connected" ? el("button", { class: "primary", onclick: () => connectDialog(i) }, t("connect")) : null,
        i.status === "connected" ? el("button", { onclick: () => testDialog(i) }, t("sendTest")) : null,
        linked ? el("button", { onclick: () => unlink(i) }, t("unlink")) : null)),
    pausedNotice(s.today),
    el("div", { class: "sections" },
      section(t("secNumber"), facts(
        t("phone"), shownPhone(i.phone) || t("none"),
        t("account"), cloud ? t("waCloud") + (i.businessName ? " · " + i.businessName : "") :
          i.business ? t("waBusiness") + (i.businessName ? " · " + i.businessName : "") : accountKind(i),
        t("profileName"), i.profileName || t("none"),
        t("createdAt"), created),
        i.status === "connected" ? el("div", { class: "actions" },
          el("button", { onclick: () => profileDialog(i) }, t("editProfile")),
          cloud ? null : el("button", { onclick: () => statusDialog(i) }, t("postStatus")),
          cloud ? null : el("button", { onclick: () => privacyDialog(i) }, t("privacy")),
          cloud ? null : el("button", { onclick: () => blockedDialog(i) }, t("blocked"))) : null),
      section(t("secKey"),
        el("p", { class: "muted small" }, t("keyHelp")),
        el("div", { class: "actions" },
          el("button", { onclick: () => rotateKeyDialog(i) }, t("rotateKey")),
          el("button", { onclick: () => keysDialog(i) }, t("scopedKeys")))),
      section(t("webhook"), facts(
        t("webhookUrl"), i.webhookUrl || t("whOff"),
        t("whState"), webhookSummary(i)),
        el("div", { class: "actions" },
          el("button", { onclick: () => webhookDialog(i) }, t("setWebhook")),
          el("a", { class: "button-link", href: "#/events/" + encodeURIComponent(i.id) }, t("liveEvents")),
          w.failed ? el("button", { onclick: () => failuresDialog(i) }, t("whSee")) : null)),
      cloud ? section(t("secCloud"), facts(
        t("cloudPhoneId"), el("span", { class: "mono" }, c.phoneNumberId || t("none")),
        t("cloudQuality"), c.qualityRating || t("none"),
        t("cloudLastError"), c.lastError ? el("span", { class: "text-bad" }, c.lastError) : t("none")),
        el("div", { class: "actions" }, el("button", { onclick: () => cloudDialog(i) }, t("cloudSetup")))) : null,
      cloud ? section(t("templates"),
        el("p", { class: "muted small" }, c.wabaId ? t("templatesHelp") : t("templatesNoWaba")),
        el("div", { class: "actions" }, c.wabaId ? el("button", { onclick: () => templatesDialog(i) }, t("seeTemplates")) :
          el("button", { onclick: () => cloudDialog(i) }, t("cloudSetup")))) : null,
      cloud ? null : section(t("labels"),
        el("p", { class: "muted small" }, t("labelsHelp")),
        el("div", { class: "actions" }, el("button", { onclick: () => labelsDialog(i) }, t("seeLabels")))),
      cloud ? null : section(t("calls"), facts(
        t("rejectCalls"), st.rejectCalls ? t("yes") : t("no"),
        t("rejectCallMessage"), st.rejectCallMessage || t("none")),
        el("div", { class: "actions" }, el("button", { onclick: () => callsDialog(i) }, t("configure")))),
      section(t("optOutSec"),
        el("p", { class: "muted small" }, t("optOutHelp")),
        facts(
          t("optOutListenShort"), st.optOut ? t("yes") : t("no"),
          t("optOutWordsShort"), st.optOut ? (st.optOutWords || []).join(", ") || t("none") : t("none")),
        el("div", { class: "actions" },
          el("button", { onclick: () => optOutSettingsDialog(i) }, t("configure")),
          el("button", { onclick: () => optOutsDialog(i) }, t("optOutSeeList")))),
      section(t("sending"), facts(
        t("lastMinute"), String(s.lastMinute),
        t("lastHour"), String(s.lastHour),
        t("queued"), String(s.queued),
        t("today"), todayText(s.today)),
        el("div", { class: "actions" }, el("button", { onclick: () => sendsDialog(i) }, t("sendsSee")))),
      el("div", { class: "card section danger-zone" },
        el("h2", {}, t("dangerZone")),
        el("p", { class: "muted small" }, t("deleteHelp")),
        el("button", { class: "danger", onclick: () => removeDialog(i) }, t("remove")))));
}

// Today's sending against the daily limits (absent limits mean none is set).
function todayText(d) {
  d = d || { sent: 0, newChats: 0 };
  const sent = d.sentLimit != null ? t("ofLimit", { n: d.sent, l: d.sentLimit }) : String(d.sent);
  let txt = t("todaySent", { s: sent });
  if (d.newChatLimit != null) txt += " · " + t("todayNewChats", { s: t("ofLimit", { n: d.newChats, l: d.newChatLimit }) });
  if (d.linkedDays != null && (d.sentLimit != null || d.newChatLimit != null)) txt += " · " + t("linkedDay", { d: d.linkedDays + 1 });
  return txt;
}

function pausedNotice(d) {
  if (!d || !d.pausedUntil) return null;
  const until = new Date(d.pausedUntil).toLocaleTimeString(lang, { hour: "2-digit", minute: "2-digit" });
  return el("p", { class: "notice" }, t("pausedUntil", { t: until }));
}

// ── Administration ───────────────────────────────────────────────────────────
// apiBase is PUBLIC_URL when the server has one (the address clients use, which may differ from
// the dashboard's behind a proxy), else the address the browser is on.
const apiBase = () => (cfg.publicUrl || location.origin).replace(/\/+$/, "");

function copyButton(value) {
  const b = el("button", { type: "button", class: "small-btn", onclick: async () => {
    try { await navigator.clipboard.writeText(value); b.textContent = t("copied"); setTimeout(() => { b.textContent = t("copy"); }, 1500); } catch (_) { /* select by hand */ }
  } }, t("copy"));
  return b;
}

function adminRow(label, value, ...extra) {
  return el("div", { class: "admin-row" }, el("div", { class: "muted" }, label), el("div", { class: "admin-value" }, value), ...extra);
}

function renderAdmin() {
  const box = $("view-admin");
  const origin = apiBase();
  const masked = adminKey.slice(0, 4) + "••••••••";
  const keyText = el("code", { class: "mono" }, masked);
  let shown = false;
  const reveal = el("button", { type: "button", class: "small-btn", onclick: () => {
    shown = !shown;
    keyText.textContent = shown ? adminKey : masked;
    reveal.textContent = shown ? t("hide") : t("show");
  } }, t("show"));
  const total = instances.length;
  const on = instances.filter((i) => i.status === "connected").length;
  const version = cfg.version || t("none");
  const globalState = el("div", { class: "muted small" }, t("globalWebhookHelp"));
  const globalRow = el("div", { class: "admin-row" }, el("div", {}, el("strong", {}, t("globalWebhook")), globalState),
    el("button", { type: "button", onclick: () => globalWebhookDialog() }, t("configure")));
  api("GET", "/webhook").then((g) => {
    if (!g) return;
    const parts = [g.url ? t("globalOn", { url: g.url }) : t("globalOff")];
    if (g.pending) parts.push(t("whPending", { n: g.pending }));
    if (g.failed) parts.push(t("whFailed", { n: g.failed }));
    globalState.textContent = parts.join(" · ");
    globalState.dataset.url = g.url || "";
    if (g.failed && !globalRow.querySelector(".fails")) {
      globalRow.append(el("button", { type: "button", class: "fails", onclick: () => failuresDialog(null) }, t("whSee")));
    }
  }).catch(() => { /* older server or no permission: keep the help text */ });

  box.replaceChildren(
    el("h1", {}, t("admin")),
    el("h2", { class: "group" }, t("credentials")),
    el("div", { class: "card list" },
      adminRow(t("serverUrl"), el("code", { class: "mono" }, origin), copyButton(origin)),
      adminRow(t("adminKey"), keyText, reveal, copyButton(adminKey)),
      el("p", { class: "muted small pad" }, t("adminKeyHelp"))),
    el("h2", { class: "group" }, t("forAll")),
    el("div", { class: "card list" },
      globalRow,
      el("div", { class: "admin-row" }, el("div", {}, el("strong", {}, t("liveEvents")), el("div", { class: "muted small" }, t("liveEventsHelp"))),
        el("a", { class: "button-link", href: "#/events" }, t("open"))),
      el("div", { class: "admin-row" }, el("div", {}, el("strong", {}, t("mcp")), el("div", { class: "muted small" }, t("mcpHelp"))),
        el("button", { type: "button", onclick: mcpDialog }, t("mcpHow"))),
      el("div", { class: "admin-row" }, el("div", {}, el("strong", {}, t("apiDocs")), el("div", { class: "muted small" }, t("apiDocsHelp"))),
        el("a", { href: "/docs/", rel: "noopener", target: "_blank" }, t("open") + " ↗"))),
    el("h2", { class: "group" }, t("server")),
    el("div", { class: "card list" },
      adminRow(t("host"), el("code", { class: "mono" }, location.host)),
      adminRow(t("apiVersion"), el("span", {}, el("code", { class: "mono" }, version), " ",
        el("a", { href: REPO + "/commits/main", rel: "noopener noreferrer", target: "_blank" }, t("whatChanged")))),
      adminRow(t("instances"), t("serverOnline", { n: on, total })),
      adminRow(t("defaultLanguage"), cfg.defaultLanguage === "pt-BR" ? "Português (Brasil)" : "English"),
      adminRow(t("license"), el("a", { href: REPO + "/blob/main/LICENSE", rel: "noopener noreferrer", target: "_blank" }, "Apache 2.0"))),
    el("p", { class: "muted small" }, t("freeNote")));
}

function globalWebhookDialog() {
  const current = (document.querySelector("#view-admin [data-url]") || {}).dataset || {};
  const url = el("input", { id: "f-url", type: "url", placeholder: "https://", autocomplete: "off", spellcheck: "false" });
  url.value = current.url || "";
  const secret = el("input", { id: "f-secret", type: "password", autocomplete: "new-password", spellcheck: "false" });
  openDialog(t("globalWebhook"), el("p", { class: "muted small" }, t("globalWebhookLong")), form([
    field("f-url", t("webhookUrlEdit"), url),
    field("f-secret", t("webhookSecret"), secret, t("webhookSecretHelp")),
  ], t("save"), async () => {
    const res = await api("PUT", "/webhook", { url: url.value.trim(), secret: secret.value });
    render();
    if (res.secret) {
      openDialog(t("globalWebhook"), el("p", { class: "notice" }, t("secretOnce")), secretBox(res.secret),
        el("button", { class: "primary", onclick: closeDialog }, t("done")));
    } else {
      closeDialog();
      toast(t("saved"));
    }
  }));
}

function mcpDialog() {
  const endpoint = apiBase() + "/mcp";
  const config = JSON.stringify({ mcpServers: { firezap: { type: "http", url: endpoint,
    headers: { Authorization: "Bearer " + t("mcpKeyPlaceholder") } } } }, null, 2);
  openDialog(t("mcp"),
    el("p", {}, t("mcpIntro")),
    el("p", { class: "muted small" }, t("mcpEndpoint")),
    secretBox(endpoint),
    el("p", { class: "muted small" }, t("mcpConfig")),
    el("pre", { class: "code" }, config),
    el("p", { class: "notice" }, t("mcpKeyAdvice")),
    el("div", { class: "row" },
      el("a", { href: "/docs/#guide/07-mcp", target: "_blank", rel: "noopener" }, t("mcpGuide") + " ↗"),
      el("button", { class: "primary", onclick: closeDialog }, t("done"))));
}

// ── Live events ──────────────────────────────────────────────────────────────
// The monitor reads GET /events (or /instances/<id>/events), a Server-Sent Events stream. It
// uses fetch instead of EventSource so the key travels in the Authorization header: a key in
// the URL would end up in proxy and server logs.
const MAX_EVENTS = 300;
let monitor = null; // { id, ctrl, paused, list, box, state, retry }

function stopMonitor() {
  if (!monitor) return;
  monitor.stopped = true;
  clearTimeout(monitor.retry);
  try { monitor.ctrl.abort(); } catch (_) { /* already closed */ }
  monitor = null;
}

function renderEvents(id) {
  if (monitor && monitor.id === id && !monitor.stopped) return; // already open: keep the list
  stopMonitor();
  const box = $("view-events");
  const state = el("span", { class: "muted small" }, t("evConnecting"));
  const pick = el("select", { "aria-label": t("instance") },
    el("option", { value: "" }, t("evAll")),
    ...instances.map((i) => el("option", { value: i.id }, i.name || i.id)));
  pick.value = id;
  pick.addEventListener("change", () => { location.hash = pick.value ? "#/events/" + encodeURIComponent(pick.value) : "#/events"; });
  const pause = el("button", { type: "button" }, t("evPause"));
  const clear = el("button", { type: "button" }, t("evClear"));
  const list = el("ul", { class: "events" });
  const m = { id, ctrl: new AbortController(), paused: false, list, state, held: [], stopped: false };
  monitor = m;
  pause.addEventListener("click", () => {
    m.paused = !m.paused;
    pause.textContent = m.paused ? t("evResume") : t("evPause");
    if (!m.paused) { for (const e of m.held) addEvent(m, e); m.held = []; }
  });
  clear.addEventListener("click", () => list.replaceChildren());
  put(box,
    el("h1", {}, t("liveEvents")),
    el("p", { class: "muted" }, t("liveEventsHelp")),
    el("div", { class: "toolbar" }, pick, pause, clear, state),
    el("div", { class: "card" }, list),
    el("p", { class: "muted small" }, t("evNote")));
  openStream(m);
}

async function openStream(m) {
  const path = m.id ? inst(m.id) + "/events" : "/events";
  m.ctrl = new AbortController();
  try {
    const res = await fetch(path, { headers: { Authorization: "Bearer " + adminKey }, cache: "no-store", credentials: "omit", signal: m.ctrl.signal });
    if (res.status === 401) { signOut(t("badKey")); return; }
    if (!res.ok || !res.body) throw new Error(String(res.status));
    m.state.textContent = t("evLive");
    m.state.className = "small ok";
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    let buf = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += value;
      let cut;
      while ((cut = buf.indexOf("\n\n")) >= 0) {
        const block = buf.slice(0, cut);
        buf = buf.slice(cut + 2);
        let name = "", data = "";
        for (const line of block.split("\n")) {
          if (line.startsWith("event: ")) name = line.slice(7);
          else if (line.startsWith("data: ")) data += line.slice(6);
        }
        if (!data) continue;
        let env;
        try { env = JSON.parse(data); } catch (_) { continue; }
        if (m.paused) { m.held.push(env); if (m.held.length > MAX_EVENTS) m.held.shift(); } else addEvent(m, env, name);
      }
    }
  } catch (_) { /* network drop or abort */ }
  if (m.stopped) return;
  m.state.textContent = t("evReconnecting");
  m.state.className = "muted small";
  m.retry = setTimeout(() => { if (!m.stopped) openStream(m); }, 3000);
}

// maskDigits hides long digit runs (phone numbers) while the privacy switch is on.
const maskDigits = (txt) => (privacy ? txt.replace(/\d{10,15}/g, (d) => d.slice(0, 4) + "****" + d.slice(-2)) : txt);

function eventSummary(env) {
  const d = env.data || {};
  if (env.event === "message.received") {
    const who = d.fromMe ? t("evMe") : (d.pushName || shownPhone(d.senderPn || d.chatPn || d.chat));
    const what = d.text ? d.text : "[" + (d.type || "?") + "]";
    return who + ": " + maskDigits(String(what)).slice(0, 140);
  }
  if (env.event === "connection.update") return String(d.status || "");
  if (env.event === "message.status") return [d.status, (d.ids || []).length + " msg"].filter(Boolean).join(" · ");
  return maskDigits(JSON.stringify(d)).slice(0, 140);
}

function addEvent(m, env) {
  const when = env.timestamp ? new Date(env.timestamp).toLocaleTimeString(lang) : "";
  const owner = byId(env.instance);
  const pre = el("pre", { class: "code", hidden: true }, maskDigits(JSON.stringify(env, null, 2)));
  const row = el("li", {},
    el("button", { type: "button", class: "event-line", onclick: () => { pre.hidden = !pre.hidden; } },
      el("span", { class: "muted mono" }, when),
      m.id ? null : el("span", { class: "tag" }, owner ? owner.name || owner.id : env.instance),
      el("strong", {}, env.event),
      el("span", { class: "event-sum" }, eventSummary(env))),
    pre);
  m.list.prepend(row);
  while (m.list.children.length > MAX_EVENTS) m.list.lastChild.remove();
}

// ── Dialog ───────────────────────────────────────────────────────────────────
function openDialog(title, ...body) {
  stopDialogTimer();
  $("dialog-title").textContent = title;
  $("dialog-body").replaceChildren(...body);
  const d = $("dialog");
  if (!d.open) d.showModal();
  const first = d.querySelector("#dialog-body input, #dialog-body textarea");
  if (first) first.focus();
}

function closeDialog() {
  stopDialogTimer();
  const d = $("dialog");
  if (d.open) d.close();
}

function stopDialogTimer() { clearInterval(dialogTimer); clearTimeout(dialogTimer); dialogTimer = null; }

function field(id, label, input, help) {
  return el("div", {}, el("label", { for: id }, label), input, help ? el("p", { class: "muted small" }, help) : null);
}

function secretBox(value) {
  const copyBtn = el("button", { type: "button", onclick: async () => {
    try { await navigator.clipboard.writeText(value); copyBtn.textContent = t("copied"); } catch (_) { /* select by hand */ }
  } }, t("copy"));
  return el("div", { class: "secret" }, el("code", {}, value), copyBtn);
}

// A form whose submit runs fn(values); errors appear inside the form.
function form(fields, submitLabel, fn) {
  const err = el("p", { class: "error", hidden: true });
  const btn = el("button", { type: "submit", class: "primary" }, submitLabel);
  const f = el("form", {}, ...fields, err, btn);
  f.addEventListener("submit", async (ev) => {
    ev.preventDefault();
    err.hidden = true;
    btn.disabled = true;
    try { await fn(); } catch (e) { err.textContent = e.message; err.hidden = false; } finally { btn.disabled = false; }
  });
  return f;
}

// ── Actions ──────────────────────────────────────────────────────────────────
function createDialog() {
  const id = el("input", { id: "f-id", required: true, pattern: "[a-z0-9\\-]{3,40}", maxlength: "40", autocomplete: "off", spellcheck: "false" });
  const name = el("input", { id: "f-name", maxlength: "80", autocomplete: "off" });
  openDialog(t("createTitle"), form([
    field("f-id", t("instanceId"), id, t("instanceIdHelp")),
    field("f-name", t("instanceName"), name),
  ], t("create"), async () => {
    const res = await api("POST", "/instances", { id: id.value.trim().toLowerCase(), name: name.value.trim() });
    await refresh();
    const created = res.instance;
    openDialog(t("createdTitle"),
      el("p", { class: "notice" }, t("apiKeyOnce")), secretBox(res.apiKey),
      el("div", { class: "row" },
        el("button", { class: "primary", onclick: () => connectDialog(created) }, t("connect")),
        el("button", { onclick: () => { closeDialog(); location.hash = "#/instances/" + encodeURIComponent(created.id); } }, t("done"))));
  }));
}

// A new API key for the instance. Whoever uses the old one (an app, an integration) stops
// working at once, so it asks for the instance id like a delete does.
function rotateKeyDialog(i) {
  const typed = el("input", { id: "f-confirm", autocomplete: "off", spellcheck: "false" });
  const revoke = el("input", { id: "f-revoke-keys", type: "checkbox" });
  openDialog(t("rotateKeyTitle", { id: i.id }),
    el("p", { class: "notice" }, t("rotateKeyWarn")),
    form([
      field("f-confirm", t("typeToConfirm", { id: i.id }), typed),
      el("div", { class: "check" }, revoke, el("label", { for: "f-revoke-keys" }, t("rotateRevokeKeys"))),
      el("p", { class: "muted small" }, t("rotateRevokeKeysHelp")),
    ], t("rotateKey"), async () => {
      if (typed.value.trim() !== i.id) throw new Error(t("typeToConfirm", { id: i.id }));
      const res = await api("POST", inst(i.id) + "/key", revoke.checked ? { revokeKeys: true } : undefined);
      openDialog(t("rotateKeyTitle", { id: i.id }), el("p", { class: "notice" }, t("apiKeyOnce")), secretBox(res.apiKey),
        ...(revoke.checked ? [el("p", { class: "muted small" }, t("rotateKeysRevoked", { n: String(res.revokedKeys || 0) }))] : []),
        el("button", { class: "primary", onclick: closeDialog }, t("done")));
    }));
}

// Scoped keys: extra keys that can only read, or read and send, optionally to some chats only.
async function keysDialog(i) {
  let data;
  try { data = await api("GET", inst(i.id) + "/keys"); } catch (e) { toast(e.message); return; }
  const keys = (data && data.keys) || [];
  const when = (v) => (v ? new Date(v).toLocaleString(lang) : t("never"));
  const expiry = (k) => {
    if (!k.expiresAt) return t("keyNoExpiry");
    const at = new Date(k.expiresAt);
    return at <= new Date() ? t("keyExpired", { t: at.toLocaleString(lang) }) : t("keyExpires", { t: at.toLocaleString(lang) });
  };
  const revoke = async (k) => {
    if (!window.confirm(t("keyConfirmRevoke", { name: k.name }))) return;
    try { await api("DELETE", inst(i.id) + "/keys/" + encodeURIComponent(k.id)); toast(t("keyRevoked")); keysDialog(i); } catch (e) { toast(e.message); }
  };
  openDialog(t("scopedKeysTitle", { id: i.id }),
    el("p", { class: "muted small" }, t("scopedKeysHelp")),
    keys.length ? el("ul", { class: "failures" }, ...keys.map((k) =>
      el("li", {},
        el("div", { class: "row tight" },
          el("strong", { class: "grow" }, k.name),
          el("span", { class: "badge" }, t(k.access === "send" ? "accessSend" : "accessRead")),
          el("button", { class: "small-btn danger", onclick: () => revoke(k) }, t("keyRevoke"))),
        el("div", { class: "muted small" },
          (k.chats && k.chats.length ? t("keyChats", { list: k.chats.map(shownChat).join(", ") }) : t("keyAllChats")),
          " · ", t("keyLastUsed", { t: when(k.lastUsedAt) }), " · ", expiry(k))))) : el("p", {}, t("noScopedKeys")),
    el("div", { class: "row" },
      el("button", { class: "primary", onclick: () => newKeyDialog(i) }, t("newScopedKey")),
      el("button", { onclick: closeDialog }, t("done"))));
}

// WhatsApp Business labels: the API's copy, kept up to date by the label events.
async function labelsDialog(i) {
  let data;
  try { data = await api("GET", inst(i.id) + "/labels"); } catch (e) { toast(e.message); return; }
  const labels = (data && data.labels) || [];
  const connected = i.status === "connected";
  const remove = async (l) => {
    if (!window.confirm(t("labelConfirmDelete", { name: l.name }))) return;
    try { await api("DELETE", inst(i.id) + "/labels/" + encodeURIComponent(l.id)); toast(t("labelDeleted")); labelsDialog(i); } catch (e) { toast(e.message); }
  };
  const sync = async (b) => {
    b.disabled = true;
    try { await api("POST", inst(i.id) + "/labels/sync"); toast(t("labelsSynced")); labelsDialog(i); } catch (e) { toast(e.message); b.disabled = false; }
  };
  const syncBtn = el("button", { onclick: () => sync(syncBtn) }, t("labelsSync"));
  openDialog(t("labelsTitle", { id: i.id }),
    el("p", { class: "muted small" }, data.syncedAt ? t("labelsSyncedAt", { t: new Date(data.syncedAt).toLocaleString(lang) }) : t("labelsNotSynced")),
    labels.length ? el("ul", { class: "failures" }, ...labels.map((l) =>
      el("li", {},
        el("div", { class: "row tight" },
          el("strong", { class: "grow" }, l.name || "—"),
          el("span", { class: "badge" }, t("labelColor", { n: l.color })),
          el("span", { class: "muted small" }, t("labelChats", { n: l.chats })),
          connected && data.syncedAt ? el("button", { class: "small-btn danger", onclick: () => remove(l) }, t("remove")) : null),
        l.type ? el("div", { class: "muted small" }, l.type) : null))) : el("p", {}, t("noLabels")),
    el("div", { class: "row" },
      connected && data.syncedAt ? el("button", { class: "primary", onclick: () => newLabelDialog(i) }, t("newLabel")) : null,
      connected ? syncBtn : null,
      el("button", { onclick: closeDialog }, t("done"))));
}

function newLabelDialog(i) {
  const name = el("input", { id: "f-label-name", required: true, maxlength: "100", autocomplete: "off" });
  const color = el("select", { id: "f-label-color" }, ...Array.from({ length: 20 }, (_, n) => el("option", { value: String(n) }, t("labelColor", { n }))));
  openDialog(t("newLabel"), form([
    field("f-label-name", t("labelName"), name),
    field("f-label-color", t("labelColorField"), color, t("labelColorHelp")),
  ], t("create"), async () => {
    await api("POST", inst(i.id) + "/labels", { name: name.value.trim(), color: Number(color.value) });
    toast(t("labelCreated"));
    labelsDialog(i);
  }));
}

// Message templates of the WhatsApp Business Account (Cloud API mode).
const TPL_STATUSES = ["APPROVED", "PENDING", "REJECTED", "PAUSED", "DISABLED"];
const TPL_LANGS = ["pt_BR", "en_US", "es", "es_MX", "es_AR", "pt_PT", "en_GB", "fr", "it", "de"];

function tplStatusText(s) { return window.I18N.en["tplStatus_" + s] ? t("tplStatus_" + s) : (s || "—"); }
function tplCategoryText(c) { return window.I18N.en["tplCategory_" + c] ? t("tplCategory_" + c) : (c || "—"); }
function tplBadge(s) {
  return s === "APPROVED" ? "connected" : s === "PENDING" || s === "IN_APPEAL" ? "connecting" :
    s === "REJECTED" || s === "DISABLED" ? "logged_out" : "disconnected";
}
function tplComponent(tp, type) {
  return (Array.isArray(tp.components) ? tp.components : []).find((c) => String(c.type || "").toUpperCase() === type);
}
// The variables of a text in the order Meta expects them: {{1}}, {{2}}… by number, named ones as they appear.
function tplVars(text) {
  const seen = [];
  for (const m of String(text || "").matchAll(/\{\{\s*([A-Za-z0-9_]+)\s*\}\}/g)) if (!seen.includes(m[1])) seen.push(m[1]);
  return seen.every((v) => /^\d+$/.test(v)) ? seen.sort((a, b) => Number(a) - Number(b)) : seen;
}
function tplParam(name, value) {
  return /^\d+$/.test(name) ? { type: "text", text: value } : { type: "text", parameter_name: name, text: value };
}

let templatesCall = 0; // only the latest list request may draw the dialog

async function templatesDialog(i, status = "", after = "", shown = []) {
  const call = ++templatesCall;
  const q = new URLSearchParams({ limit: "50" });
  if (status) q.set("status", status);
  if (after) q.set("after", after);
  let data;
  try { data = await api("GET", inst(i.id) + "/templates?" + q); } catch (e) { if (call === templatesCall) toast(e.message); return; }
  if (call !== templatesCall) return;
  const list = shown.concat((data && data.templates) || []);
  const filter = el("select", { "aria-label": t("tplStatus"), onchange: () => templatesDialog(i, filter.value) },
    el("option", { value: "" }, t("tplAll")),
    ...TPL_STATUSES.map((s) => el("option", { value: s, selected: s === status }, tplStatusText(s))));
  const remove = async (tp) => {
    if (!window.confirm(t("tplConfirmDelete", { name: tp.name, language: tp.language }))) return;
    try {
      await api("DELETE", inst(i.id) + "/templates/" + encodeURIComponent(tp.name) + "?id=" + encodeURIComponent(tp.id));
      toast(t("tplDeleted"));
      templatesDialog(i, status);
    } catch (e) { toast(e.message); }
  };
  openDialog(t("templatesTitle", { id: i.id }), filter,
    list.length ? el("ul", { class: "failures" }, ...list.map((tp) => {
      const body = tplComponent(tp, "BODY");
      const text = body && body.text ? String(body.text) : "";
      return el("li", {},
        el("div", { class: "row tight" },
          el("strong", { class: "grow mono" }, tp.name),
          el("span", { class: "badge " + tplBadge(tp.status) }, tplStatusText(tp.status))),
        el("div", { class: "row tight" },
          el("span", { class: "grow muted small" }, (tp.language || "") + " · " + tplCategoryText(tp.category)),
          tp.status === "APPROVED" && i.status === "connected" ? el("button", { class: "small-btn", onclick: () => templateTestDialog(i, tp) }, t("tplTest")) : null,
          el("button", { class: "small-btn danger", onclick: () => remove(tp) }, t("remove"))),
        text ? el("div", { class: "muted small tpl-text" }, text.length > 160 ? text.slice(0, 160) + "…" : text) : null,
        tp.rejectedReason ? el("div", { class: "small text-bad" }, t("tplRejected", { reason: tp.rejectedReason })) : null);
    })) : el("p", {}, t("noTemplates")),
    el("div", { class: "row" },
      el("button", { class: "primary", onclick: () => newTemplateDialog(i) }, t("newTemplate")),
      data.next ? el("button", { onclick: () => templatesDialog(i, status, data.next, list) }, t("tplMore")) : null,
      el("button", { onclick: closeDialog }, t("done"))));
}

function newTemplateDialog(i) {
  const name = el("input", { id: "f-tpl-name", required: true, maxlength: "512", pattern: "[a-z0-9_]+", autocomplete: "off", spellcheck: "false" });
  name.addEventListener("input", () => {
    const v = name.value.toLowerCase().replace(/[\s-]+/g, "_");
    if (v !== name.value) name.value = v;
  });
  const mine = lang === "pt-BR" ? "pt_BR" : "en_US";
  const language = el("select", { id: "f-tpl-lang" }, ...TPL_LANGS.map((l) => el("option", { value: l, selected: l === mine }, l)));
  const category = el("select", { id: "f-tpl-cat" }, ...["UTILITY", "MARKETING"].map((c) => el("option", { value: c }, tplCategoryText(c))));
  const header = el("input", { id: "f-tpl-header", maxlength: "60", autocomplete: "off" });
  const body = el("textarea", { id: "f-tpl-body", required: true, maxlength: "1024" });
  const examples = el("textarea", { id: "f-tpl-examples" });
  const examplesField = field("f-tpl-examples", t("tplExamples"), examples, t("tplExamplesHelp"));
  const showExamples = () => { examplesField.hidden = tplVars(body.value).length === 0; };
  body.addEventListener("input", showExamples);
  showExamples();
  const footer = el("input", { id: "f-tpl-footer", maxlength: "60", autocomplete: "off" });
  const buttons = el("textarea", { id: "f-tpl-buttons" });
  openDialog(t("newTemplate"), form([
    field("f-tpl-name", t("tplName"), name, t("tplNameHelp")),
    field("f-tpl-lang", t("tplLanguage"), language),
    field("f-tpl-cat", t("tplCategory"), category, t("tplCategoryHelp")),
    field("f-tpl-header", t("tplHeader"), header, t("tplHeaderHelp")),
    field("f-tpl-body", t("tplBody"), body, t("tplBodyHelp")),
    examplesField,
    field("f-tpl-footer", t("tplFooter"), footer),
    field("f-tpl-buttons", t("tplButtons"), buttons, t("tplButtonsHelp")),
  ], t("tplSubmit"), async () => {
    const vars = tplVars(body.value);
    if (vars.some((v) => !/^\d+$/.test(v))) throw new Error(t("tplNumbered"));
    const ex = examples.value.split("\n").map((s) => s.trim()).filter(Boolean);
    if (ex.length < vars.length) throw new Error(t("tplNeedExamples", { n: vars.length }));
    const components = [];
    if (header.value.trim()) components.push({ type: "HEADER", format: "TEXT", text: header.value.trim() });
    const main = { type: "BODY", text: body.value.trim() };
    if (vars.length) main.example = { body_text: [ex.slice(0, vars.length)] };
    components.push(main);
    if (footer.value.trim()) components.push({ type: "FOOTER", text: footer.value.trim() });
    const quick = buttons.value.split("\n").map((s) => s.trim()).filter(Boolean).slice(0, 10);
    if (quick.length) components.push({ type: "BUTTONS", buttons: quick.map((text) => ({ type: "QUICK_REPLY", text: text.slice(0, 25) })) });
    await api("POST", inst(i.id) + "/templates", { name: name.value.trim(), language: language.value, category: category.value, components });
    toast(t("tplSubmitted"));
    templatesDialog(i);
  }));
}

// Sends an approved template, asking for the values its variables, header media and link buttons need.
function templateTestDialog(i, tp) {
  const header = tplComponent(tp, "HEADER"), body = tplComponent(tp, "BODY"), buttons = tplComponent(tp, "BUTTONS");
  const to = el("input", { id: "f-tpl-to", inputmode: "tel", required: true, autocomplete: "off" });
  const fields = [];
  if (body && body.text) fields.push(el("p", { class: "tpl-preview" }, String(body.text)));
  fields.push(field("f-tpl-to", t("testTo"), to));
  const ask = (prefix, text) => tplVars(text).map((name, n) => {
    const input = el("input", { id: "f-tpl-" + prefix + n, required: true, autocomplete: "off" });
    fields.push(field("f-tpl-" + prefix + n, t("tplVar", { v: "{{" + name + "}}" }), input));
    return { name, input };
  });
  const format = header ? String(header.format || "TEXT").toUpperCase() : "";
  let media = null, headerVars = [];
  if (["IMAGE", "VIDEO", "DOCUMENT"].includes(format)) {
    media = el("input", { id: "f-tpl-media", type: "url", required: true, placeholder: "https://", autocomplete: "off" });
    fields.push(field("f-tpl-media", t("tplHeaderMedia"), media));
  } else if (header) headerVars = ask("h", header.text);
  const bodyVars = body ? ask("b", body.text) : [];
  const links = [];
  ((buttons && buttons.buttons) || []).forEach((b, n) => {
    if (String(b.type || "").toUpperCase() !== "URL" || !/\{\{/.test(b.url || "")) return;
    const input = el("input", { id: "f-tpl-u" + n, required: true, autocomplete: "off" });
    fields.push(field("f-tpl-u" + n, t("tplButtonVar", { n: n + 1 }), input));
    links.push({ index: String(n), input });
  });
  openDialog(t("tplTestTitle", { name: tp.name }), form(fields, t("send"), async () => {
    const components = [];
    if (media) {
      const kind = format.toLowerCase();
      components.push({ type: "header", parameters: [{ type: kind, [kind]: { link: media.value.trim() } }] });
    }
    if (headerVars.length) components.push({ type: "header", parameters: headerVars.map((v) => tplParam(v.name, v.input.value)) });
    if (bodyVars.length) components.push({ type: "body", parameters: bodyVars.map((v) => tplParam(v.name, v.input.value)) });
    for (const l of links) components.push({ type: "button", sub_type: "url", index: l.index, parameters: [{ type: "text", text: l.input.value }] });
    const res = await api("POST", inst(i.id) + "/messages/template",
      { to: to.value, name: tp.name, language: tp.language, components: components.length ? components : undefined });
    toast(t("tplSent", { to: shownPhone(res.to) }));
    templatesDialog(i);
  }));
}

// Numbers as the privacy setting shows them; group JIDs as they are.
function shownChat(c) { return c.includes("@") ? c : shownPhone(c); }

const KEY_EXPIRY_DAYS = [7, 30, 90, 365];

function newKeyDialog(i) {
  const name = el("input", { id: "f-key-name", required: true, maxlength: "80", autocomplete: "off" });
  const access = el("select", { id: "f-key-access" },
    el("option", { value: "read" }, t("accessRead")),
    el("option", { value: "send" }, t("accessSend")));
  const chats = el("textarea", { id: "f-key-chats", rows: "4", spellcheck: "false" });
  const days = el("select", { id: "f-key-expiry" },
    el("option", { value: "" }, t("keyNoExpiry")),
    ...KEY_EXPIRY_DAYS.map((d) => el("option", { value: String(d) }, t("keyExpiryDays", { n: String(d) }))));
  openDialog(t("newScopedKey"), form([
    field("f-key-name", t("keyName"), name, t("keyNameHelp")),
    field("f-key-access", t("keyAccess"), access, t("keyAccessHelp")),
    field("f-key-chats", t("keyChatsField"), chats, t("keyChatsHelp")),
    field("f-key-expiry", t("keyExpiry"), days, t("keyExpiryHelp")),
  ], t("create"), async () => {
    const list = chats.value.split(/[\s,;]+/).map((c) => c.trim()).filter(Boolean);
    const body = { name: name.value.trim(), access: access.value, chats: list };
    if (days.value) body.expiresAt = new Date(Date.now() + Number(days.value) * 86400000).toISOString();
    const res = await api("POST", inst(i.id) + "/keys", body);
    openDialog(t("newScopedKey"), el("p", { class: "notice" }, t("apiKeyOnce")), secretBox(res.apiKey),
      el("div", { class: "row" },
        el("button", { class: "primary", onclick: () => keysDialog(i) }, t("done"))));
  }));
}

function connectDialog(i) {
  if (i.provider === "cloud") { cloudDialog(i); return; }
  const tabQR = el("button", { type: "button", "aria-selected": "true" }, t("tabQR"));
  const tabPair = el("button", { type: "button", "aria-selected": "false" }, t("tabPair"));
  const tabCloud = el("button", { type: "button", "aria-selected": "false" }, t("tabCloud"));
  const area = el("div");
  const select = (which) => {
    tabQR.setAttribute("aria-selected", String(which === "qr"));
    tabPair.setAttribute("aria-selected", String(which === "pair"));
    tabCloud.setAttribute("aria-selected", String(which === "cloud"));
    stopDialogTimer();
    if (which === "qr") showQR(i, area);
    else if (which === "pair") showPair(i, area);
    else area.replaceChildren(el("p", { class: "muted small" }, t("cloudHelp")), cloudForm(i, area, null));
  };
  tabQR.addEventListener("click", () => select("qr"));
  tabPair.addEventListener("click", () => select("pair"));
  tabCloud.addEventListener("click", () => select("cloud"));
  openDialog(t("connectTitle", { id: i.id }), el("div", { class: "tabs", role: "tablist" }, tabQR, tabPair, tabCloud), area);
  select("qr");
}

// The Cloud API form: empty fields keep what is stored, so a new token can be sent alone.
function cloudForm(i, area, current) {
  const input = (id, attrs) => el("input", Object.assign({ id, autocomplete: "off", spellcheck: "false" }, attrs));
  const phoneId = input("f-cphone", { inputmode: "numeric", required: !current, pattern: "[0-9]{5,30}" });
  const waba = input("f-cwaba", { inputmode: "numeric", pattern: "[0-9]{5,30}" });
  const token = input("f-ctoken", { type: "password", autocomplete: "new-password", required: !current });
  const secret = input("f-csecret", { type: "password", autocomplete: "new-password", required: !current });
  const version = input("f-cver", { placeholder: "v23.0", pattern: "v[0-9]{1,2}\\.[0-9]" });
  if (current) {
    phoneId.value = current.phoneNumberId || "";
    waba.value = current.wabaId || "";
    token.placeholder = secret.placeholder = t("cloudKeep");
  }
  return form([
    field("f-cphone", t("cloudPhoneId"), phoneId, t("cloudPhoneIdHelp")),
    field("f-cwaba", t("cloudWaba"), waba),
    field("f-ctoken", t("cloudToken"), token, t("cloudTokenHelp")),
    field("f-csecret", t("cloudSecret"), secret, t("cloudSecretHelp")),
    field("f-cver", t("cloudVersion"), version, t("cloudVersionHelp")),
  ], t("save"), async () => {
    const res = await api("PUT", inst(i.id) + "/cloud", { phoneNumberId: phoneId.value.trim(), wabaId: waba.value.trim(),
      accessToken: token.value.trim(), appSecret: secret.value.trim(), graphVersion: version.value.trim() });
    area.replaceChildren(el("p", { class: "code" }, "✓"), el("p", {}, t("cloudSaved")), cloudHookout(res),
      el("button", { class: "primary", onclick: closeDialog }, t("done")));
    refresh();
  });
}

// What to paste in the Meta app.
function cloudHookout(cfg) {
  return el("div", {}, el("p", { class: "notice" }, t("cloudNext")),
    el("p", { class: "muted small" }, t("cloudCallback")), secretBox(cfg.webhookUrl || ""),
    el("p", { class: "muted small" }, t("cloudVerifyToken")), secretBox(cfg.verifyToken || ""));
}

async function cloudDialog(i) {
  let cfg;
  try { cfg = await api("GET", inst(i.id) + "/cloud"); } catch (e) { toast(e.message); return; }
  const area = el("div");
  const status = el("p", { class: "muted small" });
  const check = el("button", { type: "button", onclick: async () => {
    check.disabled = true;
    try { await api("POST", inst(i.id) + "/connect"); status.textContent = t("cloudChecked"); status.className = "text-ok small"; }
    catch (e) { status.textContent = e.message; status.className = "error"; }
    finally { check.disabled = false; refresh(); }
  } }, t("cloudCheck"));
  area.replaceChildren(
    facts(t("phone"), cfg.displayPhoneNumber || t("none"), t("cloudVerifiedName"), cfg.verifiedName || t("none"),
      t("cloudQuality"), cfg.qualityRating || t("none"), t("cloudLastError"), cfg.lastError || t("none")),
    el("div", { class: "row" }, check), status,
    cloudHookout(cfg),
    el("h3", {}, t("cloudSetup")),
    cloudForm(i, area, cfg));
  openDialog(t("cloudTitle", { id: i.id }), area);
}

function connected(area) {
  stopDialogTimer();
  area.replaceChildren(el("p", { class: "code" }, "✓"), el("p", {}, t("connectedOk")),
    el("button", { class: "primary", onclick: closeDialog }, t("done")));
  refresh();
}

async function showQR(i, area) {
  area.replaceChildren(el("p", { class: "muted" }, t("qrWaiting")));
  try { await api("POST", inst(i.id) + "/connect"); } catch (e) { area.replaceChildren(el("p", { class: "error" }, e.message)); return; }
  let hadCode = false;
  const tick = async () => {
    let q;
    try { q = await api("GET", inst(i.id) + "/qr"); } catch (e) { area.replaceChildren(el("p", { class: "error" }, e.message)); stopDialogTimer(); return; }
    if (q.status === "connected") return connected(area);
    if (q.code && typeof q.image === "string" && q.image.startsWith("data:image/png;base64,")) {
      hadCode = true;
      area.replaceChildren(el("p", { class: "muted" }, t("qrHelp")), el("div", { class: "qr" }, el("img", { src: q.image, alt: "QR code" })));
    } else if (hadCode && q.status === "disconnected") {
      stopDialogTimer();
      area.replaceChildren(el("p", {}, t("qrExpired")), el("button", { class: "primary", onclick: () => showQR(i, area) }, t("newCode")));
    }
  };
  await tick();
  if ($("dialog").open && !dialogTimer) dialogTimer = setInterval(tick, 2000);
}

function showPair(i, area) {
  const phone = el("input", { id: "f-phone", inputmode: "numeric", required: true, autocomplete: "off" });
  area.replaceChildren(form([field("f-phone", t("pairPhone"), phone, t("pairHelp"))], t("getCode"), async () => {
    const res = await api("POST", inst(i.id) + "/pair", { phone: phone.value });
    const code = String(res.code || "");
    area.replaceChildren(el("p", { class: "muted" }, t("pairCodeHelp")),
      el("p", { class: "code" }, code.length === 8 ? code.slice(0, 4) + "-" + code.slice(4) : code));
    dialogTimer = setInterval(async () => {
      try { const s = await api("GET", inst(i.id)); if (s.status === "connected") connected(area); } catch (_) { /* keep waiting */ }
    }, 2000);
  }));
  phone.focus();
}

function webhookDialog(i) {
  const url = el("input", { id: "f-url", type: "url", placeholder: "https://", autocomplete: "off", spellcheck: "false" });
  url.value = i.webhookUrl || "";
  const secret = el("input", { id: "f-secret", type: "password", autocomplete: "new-password", spellcheck: "false" });
  openDialog(t("webhookTitle", { id: i.id }), form([
    field("f-url", t("webhookUrlEdit"), url),
    field("f-secret", t("webhookSecret"), secret, t("webhookSecretHelp")),
  ], t("save"), async () => {
    const res = await api("PUT", inst(i.id) + "/webhook", { url: url.value.trim(), secret: secret.value });
    await refresh();
    if (res.secret) {
      openDialog(t("webhookTitle", { id: i.id }), el("p", { class: "notice" }, t("secretOnce")), secretBox(res.secret),
        el("button", { class: "primary", onclick: closeDialog }, t("done")));
    } else {
      closeDialog();
      toast(t("saved"));
    }
  }));
}

// failuresDialog(null) shows the failures of the global webhook.
async function failuresDialog(i) {
  const base = i ? inst(i.id) + "/webhook" : "/webhook";
  let data;
  try { data = await api("GET", base + "/failures?limit=100"); } catch (e) { toast(e.message); return; }
  const list = (data && data.failures) || [];
  const when = (v) => (v ? new Date(v).toLocaleString(lang) : "");
  const act = async (what) => {
    try {
      const res = await api("POST", base + "/failures/" + what);
      closeDialog();
      toast(what === "retry" ? t("whRequeued", { n: res.requeued }) : t("whDiscarded", { n: res.discarded }));
      if (i) refresh(); else render();
    } catch (e) { toast(e.message); }
  };
  openDialog(t("whFailuresTitle", { id: i ? i.id : t("globalWebhook") }),
    el("p", { class: "muted small" }, t("whFailuresHelp")),
    list.length ? el("ul", { class: "failures" }, ...list.map((f) =>
      el("li", {}, el("strong", {}, f.event), " · ", when(f.failedAt || f.createdAt), " · ", t("whAttempts", { n: f.attempts }),
        el("div", { class: "muted small" }, f.lastError)))) : el("p", {}, t("none")),
    el("div", { class: "row" },
      list.length ? el("button", { class: "primary", onclick: () => act("retry") }, t("whRetryAll")) : null,
      list.length ? el("button", { class: "danger", onclick: () => { if (window.confirm(t("whConfirmDiscard"))) act("discard"); } }, t("whDiscardAll")) : null,
      el("button", { onclick: closeDialog }, t("done"))));
}

// Automatic rejection of incoming calls, with an optional message to the caller.
function callsDialog(i) {
  const s = i.settings || { rejectCalls: false, rejectCallMessage: "" };
  const reject = el("input", { id: "f-reject", type: "checkbox" });
  reject.checked = !!s.rejectCalls;
  const message = el("textarea", { id: "f-reject-msg", rows: "3", maxlength: "1000" });
  message.value = s.rejectCallMessage || "";
  openDialog(t("callsTitle", { id: i.id }), form([
    el("div", { class: "check" }, reject, el("label", { for: "f-reject" }, t("rejectCalls"))),
    field("f-reject-msg", t("rejectCallMessage"), message, t("rejectCallMessageHelp")),
  ], t("save"), async () => {
    await api("PUT", inst(i.id) + "/settings", { rejectCalls: reject.checked, rejectCallMessage: message.value.trim() });
    await refresh();
    closeDialog();
    toast(t("saved"));
  }));
}

// Opt-out: the words people send to stop receiving messages, and the list of who asked.
function optChatText(c) {
  c = String(c || "");
  return c.endsWith("@s.whatsapp.net") ? shownPhone(c.split("@")[0]) : shownChat(c);
}
const wordLines = (v) => v.split(/\r?\n/).map((w) => w.trim()).filter(Boolean);

function optOutSettingsDialog(i) {
  const s = i.settings || {};
  const on = el("input", { id: "f-optout", type: "checkbox" });
  on.checked = !!s.optOut;
  const words = el("textarea", { id: "f-optout-words", rows: "4" });
  words.value = (s.optOutWords || []).join("\n");
  const reply = el("textarea", { id: "f-optout-reply", rows: "2", maxlength: "1000" });
  reply.value = s.optOutReply || "";
  const inWords = el("textarea", { id: "f-optin-words", rows: "2" });
  inWords.value = (s.optInWords || []).join("\n");
  const inReply = el("textarea", { id: "f-optin-reply", rows: "2", maxlength: "1000" });
  inReply.value = s.optInReply || "";
  openDialog(t("optOutTitle", { id: i.id }), form([
    el("div", { class: "check" }, on, el("label", { for: "f-optout" }, t("optOutListen"))),
    field("f-optout-words", t("optOutWords"), words, t("optOutWordsHelp")),
    field("f-optout-reply", t("optOutReply"), reply, t("optOutReplyHelp")),
    field("f-optin-words", t("optInWords"), inWords, t("optInWordsHelp")),
    field("f-optin-reply", t("optInReply"), inReply),
  ], t("save"), async () => {
    await api("PUT", inst(i.id) + "/settings", {
      optOut: on.checked, optOutWords: wordLines(words.value), optOutReply: reply.value.trim(),
      optInWords: wordLines(inWords.value), optInReply: inReply.value.trim(),
    });
    await refresh();
    closeDialog();
    toast(t("saved"));
  }));
}

async function optOutsDialog(i) {
  let data;
  try { data = await api("GET", inst(i.id) + "/optouts"); } catch (e) { toast(e.message); return; }
  const list = (data && data.optOuts) || [];
  const remove = async (o) => {
    if (!window.confirm(t("optOutConfirmRemove", { chat: optChatText(o.chat) }))) return;
    try { await api("DELETE", inst(i.id) + "/optouts/" + encodeURIComponent(o.chat)); toast(t("optOutRemoved")); optOutsDialog(i); } catch (e) { toast(e.message); }
  };
  const chat = el("input", { id: "f-optout-chat", inputmode: "tel", required: true, autocomplete: "off" });
  openDialog(t("optOutListTitle", { id: i.id }),
    el("p", { class: "muted small" }, t("optOutListHelp", { n: list.length })),
    list.length ? el("ul", { class: "failures" }, ...list.map((o) =>
      el("li", {},
        el("div", { class: "row tight" },
          el("strong", { class: "grow" }, optChatText(o.chat)),
          el("button", { class: "small-btn danger", onclick: () => remove(o) }, t("optOutRemoveBtn"))),
        el("div", { class: "muted small" },
          new Date(o.createdAt).toLocaleString(lang) + " · " +
          (o.source === "keyword" ? t("optOutByWord", { word: o.word || "—" }) : t("optOutByApi")))))) : el("p", {}, t("optOutEmpty")),
    form([field("f-optout-chat", t("optOutAdd"), chat, t("optOutAddHelp"))], t("optOutAddBtn"), async () => {
      await api("POST", inst(i.id) + "/optouts", { chat: chat.value.trim() });
      toast(t("optOutAdded"));
      optOutsDialog(i);
    }),
    el("div", { class: "row" }, el("button", { onclick: closeDialog }, t("done"))));
}

// The send log: what the API sent and what became of it. No message content is kept.
const SEND_STATUSES = ["sent", "delivered", "read", "played", "failed", "blocked"];
const sendBadge = (s) => (s === "read" || s === "played" ? "connected" : s === "delivered" ? "connecting" :
  s === "failed" || s === "blocked" ? "logged_out" : "disconnected");
let sendsCall = 0; // only the latest request may draw the dialog

async function sendsDialog(i, status = "", chat = "", before = "", shown = []) {
  const call = ++sendsCall;
  const q = new URLSearchParams({ limit: "50" });
  if (status) q.set("status", status);
  if (chat) q.set("chat", chat);
  if (before) q.set("before", before);
  let data;
  try { data = await api("GET", inst(i.id) + "/sends?" + q); } catch (e) { if (call === sendsCall) toast(e.message); return; }
  if (call !== sendsCall) return;
  const list = shown.concat((data && data.sends) || []);
  const filter = el("select", { "aria-label": t("sendsStatus"), onchange: () => sendsDialog(i, filter.value, number.value.trim()) },
    el("option", { value: "" }, t("sendsAll")),
    ...SEND_STATUSES.map((s) => el("option", { value: s, selected: s === status }, t("sendStatus_" + s))));
  const number = el("input", { id: "f-sends-chat", inputmode: "tel", autocomplete: "off", placeholder: t("sendsNumber") });
  number.value = chat;
  const search = el("form", { class: "row tight filter-row" }, filter, number, el("button", { type: "submit" }, t("sendsFilter")));
  search.addEventListener("submit", (ev) => { ev.preventDefault(); sendsDialog(i, filter.value, number.value.trim()); });
  openDialog(t("sendsTitle", { id: i.id }), search,
    list.length ? el("ul", { class: "failures" }, ...list.map((e) =>
      el("li", {},
        el("div", { class: "row tight" },
          el("strong", { class: "grow" }, optChatText(e.chat)),
          el("span", { class: "badge " + sendBadge(e.status) }, t("sendStatus_" + e.status))),
        el("div", { class: "muted small" },
          new Date(e.createdAt).toLocaleString(lang) + " · " + (e.kind || "—") + (e.source === "auto" ? " · " + t("sendsAuto") : "")),
        e.error ? el("div", { class: "small text-bad" }, e.error) : null))) : el("p", {}, t("sendsEmpty")),
    el("div", { class: "row" },
      data.next ? el("button", { onclick: () => sendsDialog(i, status, chat, data.next, list) }, t("tplMore")) : null,
      el("button", { onclick: closeDialog }, t("done"))));
}

// The profile of the instance's own number. Web mode: name, about and photo; Cloud API mode:
// about and the business details (the name is changed in WhatsApp Manager).
const readFile = (file) => new Promise((resolve, reject) => {
  const r = new FileReader();
  r.onload = () => resolve(r.result);
  r.onerror = () => reject(new Error(t("prPhotoRead")));
  r.readAsDataURL(file);
});

async function profileDialog(i) {
  let p;
  try { p = await api("GET", inst(i.id) + "/profile"); } catch (e) { toast(e.message); return; }
  const cloud = i.provider === "cloud";
  const b = p.business || {};
  const input = (id, value, max) => { const x = el("input", { id, maxlength: String(max), autocomplete: "off" }); x.value = value || ""; return x; };
  const name = input("f-pr-name", p.name, 25);
  const about = input("f-pr-about", p.about, 139);
  const desc = el("textarea", { id: "f-pr-desc", rows: "3", maxlength: "512" });
  desc.value = b.description || "";
  const address = input("f-pr-address", b.address, 256);
  const email = input("f-pr-email", b.email, 128);
  const sites = el("textarea", { id: "f-pr-sites", rows: "2" });
  sites.value = (b.websites || []).join("\n");
  const vertical = input("f-pr-vertical", b.vertical, 32);
  const photo = el("input", { id: "f-pr-photo", type: "file", accept: "image/jpeg,image/png" });
  const fields = cloud ? [
    el("p", { class: "muted small" }, t("prCloudName", { name: p.name || "—" })),
    field("f-pr-about", t("prAbout"), about),
    field("f-pr-desc", t("prDescription"), desc),
    field("f-pr-address", t("prAddress"), address),
    field("f-pr-email", t("prEmail"), email),
    field("f-pr-sites", t("prWebsites"), sites, t("prWebsitesHelp")),
    field("f-pr-vertical", t("prVertical"), vertical, t("prVerticalHelp")),
  ] : [
    field("f-pr-name", t("prName"), name, t("prNameHelp")),
    field("f-pr-about", t("prAbout"), about, t("prAboutHelp")),
    field("f-pr-photo", t("prPhoto"), photo, t("prPhotoHelp")),
    b.categories ? el("p", { class: "muted small" }, t("prWebBusiness")) : null,
  ];
  openDialog(t("prTitle", { id: i.id }), form(fields, t("save"), async () => {
    const body = {};
    if (!cloud && name.value.trim() !== (p.name || "")) body.name = name.value.trim();
    if (about.value !== (p.about || "")) body.about = about.value;
    if (cloud) {
      if (desc.value.trim() !== (b.description || "")) body.description = desc.value.trim();
      if (address.value.trim() !== (b.address || "")) body.address = address.value.trim();
      if (email.value.trim() !== (b.email || "")) body.email = email.value.trim();
      const list = wordLines(sites.value);
      if (list.join("\n") !== (b.websites || []).join("\n")) body.websites = list;
      if (vertical.value.trim().toUpperCase() !== (b.vertical || "")) body.vertical = vertical.value.trim().toUpperCase();
    }
    const file = photo.files && photo.files[0];
    if (!Object.keys(body).length && !file) throw new Error(t("prNothing"));
    if (Object.keys(body).length) await api("PUT", inst(i.id) + "/profile", body);
    if (file) await api("PUT", inst(i.id) + "/profile/photo", { base64: await readFile(file) });
    closeDialog();
    toast(t("saved"));
    refresh();
  }));
}

// A text status (24-hour story) on a colored background.
const STATUS_FONTS = [0, 1, 2, 6, 7, 8, 9, 10];

function statusDialog(i) {
  const text = el("textarea", { id: "f-st-text", rows: "3", maxlength: "700", required: true });
  const color = el("input", { id: "f-st-color", type: "color", value: "#1e3a5f" });
  const font = el("select", { id: "f-st-font" }, ...STATUS_FONTS.map((n) => el("option", { value: String(n) }, t("statusFont_" + n))));
  openDialog(t("statusTitle", { id: i.id }),
    el("p", { class: "muted small" }, t("statusHelp")),
    form([
      field("f-st-text", t("statusText"), text),
      field("f-st-color", t("statusColor"), color),
      field("f-st-font", t("statusFont"), font),
    ], t("statusPost"), async () => {
      const res = await api("POST", inst(i.id) + "/status", { type: "text", text: text.value.trim(), backgroundColor: color.value, font: Number(font.value) });
      refresh();
      const del = el("button", { class: "danger", onclick: async () => {
        del.disabled = true;
        try { await api("DELETE", inst(i.id) + "/status/" + encodeURIComponent(res.id)); closeDialog(); toast(t("statusDeleted")); } catch (e) { toast(e.message); del.disabled = false; }
      } }, t("statusDelete"));
      openDialog(t("statusTitle", { id: i.id }), el("p", {}, t("statusPosted")),
        el("div", { class: "row" }, del, el("button", { onclick: closeDialog }, t("done"))));
    }));
}

// Privacy settings: each select offers the values WhatsApp accepts for that setting.
const PRIVACY_FIELDS = [
  ["lastSeen", ["all", "contacts", "contact_blacklist", "none"]],
  ["online", ["all", "match_last_seen"]],
  ["profilePhoto", ["all", "contacts", "contact_blacklist", "none"]],
  ["about", ["all", "contacts", "contact_blacklist", "none"]],
  ["readReceipts", ["all", "none"]],
  ["groupAdd", ["all", "contacts", "contact_blacklist", "none"]],
  ["callAdd", ["all", "known"]],
];

// Settings whose values read differently from "everyone / my contacts / nobody".
const PRIVACY_OWN_WORDS = ["online", "readReceipts", "callAdd"];

async function privacyDialog(i) {
  let p;
  try { p = await api("GET", inst(i.id) + "/privacy"); } catch (e) { toast(e.message); return; }
  const selects = PRIVACY_FIELDS.map(([name, values]) => {
    const s = el("select", { id: "f-pv-" + name },
      ...values.map((v) => el("option", { value: v, selected: p[name] === v }, t("pvValue_" + (PRIVACY_OWN_WORDS.includes(name) ? name + "_" : "") + v))));
    return [name, s];
  });
  openDialog(t("pvTitle", { id: i.id }),
    el("p", { class: "muted small" }, t("pvHelp")),
    form(selects.map(([name, s]) => field("f-pv-" + name, t("pvField_" + name), s)), t("save"), async () => {
      const body = {};
      for (const [name, s] of selects) if (s.value !== (p[name] || "")) body[name] = s.value;
      if (!Object.keys(body).length) throw new Error(t("prNothing"));
      await api("PUT", inst(i.id) + "/privacy", body);
      closeDialog();
      toast(t("saved"));
    }));
}

async function blockedDialog(i) {
  let data;
  try { data = await api("GET", inst(i.id) + "/blocklist"); } catch (e) { toast(e.message); return; }
  const list = (data && data.blocked) || [];
  const shown = (b) => optChatText(b.chatPn || b.chat);
  const unblock = async (b) => {
    if (!window.confirm(t("blkConfirmUnblock", { chat: shown(b) }))) return;
    try { await api("DELETE", inst(i.id) + "/blocklist/" + encodeURIComponent(b.chatPn || b.chat)); toast(t("blkUnblocked")); blockedDialog(i); } catch (e) { toast(e.message); }
  };
  const chat = el("input", { id: "f-blk-chat", inputmode: "tel", required: true, autocomplete: "off" });
  openDialog(t("blkTitle", { id: i.id }),
    el("p", { class: "muted small" }, t("blkHelp", { n: list.length })),
    list.length ? el("ul", { class: "failures" }, ...list.map((b) =>
      el("li", {},
        el("div", { class: "row tight" },
          el("strong", { class: "grow" }, shown(b)),
          el("button", { class: "small-btn danger", onclick: () => unblock(b) }, t("blkUnblockBtn")))))) : el("p", {}, t("blkEmpty")),
    form([field("f-blk-chat", t("blkAdd"), chat, t("blkAddHelp"))], t("blkAddBtn"), async () => {
      if (!window.confirm(t("blkConfirmBlock", { chat: formatPhone(chat.value) }))) return;
      await api("PUT", inst(i.id) + "/blocklist/" + encodeURIComponent(chat.value.trim()));
      toast(t("blkBlocked"));
      blockedDialog(i);
    }),
    el("div", { class: "row" }, el("button", { onclick: closeDialog }, t("done"))));
}

function testDialog(i) {
  const to = el("input", { id: "f-to", inputmode: "tel", required: true, autocomplete: "off" });
  const preview = el("p", { class: "muted small" }, t("phoneHint"));
  to.addEventListener("input", () => { preview.textContent = to.value.trim() ? formatPhone(to.value) : t("phoneHint"); });
  const text = el("textarea", { id: "f-text", required: true, maxlength: "4096" });
  text.value = t("testDefault");
  openDialog(t("testTitle", { id: i.id }), form([
    field("f-to", t("testTo"), to), preview,
    field("f-text", t("testText"), text),
  ], t("send"), async () => {
    const res = await api("POST", inst(i.id) + "/messages/text", { to: to.value, text: text.value });
    closeDialog();
    toast(t("sentTo", { to: shownPhone(res.to) }));
    refresh();
  }));
}

async function unlink(i) {
  if (!window.confirm(t(i.provider === "cloud" ? "confirmUnlinkCloud" : "confirmUnlink", { id: i.id }))) return;
  try { await api("POST", inst(i.id) + "/logout"); toast(t("unlinked")); } catch (e) { toast(e.message); }
  refresh();
}

function removeDialog(i) {
  const typed = el("input", { id: "f-confirm", autocomplete: "off", spellcheck: "false" });
  openDialog(t("remove") + " " + i.id, el("p", {}, t("confirmDelete", { id: i.id })), form([
    field("f-confirm", t("typeToConfirm", { id: i.id }), typed),
  ], t("remove"), async () => {
    if (typed.value.trim() !== i.id) throw new Error(t("typeToConfirm", { id: i.id }));
    await api("DELETE", inst(i.id));
    closeDialog();
    toast(t("deleted"));
    location.hash = "#/instances";
    refresh();
  }));
}

// ── Start ────────────────────────────────────────────────────────────────────
async function start() {
  try { cfg = await (await fetch("config.json", { cache: "no-store" })).json(); } catch (_) { /* defaults */ }
  const saved = store("local", "get", LANG_STORE);
  const browser = (navigator.language || "").toLowerCase().startsWith("pt") ? "pt-BR" : "";
  lang = window.I18N[saved] ? saved : window.I18N[cfg.defaultLanguage] ? cfg.defaultLanguage : browser || "en";
  privacy = store("local", "get", PRIVACY_STORE) !== "off";
  $("version").textContent = cfg.version ? "v" + cfg.version : "";
  applyTexts();

  $("lang").addEventListener("change", (e) => {
    lang = e.target.value;
    store("local", "set", LANG_STORE, lang);
    applyTexts();
    render();
  });
  $("logout").addEventListener("click", () => signOut(""));
  $("new-instance").addEventListener("click", createDialog);
  // The list refreshes by itself every few seconds, so a click must show that it did something.
  $("refresh").addEventListener("click", async () => {
    const b = $("refresh");
    if (b.disabled) return;
    b.disabled = true;
    b.classList.add("spinning");
    const started = Date.now();
    const ok = await refresh();
    setTimeout(() => { b.classList.remove("spinning"); b.disabled = false; }, Math.max(0, 500 - (Date.now() - started)));
    if (ok) toast(t("refreshed"));
  });
  $("search").addEventListener("input", renderList);
  $("filter").addEventListener("change", renderList);
  $("select-mode").addEventListener("click", () => { selectMode = !selectMode; if (!selectMode) selected.clear(); renderList(); });
  $("bulk-cancel").addEventListener("click", () => { selectMode = false; selected.clear(); renderList(); });
  $("bulk-all").addEventListener("click", () => { for (const i of visibleInstances()) selected.add(i.id); renderList(); });
  $("bulk-unlink").addEventListener("click", bulkUnlink);
  $("bulk-delete").addEventListener("click", bulkDelete);
  $("privacy").addEventListener("click", () => {
    privacy = !privacy;
    store("local", "set", PRIVACY_STORE, privacy ? "on" : "off");
    applyTexts();
    render();
    loadPhotos();
  });
  for (const b of document.querySelectorAll("button.sort")) {
    b.addEventListener("click", () => {
      sortBy = sortBy.key === b.dataset.sort ? { key: sortBy.key, dir: -sortBy.dir } : { key: b.dataset.sort, dir: 1 };
      renderList();
    });
  }
  window.addEventListener("hashchange", render);
  $("dialog").addEventListener("close", stopDialogTimer);
  $("login-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const err = $("login-error");
    err.hidden = true;
    try { await signIn($("admin-key").value.trim()); } catch (e) { adminKey = ""; err.textContent = e.message; err.hidden = false; }
  });

  const key = store("session", "get", KEY_STORE);
  if (key) {
    try { await signIn(key); return; } catch (_) { store("session", "del", KEY_STORE); }
  }
  signOut("");
}

document.addEventListener("DOMContentLoaded", start);
