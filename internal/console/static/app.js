"use strict";

const $ = (sel, root = document) => root.querySelector(sel);
const el = (tag, props = {}, ...children) => {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (k in e && typeof v !== "string") e[k] = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children.flat(3)) {
    if (c === undefined || c === null || c === false || c === "") continue;
    e.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return e;
};
const enc = encodeURIComponent;

const bytes = (n) => {
  if (!n) return "0 B";
  const u = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i ? n.toFixed(1) : String(n)) + " " + u[i];
};
const when = (t) => {
  if (!t) return el("span", { class: "faint" }, "—");
  const d = new Date(t);
  if (isNaN(d) || d.getFullYear() < 2000) return el("span", { class: "faint" }, "—");
  const s = (Date.now() - d) / 1000;
  const rel = Math.abs(s) < 60 ? "just now"
    : s < 0 ? "in " + span(-s)
    : span(s) + " ago";
  return el("time", { datetime: d.toISOString(), title: d.toLocaleString() }, rel);
};
function span(s) {
  const m = s / 60, h = m / 60, d = h / 24;
  if (m < 60) return Math.round(m) + " min";
  if (h < 48) return Math.round(h) + " h";
  if (d < 60) return Math.round(d) + " days";
  return Math.round(d / 30) + " months";
}

const SVGNS = "http://www.w3.org/2000/svg";
const ICONS = {
  doc: ["M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z", "M14 3v5h5"],
  key: ["c:8,15,4", "M11 12l9-9M17 6l3 3M14 9l2 2"],
  clock: ["c:12,12,9", "M12 7v5l3 2"],
  ban: ["c:12,12,9", "M5.6 5.6l12.8 12.8"],
  check: ["M5 12.5l4.5 4.5L19 7.5"],
  x: ["M6 6l12 12M18 6L6 18"],
  dots: ["c:5,12,1.4", "c:12,12,1.4", "c:19,12,1.4"],
  copy: ["M9 9h10a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1V10a1 1 0 0 1 1-1z", "M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1"],
  chevron: ["M9 6l6 6-6 6"],
  chevronLeft: ["M15 6l-6 6 6 6"],
  info: ["c:12,12,9", "M12 11v5M12 8h.01"],
  search: ["c:11,11,7", "M20 20l-3.5-3.5"],
  folderLock: ["M20 10V8a2 2 0 0 0-2-2h-6l-2-2H5a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h6", "M14.5 16h6a.5.5 0 0 1 .5.5v3.5a.5.5 0 0 1-.5.5h-6a.5.5 0 0 1-.5-.5v-3.5a.5.5 0 0 1 .5-.5z", "M15.5 16v-1.5a2 2 0 0 1 4 0V16"],
  folder: ["M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"],
  archive: ["M3.5 4h17a.5.5 0 0 1 .5.5v3a.5.5 0 0 1-.5.5h-17a.5.5 0 0 1-.5-.5v-3a.5.5 0 0 1 .5-.5z", "M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8", "M10 12h4"],
  user: ["c:12,8,4", "M4 21a8 8 0 0 1 16 0"],
  users: ["c:9,8,3.5", "M2.5 20a6.5 6.5 0 0 1 13 0", "M16 4.5a3.5 3.5 0 0 1 0 7M18 14a6.5 6.5 0 0 1 3.5 6"],
  userPlus: ["c:9,8,4", "M2 21a7 7 0 0 1 14 0", "M19 8v6M16 11h6"],
  monitor: ["M4 4h16a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1z", "M8 20h8M12 16v4"],
  shield: ["M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"],
  plus: ["M12 5v14M5 12h14"],
  drive: ["M3 13h18v6a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z", "M3 13l3-8h12l3 8", "M7 17h.01M11 17h.01"],
  trash: ["M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"],
  arrowRight: ["M5 12h14M13 6l6 6-6 6"],
  download: ["M12 4v12M7 11l5 5 5-5M5 20h14"],
  refresh: ["M20 11a8 8 0 1 0-2.3 5.7", "M20 4v7h-7"],
  external: ["M14 4h6v6M20 4l-9 9", "M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"],
  file: ["M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z", "M14 3v5h5"],
};
function icon(name, size = 16) {
  const svg = document.createElementNS(SVGNS, "svg");
  for (const [k, v] of Object.entries({ viewBox: "0 0 24 24", width: size, height: size, fill: "none", stroke: "currentColor", "stroke-width": 1.8,
    "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true", focusable: "false", class: "icon" })) svg.setAttribute(k, v);
  for (const d of ICONS[name] || []) {
    let shape;
    if (d.startsWith("c:")) {
      const [cx, cy, r] = d.slice(2).split(",");
      shape = document.createElementNS(SVGNS, "circle");
      shape.setAttribute("cx", cx); shape.setAttribute("cy", cy); shape.setAttribute("r", r);
    } else {
      shape = document.createElementNS(SVGNS, "path");
      shape.setAttribute("d", d);
    }
    svg.append(shape);
  }
  return svg;
}
const exactTime = (t) => {
  const d = new Date(t);
  if (!t || isNaN(d)) return el("span", { class: "faint" }, "—");
  return el("span", { class: "exact-time" }, el("span", {}, d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "long" }), " ", el("span", { class: "hint" }, "(", when(t), ")")),
    el("span", { class: "mono faint" }, d.toISOString()));
};
function copyButton(value, label = "Copy") {
  const b = el("button", { type: "button", class: "icon-btn copy-btn", "aria-label": label, title: label }, icon("copy"));
  b.addEventListener("click", async () => {
    try { await navigator.clipboard.writeText(value); b.replaceChildren(icon("check")); b.setAttribute("aria-label", "Copied"); toast("Copied to the clipboard"); }
    catch { toast("Copy failed: select the text and copy it manually", true); }
    setTimeout(() => { if (b.isConnected) { b.replaceChildren(icon("copy")); b.setAttribute("aria-label", label); } }, 1500);
  });
  return b;
}

let openMenu = null;
function closeMenu(refocus = false) {
  if (!openMenu) return;
  const { menu, btn } = openMenu;
  openMenu = null;
  menu.remove();
  btn.setAttribute("aria-expanded", "false");
  if (refocus && btn.isConnected) btn.focus();
}
document.addEventListener("mousedown", (e) => { if (openMenu && !openMenu.menu.contains(e.target) && !openMenu.btn.contains(e.target)) closeMenu(); });
window.addEventListener("resize", () => closeMenu());
document.addEventListener("scroll", (e) => { if (openMenu && !openMenu.menu.contains(e.target)) closeMenu(); }, true);
function rowMenu(label, items) {
  const btn = el("button", { type: "button", class: "icon-btn menu-btn", "aria-haspopup": "menu", "aria-expanded": "false", "aria-label": label, title: "Actions" }, icon("dots", 18));
  const open = (last = false) => {
    closeMenu();
    const buttons = items.filter(Boolean).map((it) => {
      const b = el("button", { type: "button", role: "menuitem", tabindex: "-1", class: "menu-item" + (it.danger ? " danger" : "") }, it.icon ? icon(it.icon) : "", it.label);
      b.addEventListener("click", async () => {
        closeMenu(true);
        const row = btn.closest("tr, li");
        let p;
        try { p = it.onSelect(); } catch (err) { p = Promise.reject(err); }
        if (!(p && p.then)) return;
        btn.disabled = true; btn.setAttribute("aria-busy", "true"); row?.classList.add("row-busy");
        try { await p; }
        catch (err) { toast(err.message, true); }
        finally {
          btn.disabled = false; btn.removeAttribute("aria-busy"); row?.classList.remove("row-busy");
          if (btn.isConnected && (document.activeElement === document.body || !document.activeElement)) btn.focus();
        }
      });
      return b;
    });
    const menu = el("div", { class: "menu", role: "menu", "aria-label": label }, buttons);
    menu.addEventListener("keydown", (e) => {
      const i = buttons.indexOf(document.activeElement);
      const to = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: buttons.length - 1 }[e.key];
      if (to !== undefined) { e.preventDefault(); buttons[(to + buttons.length) % buttons.length].focus(); }
      else if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); e.stopPropagation(); closeMenu(true); }
    });
    document.body.append(menu);
    const r = btn.getBoundingClientRect(), mw = menu.offsetWidth, mh = menu.offsetHeight;
    const top = r.bottom + 4 + mh > window.innerHeight - 8 ? r.top - 4 - mh : r.bottom + 4;
    menu.style.top = Math.max(8, top) + "px";
    menu.style.left = Math.max(8, Math.min(r.right - mw, window.innerWidth - mw - 8)) + "px";
    btn.setAttribute("aria-expanded", "true");
    openMenu = { menu, btn };
    buttons[last ? buttons.length - 1 : 0]?.focus();
  };
  btn.addEventListener("click", () => (openMenu && openMenu.btn === btn ? closeMenu(true) : open()));
  btn.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); open(e.key === "ArrowUp"); }
  });
  return btn;
}

const badge = (text, kind = "neutral") => el("span", { class: "badge " + kind }, text);
const roleName = (r) => (r === "lead" ? "Owner" : r[0].toUpperCase() + r.slice(1));
const roleBadge = (r) => badge(roleName(r), { lead: "accent", operator: "neutral", viewer: "outline" }[r] || "neutral");
let me = { username: "", admin: false };
const isAdmin = () => me.admin;

let toastTimer;
function toast(msg, isError = false) {
  const t = $("#toast");
  t.textContent = msg;
  t.className = "toast" + (isError ? " error" : "");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.add("hidden"), isError ? 7000 : 4000);
}

function openDialog({ title, body, content = [], actions, role, initial, cls = "" }) {
  closeMenu();
  const prev = document.activeElement;
  const id = "dlg-" + Math.random().toString(36).slice(2, 8);
  const d = el("dialog", { class: ("dialog " + cls).trim(), role, "aria-labelledby": id + "-t", "aria-describedby": body ? id + "-b" : undefined },
    el("h2", { id: id + "-t" }, title),
    body ? el("p", { id: id + "-b", class: "dialog-body" }, body) : "",
    content,
    el("div", { class: "dialog-actions" }, actions));
  d.addEventListener("close", () => { d.remove(); if (prev && prev.isConnected && prev.focus) prev.focus(); });
  let downOutside = false;
  const outside = (e) => { const r = d.getBoundingClientRect(); return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom; };
  d.addEventListener("mousedown", (e) => { downOutside = e.target === d && outside(e); });
  d.addEventListener("click", (e) => { if (downOutside && e.target === d && outside(e) && !d.dataset.busy) d.close(); downOutside = false; });
  d.addEventListener("cancel", (e) => { if (d.dataset.busy) e.preventDefault(); });
  document.body.append(d);
  d.showModal();
  (initial ? initial() : $("button", d))?.focus();
  return d;
}

function confirmDanger({ title, body, confirmLabel, typeToConfirm = "", danger = true }) {
  return new Promise((resolve) => {
    let result = false;
    const input = typeToConfirm ? el("input", { autocomplete: "off", spellcheck: "false", "aria-label": "Type " + typeToConfirm + " to confirm" }) : null;
    const ok = el("button", { type: "button", class: danger ? "danger-solid" : "primary" }, confirmLabel);
    const cancel = el("button", { type: "button", class: "secondary" }, "Cancel");
    const d = openDialog({
      title, body, role: "alertdialog",
      content: input ? [el("p", { class: "confirm-label" }, "Type ", el("code", {}, typeToConfirm), " to confirm"), input] : [],
      actions: [cancel, ok],
      initial: () => input || cancel,
    });
    if (input) {
      ok.disabled = true;
      input.addEventListener("input", () => { ok.disabled = input.value.trim() !== typeToConfirm; });
      input.addEventListener("keydown", (e) => { if (e.key === "Enter" && !ok.disabled) { e.preventDefault(); ok.click(); } });
    }
    ok.addEventListener("click", () => { result = true; d.close(); });
    cancel.addEventListener("click", () => d.close());
    d.addEventListener("close", () => resolve(result));
  });
}

function formDialog({ title, body, fields, submitLabel, onSubmit }) {
  const inputs = {};
  const rows = fields.map((f) => {
    const fid = "f-" + Math.random().toString(36).slice(2, 8);
    let input;
    if (f.type === "checkbox") {
      input = el("input", { id: fid, name: f.name, type: "checkbox", checked: !!f.value, "aria-describedby": f.hint ? fid + "-h" : undefined });
      inputs[f.name] = input;
      return el("div", { class: "field" }, el("label", { class: "check", for: fid }, input, f.label), f.hint ? el("span", { id: fid + "-h", class: "hint" }, f.hint) : "");
    }
    if (f.type === "select") {
      input = el("select", { id: fid, name: f.name, required: f.required },
        ...(f.options || []).map((o) => el("option", { value: typeof o === "string" ? o : o.value }, typeof o === "string" ? o : o.label)));
      if (f.value !== undefined) input.value = f.value;
    } else {
      input = el("input", { id: fid, name: f.name, type: f.type || "text", required: f.required, pattern: f.pattern,
        min: f.min, max: f.max, maxlength: f.maxlength, value: f.value ?? "", autocomplete: "off",
        "aria-describedby": f.hint ? fid + "-h" : undefined });
    }
    inputs[f.name] = input;
    return el("div", { class: "field" }, el("label", { for: fid }, f.label), input, f.hint ? el("span", { id: fid + "-h", class: "hint" }, f.hint) : "");
  });
  const err = el("p", { class: "msg error hidden", role: "alert" });
  const ok = el("button", { type: "button", class: "primary" }, submitLabel);
  const cancel = el("button", { type: "button", class: "secondary" }, "Cancel");
  const form = el("form", { class: "stack" }, rows, err);
  const d = openDialog({ title, body, content: form, actions: [cancel, ok], initial: () => Object.values(inputs)[0] });
  ok.addEventListener("click", () => form.requestSubmit());
  for (const i of Object.values(inputs)) i.addEventListener("keydown", (e) => { if (e.key === "Enter" && i.tagName === "INPUT") { e.preventDefault(); form.requestSubmit(); } });
  cancel.addEventListener("click", () => d.close());
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!form.reportValidity()) return;
    const values = Object.fromEntries(Object.entries(inputs).map(([k, i]) => [k, i.type === "checkbox" ? i.checked : i.value.trim()]));
    ok.disabled = true; ok.setAttribute("aria-busy", "true"); d.dataset.busy = "1";
    try { await onSubmit(values); delete d.dataset.busy; d.close(); }
    catch (ex) { err.textContent = ex.message; err.classList.remove("hidden"); }
    finally { delete d.dataset.busy; ok.disabled = false; ok.removeAttribute("aria-busy"); }
  });
}

function secretDialog({ title, value, note }) {
  const field = el("input", { class: "mono", readonly: true, value, "aria-label": title });
  const copy = el("button", { type: "button", class: "secondary" }, "Copy");
  const done = el("button", { type: "button", class: "primary" }, "I've saved it");
  copy.addEventListener("click", async () => {
    try { await navigator.clipboard.writeText(value); copy.textContent = "Copied"; }
    catch { field.select(); toast("Copy failed: the value is selected, copy it manually", true); }
  });
  const d = openDialog({ title, body: note, content: el("div", { class: "secret-row" }, field, copy), actions: [done], initial: () => copy });
  done.addEventListener("click", () => d.close());
}

let touring = false;
let sample = null;
async function api(method, path, body) {
  if (touring) {
    if (method !== "GET") throw new Error("Not available during the tour: this is sample data.");
    const key = sample && Object.hasOwn(sample, path) ? path : path.split("?")[0];
    if (!sample || !Object.hasOwn(sample, key)) throw new Error("Not part of the tour.");
    return structuredClone(sample[key]);
  }
  const opts = { method, headers: {}, credentials: "same-origin" };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  const res = await fetch("/console/api/" + path, opts);
  let data = null;
  try { data = await res.json(); } catch {  }
  if (res.status === 401 && path !== "login" && path !== "setup") { showAuth("login"); throw new Error("Your session ended. Sign in again."); }
  if (res.status === 403 && data && data.error === "password change required") { showAuth("password"); throw new Error(data.error); }
  if (!res.ok) throw new Error((data && data.error) || res.statusText);
  return data;
}

const cache = {};
let cacheEpoch = 0, cacheSample = null;
function setSampleMode(on) {
  touring = on;
  sample = on ? sampleData() : null;
  cacheEpoch++;
  cacheSample = null;
  for (const k of Object.keys(cache)) delete cache[k];
  for (const c of document.querySelectorAll("[data-count]")) c.textContent = "";
  document.body.classList.toggle("touring", on);
  $("#sample-banner").replaceChildren(on ? el("span", { class: "sample-pill" }, icon("info", 14), "Sample data — tour in progress") : "");
}
async function load(...names) {
  const paths = { operators: "users", engagements: "engagements", teams: "teams", audit: "audit", metrics: "metrics", directory: "directory" };
  const epoch = cacheEpoch, mode = touring;
  const got = await Promise.all(names.map((n) => api("GET", paths[n])));
  if (epoch !== cacheEpoch || mode !== touring) throw new Error("The data changed while loading. Try again.");
  if (cacheSample !== null && cacheSample !== mode) {
    for (const k of Object.keys(cache)) delete cache[k];
    console.error("cache self-check failed: sample and real data were about to mix");
    throw new Error("The data changed while loading. Try again.");
  }
  cacheSample = mode;
  names.forEach((n, i) => { cache[n] = got[i]; });
  if (cache.directory && !isAdmin()) {
    cache.operators = cache.directory.users;
    cache.teams = cache.directory.teams;
  }
  updateCounts();
}
function updateCounts() {
  const set = (k, n) => { const c = $(`[data-count="${k}"]`); if (c) c.textContent = n === undefined ? "" : String(n); };
  if (cache.engagements) set("engagements", cache.engagements.filter((e) => (e.state || "active") === "active").length);
  if (cache.operators) set("users", cache.operators.filter((o) => !o.revoked).length);
  if (cache.teams) set("teams", cache.teams.length);
}
const metricsOf = (id) => (cache.metrics?.engagements || []).find((m) => m.id === id) || {};

const AUTH_PATHS = { setup: "setup", login: "login", password: "change-password" };
const AUTH_TITLES = { setup: "Set up", login: "Sign in", password: "Choose your password" };
const here = () => location.pathname + location.search;
const isAuthPath = (p) => /^\/(login|setup|change-password)(\?|\/|$)/.test(p);
function nextPath() {
  const next = isAuthPath(location.pathname) ? new URLSearchParams(location.search).get("next") || "" : here();
  return /^\/[a-z]/.test(next) && !isAuthPath(next) && !next.startsWith("/console/") ? next : "";
}
function showAuth(view, keepNext = true) {
  const next = keepNext ? nextPath() : "";
  history.replaceState(null, "", "/" + AUTH_PATHS[view] + (next ? "?next=" + enc(next) : ""));
  document.title = AUTH_TITLES[view] + " · ShadowSync Console";
  $("#shell").classList.add("hidden");
  $("#auth").classList.remove("hidden");
  for (const v of ["setup", "login", "password"]) $("#view-" + v).classList.toggle("hidden", v !== view);
  if (view === "password") {
    for (const id of ["p-new", "p-rep"]) $("#" + id).minLength = pwPolicy().min_length;
    $("#p-new").placeholder = pwRules().replace(/^a/, "A");
  }
  const remembered = view === "login" && prefillLogin();
  (remembered ? $("#l-pw") : $("#view-" + view + " input:not([value])"))?.focus();
}
const LOGIN_USER_KEY = "ss-login-user";
function prefillLogin() {
  let u = "";
  try { u = localStorage.getItem(LOGIN_USER_KEY) || ""; } catch {  }
  if (!u) return false;
  $("#l-user").value = u;
  return true;
}
function rememberLogin(user) {
  try { if (user) localStorage.setItem(LOGIN_USER_KEY, user); } catch {  }
}
function showShell() {
  $("#auth").classList.add("hidden");
  $("#shell").classList.remove("hidden");
}
const formValues = (form) => Object.fromEntries(new FormData(form).entries());
function formError(form, msg) {
  const m = $(".msg.error", form);
  m.textContent = msg || "";
  m.classList.toggle("hidden", !msg);
}

let authBusy = false;
$("#login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  if (authBusy) return;
  formError(e.target);
  const btn = $("button[type=submit]", e.target);
  authBusy = true; btn.setAttribute("aria-busy", "true");
  try {
    const d = formValues(e.target);
    const me = await api("POST", "login", { username: d.username, password: d.password });
    rememberLogin(d.username);
    e.target.reset();
    await boot(me);
  } catch (err) { formError(e.target, err.message); }
  finally { authBusy = false; btn.removeAttribute("aria-busy"); }
});

async function changePassword(form) {
  const d = formValues(form);
  if (d.new !== d.repeat) throw new Error("The new passwords don't match.");
  await api("POST", "password", { current: d.current, new: d.new });
  form.reset();
}
$("#password-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  formError(e.target);
  try { await changePassword(e.target); toast("Password changed. Sign in with the new password."); showAuth("login"); }
  catch (err) { formError(e.target, err.message); }
});

$("#setup-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  formError(e.target);
  const d = formValues(e.target);
  if (d.new !== d.repeat) return formError(e.target, "The passwords don't match.");
  try {
    const r = await api("POST", "setup", { code: d.code.trim(), username: d.username.trim(), password: d.new });
    e.target.reset();
    toast("Admin account created. Welcome!");
    await boot(r);
  } catch (err) { formError(e.target, err.message); }
});

for (const b of document.querySelectorAll(".reveal")) {
  b.addEventListener("click", () => {
    const input = b.parentElement.querySelector("input");
    const show = input.type === "password";
    input.type = show ? "text" : "password";
    b.setAttribute("aria-pressed", String(show));
    b.setAttribute("aria-label", show ? "Hide password" : "Show password");
    input.focus();
  });
}

$("#logout").addEventListener("click", async () => {
  try { await api("POST", "logout", {}); } catch {  }
  me = { username: "", admin: false };
  showAuth("login", false);
});

const sidebar = $("#sidebar");
function setMenu(open) {
  sidebar.classList.toggle("open", open);
  $("#scrim").classList.toggle("hidden", !open);
  $("#menu-open").setAttribute("aria-expanded", String(open));
  if (open) $("nav a", sidebar).focus();
}
$("#menu-open").addEventListener("click", () => setMenu(true));
$("#scrim").addEventListener("click", () => setMenu(false));
sidebar.addEventListener("keydown", (e) => { if (e.key === "Escape" && sidebar.classList.contains("open")) { setMenu(false); $("#menu-open").focus(); } });
sidebar.addEventListener("click", (e) => { if (e.target.closest("a")) setMenu(false); });

function applyTheme(v) {
  const root = document.documentElement;
  root.classList.add("no-transition");
  if (v === "system") delete document.documentElement.dataset.theme; else document.documentElement.dataset.theme = v;
  for (const b of document.querySelectorAll("[data-theme-choice]")) b.setAttribute("aria-checked", String(b.dataset.themeChoice === v));
  void root.offsetHeight;
  requestAnimationFrame(() => requestAnimationFrame(() => root.classList.remove("no-transition")));
}
let savedTheme = "system";
try { savedTheme = localStorage.getItem("ss-theme") || "system"; } catch {  }
applyTheme(savedTheme);
for (const b of document.querySelectorAll("[data-theme-choice]")) {
  b.addEventListener("click", () => {
    applyTheme(b.dataset.themeChoice);
    try { localStorage.setItem("ss-theme", b.dataset.themeChoice); } catch {  }
  });
}

const routes = {
  overview: pageOverview,
  engagements: (id, q) => (id ? pageEngagement(id, q) : pageEngagements(id, q)),
  users: (name, q) => (name ? pageUser(name, q) : pageUsers(name, q)),
  teams: (name, q) => (name ? pageTeam(name, q) : pageTeams(name, q)),
  devices: pageDevices,
  audit: pageAudit,
  settings: pageSettings,
  account: pageAccount,
};
const memberRoutes = new Set(["engagements", "account", "devices"]);

function parseRoute() {
  const home = isAdmin() ? "overview" : "engagements";
  const path = location.pathname.replace(/^\/+|\/+$/g, "") || home;
  const query = location.search.slice(1);
  const [name, ...rest] = path.split("/").map(decodeURIComponent);
  if (new URLSearchParams(query).has("admin-only")) return { name: home, param: "", query: new URLSearchParams(), denied: true };
  if (!routes[name] || (!isAdmin() && !memberRoutes.has(name))) return { name: home, param: "", query: new URLSearchParams(), denied: !!routes[name] && name !== home };
  return { name, param: rest.join("/"), query: new URLSearchParams(query || "") };
}

let renderSeq = 0;
const LOADING_DELAY = 150;
const MIN_SKELETON = 300;
let shownKey = "";
async function render(focus = true) {
  closeMenu();
  const { name, param, query, denied } = parseRoute();
  if (denied) {
    history.replaceState(null, "", "/" + name);
    toast("That page is for admins. You're on Engagements.");
  }
  if (touring && !tourPages().has("/" + [name, param].filter(Boolean).join("/"))) endTour();
  for (const a of document.querySelectorAll("#sidebar a[data-route]")) {
    if (a.dataset.route === name) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  }
  const seq = ++renderSeq;
  const main = $("#content");
  const key = name + "/" + param;
  const fresh = key !== shownKey;
  main.setAttribute("aria-busy", "true");
  let skAt = 0;
  const slow = setTimeout(() => {
    if (seq !== renderSeq) return;
    if (fresh) { main.replaceChildren(skeleton(name, param)); shownKey = ""; skAt = performance.now(); }
    else main.classList.add("refreshing");
  }, LOADING_DELAY);
  try {
    const nodes = await routes[name](param, query);
    if (seq !== renderSeq) return;
    clearTimeout(slow);
    const wait = skAt ? MIN_SKELETON - (performance.now() - skAt) : 0;
    if (wait > 0) { await new Promise((r) => setTimeout(r, wait)); if (seq !== renderSeq) return; }
    const list = [nodes].flat();
    if (skAt && list[0] instanceof Element) list[0].classList.add("page-in");
    main.replaceChildren(...list);
  } catch (err) {
    if (seq !== renderSeq) return;
    main.replaceChildren(errorPage(err, () => render()));
  } finally {
    clearTimeout(slow);
    if (seq === renderSeq) { main.removeAttribute("aria-busy"); main.classList.remove("refreshing"); shownKey = key; }
  }
  const want = "/" + name + (param ? "/" + enc(param) : "") + (query.toString() ? "?" + query : "");
  if (here() !== want) history.replaceState(null, "", want);
  const h1 = $("h1", main);
  document.title = (h1 ? (h1.dataset.title || h1.textContent) + " · " : "") + "ShadowSync Console";
  if (focus && h1) h1.focus({ preventScroll: false });
}
window.addEventListener("popstate", () => {
  if (!me.username) return boot();
  if (isAuthPath(location.pathname)) return go("/");
  render();
});
const go = (to) => { if (here() !== to) history.pushState(null, "", to); render(); };
document.addEventListener("click", (e) => {
  const a = e.target.closest("a[href]");
  if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  const href = a.getAttribute("href");
  if (!href.startsWith("/") || href.startsWith("//") || href.startsWith("/console/") || a.hasAttribute("download") || a.target) return;
  e.preventDefault();
  if (!me.username) return;
  go(href);
});

const sk = (cls = "", w = "") => el("span", { class: ("sk " + cls + (w ? " w-" + w : "")).trim() });
const skLines = (...ws) => el("span", { class: "sk-lines" }, ws.map((w, i) => sk(i ? "sk-sub" : "sk-text", w)));
function skTable(rows = 5, cols = 4, lead = "tile") {
  const widths = ["60", "40", "30", "50", "20"];
  return el("div", { class: "card flush sk-table" },
    el("div", { class: "sk-row sk-head" }, Array.from({ length: cols }, (_, i) => sk("sk-sub", i ? "20" : "30"))),
    Array.from({ length: rows }, (_, r) => el("div", { class: "sk-row" },
      el("span", { class: "sk-cell sk-main" }, sk(lead === "avatar" ? "sk-avatar" : "sk-tile"), skLines(widths[r % 5], "30")),
      Array.from({ length: cols - 1 }, (_, i) => el("span", { class: "sk-cell" }, sk("sk-text", widths[(r + i + 1) % 5]))))));
}
const skHead = (withTile = false, lead = true, round = false) => withTile
  ? el("div", { class: "page-head with-tile" }, el("nav", { class: "crumbs" }, skt("20")),
    el("div", { class: "title-row" }, el("div", { class: "title-block" }, sk(round ? "avatar avatar-lg" : "tile tile-lg"),
      el("div", { class: "title-text" }, el("h1", {}, skt("20")), el("p", { class: "head-meta" }, skt("30")))), el("div", { class: "page-actions" }, sk("sk-button"))))
  : el("div", { class: "page-head" }, el("div", { class: "title-row" }, el("h1", {}, skt("20")), el("div", { class: "page-actions" }, sk("sk-button"))),
    lead ? el("p", { class: "lead" }, lead === 2 ? [skt("80"), el("br"), skt("50")] : skt("60")) : "");
const skToolbar = (n = 2) => el("div", { class: "toolbar" }, sk("sk-input"), Array.from({ length: n }, () => sk("sk-select")));
const skStats = () => el("div", { class: "stats stats-3" }, Array.from({ length: 3 }, () => el("div", { class: "stat stat-icon" }, sk("stat-ico"),
  el("div", { class: "stat-text" }, el("span", { class: "stat-label" }, skt("40")), el("b", { class: "stat-value" }, skt("10")), el("span", { class: "hint" }, skt("50"))))));
const skSection = (body, hint = true, action = false) => el("section", { class: "psec" }, el("div", { class: "psec-head" }, el("h2", {}, skt("20")), action ? el("div", { class: "card-actions" }, sk("sk-button")) : ""),
  hint ? el("p", { class: "hint" }, skt("60")) : "", body);
const skTabs = () => el("div", { class: "tabs sk-tabs" }, ["50", "70", "40", "50"].map((w) => sk("sk-tab", w)));
const skt = (w) => [el("span", { class: "sk sk-inline w-" + w }), "\u200b"];
function skOverview() {
  const rows = (n, lead) => el("ul", { class: "list-rows flat" }, Array.from({ length: n }, (_, i) => el("li", {},
    el("div", { class: "entity" }, sk(lead), el("div", { class: "two-line" }, el("span", { class: "primary-text" }, skt(["30", "40", "20"][i % 3])), el("span", { class: "sub" }, skt("20")))),
    el("span", { class: "list-mid" }, skt("50")))));
  const listCard = (n, lead) => el("section", { class: "card flush panel" }, el("div", { class: "card-head pad" }, el("h2", {}, skt("30")), skt("20")), rows(n, lead));
  const active = (cache.engagements || []).filter((g) => (g.state || "active") !== "archived").length;
  return [
    el("div", { class: "page-head" }, el("div", { class: "title-row" }, el("h1", {}, skt("20"))), el("p", { class: "lead" }, skt("60"))),
    el("div", { class: "metrics" }, Array.from({ length: 4 }, () => el("div", { class: "metric" },
      el("span", { class: "metric-label" }, skt("40")), sk("tile tile-sm"), el("b", { class: "metric-value" }, skt("30")), el("span", { class: "hint" }, skt("50"))))),
    el("div", { class: "grid-2" },
      el("div", { class: "panel-anchor" }, el("section", { class: "card panel" }, el("div", { class: "card-head" }, el("h2", {}, skt("40")), sk("sk-btn")),
        el("div", { class: "health-body" }, el("ul", { class: "attention sk-attention" }, ["70", "60", "80", "50"].map((w) => el("li", {}, el("span", {}, skt(w)), sk("sk-btn"))))))),
      el("section", { class: "card panel" }, el("div", { class: "card-head" }, el("h2", {}, skt("30")), skt("20")), el("div", { class: "stack-bar empty-bar" }),
        el("ul", { class: "legend" }, ["40", "50", "40", "30"].map((w) => el("li", {}, sk("dot-key"), skt(w), el("span", { class: "num" }, skt("10"))))),
        el("div", { class: "row-actions start" }, sk("sk-button"), sk("sk-button")), el("p", { class: "hint" }))),
    listCard(Math.min(6, Math.max(1, active || 2)), "tile tile-md"),
    listCard(6, "act-tile")];
}
function skeleton(name, param) {
  let body;
  if (name === "overview") body = skOverview();
  else if (name === "account" || (name === "users" && param)) body = [skHead(true, true, true), el("div", { class: "tabs-view" }, skTabs(), el("div", { class: "tab-panel" },
    el("div", { class: "stat-tiles" }, Array.from({ length: 4 }, () => el("button", { type: "button", class: "stat-tile", tabindex: "-1" }, sk("sk-ico icon"), el("b", {}, skt("10")), el("span", {}, skt("40"))))),
    skSection(el("div", { class: "card sk-card" }, skLines("40", "60"), skLines("30", "50"), skLines("40", "40")), false)))];
  else if (name === "engagements" && param) body = [skHead(true), el("div", { class: "eng-stats" }, Array.from({ length: 4 }, () => el("div", { class: "stat eng-stat" },
    el("span", { class: "eng-stat-label" }, skt("40")), el("b", { class: "eng-stat-value" }, skt("10")), el("span", { class: "eng-stat-sub" }, skt("50"))))),
    skSection(skTable(6, 3, "tile")), skSection(skTable(4, 5, "avatar"))];
  else if (param) body = [skHead(true, true, name === "teams"), skSection(el("div", { class: "card sk-card" }, skLines("50", "30"), skLines("40", "60"), skLines("60", "40"))), skSection(skTable(3, 4, name === "teams" ? "avatar" : "tile"))];
  else if (name === "devices") body = [skHead(false, 2), skStats(), skTabs(), skToolbar(2), skTable(5, 5, "tile")];
  else if (name === "audit") body = [skHead(), skToolbar(3), skTable(8, 6, "none")];
  else if (name === "settings") body = [skHead(), skSection(skTable(3, 4, "none"), true, true), skSection(el("div", { class: "card sk-card" }, skLines("40", "60"), skLines("30", "50"), skLines("40", "40")))];
  else body = [skHead(), skToolbar(name === "users" ? 2 : 0), skTable(5, name === "teams" ? 3 : 5, name === "users" ? "avatar" : "tile")];
  return el("div", { class: "page skeleton" }, el("p", { class: "sr-only", role: "status" }, "Loading…"), el("div", { class: "sk-body", "aria-hidden": "true" }, body));
}
function errorPage(err, retry) {
  return page({ title: "Something went wrong" },
    el("div", { class: "empty boxed error-state", role: "alert" },
      el("span", { class: "ok-ring err-ring", "aria-hidden": "true" }, icon("x", 22)),
      el("p", { class: "empty-title" }, "This page couldn't load"),
      el("p", {}, err.message || "Unknown error"),
      button("Try again", retry, "secondary")));
}
const spinner = (text = "Loading…") => el("span", { class: "inline-loading", role: "status" }, el("span", { class: "spin", "aria-hidden": "true" }), text);

const ENTITY = {
  engagement: { icon: "folderLock", label: "Engagement" },
  archived: { icon: "archive", label: "Archived engagement" },
  user: { icon: "user", label: "User" },
  team: { icon: "users", label: "Team" },
  key: { icon: "key", label: "Device code" },
  device: { icon: "monitor", label: "Device" },
  storage: { icon: "drive", label: "Storage" },
};
const tile = (kind, size = "md") => el("span", { class: `tile tile-${kind} tile-${size}`, "aria-hidden": "true" }, icon(ENTITY[kind].icon, { sm: 14, md: 18, lg: 26 }[size]));
const engTile = (state, size) => tile(state === "archived" ? "archived" : "engagement", size);
const initials = (name) => {
  const parts = String(name).split(/[-_.\s]+/).filter(Boolean);
  return (parts.length > 1 ? parts[0][0] + parts[1][0] : String(name).slice(0, 2)).toUpperCase();
};
const avatar = (name, size = "md") => el("span", { class: `avatar avatar-${size}`, "aria-hidden": "true" }, initials(name));
const entityCell = (lead, name, href, sub) => el("div", { class: "entity" }, lead,
  el("div", { class: "two-line" }, href ? el("a", { class: "primary-text", href }, name) : el("span", { class: "primary-text" }, name), sub ? el("span", { class: "sub" }, sub) : ""));
const iconCount = (ic, n, title) => el("span", { class: "icon-count", title }, icon(ic, 15), String(n));
const plural = (n, one, many = one + "s") => `${n} ${n === 1 ? one : many}`;

function page({ title, crumbs = [], badges = [], actions = [], lead, tile: lead_tile, meta = [], h1Label }, ...sections) {
  const h1 = el("h1", { tabindex: "-1", "data-title": h1Label || title }, title, ...badges);
  const metaLine = meta.filter(Boolean).length ? el("p", { class: "head-meta" }, meta.filter(Boolean)) : "";
  return el("div", { class: "page" },
    el("div", { class: "page-head" + (lead_tile ? " with-tile" : "") },
      crumbs.length ? el("nav", { class: "crumbs", "aria-label": "Breadcrumb" },
        ...crumbs.map(([label, href]) => [el("a", { href }, label), el("span", { "aria-hidden": "true" }, icon("chevron", 12))]),
        el("span", { "aria-current": "page" }, title)) : "",
      el("div", { class: "title-row" },
        lead_tile ? el("div", { class: "title-block" }, lead_tile, el("div", { class: "title-text" }, h1, metaLine)) : h1,
        actions.filter(Boolean).length ? el("div", { class: "page-actions" }, actions) : ""),
      lead ? el("p", { class: "lead" }, lead) : "",
      lead_tile ? "" : metaLine),
    sections);
}
function section(title, { actions = [], hint, cls = "" } = {}, ...body) {
  return el("section", { class: "card " + cls },
    el("div", { class: "card-head" }, el("h2", {}, title), actions.length ? el("div", { class: "card-actions" }, actions) : ""),
    hint ? el("p", { class: "hint" }, hint) : "",
    body);
}
function psec(title, { actions = [], hint, cls = "" } = {}, ...body) {
  return el("section", { class: ("psec " + cls).trim() },
    el("div", { class: "psec-head" }, el("h2", {}, title), actions.filter(Boolean).length ? el("div", { class: "card-actions" }, actions) : ""),
    hint ? el("p", { class: "hint" }, hint) : "",
    body);
}
const mgmtRow = (title, desc, action, danger = false) => el("div", { class: "mgmt-row" + (danger ? " danger" : "") },
  el("div", {}, el("strong", {}, title), el("p", { class: "hint" }, desc)), action);

function table(cols, rows, empty) {
  if (!rows.length) return emptyState(empty);
  const linked = rows.some((r) => r && r.href);
  const all = linked ? [...cols, { label: "", cls: "c-go", sr: "Open" }] : cols;
  return el("div", { class: "table-wrap" }, el("table", { class: "data" + (linked ? " linked" : "") },
    el("thead", {}, el("tr", {}, all.map((c) => el("th", { class: c.num ? "num" : c.cls || "", scope: "col" },
      c.label || el("span", { class: "sr-only" }, c.sr || (c.cls === "actions" ? "Actions" : "")))))),
    el("tbody", {}, rows.map((r) => {
      const cells = Array.isArray(r) ? r : r.cells;
      const tr = el("tr", { class: [r.href ? "link-row" : "", r.cls || ""].join(" ").trim() || undefined },
        cells.map((cell, i) => el("td", { class: cols[i].num ? "num" : cols[i].cls || "", "data-label": cols[i].cls === "c-main" ? "" : cols[i].label }, cell)),
        r.href ? el("td", { class: "c-go", "data-label": "" }, icon("chevron")) : "");
      if (r.href) tr.addEventListener("click", (e) => {
        if (e.target.closest("a, button, select, input, label") || getSelection().toString()) return;
        go(r.href);
      });
      return tr;
    }))));
}
function emptyState(e) {
  if (!e) return el("p", { class: "empty" }, "Nothing here yet.");
  return el("div", { class: "empty" + (e.kind ? " boxed" : "") }, e.kind ? tile(e.kind, "md") : "",
    e.title ? el("p", { class: "empty-title" }, e.title) : "", el("p", {}, e.text), e.action || "");
}
const PAGE_SIZES = [25, 50, 100];
const PAGE_SIZE_KEY = "ss-page-size";
function pagedTable(noun, nouns = noun + "s") {
  let idx = 0, size = 25, last = null;
  try { const v = +sessionStorage.getItem(PAGE_SIZE_KEY); if (PAGE_SIZES.includes(v)) size = v; } catch {  }
  const scroll = el("div", { class: "scroll-area" });
  const bar = el("div", { class: "pager-bar" });
  const card = el("section", { class: "card flush scroll-card" }, scroll, bar);
  const show = (keepScroll = false) => {
    const { cols, rows, empty } = last;
    const pages = Math.max(1, Math.ceil(rows.length / size));
    idx = Math.min(Math.max(idx, 0), pages - 1);
    const from = idx * size;
    scroll.replaceChildren(table(cols, rows.slice(from, from + size), empty));
    if (!keepScroll) scroll.scrollTop = 0;
    if (!rows.length) { bar.hidden = true; bar.replaceChildren(); return; }
    bar.hidden = false;
    const sizeSel = el("select", { class: "compact", "aria-label": "Rows per page" }, PAGE_SIZES.map((n) => el("option", { value: n }, String(n))));
    sizeSel.value = String(size);
    sizeSel.addEventListener("change", () => {
      size = +sizeSel.value; idx = 0;
      try { sessionStorage.setItem(PAGE_SIZE_KEY, String(size)); } catch {  }
      show();
      bar.querySelector("select")?.focus();
    });
    const nav = (to, label, ic) => {
      const b = el("button", { type: "button", class: "icon-btn pager-btn", "aria-label": label, title: label, disabled: to < 0 || to >= pages }, icon(ic, 16));
      b.addEventListener("click", () => { idx = to; show(); const again = bar.querySelector(`[aria-label="${label}"]`); (again && !again.disabled ? again : bar.querySelector(".pager-btn:not(:disabled)"))?.focus(); });
      return b;
    };
    bar.replaceChildren(
      el("span", { class: "pager-count", role: "status" }, rows.length <= size ? plural(rows.length, noun, nouns) : `${from + 1}–${Math.min(from + size, rows.length)} of ${rows.length} ${nouns}`),
      el("div", { class: "pager-ctl" },
        el("label", { class: "pager-size" }, "Rows", sizeSel),
        pages > 1 ? [nav(idx - 1, "Previous page", "chevronLeft"), el("span", { class: "pager-page" }, `Page ${idx + 1} of ${pages}`), nav(idx + 1, "Next page", "chevron")] : ""));
  };
  return {
    card,
    draw(cols, rows, empty, reset = true) { last = { cols, rows, empty }; if (reset) idx = 0; show(!reset); },
  };
}
function summary(pairs) {
  return el("dl", { class: "summary" }, pairs.filter(Boolean).map(([k, v]) => [el("dt", {}, k), el("dd", {}, v)]));
}
function tabsView(tabs, current) {
  const id = "tabs-" + Math.random().toString(36).slice(2, 8);
  const panel = el("div", { class: "tab-panel", role: "tabpanel", tabindex: "0" });
  const btns = tabs.map((t) => el("button", { type: "button", role: "tab", id: `${id}-${t.id}`, class: "tab", "aria-controls": id + "-panel" },
    t.label, t.count !== undefined ? el("span", { class: "tab-count" }, String(t.count)) : ""));
  panel.id = id + "-panel";
  const select = (i, focus = false) => {
    btns.forEach((b, j) => { b.setAttribute("aria-selected", String(i === j)); b.tabIndex = i === j ? 0 : -1; });
    panel.setAttribute("aria-labelledby", btns[i].id);
    panel.replaceChildren(...[tabs[i].render()].flat());
    if (focus) btns[i].focus();
    const q = new URLSearchParams(location.search);
    if (i === 0) q.delete("tab"); else q.set("tab", tabs[i].id);
    const to = location.pathname + (q.toString() ? "?" + q : "");
    if (here() !== to && panel.isConnected) history.replaceState(null, "", to);
  };
  btns.forEach((b, i) => {
    b.addEventListener("click", () => select(i));
    b.addEventListener("keydown", (e) => {
      const to = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: btns.length - 1 }[e.key];
      if (to !== undefined) { e.preventDefault(); select((to + btns.length) % btns.length, true); }
    });
  });
  const start = Math.max(0, tabs.findIndex((t) => t.id === current));
  select(start);
  const view = el("div", { class: "tabs-view" }, el("div", { class: "tabs", role: "tablist" }, btns), panel);
  view.select = (tid) => select(Math.max(0, tabs.findIndex((t) => t.id === tid)), true);
  return view;
}
const searchBox = (placeholder, value = "") => el("input", { type: "search", placeholder, value, "aria-label": placeholder.replace(/…$/, "") });
const searchWrap = (input) => el("div", { class: "search-wrap" }, icon("search"), input);
function button(label, onclick, cls = "secondary") {
  const b = el("button", { type: "button", class: cls }, label);
  b.addEventListener("click", async () => {
    b.disabled = true; b.setAttribute("aria-busy", "true");
    try { await onclick(); } catch (err) { toast(err.message, true); }
    finally {
      b.disabled = false; b.removeAttribute("aria-busy");
      if (b.isConnected && (document.activeElement === document.body || !document.activeElement)) b.focus();
    }
  });
  return b;
}
const link = (label, href) => el("a", { href }, label);
const engLink = (id) => link(id, "/engagements/" + enc(id));
const opLink = (n) => (isAdmin() ? link(n, "/users/" + enc(n)) : el("span", {}, n));
const activeOperators = () => (cache.operators || []).filter((o) => !o.revoked);

function activitySentence(a) {
  const n = actionName(a.action), p = a.path || "";
  const [x, y] = p.includes("/") ? [p.slice(0, p.indexOf("/")), p.slice(p.indexOf("/") + 1)] : [p, ""];
  const first = p.split(" ")[0];
  const fail = a.allowed ? "" : " (denied)";
  const t = {
    put: ["File updated", [a.engagement, shortPath(p)]], delete: ["File deleted", [a.engagement, shortPath(p)]], get: ["File read", [a.engagement, shortPath(p)]],
    "create-engagement": ["Engagement created", [a.engagement || first]], "create-team": ["Team created", ["@" + p]], "delete-team": ["Team deleted", ["@" + p]],
    "team-add": ["Operator added to team", [y + " → @" + x]], "team-remove": ["Operator removed from team", [y + " ← @" + x]],
    "set-member": ["Member access changed", [a.engagement || first, a.engagement ? p : p.split(" ").slice(1).join(" ")]],
    "remove-member": ["Member removed", [a.engagement || first, a.engagement ? p : p.split(" ").slice(1).join(" ")]],
    "create-user": ["User created", [p]], "create-operator": ["User created", [p]], "revoke-user": ["User blocked", [p]], "unblock-user": ["User unblocked", [p]], "delete-user": ["User deleted", [p]], "password-policy": ["Password rules changed", []], "user-admin": ["Admin rights changed", [p, (a.reason || "").trim()]],
    "reset-password": ["Password reset", [p]], password: ["Password changed", [p]], login: ["Signed in to the console", [p]], setup: ["Console set up", [p]],
    "enroll_code.create": ["Device code created", [(a.reason || "").replace(/^for /, "").split(",")[0]]], "enroll_code.revoke": ["Device code cancelled", [(a.reason || "").replace(/^code of /, "").split(":")[0]]],
    "enroll_code.redeem": ["Device added with a code", [actorName(a), a.device]], "enroll_code.expire": ["Device code expired unused", [(a.reason || "").replace(/^unused code of | expired$/g, "")]],
    "revoke-device": ["Device revoked", [p]], revoke: ["Device revoked", [p]], renew: ["Certificate renewed", [actorName(a)]],
    auth: ["Device rejected", [actorName(a)]], "storage-gc": ["Storage cleanup ran", [(a.reason || "").replace(/^\{|\}$/g, "")]],
    broadcast: ["Broadcast posted", [a.engagement, a.reason]],
    archive: ["Engagement archived", [a.engagement]], restore: ["Engagement restored", [a.engagement]], export: ["Engagement exported", [a.engagement]],
    "archive-start": ["Archive started", [a.engagement]], "restore-start": ["Restore started", [a.engagement]], "export-start": ["Export started", [a.engagement]], "export-download": ["Export downloaded", [p]],
  }[n] || [n.replace(/-/g, " ").replace(/^./, (c) => c.toUpperCase()), [a.engagement, p]];
  return [t[0] + fail, t[1].filter(Boolean).join(" · ")];
}
const GROUP_ICON = { read: "file", create: "plus", update: "file", delete: "trash", auth: "key", other: "info" };
const activityIcon = (a) => {
  const n = actionName(a.action);
  if (isFileEvent(a)) return "file";
  if (/team/.test(n)) return "users";
  if (/member|user|operator|admin|password/.test(n)) return "user";
  if (/key|login|auth|renew/.test(n)) return "key";
  if (/device|enroll|revoke$/.test(n)) return "monitor";
  if (/engagement|archive|restore|export/.test(n)) return "folderLock";
  if (n === "storage-gc") return "drive";
  return GROUP_ICON[a.group] || "info";
};

const ACK_TTL = 30 * 864e5;
const ackKey = () => "ss-alert-acks:" + (me && me.username ? me.username : "");
function loadAcks() {
  if (touring) return [];
  try {
    const v = JSON.parse(localStorage.getItem(ackKey()) || "[]");
    return Array.isArray(v) ? v.filter((a) => a && typeof a.id === "string" && typeof a.at === "number") : [];
  } catch { return []; }
}
function saveAcks(list) {
  if (touring) return;
  try { if (list.length) localStorage.setItem(ackKey(), JSON.stringify(list)); else localStorage.removeItem(ackKey()); } catch {  }
}

async function pageOverview() {
  await load("metrics", "engagements", "operators", "teams", "audit");
  const [vers, devs] = await Promise.all([serverVersions(), api("GET", "devices").catch(() => [])]);
  const t = cache.metrics.totals;
  const ms = cache.metrics.engagements;
  const files = ms.reduce((s, m) => s + (m.files || 0), 0);
  const ops = activeOperators();
  const devices = ops.reduce((s, o) => s + (o.devices || 0), 0);
  const metric = (kind, label, value, sub, href) => el("a", { class: "metric", href }, el("span", { class: "metric-label" }, label), tile(kind, "sm"),
    el("b", { class: "metric-value" }, value), el("span", { class: "hint" }, sub));

  const alerts = [];
  const now = Date.now();
  const denied = cache.audit.filter((a) => !a.allowed && now - new Date(a.ts) < 864e5);
  const failedLogins = denied.filter((a) => actionName(a.action) === "login" || actionName(a.action) === "setup").length;
  const add = (kind, text, href, id) => alerts.push({ kind, text, href, id });
  if (denied.length) add("danger", `${plural(denied.length, "denied request")} in the last 24 h` + (failedLogins ? `, ${plural(failedLogins, "failed sign-in")}` : ""), "/audit?result=denied&since=24h",
    "denied:" + denied.map((a) => a.ts).sort().pop());
  for (const m of ms) if (m.state === "archiving" || m.state === "restoring") add("warning", `${m.id} is ${m.state}`, "/engagements/" + enc(m.id), `job:${m.id}:${m.state}`);
  for (const o of ops) if (!o.devices) add("info", `${o.name} has no device yet, so they can't sync`, "/users/" + enc(o.name) + "?tab=devices", "no-device:" + o.name);
  for (const u of ops) if (u.login && u.must_change) add("info", `${u.name} hasn't signed in and chosen a password yet`, "/users/" + enc(u.name), "must-change:" + u.name);
  if (vers && vers.server_update) add("info", `ShadowSync server ${vers.server_latest} is available (this server runs ${vers.server})`, "/settings", "server-update:" + vers.server_latest);
  if (vers) {
    const liveDevs = devs.filter((d) => !d.revoked && d.client_version);
    const tooOld = liveDevs.filter((d) => verLess(d.client_version, vers.min_ss));
    const behind = vers.recommended_ss ? liveDevs.filter((d) => !tooOld.includes(d) && verLess(d.client_version, vers.recommended_ss)) : [];
    if (tooOld.length) add("warning", `${plural(tooOld.length, "device")} ${tooOld.length > 1 ? "run" : "runs"} an ss older than ${vers.min_ss}, which this server no longer accepts`, "/devices", `old-clients:${vers.min_ss}:${tooOld.map((d) => d.id).sort().join(",")}`);
    if (behind.length) add("info", `${plural(behind.length, "device")} can update to ss ${vers.recommended_ss}`, "/devices", `update-clients:${vers.recommended_ss}:${behind.map((d) => d.id).sort().join(",")}`);
  }
  for (const m of ms) {
    if ((m.state || "active") === "active" && m.last_write && now - new Date(m.last_write) > 30 * 864e5)
      add("info", `${m.id}: no writes for ${span((now - new Date(m.last_write)) / 1000)}. Archive candidate`, "/engagements/" + enc(m.id), `idle:${m.id}:${m.last_write}`);
    if (m.reclaimable_bytes > Math.max(1 << 30, 0.1 * m.stored_bytes)) add("info", `${m.id}: ${bytes(m.reclaimable_bytes)} reclaimable. Run cleanup`, "/overview", "reclaim:" + m.id);
  }
  const current = new Set(alerts.map((a) => a.id));
  let acks = loadAcks().filter((a) => current.has(a.id) && now - a.at < ACK_TTL);
  saveAcks(acks);
  const pillSlot = el("span", { class: "pill-slot" });
  const healthHead = el("span", { class: "health-head" });
  const healthBody = el("div", { class: "health-body" });
  let showAcked = false;
  const setAcks = (next) => { acks = next; saveAcks(acks); drawHealth(); };
  const drawHealth = () => {
    const done = new Set(acks.map((a) => a.id));
    const open = alerts.filter((a) => !done.has(a.id));
    const acked = alerts.filter((a) => done.has(a.id));
    const worst = open.some((a) => a.kind === "danger") ? "danger" : open.some((a) => a.kind === "warning") ? "warning" : "info";
    pillSlot.replaceChildren(open.length ? el("a", { class: "health-pill " + worst, href: "#health" }, plural(open.length, "alert")) : "");
    healthHead.replaceChildren(open.length ? button([icon("check", 14), "Acknowledge all"], () => setAcks([...acks, ...open.map((a) => ({ id: a.id, at: Date.now() }))]), "ghost") : "");
    const row = (a, isAcked) => {
      const act = isAcked
        ? button("Restore", () => setAcks(acks.filter((x) => x.id !== a.id)), "ghost")
        : button(icon("check", 15), () => setAcks([...acks, { id: a.id, at: Date.now() }]), "icon-btn");
      if (!isAcked) { act.setAttribute("aria-label", "Acknowledge: " + a.text); act.title = "Acknowledge"; }
      return el("li", { class: a.kind + (isAcked ? " acked" : "") }, el("a", { href: a.href }, a.text), act);
    };
    const toggle = acked.length ? button(showAcked ? "Hide acknowledged" : `Show ${plural(acked.length, "acknowledged alert")}`, () => { showAcked = !showAcked; drawHealth(); }, "ghost") : "";
    const expanded = showAcked && acked.length;
    healthBody.replaceChildren(
      el("div", { class: "health-scroll" + (open.length ? "" : " is-clear") + (expanded ? " expanded" : ""), tabindex: open.length || expanded ? "0" : undefined, role: open.length || expanded ? "region" : undefined, "aria-label": open.length || expanded ? "Alerts" : undefined },
        open.length ? el("ul", { class: "attention" }, open.map((a) => row(a, false)))
          : expanded ? el("p", { class: "clear-line" }, el("span", { class: "ok-dot", "aria-hidden": "true" }, icon("check", 13)), el("strong", {}, "All clear."), ` ${plural(acked.length, "alert")} acknowledged:`)
          : el("div", { class: "empty all-clear" }, el("span", { class: "ok-ring", "aria-hidden": "true" }, icon("check", 22)), el("p", { class: "empty-title" }, "All clear"),
            el("p", {}, acked.length ? `Nothing new needs your attention (${acked.length} acknowledged).` : "Nothing requires your attention.")),
        expanded ? el("ul", { class: "attention acked-list" }, acked.map((a) => row(a, true))) : ""),
      toggle ? el("div", { class: "row-actions start health-foot" }, toggle) : "");
  };
  drawHealth();

  const older = Math.max(0, (t.stored_bytes || 0) - (t.live_bytes || 0) - (t.reclaimable_bytes || 0));
  const parts = [["live", "Live content", t.live_bytes || 0], ["versions", "Older versions", older], ["reclaim", "Reclaimable", t.reclaimable_bytes || 0], ["archive", "Archives", t.archive_bytes || 0]];
  const total = parts.reduce((s, p) => s + p[2], 0);
  const bar = el("div", { class: "stack-bar", role: "img", "aria-label": parts.map(([, l, v]) => `${l} ${bytes(v)}`).join(", ") },
    parts.filter((p) => p[2] > 0).map(([k, , v]) => { const s = el("span", { class: "seg seg-" + k }); s.style.flexGrow = String(v / total); return s; }));
  const gcResult = el("p", { class: "hint", role: "status" });
  const scanned = ms.map((m) => m.scanned_at).filter(Boolean).sort().pop();

  const active = cache.engagements.filter((g) => (g.state || "active") !== "archived");
  const panel = (ic, title, extra, ...body) => el("section", { class: "card panel" }, el("div", { class: "card-head" }, el("h2", {}, icon(ic, 17), title), extra || ""), body);

  return page({ title: "Overview", lead: "Monitor your ShadowSync infrastructure.", actions: [pillSlot] },
    el("div", { class: "metrics" },
      metric("engagement", "Engagements", String(t.engagements), `${t.archived} archived`, "/engagements"),
      metric("user", "Operators", String(ops.length), plural(cache.teams.length, "team"), "/users"),
      metric("device", "Devices", String(devices), "Registered", "/users"),
      metric("storage", "Live content", bytes(t.live_bytes), plural(files, "file"), "/engagements?state=all")),
    el("div", { class: "grid-2" },
      el("div", { id: "health", class: "panel-anchor" }, panel("shield", "Security & health", healthHead, healthBody)),
      panel("drive", "Storage", scanned ? el("span", { class: "hint" }, "Scanned ", when(scanned)) : "",
        total ? bar : el("div", { class: "stack-bar empty-bar" }),
        el("ul", { class: "legend" }, parts.map(([k, l, v]) => el("li", {}, el("span", { class: "dot-key seg-" + k, "aria-hidden": "true" }), el("span", {}, l), el("span", { class: "num" }, bytes(v))))),
        el("div", { class: "row-actions start" },
          button("Rescan", async () => { await api("GET", "metrics?refresh=1"); await render(false); toast("Storage sizes refreshed"); }),
          button("Cleanup…", async () => {
            if (!(await confirmDanger({ title: "Run storage cleanup now?", body: "Deletes stored file versions that no current file uses. Current files are never touched. It also runs on a schedule.", confirmLabel: "Run cleanup", danger: false }))) return;
            const r = await api("POST", "maintenance/gc", {});
            gcResult.textContent = `Deleted ${r.deleted} unused versions (${bytes(r.freed_bytes)} freed), kept ${r.kept}.`;
          })),
        gcResult)),
    el("section", { class: "card flush panel" }, el("div", { class: "card-head pad" }, el("h2", {}, "Active engagements"), link(["View all ", icon("arrowRight", 14)], "/engagements")),
      active.length ? el("ul", { class: "list-rows flat" }, active.slice(0, 6).map((g) => {
        const m = metricsOf(g.id);
        const owners = Object.entries(g.members).filter(([, r]) => r === "lead").map(([o]) => o);
        const li = el("li", { class: "link-row" }, entityCell(engTile(g.state), g.id, "/engagements/" + enc(g.id), [owners.join(", ") || "no owner", " · ", plural(Object.keys(g.members).length, "member")]),
          el("span", { class: "list-mid" }, plural(m.files ?? 0, "file"), el("span", { class: "faint" }, " / "), bytes(m.live_bytes)),
          engStatus(g.state), icon("chevron"));
        li.addEventListener("click", (e) => { if (!e.target.closest("a, button")) go("/engagements/" + enc(g.id)); });
        return li;
      })) : emptyState({ kind: "engagement", title: "No active engagements", text: "Create one from Engagements." })),
    el("section", { class: "card flush panel" }, el("div", { class: "card-head pad" }, el("h2", {}, "Recent activity"), link(["View audit log ", icon("arrowRight", 14)], "/audit")),
      cache.audit.length ? el("ul", { class: "list-rows flat activity" }, cache.audit.slice(0, 6).map((a) => {
        const [title, detail] = activitySentence(a);
        const li = el("li", { class: "link-row" + (a.allowed ? "" : " denied") },
          el("span", { class: "act-tile act-" + (ACTION_GROUPS[a.group] ? a.group : "other"), "aria-hidden": "true" }, icon(a.allowed ? activityIcon(a) : "x", 15)),
          el("div", { class: "two-line" }, el("button", { type: "button", class: "cell-link primary-text", "aria-label": `${title}: ${detail}. Event details` }, title), el("span", { class: "sub" }, detail || actorName(a))),
          el("span", { class: "list-time" }, when(a.ts)));
        li.addEventListener("click", () => auditDetails(a));
        return li;
      })) : emptyState({ text: "No events yet." })));
}

const ENG_STATE = { active: ["Active", "st-active"], archived: ["Archived", "st-expired"], archiving: ["Archiving…", "st-expiring"], restoring: ["Restoring…", "st-expiring"] };
const engStatus = (s) => { const [l, c] = ENG_STATE[s || "active"] || [s, ""]; return el("span", { class: "status " + c }, l); };

async function pageEngagements(_p, query) {
  await load(...(isAdmin() ? ["engagements", "metrics", "operators"] : ["engagements", "metrics"]));
  const filter = ["active", "archived", "all"].includes(query.get("state")) ? query.get("state") : "active";
  const inTab = (g, f) => f === "all" || (g.state || "active") === f || (f === "active" && ["archiving", "restoring"].includes(g.state));
  const list = cache.engagements.filter((g) => inTab(g, filter));
  const n = (f) => cache.engagements.filter((g) => inTab(g, f)).length;
  const tabs = el("nav", { class: "tabs tabs-nav", "aria-label": "Filter by state" },
    ["active", "archived", "all"].map((s) => el("a", { class: "tab", href: "/engagements?state=" + s, "aria-current": s === filter ? "true" : undefined },
      s[0].toUpperCase() + s.slice(1), el("span", { class: "tab-count" }, String(n(s))))));
  const search = searchBox("Search engagements…", query.get("q") || "");
  const pt = pagedTable("engagement");
  const draw = () => {
    const q = search.value.trim().toLowerCase();
    const rows = list.filter((g) => !q || g.id.toLowerCase().includes(q) || Object.keys(g.members).some((m) => m.toLowerCase().includes(q)));
    pt.draw(
      [{ label: "Engagement", cls: "c-main" }, { label: "Owner" }, { label: "Members" }, { label: "Storage" }, { label: "Last write" }],
      rows.map((g) => {
        const m = metricsOf(g.id);
        const teams = Object.keys(g.teams || {});
        const owners = Object.entries(g.members).filter(([, r]) => r === "lead").map(([o]) => o);
        const size = g.state === "archived" ? bytes(m.archive_bytes) + " zip" : m.scanned_at || m.live_bytes ? bytes(m.live_bytes) : "—";
        return { href: "/engagements/" + enc(g.id), cells: [
          entityCell(engTile(g.state), g.id, "/engagements/" + enc(g.id), engStatus(g.state)),
          owners.join(", ") || el("span", { class: "faint" }, "—"),
          [iconCount("users", Object.keys(g.members).length, "Members"), teams.length ? el("span", { class: "hint", title: teams.map((x) => "@" + x).join(", ") }, " +" + plural(teams.length, "team")) : ""],
          el("div", { class: "two-line" }, el("span", {}, size), el("span", { class: "sub" }, plural(m.files ?? 0, "file"))),
          when(m.last_write)] };
      }),
      q ? { text: "No engagements match your search." }
        : { kind: "engagement", title: filter === "archived" ? "No archived engagements" : "No engagements yet",
          text: filter === "archived" ? "Archived engagements are packed into one encrypted zip each." : isAdmin() ? "Create one: you become its owner." : "Create one (you become its owner), or ask its owner to add you.",
          action: filter === "archived" ? "" : button([icon("plus"), "New engagement"], () => newEngagementDialog(), "primary") });
  };
  search.addEventListener("input", draw);
  draw();
  const pg = page({ title: "Engagements", actions: [button([icon("plus"), "New engagement"], () => newEngagementDialog(), "primary")],
    lead: isAdmin() ? "Manage engagement vaults, access and storage." : "The engagements you are on. Anyone can create one and becomes its owner." },
    el("div", { class: "toolbar spread" }, tabs, searchWrap(search)),
    pt.card);
  pg.classList.add("page-fill");
  return pg;
}

function newEngagementDialog() {
  formDialog({
    title: "New engagement", submitLabel: "Create engagement",
    body: "You become its owner. The owner maintains the scope and README in the vault.",
    fields: [
      { name: "id", label: "Engagement ID", required: true, pattern: "[a-z0-9][a-z0-9_\\-]{0,63}", hint: "Lowercase letters, digits, - and _. For example acme-2026q4." },
    ],
    onSubmit: async (v) => { await api("POST", "engagements", { id: v.id }); toast("Engagement created"); go("/engagements/" + enc(v.id)); },
  });
}

const ENG_BADGE = { active: ["Active", "success"], archived: ["Archived", "neutral"], archiving: ["Archiving…", "warning pulse"], restoring: ["Restoring…", "warning pulse"] };
const engBadge = (s) => { const [l, k] = ENG_BADGE[s || "active"] || [s, "neutral"]; return badge(l, k); };
const statCard = (ic, label, value, sub) => el("div", { class: "stat eng-stat" },
  el("span", { class: "eng-stat-label" }, icon(ic, 15), label),
  el("b", { class: "eng-stat-value" }, value),
  el("span", { class: "eng-stat-sub" }, sub || " "));

async function archiveEngagement(id) {
  if (!(await confirmDanger({ title: `Archive ${id}?`,
    body: "Members lose write access and the engagement becomes read-only until an admin restores it. Its files are packed into one compressed, encrypted zip and the individual stored files are deleted.",
    confirmLabel: "Archive engagement", typeToConfirm: id }))) return;
  await startJob(id, "archive");
}
async function restoreEngagement(id) {
  if (!(await confirmDanger({ title: `Restore ${id}?`, body: "Its files become live and writable again, and members can sync.", confirmLabel: "Restore engagement", danger: false }))) return;
  await startJob(id, "restore");
}

async function pageEngagement(id) {
  await load(...(isAdmin() ? ["engagements", "metrics", "operators", "teams", "audit"] : ["engagements", "metrics"]));
  let g = cache.engagements.find((x) => x.id === id);
  if (g && !isAdmin() && g.members[me.username] === "lead") await load("directory");
  if (!g) return page({ title: id, crumbs: [["Engagements", "/engagements"]] }, emptyState({ kind: "engagement", title: "Engagement not found", text: "This engagement doesn't exist.", action: link("Back to engagements", "/engagements") }));
  const m = metricsOf(id);
  const state = g.state || "active";
  const admin = isAdmin();
  const owner = g.members[me.username] === "lead";
  const canManage = admin || owner;
  const frozen = state !== "active" || !canManage;
  const busy = state === "archiving" || state === "restoring";

  const via = {};
  for (const gr of g.grants || []) (via[gr.operator] ||= []).push(gr.source === "direct" ? "direct" : gr.source.replace("team:", "@"));
  const per = Object.entries(m.per_operator_bytes || {}).sort((a, b) => b[1] - a[1]);
  const maxPer = per.length ? per[0][1] : 1;
  const stored = Object.fromEntries(per);
  const storageCell = (op) => el("span", { class: "storage-cell" },
    el("meter", { min: 0, max: maxPer, value: stored[op] || 0, "aria-label": "Storage used by " + op }),
    el("span", { class: "num" }, bytes(stored[op] || 0)));
  const formerOwners = per.filter(([op, n]) => n > 0 && !(op in g.members));
  const memberRows = Object.entries(g.members).sort().map(([op, role]) => {
    const direct = (g.grants || []).find((gr) => gr.operator === op && gr.source === "direct");
    let roleCell = roleBadge(role), control = "";
    if (!frozen && direct && role !== "lead") {
      const sel = el("select", { class: "compact role-select", "aria-label": "Role of " + op, title: "Change role" }, ["operator", "viewer"].map((r) => el("option", { value: r }, roleName(r))));
      sel.value = direct.role;
      sel.addEventListener("change", async () => {
        sel.disabled = true;
        try { await api("POST", "members", { engagement: id, operator: op, role: sel.value }); toast(`${op} is now ${sel.value}`); await render(false); }
        catch (err) { toast(err.message, true); sel.value = direct.role; }
        finally { sel.disabled = false; }
      });
      roleCell = sel;
      control = el("span", { class: "row-actions" },
        button([icon("trash", 15), el("span", {}, "Remove")], () => removeMember(id, op), "ghost danger-ghost compact-btn"));
      control.firstChild.setAttribute("aria-label", "Remove " + op);
    } else if (!frozen && role !== "lead") {
      control = el("span", { class: "hint" }, "via team only");
    }
    return [entityCell(avatar(op, "sm"), op, admin ? "/users/" + enc(op) : "", op === me.username ? "you" : ""), roleCell, (via[op] || []).join(", "), storageCell(op), control];
  });
  const teamItems = Object.entries(g.teams || {}).sort().map(([t, role]) => {
    const team = (cache.teams || []).find((x) => x.name === t);
    const detach = frozen ? "" : button([icon("trash", 15), el("span", {}, "Detach")], () => detachTeam(id, t), "ghost danger-ghost compact-btn");
    if (detach) detach.setAttribute("aria-label", "Detach @" + t);
    return el("li", {}, entityCell(tile("team", "sm"), "@" + t, admin ? "/teams/" + enc(t) : "", team ? plural(team.members.length, "member") : ""),
      roleBadge(role), detach);
  });

  const audit = admin ? cache.audit.filter((a) => a.engagement === id).slice(0, 6) : [];
  const owners = Object.entries(g.members).filter(([, r]) => r === "lead").map(([o]) => o);
  const nMembers = Object.keys(g.members).length, nTeams = Object.keys(g.teams || {}).length;
  const myRole = g.members[me.username];

  const banner = state === "archived"
    ? el("div", { class: "banner neutral" }, el("strong", {}, "Archived" + (m.archived_at ? " on " + new Date(m.archived_at).toLocaleDateString() : "") + ". "),
        `Stored as a ${bytes(m.archive_bytes)} zip${m.saved_percent ? ` (saved ${Math.round(m.saved_percent)}%)` : ""}. It's read-only: members can't sync and members or teams can't be changed until it's restored.`)
    : busy ? el("div", { class: "banner warning" }, el("strong", {}, state[0].toUpperCase() + state.slice(1) + "… "), "All actions are paused until the job finishes. Progress is shown at the bottom right.")
    : "";

  const changeOwnerOK = canManage && !busy && state === "active";
  const archiveOK = admin && !busy && state === "active";
  const restoreOK = admin && !busy && state === "archived";
  const exportBtn = admin && !busy ? button([icon("download"), "Export zip"], () => startJob(id, "export")) : "";
  const moreItems = [
    changeOwnerOK ? { label: "Change owner…", icon: "user", onSelect: () => changeOwnerDialog(g, owners) } : null,
    restoreOK ? { label: "Restore…", icon: "refresh", onSelect: () => restoreEngagement(id) } : null,
    archiveOK ? { label: "Archive…", icon: "archive", danger: true, onSelect: () => archiveEngagement(id) } : null,
  ].filter(Boolean);
  const moreBtn = moreItems.length ? rowMenu("More actions for " + id, moreItems) : "";
  if (moreBtn) moreBtn.classList.add("head-menu");

  const bcastStat = statCard("info", "Broadcasts · 24 h", "—", "Loading…");
  const setBcastStat = (items, capped) => {
    const day = Date.now() - 864e5;
    const recent = items.filter((b) => new Date(b.created_at) > day);
    const hot = recent.filter((b) => b.severity === "high" || b.severity === "critical").length;
    bcastStat.querySelector(".eng-stat-value").textContent = String(recent.length) + (capped && recent.length === items.length ? "+" : "");
    const sub = bcastStat.querySelector(".eng-stat-sub");
    sub.replaceChildren(hot ? el("span", { class: "hot" }, plural(hot, "high or critical", "high or critical")) : items.length ? ["Latest ", when(items[0].created_at)] : "None posted yet");
  };
  const bcastFail = () => { bcastStat.querySelector(".eng-stat-sub").textContent = "Unavailable"; };

  const stats = el("div", { class: "eng-stats" },
    statCard("users", "Members", String(nMembers), [plural(owners.length, "owner"), " · ", plural(nTeams, "team")]),
    statCard("file", "Files", String(m.files ?? 0), m.last_write ? ["Last write ", when(m.last_write)] : "No writes yet"),
    state === "archived"
      ? statCard("archive", "Archive", bytes(m.archive_bytes), "Compressed zip")
      : statCard("drive", "Live content", bytes(m.live_bytes), m.encrypted ? "Encrypted at rest" : "Not encrypted at rest"),
    bcastStat);

  const peopleHint = [owners.length ? ["Owned by ", owners.map((o, i) => [i ? ", " : "", opLink(o)])] : "No owner",
    myRole ? [". Your role: ", roleBadge(myRole)] : admin ? ". You're not a member; admins manage every engagement." : ""].flat(Infinity);

  const storageRows = [
    ["Live content", bytes(m.live_bytes)],
    state === "archived" ? ["Archive", bytes(m.archive_bytes) + " zip"] : ["Stored", m.scanned_at ? [bytes(m.stored_bytes), el("span", { class: "hint" }, " · scanned "), when(m.scanned_at)] : el("span", { class: "faint" }, "not scanned yet")],
    state !== "archived" ? ["Reclaimable", bytes(m.reclaimable_bytes)] : null,
    ["Encrypted at rest", m.encrypted ? "Yes" : "No"],
  ].filter(Boolean);
  const storageCard = el("section", { class: "card eng-side-card" },
    el("div", { class: "card-head" }, el("h2", {}, "Storage")),
    el("dl", { class: "kv-list compact" }, storageRows.map(([k, v]) => el("div", {}, el("dt", {}, k), el("dd", {}, v)))));
  const settingsRows = [
    changeOwnerOK ? mgmtRow("Change owner", "Hand the engagement to another member. The current owner stays on it as an operator.",
      button("Change owner…", () => changeOwnerDialog(g, owners), "secondary")) : "",
    restoreOK ? mgmtRow("Restore engagement", "Re-creates every file from the archive, checks them, and makes the engagement writable again.",
      button("Restore…", () => restoreEngagement(id), "secondary")) : "",
  ].filter(Boolean);
  const settingsCard = settingsRows.length ? el("section", { class: "card eng-side-card" },
    el("div", { class: "card-head" }, el("h2", {}, "Settings")), settingsRows) : "";

  return page({ title: id, crumbs: [["Engagements", "/engagements"]], tile: engTile(state, "lg"), badges: [engBadge(state)], actions: [exportBtn, moreBtn],
    meta: [iconCount("users", plural(nMembers, "member"), "Members"),
      el("span", { class: "icon-count" }, icon("file", 15), plural(m.files ?? 0, "file") + " · " + bytes(state === "archived" ? m.archive_bytes : m.live_bytes)),
      el("span", { class: "icon-count", title: "Last write" }, icon("clock", 15), m.last_write ? ["Last write ", when(m.last_write)] : "No writes yet")] },
    banner,
    stats,
    broadcastsFeed(id, setBcastStat, bcastFail),
    psec("People and access", { hint: peopleHint, cls: "eng-people" },
      el("div", { class: "sub-head" }, el("h3", {}, "Members ", el("span", { class: "tab-count" }, String(memberRows.length))),
        frozen ? "" : button([icon("userPlus"), "Add member"], () => addMemberDialog(g), "secondary")),
      el("div", { class: "card flush" }, table([{ label: "Operator", cls: "c-main" }, { label: "Role", cls: "c-role" }, { label: "Granted via" }, { label: "Storage" }, { label: "", cls: "actions" }], memberRows, { text: "No members." })),
      formerOwners.length ? el("p", { class: "hint" }, "Also stored by former members: ", formerOwners.map(([op, n], i) => [i ? ", " : "", op + " (" + bytes(n) + ")"])) : "",
      el("div", { class: "sub-head" }, el("h3", {}, "Teams ", el("span", { class: "tab-count" }, String(teamItems.length))),
        frozen ? "" : button([icon("plus"), "Attach team"], () => attachTeamDialog(g), "secondary")),
      teamItems.length ? el("ul", { class: "card flush access-list" }, teamItems)
        : el("p", { class: "inline-empty" }, icon("users", 15), frozen ? "No teams attached." : "No teams attached. Attaching one gives all its members a role here."),
      teamItems.length ? el("p", { class: "hint" }, "Every member of an attached team gets its role here. Teams grant operator or viewer, never owner.") : ""),
    admin ? psec("Audit trail", { actions: [link("All events ›", "/audit?eng=" + enc(id))] }, el("div", { class: "card flush" }, auditTable(audit, true))) : "",
    el("div", { class: "eng-lower" + (settingsCard ? "" : " single") }, storageCard, settingsCard),
    archiveOK ? psec("Danger zone", { cls: "danger-zone eng-danger" },
      mgmtRow("Archive engagement", "Freezes it, packs every file into one compressed, encrypted zip, verifies it, then deletes the individual stored files. Restore brings it back.",
        button([icon("archive"), "Archive…"], () => archiveEngagement(id), "danger-outline"), true)) : "");
}

const BCAST_SEVERITY = { info: "neutral", low: "outline", medium: "warning", high: "danger", critical: "danger-solid" };
const BCAST_KIND = { finding: "Finding", data: "Data", note: "Note" };
let lastInput = Date.now();
for (const ev of ["pointerdown", "keydown", "wheel", "touchstart"]) {
  document.addEventListener(ev, () => { lastInput = Date.now(); }, { passive: true, capture: true });
}
const BCAST_ACTIVE_MS = 5 * 60 * 1000;
const BCAST_FETCH = 100;
const BCAST_STEP = 6;
function broadcastsFeed(id, onItems, onFail) {
  const status = el("p", { class: "hint feed-status", role: "status" }, "Loading broadcasts…");
  const list = el("ol", { class: "feed", "aria-label": "Team broadcasts, newest first" });
  const more = el("button", { type: "button", class: "secondary feed-more", hidden: true });
  const foot = el("div", { class: "feed-foot", hidden: true }, more);
  const note = el("p", { class: "hint feed-note", role: "status", hidden: true });
  const card = el("div", { class: "card flush feed-card" }, note, status, list, foot);
  const sec = psec("Activity", { hint: "Findings, data and notes that members and their agents broadcast to the whole team.", cls: "eng-activity" }, card);
  let timer = 0, newest = null, items = [], shown = BCAST_STEP;
  const draw = () => {
    if (!items.length) {
      list.replaceChildren();
      list.hidden = true;
      foot.hidden = true;
      status.hidden = false;
      status.className = "feed-empty";
      status.replaceChildren(tile("engagement", "sm"), el("span", {}, el("strong", {}, "No broadcasts yet. "), "When a member or their agent posts a finding, data or a note, it shows up here."));
      return;
    }
    status.hidden = true;
    list.hidden = false;
    list.replaceChildren(...items.slice(0, shown).map(feedItem));
    const left = items.length - shown;
    foot.hidden = left <= 0 && shown <= BCAST_STEP;
    more.hidden = false;
    if (left > 0) { more.textContent = `Show more (${left} older)`; more.dataset.mode = "more"; }
    else { more.textContent = "Show fewer"; more.dataset.mode = "less"; }
  };
  more.addEventListener("click", () => {
    if (more.dataset.mode === "more") shown += BCAST_STEP;
    else { shown = BCAST_STEP; sec.scrollIntoView({ block: "start" }); }
    draw();
  });
  const refresh = async () => {
    if (timer && !sec.isConnected) { clearInterval(timer); return; }
    if (document.hidden || $("#shell").classList.contains("hidden")) return;
    if (timer && Date.now() - lastInput > BCAST_ACTIVE_MS) return;
    try {
      const r = await api("GET", `engagements/${enc(id)}/broadcasts?after=-1&limit=${BCAST_FETCH}`);
      const next = [...(r.broadcasts || [])].reverse();
      const top = next.length ? next[0].id : 0;
      onItems(next, next.length >= BCAST_FETCH);
      note.hidden = true;
      if (top !== newest) {
        newest = top;
        items = next;
        draw();
      }
    } catch (err) {
      if (newest === null) {
        status.className = "hint feed-status";
        status.hidden = false;
        status.textContent = "Couldn't load broadcasts: " + err.message;
        onFail();
      } else {
        note.textContent = "Couldn't refresh broadcasts: " + err.message;
        note.hidden = false;
      }
    }
  };
  refresh();
  timer = setInterval(refresh, 30000);
  return sec;
}
function feedItem(b) {
  const sev = b.severity || "info";
  return el("li", { class: "feed-item sev-" + sev },
    el("div", { class: "feed-sev" }, badge(sev[0].toUpperCase() + sev.slice(1), BCAST_SEVERITY[sev] || "neutral")),
    el("div", { class: "feed-main" },
      el("div", { class: "feed-head" },
        el("strong", { class: "feed-title" }, b.title),
        el("span", { class: "feed-time" }, when(b.created_at))),
      el("div", { class: "feed-meta" },
        el("span", { class: "feed-kind" }, BCAST_KIND[b.kind] || b.kind),
        el("span", { class: "feed-by" }, avatar(b.operator, "xs"), b.operator),
        b.agent ? el("span", { class: "feed-agent", title: "Posted by " + b.operator + "'s " + b.agent + " agent" }, icon("monitor", 13), b.agent + " agent") : ""),
      b.body ? el("p", { class: "feed-body" }, b.body) : "",
      b.path ? el("code", { class: "path feed-path", title: "Vault note" }, icon("file", 13), b.path) : ""));
}

function addMemberDialog(g) {
  const candidates = activeOperators().filter((o) => !(o.name in g.members));
  if (!candidates.length) return toast("Every active operator is already a member.", true);
  formDialog({
    title: `Add a member to ${g.id}`, submitLabel: "Add member",
    fields: [
      { name: "operator", label: "Operator", type: "select", required: true, options: candidates.map((o) => o.name) },
      { name: "role", label: "Role", type: "select", options: ["operator", "viewer"], value: "operator", hint: "Viewers can read everything and write nothing." },
    ],
    onSubmit: async (v) => { await api("POST", "members", { engagement: g.id, operator: v.operator, role: v.role }); toast(`${v.operator} added as ${v.role}`); await render(false); },
  });
}

function attachTeamDialog(g) {
  const candidates = (cache.teams || []).filter((t) => !(t.name in (g.teams || {})));
  if (!candidates.length) return toast("No other teams to attach. Create one under Teams.", true);
  formDialog({
    title: `Attach a team to ${g.id}`, submitLabel: "Attach team",
    fields: [
      { name: "team", label: "Team", type: "select", required: true, options: candidates.map((t) => ({ value: t.name, label: "@" + t.name })) },
      { name: "role", label: "Role for its members", type: "select", options: ["operator", "viewer"], value: "operator" },
    ],
    onSubmit: async (v) => { await api("POST", "members", { engagement: g.id, team: v.team, role: v.role }); toast(`@${v.team} attached`); await render(false); },
  });
}

function changeOwnerDialog(g, owners) {
  const candidates = Object.keys(g.members).filter((o) => !owners.includes(o) && activeOperators().some((u) => u.name === o));
  if (!candidates.length) return toast("Add the new owner as a member first.", true);
  formDialog({
    title: `Change the owner of ${g.id}`, submitLabel: "Make owner",
    fields: [{ name: "owner", label: "New owner", type: "select", options: candidates }],
    onSubmit: async (v) => {
      await api("POST", "members", { engagement: g.id, operator: v.owner, role: "lead" });
      for (const o of owners) await api("POST", "members", { engagement: g.id, operator: o, role: "operator" });
      toast(`${v.owner} now owns ${g.id}`);
      await render(false);
    },
  });
}

async function removeMember(eng, op) {
  if (!(await confirmDanger({ title: `Remove ${op} from ${eng}?`, body: "Their direct access ends. If a team still grants them access, they keep that role.", confirmLabel: "Remove member" }))) return;
  const r = await api("DELETE", "members?" + new URLSearchParams({ engagement: eng, operator: op }));
  toast(r && r.note ? r.note : `${op} removed`);
  await render(false);
}

async function detachTeam(eng, team) {
  if (!(await confirmDanger({ title: `Detach @${team} from ${eng}?`, body: "Members who only had access through this team lose it.", confirmLabel: "Detach team" }))) return;
  await api("DELETE", "members?" + new URLSearchParams({ engagement: eng, team }));
  toast(`@${team} detached`);
  await render(false);
}

const JOBS_KEY = "ss-jobs";
const jobs = new Map();
function saveJobs() { try { sessionStorage.setItem(JOBS_KEY, JSON.stringify([...jobs.values()].filter((j) => j.job.state === "running").map((j) => j.job))); } catch {  } }

async function startJob(eng, kind) {
  const j = await api("POST", `engagements/${enc(eng)}/${kind}`, {});
  trackJob(j);
  if (kind !== "export") await render(false);
}

function trackJob(j) {
  jobs.set(j.id, { job: j });
  saveJobs();
  drawJobs();
  poll(j.id);
}

async function poll(id) {
  const entry = jobs.get(id);
  while (entry && entry.job.state === "running") {
    await new Promise((r) => setTimeout(r, 700));
    try { entry.job = await api("GET", "jobs/" + enc(id)); }
    catch (err) { entry.job = { ...entry.job, state: "failed", error: err.message }; }
    drawJobs();
  }
  saveJobs();
  if (entry && entry.job.kind !== "export" && parseRoute().name !== "account") render(false);
}

function drawJobs() {
  const box = $("#jobs");
  box.replaceChildren(...[...jobs.values()].map(({ job: j }) => {
    const label = { archive: "Archive", restore: "Restore", export: "Export" }[j.kind] + " · " + j.engagement;
    const m = /(\d+)\/(\d+)/.exec(j.progress || "");
    const r = j.result || {};
    let body;
    if (j.state === "running") {
      body = [el("progress", m ? { max: m[2], value: m[1] } : {}), el("span", { class: "hint" }, j.progress || "starting…")];
    } else if (j.state === "failed") {
      body = el("p", { class: "msg error", role: "alert" }, j.error || "failed");
    } else if (j.kind === "export") {
      body = [el("span", { class: "hint" }, `Ready: ${bytes(r.bytes)}. The link works once.`),
        el("a", { class: "btn primary", href: "/console/api/exports/" + enc(j.id), download: r.filename || j.engagement + ".zip" }, "Download zip")];
    } else if (j.kind === "archive") {
      const pct = r.live_stored_bytes ? Math.round(100 * (1 - r.archive_bytes / r.live_stored_bytes)) : 0;
      body = el("span", { class: "hint" }, `Done: ${r.files} files in ${bytes(r.archive_bytes)} (${pct}% smaller), ${bytes(r.freed_bytes)} freed.`);
    } else {
      body = el("span", { class: "hint" }, `Done: ${r.files} files are live again.`);
    }
    const close = j.state === "running" ? "" : el("button", { class: "icon-btn", "aria-label": "Dismiss", onclick: () => { jobs.delete(j.id); drawJobs(); } }, "×");
    return el("div", { class: "job " + j.state }, el("div", { class: "job-head" }, el("strong", {}, label), close), body);
  }));
}

function resumeJobs() {
  let saved = [];
  try { saved = JSON.parse(sessionStorage.getItem(JOBS_KEY) || "[]"); } catch {  }
  for (const j of saved) if (!jobs.has(j.id)) trackJob(j);
}

const pwPolicy = () => (me && me.password_policy) || { min_length: 12 };
function pwRules(p = pwPolicy()) {
  const parts = [`at least ${p.min_length} characters`];
  for (const [k, w] of [["min_upper", "uppercase letter"], ["min_lower", "lowercase letter"], ["min_digits", "digit"], ["min_symbols", "symbol"]]) {
    if (p[k] > 0) parts.push(`${p[k]} ${w}${p[k] > 1 ? "s" : ""}`);
  }
  return parts.length > 1 ? parts.slice(0, -1).join(", ") + " and " + parts.at(-1) : parts[0];
}
const userState = (u) => u.deleted ? ["deleted", "Deleted", "st-revoked"] : u.revoked ? ["blocked", "Blocked", "st-revoked"] : !u.login ? ["nologin", "No sign-in", "st-expired"]
  : u.must_change ? ["temp", "Temporary password", "st-expiring"] : ["active", "Active", "st-active"];
const roleTag = (admin) => admin ? el("span", { class: "role-tag admin" }, icon("shield", 14), "Admin") : el("span", { class: "role-tag" }, "Member");

async function pageUsers(_p, query) {
  await load("operators", "engagements");
  const engsOf = (name) => cache.engagements.filter((g) => name in g.members);
  const search = searchBox("Search users…", query.get("q") || "");
  const roleSel = el("select", { "aria-label": "Filter by role" }, el("option", { value: "" }, "All roles"), el("option", { value: "admin" }, "Admin"), el("option", { value: "member" }, "Member"));
  roleSel.value = ["admin", "member"].includes(query.get("role")) ? query.get("role") : "";
  const stSel = el("select", { "aria-label": "Filter by sign-in status" }, el("option", { value: "" }, "All statuses"),
    [["active", "Active"], ["temp", "Temporary password"], ["nologin", "No sign-in"], ["blocked", "Blocked"], ["deleted", "Deleted"]].map(([v, l]) => el("option", { value: v }, l)));
  stSel.value = query.get("status") || "";
  const pt = pagedTable("user");
  const draw = (sync = true) => {
    const q = search.value.trim().toLowerCase();
    const list = cache.operators.filter((u) => (!q || u.name.toLowerCase().includes(q))
      && (!roleSel.value || (roleSel.value === "admin") === !!u.admin) && (!stSel.value || userState(u)[0] === stSel.value));
    pt.draw(
      [{ label: "User", cls: "c-main" }, { label: "Role" }, { label: "Sign-in" }, { label: "Engagements" }, { label: "Devices", num: true }],
      list.map((u) => {
        const [, label, cls] = userState(u);
        const engs = engsOf(u.name);
        return { href: "/users/" + enc(u.name), cells: [
          entityCell(avatar(u.name), u.name, "/users/" + enc(u.name), u.name === me.username ? "You" : ""),
          roleTag(u.admin), el("span", { class: "status " + cls }, label),
          el("span", { title: engs.map((g) => g.id).join(", ") }, plural(engs.length, "engagement")),
          String(u.devices)] };
      }),
      { text: cache.operators.length ? "No users match these filters." : "No users yet.", kind: cache.operators.length ? undefined : "user" });
    if (sync) {
      const p = new URLSearchParams();
      if (search.value.trim()) p.set("q", search.value.trim());
      if (roleSel.value) p.set("role", roleSel.value);
      if (stSel.value) p.set("status", stSel.value);
      const to = "/users" + (p.toString() ? "?" + p : "");
      if (here() !== to) history.replaceState(null, "", to);
    }
  };
  search.addEventListener("input", () => draw());
  roleSel.addEventListener("change", () => draw());
  stSel.addEventListener("change", () => draw());
  draw(false);
  const pg = page({ title: "Users", actions: [button([icon("plus"), "New user"], newUserDialog, "primary")], lead: "Manage operators, permissions and credentials." },
    el("div", { class: "toolbar" }, searchWrap(search), roleSel, stSel),
    pt.card);
  pg.classList.add("page-fill");
  return pg;
}

function newUserDialog() {
  formDialog({
    title: "New user", submitLabel: "Create user",
    body: "They get a temporary password, shown once. At their first sign-in they must choose their own before they can do anything else.",
    fields: [
      { name: "name", label: "Username", required: true, pattern: "[a-z0-9][a-z0-9_\\-]{0,31}", hint: "Lowercase letters, digits, - and _. Also their name in the vault." },
      { name: "admin", label: "Admin (can see and manage everything)", type: "checkbox" },
    ],
    onSubmit: async (v) => {
      const r = await api("POST", "users", { name: v.name, admin: v.admin });
      go("/users/" + enc(v.name));
      secretDialog({ title: `Temporary password for ${r.name}`, value: r.temporary_password,
        note: `Shown only once. Give it to ${r.name} privately: they sign in at ${location.origin} and must choose their own password first. Add a device for them on their page so ss can sync.` });
    },
  });
}

function profilePage(o) {
  const { name, u, engs, teams, devices, codes, account } = o;
  const self = name === me.username;
  const viewerAdmin = isAdmin();
  const revoked = !!(u && u.revoked);
  const [, stLabel, stCls] = u ? userState(u) : ["active", "Active", "st-active"];
  const signin = !u ? "Enabled" : u.deleted ? "Deleted" : u.revoked ? "Blocked" : !u.login ? "No sign-in yet" : u.must_change ? "Temporary password (not changed yet)" : "Enabled";

  const adminActions = () => {
    if (account || self || !viewerAdmin || u.deleted) return [];
    if (revoked) {
      const unblockBtn = button("Unblock…", async () => {
        if (!(await confirmDanger({ title: `Unblock ${name}?`, body: (u.admin ? "They get their admin rights back, and they can" : "They can") + " sign in again with their current password, their devices work again, and their team access comes back. If their password may have leaked, reset it first. Devices you revoked one by one stay revoked.", confirmLabel: "Unblock user", danger: false }))) return;
        await api("POST", `users/${enc(name)}/unblock`, {}); toast(`${name} unblocked`); await render(false);
      });
      const deleteBtn = button([icon("trash"), "Delete user…"], async () => {
        if (!(await confirmDanger({ title: `Delete ${name} permanently?`, body: "Removes their sign-in, devices, device codes, teams and engagement access for good. The audit log keeps their name, the name can't be used again, and files they wrote stay in the engagements. This can't be undone.", confirmLabel: "Delete user", typeToConfirm: name }))) return;
        await api("DELETE", `users/${enc(name)}`); toast(`${name} deleted`); await render(false);
      }, "danger-outline");
      const resetBlocked = button("Reset password…", async () => {
        if (!(await confirmDanger({ title: `Reset ${name}'s password?`, body: "They stay blocked. When you unblock them, they sign in with this temporary password and must choose their own.", confirmLabel: "Reset password", danger: false }))) return;
        const r = await api("POST", `users/${enc(name)}/reset`, {});
        await render(false);
        secretDialog({ title: `Temporary password for ${name}`, value: r.temporary_password, note: "Shown only once. They must choose their own at the next sign-in." });
      });
      return [psec("Danger zone", { cls: "danger-zone" },
        mgmtRow("Reset password", "Replace a password that may have leaked before you unblock them.", resetBlocked),
        mgmtRow("Unblock user", "Restore their sign-in, devices and team access" + (u.admin ? ", and their admin rights." : "."), unblockBtn),
        mgmtRow("Delete user", "Permanent. The audit log keeps their name; nothing else about the account stays.", deleteBtn, true))];
    }
    const resetBtn = button(u.login ? "Reset password…" : "Give a sign-in…", async () => {
      if (!(await confirmDanger({ title: u.login ? `Reset ${name}'s password?` : `Give ${name} a console sign-in?`,
        body: "They get a new temporary password and must choose their own at the next sign-in. Their current sessions end.", confirmLabel: u.login ? "Reset password" : "Create sign-in", danger: false }))) return;
      const r = await api("POST", `users/${enc(name)}/reset`, {});
      await render(false);
      secretDialog({ title: `Temporary password for ${name}`, value: r.temporary_password, note: "Shown only once. They must choose their own at the next sign-in." });
    });
    const adminBtn = button(u.admin ? "Remove admin…" : "Make admin…", async () => {
      const ok = await confirmDanger(u.admin
        ? { title: `Remove admin rights from ${name}?`, body: "They will only see the engagements they are on, in the console and in ss.", confirmLabel: "Remove admin" }
        : { title: `Make ${name} an admin?`, body: "They can see and manage everything: users, engagements, teams, devices, archives and the audit log.", confirmLabel: "Make admin", danger: false });
      if (!ok) return;
      await api("POST", `users/${enc(name)}/admin`, { admin: !u.admin }); await render(false);
    });
    const revokeBtn = button([icon("ban"), "Block user…"], async () => {
      if (!(await confirmDanger({ title: `Block ${name}?`, body: "Their sign-in and devices stop working immediately and their team access is removed. Their files stay readable by the team. You can unblock them later.", confirmLabel: "Block user", typeToConfirm: name }))) return;
      await api("POST", `users/${enc(name)}/revoke`, {}); toast(`${name} blocked`); await render(false);
    }, "danger-outline");
    return [
      psec("Account management", {},
        mgmtRow(u.login ? "Reset password" : "Console sign-in", u.login ? "Issue a new temporary password. They choose their own at the next sign-in." : "Give them a temporary password so they can sign in here.", resetBtn),
        mgmtRow(u.admin ? "Remove admin rights" : "Make admin", u.admin ? "They keep access only to the engagements they are on." : "Admins see and manage everything.", adminBtn)),
      psec("Danger zone", { cls: "danger-zone" },
        mgmtRow("Block user", "Their sign-in and devices stop working immediately. You can unblock them later, or delete them for good.", revokeBtn, true)),
    ];
  };

  const securitySection = () => {
    if (!account) return "";
    const form = el("form", { class: "stack narrow-form" },
      el("div", { class: "field" }, el("label", { for: "acc-cur" }, "Current password"), el("input", { id: "acc-cur", name: "current", type: "password", autocomplete: "current-password", required: true })),
      el("div", { class: "field" }, el("label", { for: "acc-new" }, "New password"), el("input", { id: "acc-new", name: "new", type: "password", autocomplete: "new-password", minlength: String(pwPolicy().min_length), required: true, "aria-describedby": "acc-new-h" }), el("span", { id: "acc-new-h", class: "hint" }, "Minimum: " + pwRules() + ".")),
      el("div", { class: "field" }, el("label", { for: "acc-rep" }, "Confirm new password"), el("input", { id: "acc-rep", name: "repeat", type: "password", autocomplete: "new-password", minlength: String(pwPolicy().min_length), required: true })),
      el("p", { class: "msg error hidden", role: "alert" }),
      el("div", {}, el("button", { type: "submit" }, "Update password")));
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      formError(form);
      try { await changePassword(form); toast("Password changed. Sign in with the new password."); showAuth("login"); }
      catch (err) { formError(form, err.message); }
    });
    return psec("Security", { hint: "Changing your password signs you out everywhere, this browser included." },
      el("div", { class: "mgmt-row form-row" }, el("div", {}, el("strong", {}, "Password"), el("p", { class: "hint" }, "Choose " + pwRules() + ". A passphrase works well.")), form));
  };

  let view;
  const statTile = (ic, n, label, tab) => {
    const b = el("button", { type: "button", class: "stat-tile" }, icon(ic, 18), el("b", {}, String(n)), el("span", {}, label));
    b.addEventListener("click", () => view.select(tab));
    return b;
  };
  const canRevokeDevices = viewerAdmin && !revoked;
  const codesPath = account ? "me/enroll-codes" : `users/${enc(name)}/enroll-codes`;
  const canAddDevice = !revoked && (account || viewerAdmin);
  const info = [["Username", el("span", { class: "mono" }, name)],
    ["Access level", (u ? u.admin : o.admin) ? "Administrator: sees and manages everything (console and ss CLI)" : "Member: sees the engagements they are on"],
    ["Console sign-in", signin], u ? ["Created", when(u.created_at)] : null].filter(Boolean);
  const tabs = [
    { id: "overview", label: "Overview", render: () => [
      el("div", { class: "stat-tiles" },
        statTile("folderLock", engs.length, "Engagements", "engagements"), statTile("users", teams.length, "Teams", "teams"),
        statTile("monitor", devices.filter((d) => !d.revoked).length, "Active devices", "devices"), statTile("key", codes.length, "Pending device codes", "devices")),
      psec("Account information", {}, el("dl", { class: "kv-list" }, info.map(([k, v]) => el("div", {}, el("dt", {}, k), el("dd", {}, v))))),
      securitySection(),
      ...adminActions(),
    ] },
    { id: "engagements", label: "Engagements", count: engs.length, render: () => el("div", { class: "card flush" }, table([{ label: "Engagement", cls: "c-main" }, { label: "Role" }, { label: "Last write" }],
      engs.map((g) => ({ href: "/engagements/" + enc(g.id), cells: [entityCell(engTile(g.state, "sm"), g.id, "/engagements/" + enc(g.id), ""), roleBadge(g.members[name]), when(metricsOf(g.id).last_write)] })),
      { kind: "engagement", title: "No engagements", text: account ? "You aren't on any engagement yet. Create one under Engagements, or ask its owner to add you." : "Not on any engagement. Add them from an engagement's page." })) },
    { id: "teams", label: "Teams", count: teams.length, render: () => psec("Teams", {
      actions: !account && viewerAdmin && !revoked ? [button([icon("plus"), "Add to team"], () => addToTeamDialog(name, teams), "secondary")] : [],
      hint: account && !viewerAdmin ? "Teams give their members a role on every engagement they're attached to. Admins manage team membership." : "Teams give their members a role on every engagement they're attached to." },
      el("div", { class: "card flush" }, table([{ label: "Team", cls: "c-main" }, { label: "Members" }, { label: "Engagements" }, ...(account ? [] : [{ label: "", cls: "actions" }])],
        teams.map((t) => {
          const href = viewerAdmin ? "/teams/" + enc(t.name) : "";
          const cells = [entityCell(tile("team", "sm"), "@" + t.name, href, ""), iconCount("users", t.count, "Members"),
            Object.entries(t.engagements || {}).sort().map(([e, r], i) => [i ? ", " : "", engLink(e), el("span", { class: "hint" }, " " + roleName(r).toLowerCase())])];
          if (!account) cells.push(rowMenu("Actions for @" + t.name, [{ label: "Remove from team…", icon: "trash", danger: true, onSelect: async () => {
            if (!(await confirmDanger({ title: `Remove ${name} from @${t.name}?`, body: "They lose every access granted through this team.", confirmLabel: "Remove from team" }))) return;
            try { await api("DELETE", `teams/${enc(t.name)}/members/${enc(name)}`); await render(false); } catch (err) { toast(err.message, true); }
          } }]));
          return href ? { href, cells } : cells;
        }),
        { kind: "team", title: "Not in any team", text: account ? "An admin can add you to a team." : "Add them to a team to grant access to its engagements." }))) },
    { id: "devices", label: "Devices", count: devices.length, render: () => [
      psec("Devices", {
        actions: canAddDevice ? [button([icon("plus"), "Add device"], () => addDeviceDialog(name, codesPath, account), account ? "primary" : "secondary")] : [],
        hint: (account ? "Each machine that runs ss is a device. Add one with a single-use code; its certificate then renews itself."
          : `Each machine ${name} runs ss on is a device.` + (viewerAdmin && !revoked ? " Add device creates a single-use code to hand to them." : ""))
          + (account && !viewerAdmin ? " Ask an admin to revoke a lost one." : "") },
        el("div", { class: "card flush" }, table([{ label: "Device", cls: "c-main" }, { label: "Certificate expires" }, { label: "Status" }, ...(canRevokeDevices ? [{ label: "", cls: "actions" }] : [])],
          devices.map((d) => [entityCell(tile("device", "sm"), d.id, "", ""), when(d.not_after),
            d.revoked ? el("span", { class: "status st-revoked" }, "Revoked") : el("span", { class: "status st-active" }, "Active"),
            ...(canRevokeDevices ? [d.revoked ? "" : rowMenu("Actions for device " + d.id, [{ label: "Revoke device…", icon: "ban", danger: true, onSelect: async () => {
              if (!(await confirmDanger({ title: `Revoke device ${d.id}?`, body: "It is cut off immediately and can't log back in: the machine needs a new device code.", confirmLabel: "Revoke device" }))) return;
              try { await api("POST", `devices/${enc(name)}/${enc(d.id)}/revoke`, {}); await render(false); } catch (err) { toast(err.message, true); }
            } }])] : [])]),
          { kind: "device", title: "No devices yet", text: canAddDevice ? "Add device creates a code; ss login with it on the new machine." : "They appear after the first ss login." }))),
      codes.length ? psec("Pending device codes", { hint: "Each code adds one device. It stops working once used, cancelled or expired." },
        el("div", { class: "card flush" }, table([{ label: "Code", cls: "c-main" }, { label: "Expires" }, { label: "Created by" }, ...(canAddDevice ? [{ label: "", cls: "actions" }] : [])],
          codes.map((c) => [entityCell(tile("key", "sm"), c.device_name || "Unnamed device", "", el("code", { class: "sub-mono" }, "ssc_" + c.id.slice(0, 8) + "…")),
            when(c.expires_at), (c.created_by || "").replace(/^console:/, "") || "—",
            ...(canAddDevice ? [button("Cancel", async () => {
              if (!(await confirmDanger({ title: "Cancel this code?", body: "It can no longer add a device. You can create a new one at any time.", confirmLabel: "Cancel code" }))) return;
              await api("DELETE", `${codesPath}/${enc(c.id)}`); toast("Code cancelled"); await render(false);
            }, "secondary")] : [])])))) : "",
    ] },
  ];
  view = tabsView(tabs, o.query.get("tab"));
  const isAdm = u ? u.admin : o.admin;
  return page({ title: name, h1Label: account ? "Account" : name, crumbs: [account ? ["Account", "/account"] : ["Users", "/users"]], tile: avatar(name, "lg"),
    badges: [isAdm ? badge("Admin", "accent") : (account ? "" : badge("Member", "neutral")), self ? el("span", { class: "you" }, "You") : ""],
    meta: [el("span", { class: "status " + stCls }, stLabel === "Active" ? "Active account" : stLabel)],
    actions: account ? (viewerAdmin ? [el("a", { class: "btn", href: "/users/" + enc(name) }, "View as admin")] : [])
      : self ? [el("a", { class: "btn", href: "/account" }, "Account settings")] : [] },
    view);
}

async function pageUser(name, query) {
  await load("operators", "engagements", "teams", "metrics");
  const u = cache.operators.find((x) => x.name === name);
  if (!u) return page({ title: name, crumbs: [["Users", "/users"]] }, emptyState({ kind: "user", title: "User not found", text: "No such user.", action: link("Back to users", "/users") }));
  const [devices, codes] = await Promise.all([api("GET", "devices?operator=" + enc(name)), u.revoked ? [] : api("GET", `users/${enc(name)}/enroll-codes`)]);
  return profilePage({ name, u, query, devices, codes,
    engs: cache.engagements.filter((g) => name in g.members),
    teams: cache.teams.filter((t) => t.members.includes(name)).map((t) => ({ name: t.name, engagements: t.engagements, count: t.members.length })) });
}

function addToTeamDialog(name, current) {
  const options = (cache.teams || []).filter((t) => !current.some((c) => c.name === t.name));
  if (!options.length) return toast(cache.teams.length ? `${name} is already in every team.` : "No teams yet. Create one under Teams.", true);
  formDialog({
    title: `Add ${name} to a team`, submitLabel: "Add to team",
    fields: [{ name: "team", label: "Team", type: "select", options: options.map((t) => ({ value: t.name, label: "@" + t.name })) }],
    onSubmit: async (v) => { await api("POST", `teams/${enc(v.team)}/members`, { operator: name }); toast(`${name} added to @${v.team}`); await render(false); },
  });
}

const CODE_TTLS = [["15m", "15 minutes"], ["1h", "1 hour"], ["24h", "24 hours (the longest)"]];

function addDeviceDialog(name, codesPath, own) {
  formDialog({
    title: own ? "Add a device" : `Add a device for ${name}`, submitLabel: "Create code",
    body: own ? "You get a single-use code. Run ss login with it on the new machine before it expires."
      : `You get a single-use code that adds one device for ${name}. Hand it to them over a channel you trust.`,
    fields: [
      { name: "device_name", label: "Device name (optional)", maxlength: 64, hint: "For example kali-vm or laptop. Only a reminder: shown on pending codes." },
      { name: "ttl", label: "Code expires after", type: "select", value: "15m", options: CODE_TTLS.map(([value, label]) => ({ value, label })) },
    ],
    onSubmit: async (v) => {
      const r = await api("POST", codesPath, { device_name: v.device_name, ttl: v.ttl });
      codeDialog(r, own ? "" : name);
    },
  });
}

function codeDialog(r, forName) {
  const cmd = r.command || `ss login <server> ${r.code}`;
  const copies = [];
  const row = (label, value, copyLabel) => el("div", { class: "field" }, el("span", { class: "code-label" }, label),
    el("div", { class: "code-box" }, el("code", { class: "mono code-value" }, value), copies[copies.push(copyButton(value, copyLabel)) - 1]));
  const left = el("strong", { class: "countdown" });
  const status = el("p", { class: "hint code-expiry", role: "status" }, "Expires in ", left, " (", el("span", {}, new Date(r.expires_at).toLocaleTimeString()), "). It works once.");
  const done = el("button", { type: "button", class: "primary" }, "Done");
  const d = openDialog({ title: forName ? `Device code for ${forName}` : "Your device code", cls: "wide",
    body: "Copy it now: it isn't shown again. On the new machine, run:",
    content: [row("Command", cmd, "Copy command"), row("Code only", r.code, "Copy code"), status], actions: [done], initial: () => copies[0] });
  const end = new Date(r.expires_at).getTime();
  const tick = () => {
    const s = Math.max(0, Math.round((end - Date.now()) / 1000));
    left.textContent = s >= 3600 ? `${Math.floor(s / 3600)} h ${String(Math.floor(s / 60) % 60).padStart(2, "0")} min` : `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
    if (!s) { status.replaceChildren("This code has expired. Create a new one."); status.classList.add("expired"); clearInterval(timer); }
  };
  const timer = setInterval(tick, 1000);
  tick();
  d.addEventListener("close", () => { clearInterval(timer); render(false); });
  done.addEventListener("click", () => d.close());
}

const STALE_DAYS = 30;
const DEVICE_STATUS = {
  active: { label: "Active" },
  stale: { label: `Not seen in ${STALE_DAYS} days` },
  relink: { label: "Needs re-linking" },
  revoked: { label: "Revoked" },
};
function deviceStatus(d) {
  if (d.revoked) return "revoked";
  const now = Date.now();
  if (new Date(d.not_after).getTime() + 120 * 864e5 < now) return "relink";
  const seen = d.last_seen || d.renewed_at || d.created_at;
  if (seen && now - new Date(seen).getTime() > STALE_DAYS * 864e5) return "stale";
  return "active";
}
const deviceStatusBadge = (st) => el("span", { class: "status " + (st === "active" ? "st-active" : st === "revoked" ? "st-revoked" : "st-expiring") }, DEVICE_STATUS[st].label);

function adminAddDeviceDialog() {
  const users = (cache.operators || []).filter((o) => !o.revoked).map((o) => o.name).sort();
  formDialog({
    title: "Add a device", submitLabel: "Create code",
    body: "You get a single-use code that adds one device for the user you choose. Hand it to them over a channel you trust.",
    fields: [
      { name: "user", label: "User", type: "select", value: users[0] || "", options: users.map((n) => ({ value: n, label: n })) },
      { name: "device_name", label: "Device name (optional)", maxlength: 64, hint: "For example kali-vm or laptop. Only a reminder: shown on pending codes." },
      { name: "ttl", label: "Code expires after", type: "select", value: "15m", options: CODE_TTLS.map(([value, label]) => ({ value, label })) },
    ],
    onSubmit: async (v) => {
      const r = await api("POST", `users/${enc(v.user)}/enroll-codes`, { device_name: v.device_name, ttl: v.ttl });
      codeDialog(r, v.user);
    },
  });
}

async function pageDevices(_p, query) {
  const admin = isAdmin();
  let devices, codes;
  if (admin) {
    await load("operators");
    [devices, codes] = await Promise.all([api("GET", "devices"), api("GET", "enroll-codes")]);
  } else {
    [devices, codes] = await Promise.all([api("GET", "me/devices"), api("GET", "me/enroll-codes")]);
  }
  const statuses = devices.map(deviceStatus);
  const count = (st) => statuses.filter((x) => x === st).length;
  const stat = (ic, tone, label, value, sub) => el("div", { class: "stat stat-icon" },
    el("span", { class: "stat-ico tone-" + tone }, icon(ic, 18)),
    el("div", { class: "stat-text" }, el("span", { class: "stat-label" }, label), el("b", { class: "stat-value" }, String(value)), el("span", { class: "hint" }, sub)));
  const codesPathFor = (user) => admin ? `users/${enc(user)}/enroll-codes` : "me/enroll-codes";

  const search = el("input", { type: "search", placeholder: admin ? "Search device or user…" : "Search devices…", value: query.get("q") || "", "aria-label": "Search devices" });
  const opSel = admin ? el("select", { "aria-label": "Filter by user" }, el("option", { value: "" }, "All users"),
    [...new Set(devices.map((d) => d.operator))].sort().map((n) => el("option", { value: n }, n))) : null;
  if (opSel) opSel.value = query.get("operator") || "";
  const stSel = el("select", { "aria-label": "Filter by status" }, el("option", { value: "" }, "All statuses"),
    Object.entries(DEVICE_STATUS).map(([v, s]) => el("option", { value: v }, s.label)));
  stSel.value = DEVICE_STATUS[query.get("status")] ? query.get("status") : "";
  const pt = pagedTable("device");
  const vers = await serverVersions();
  const recSS = vers && vers.recommended_ss, recPlugin = vers && vers.recommended_plugin;
  const verCell = (cur, rec, extra) => cur ? el("div", { class: "two-line ver-cell" }, el("span", {}, cur,
    vers && verLess(cur, vers.min_ss) ? [" ", badge("too old", "danger")] : rec && verLess(cur, rec) ? [" ", badge("update " + rec, "warning")] : ""),
    extra ? el("span", { class: "sub" }, extra) : "") : el("span", { class: "hint" }, "—");
  const cols = [{ label: "Device", cls: "c-main" }, ...(admin ? [{ label: "User" }] : []), { label: "Last seen" }, { label: "ss" }, { label: "Plugin" }, { label: "Certificate" }, { label: "Status" }, ...(admin ? [{ label: "", cls: "actions" }] : [])];
  const draw = (sync = true) => {
    const q = search.value.trim().toLowerCase(), op = opSel ? opSel.value : "", st = stSel.value;
    const list = devices.map((d, i) => [d, statuses[i]]).filter(([d, s]) => (!op || d.operator === op) && (!st || s === st)
      && (!q || [d.id, d.operator].some((v) => (v || "").toLowerCase().includes(q))));
    pt.draw(cols, list.map(([d, s]) => [
      entityCell(tile("device", "sm"), d.id, "", "added " + new Date(d.created_at).toLocaleDateString()),
      ...(admin ? [el("a", { class: "nowrap", href: "/users/" + enc(d.operator) + "?tab=devices" }, d.operator)] : []),
      when(d.last_seen),
      verCell(d.client_version, recSS, d.client_platform),
      verCell(d.plugin_version, recPlugin),
      d.revoked ? el("span", { class: "faint" }, "—") : el("div", { class: "two-line nowrap" }, el("span", {}, new Date(d.not_after) < new Date() ? "Expired" : "Renews itself"), el("span", { class: "sub" }, new Date(d.not_after) < new Date() ? "" : "expires ", when(d.not_after))),
      deviceStatusBadge(s),
      ...(admin ? [d.revoked ? "" : rowMenu("Actions for device " + d.id, [{ label: "Revoke device…", icon: "ban", danger: true, onSelect: async () => {
        if (!(await confirmDanger({ title: `Revoke device ${d.id} (${d.operator})?`, body: "It is cut off immediately and can't renew. To use the machine again, add it as a new device.", confirmLabel: "Revoke device" }))) return;
        try { await api("POST", `devices/${enc(d.operator)}/${enc(d.id)}/revoke`, {}); toast("Device revoked"); await render(false); } catch (err) { toast(err.message, true); }
      } }])] : []),
    ]), { kind: "device", title: devices.length ? "No devices match these filters" : "No devices yet", text: devices.length ? "Clear a filter to see more." : "Add device creates a single-use code; run ss login with it on the machine." });
    const p = new URLSearchParams();
    if (search.value.trim()) p.set("q", search.value.trim());
    if (op) p.set("operator", op);
    if (st) p.set("status", st);
    const tab = new URLSearchParams(location.search).get("tab");
    if (tab) p.set("tab", tab);
    const to = "/devices" + (p.toString() ? "?" + p : "");
    if (sync && here() !== to) history.replaceState(null, "", to);
  };
  search.addEventListener("input", () => draw());
  opSel?.addEventListener("change", () => draw());
  stSel.addEventListener("change", () => draw());
  draw(false);

  const codesTable = () => el("div", { class: "card flush" }, table(
    [{ label: "Code", cls: "c-main" }, ...(admin ? [{ label: "For" }] : []), { label: "Expires" }, { label: "Created by" }, { label: "", cls: "actions" }],
    codes.map((c) => [entityCell(tile("key", "sm"), c.device_name || "Unnamed device", "", el("code", { class: "sub-mono" }, "ssc_" + c.id.slice(0, 8) + "…")),
      ...(admin ? [c.user] : []), when(c.expires_at), (c.created_by || "").replace(/^console:/, "") || "—",
      button("Cancel", async () => {
        if (!(await confirmDanger({ title: "Cancel this code?", body: "It can no longer add a device. You can create a new one at any time.", confirmLabel: "Cancel code" }))) return;
        try { await api("DELETE", `${codesPathFor(c.user)}/${enc(c.id)}`); toast("Code cancelled"); await render(false); } catch (err) { toast(err.message, true); }
      }, "secondary")]),
    { kind: "key", title: "No pending codes", text: "Add device creates a single-use code. It shows here until it is used, cancelled or expires." }));

  const tabs = [
    { id: "devices", label: "Devices", count: devices.length, render: () => [el("div", { class: "toolbar" }, searchWrap(search), opSel || "", stSel), pt.card] },
    { id: "codes", label: "Pending codes", count: codes.length, render: () => psec("Pending device codes", { hint: "Each code adds one device, once. It stops working when used, cancelled or expired." }, codesTable()) },
  ];
  const view = tabsView(tabs, query.get("tab"));

  const pg = page({ title: "Devices",
    lead: admin ? "Every machine that runs ss. Certificates renew themselves; a device not seen for a long time is a candidate to revoke."
      : "The machines you run ss on. Certificates renew themselves; ask an admin to revoke a lost one.",
    actions: [button([icon("plus"), "Add device"], () => (admin ? adminAddDeviceDialog() : addDeviceDialog(me.username, "me/enroll-codes", true)), "primary")] },
    el("div", { class: "stats stats-3" },
      stat("monitor", "success", "Active devices", count("active"), "Seen recently, certificate renewing"),
      stat("clock", "warning", "Need attention", count("stale") + count("relink"), `Not seen in ${STALE_DAYS} days, or must re-link`),
      stat("key", "info", "Pending codes", codes.length, "Single-use, not redeemed yet")),
    view);
  pg.classList.add("page-fill");
  return pg;
}

async function pageTeams(_p, query) {
  await load("teams");
  const search = searchBox("Search teams…", query.get("q") || "");
  const pt = pagedTable("team");
  const draw = () => {
    const q = search.value.trim().toLowerCase().replace(/^@/, "");
    const list = cache.teams.filter((t) => !q || t.name.toLowerCase().includes(q) || t.members.some((m) => m.toLowerCase().includes(q)));
    pt.draw([{ label: "Team", cls: "c-main" }, { label: "Members" }, { label: "Engagements" }],
      list.map((t) => ({ href: "/teams/" + enc(t.name), cells: [entityCell(tile("team"), "@" + t.name, "/teams/" + enc(t.name), ""),
        iconCount("users", t.members.length, t.members.join(", ") || "No members"),
        iconCount("folder", Object.keys(t.engagements || {}).length, Object.keys(t.engagements || {}).join(", ") || "No engagements")] })),
      q ? { text: "No teams match your search." }
        : { kind: "team", title: "No teams yet", text: "Attach a team to an engagement to give all its members a role there.", action: button([icon("plus"), "New team"], newTeamDialog, "primary") });
  };
  search.addEventListener("input", draw);
  draw();
  const pg = page({ title: "Teams", actions: [button([icon("plus"), "New team"], newTeamDialog, "primary")], lead: "Manage operator groups and engagement access." },
    el("div", { class: "toolbar" }, searchWrap(search)),
    pt.card);
  pg.classList.add("page-fill");
  return pg;
}

function newTeamDialog() {
  formDialog({
    title: "New team", submitLabel: "Create team",
    fields: [{ name: "name", label: "Name", required: true, pattern: "[a-z0-9][a-z0-9_\\-]{0,31}", hint: "For example red-team." }],
    onSubmit: async (v) => { await api("POST", "teams", { name: v.name }); go("/teams/" + enc(v.name)); },
  });
}

async function pageTeam(name) {
  await load("teams", "operators");
  const t = cache.teams.find((x) => x.name === name);
  if (!t) return page({ title: "@" + name, crumbs: [["Teams", "/teams"]] }, emptyState({ kind: "team", title: "Team not found", text: "No such team.", action: link("Back to teams", "/teams") }));
  const candidates = activeOperators().filter((o) => !t.members.includes(o.name));
  const engs = Object.entries(t.engagements || {}).sort();
  const addMember = () => {
    if (!candidates.length) return toast("Every active operator is already in this team.", true);
    formDialog({ title: `Add a member to @${name}`, submitLabel: "Add to team",
      fields: [{ name: "operator", label: "Operator", type: "select", options: candidates.map((o) => o.name) }],
      onSubmit: async (v) => { await api("POST", `teams/${enc(name)}/members`, { operator: v.operator }); await render(false); } });
  };
  const removeFromTeam = async (m) => {
    if (!(await confirmDanger({ title: `Remove ${m} from @${name}?`, body: "They lose every access granted through this team.", confirmLabel: "Remove from team" }))) return;
    try { await api("DELETE", `teams/${enc(name)}/members/${enc(m)}`); await render(false); } catch (err) { toast(err.message, true); }
  };
  const opOf = (m) => (cache.operators || []).find((o) => o.name === m) || {};
  return page({ title: "@" + name, crumbs: [["Teams", "/teams"]], tile: tile("team", "lg"),
    meta: [iconCount("users", plural(t.members.length, "member"), "Members"), iconCount("folder", plural(engs.length, "engagement"), "Engagements")],
    actions: [button([icon("userPlus"), "Add member"], addMember, "primary")] },
    psec("Members", {},
      t.members.length ? el("ul", { class: "list-rows" }, t.members.map((m) => el("li", {},
        entityCell(avatar(m), m, "/users/" + enc(m), opOf(m).revoked ? "Blocked" : opOf(m).admin ? "Admin" : "Member"),
        rowMenu("Actions for " + m, [{ label: "View user", icon: "user", onSelect: () => go("/users/" + enc(m)) },
          { label: "Remove from team…", icon: "trash", danger: true, onSelect: () => removeFromTeam(m) }]))))
        : emptyState({ kind: "user", title: "No members yet", text: "Members get this team's role on every engagement it's attached to.", action: button([icon("userPlus"), "Add member"], addMember, "secondary") })),
    psec("Engagements", { hint: engs.length ? "Attach or detach this team from an engagement's page." : "" },
      engs.length ? el("div", { class: "card flush" }, table([{ label: "Engagement", cls: "c-main" }, { label: "Role" }],
        engs.map(([e, r]) => ({ href: "/engagements/" + enc(e), cells: [entityCell(tile("engagement", "sm"), e, "/engagements/" + enc(e), ""), roleBadge(r)] }))))
        : emptyState({ kind: "engagement", title: "No engagements assigned", text: "Assign this team to an engagement to grant access.",
          action: el("a", { class: "btn", href: "/engagements" }, "Browse engagements", icon("arrowRight", 14)) })),
    psec("Team management", { cls: "danger-zone" },
      mgmtRow("Delete team", "Permanently remove this team and the access it grants. Direct memberships are kept.",
        button([icon("trash"), "Delete team"], async () => {
          if (!(await confirmDanger({ title: `Delete team @${name}?`, body: "Every access granted through it is removed. Direct memberships are kept.", confirmLabel: "Delete team", typeToConfirm: name }))) return;
          await api("DELETE", `teams/${enc(name)}`); go("/teams");
        }, "danger-outline"), true)));
}

const ACTION_GROUPS = { read: "Read", create: "Create", update: "Update", delete: "Delete", auth: "Auth", other: "Other" };
const actionName = (a) => a.replace(/^console-/, "");
const actionBadge = (a) => el("span", { class: "act act-" + (ACTION_GROUPS[a.group] ? a.group : "other"), title: `${ACTION_GROUPS[a.group] || "Other"} · ${a.action}` }, actionName(a.action));
const actorName = (a) => { const n = (a.actor || "").replace(/^console:/, ""); return n === "?" ? "not signed in" : n || "—"; };
const actorVia = (a) => (a.device ? a.device : a.actor.startsWith("console:") ? "console" : "");
const isFileEvent = (a) => a.engagement && a.path && ["put", "delete", "get", "read"].includes(a.action);
const shortPath = (p) => { const parts = p.split("/"); return parts.length > 2 ? parts[0] + "/…/" + parts[parts.length - 1] : p; };
const sourceIP = (a) => (/\bfrom (\d{1,3}(?:\.\d{1,3}){3}|[0-9a-f]*:[0-9a-f:.]+)$/i.exec(a.reason || "") || [])[1] || "";

function auditDetails(a) {
  const via = a.device ? "Device" : "Source";
  const close = el("button", { type: "button", class: "primary" }, "Close");
  const kv = (k, v) => [el("dt", {}, k), el("dd", {}, v)];
  const ip = sourceIP(a);
  const d = openDialog({
    title: "Event details", cls: "wide",
    content: el("dl", { class: "kv event-kv" },
      kv("Action", [actionBadge(a), el("span", { class: "hint" }, " " + (ACTION_GROUPS[a.group] || "Other") + (a.action !== actionName(a.action) ? " · " + a.action : ""))]),
      kv("Result", a.allowed ? el("span", { class: "result ok" }, icon("check", 14), "Allowed") : el("span", { class: "result denied" }, icon("x", 14), "Denied")),
      a.reason ? kv(a.allowed ? "Note" : "Reason", el("span", { class: a.allowed ? "" : "danger-text" }, a.reason)) : "",
      kv("Actor", actorName(a)),
      kv(via, actorVia(a) ? el("code", {}, actorVia(a)) : el("span", { class: "faint" }, "—")),
      kv("Engagement", a.engagement ? engLink(a.engagement) : el("span", { class: "faint" }, "—")),
      kv(isFileEvent(a) ? "Resource" : "Detail", a.path ? el("div", { class: "with-copy" }, el("code", { class: "path" }, a.path), copyButton(a.path, "Copy path")) : el("span", { class: "faint" }, "—")),
      kv("Time", exactTime(a.ts)),
      kv("Source IP", ip ? el("code", {}, ip) : el("span", { class: "faint" }, "Not recorded")),
      kv("Event ID", el("span", { class: "mono faint" }, "#" + a.id))),
    actions: [close], initial: () => close,
  });
  close.addEventListener("click", () => d.close());
}

function auditTable(rows, compact = false) {
  if (!rows.length) return emptyState({ text: "No events." });
  const cols = [["Time", "c-time"], ["Actor", "c-actor"], ["Action", "c-act"], ...(compact ? [] : [["Engagement", "c-eng"]]), ["Resource", "c-res"], ["Result", "c-result"]];
  return el("div", { class: "table-wrap" }, el("table", { class: "data audit" + (compact ? " compact" : "") },
    el("colgroup", {}, cols.map(([, c]) => el("col", { class: c }))),
    el("thead", {}, el("tr", {}, cols.map(([l, c]) => el("th", { class: c, scope: "col" }, l)))),
    el("tbody", {}, rows.map((a) => auditRow(a, compact)))));
}
function auditRow(a, compact = false) {
  const open = el("button", { type: "button", class: "cell-link", "aria-label": `Details: ${actionName(a.action)} by ${actorName(a)}, ${new Date(a.ts).toLocaleString()}` }, when(a.ts));
  open.addEventListener("click", () => auditDetails(a));
  const via = actorVia(a);
  const res = !a.path ? el("span", { class: "faint" }, "—")
    : isFileEvent(a) ? el("span", { class: "res", title: a.path }, icon("doc", 14), el("span", { class: "res-text" }, shortPath(a.path)))
    : el("span", { class: "res", title: a.path }, el("span", { class: "res-text" }, a.path));
  const tr = el("tr", { class: a.allowed ? "" : "denied" },
    el("td", { class: "c-time", "data-label": "" }, open),
    el("td", { class: "c-actor", "data-label": "" }, el("span", { class: "actor" }, el("span", { class: "actor-name" }, actorName(a)), via ? el("code", { class: "sub-mono", title: a.device || "Console session" }, a.device ? via.slice(0, 8) : via) : "")),
    el("td", { class: "c-act", "data-label": "" }, actionBadge(a)),
    compact ? "" : el("td", { class: "c-eng", "data-label": "" }, a.engagement ? el("a", { class: "pill", href: "/engagements/" + enc(a.engagement), title: "Engagement " + a.engagement }, a.engagement) : el("span", { class: "faint" }, "—")),
    el("td", { class: "c-res", "data-label": "" }, res),
    el("td", { class: "c-result", "data-label": "" }, a.allowed
      ? el("span", { class: "result ok" }, icon("check", 14), "OK")
      : el("span", { class: "result denied", title: a.reason || "" }, icon("x", 14), "Denied")));
  tr.addEventListener("click", (e) => { if (!e.target.closest("a, button") && !getSelection().toString()) auditDetails(a); });
  return tr;
}

const AUDIT_PAGE = 50;
const AUDIT_SINCE = { "": "All time", "1h": "Last hour", "24h": "Last 24h", "7d": "Last 7 days", "30d": "Last 30 days" };
async function pageAudit(_p, query) {
  const eng = query.get("eng") || "";
  const search = el("input", { type: "search", placeholder: "Search actor, action, path…", value: query.get("q") || "", "aria-label": "Search events" });
  const groupSel = el("select", { "aria-label": "Action" }, el("option", { value: "" }, "All actions"), Object.entries(ACTION_GROUPS).map(([v, l]) => el("option", { value: v }, l)));
  groupSel.value = ACTION_GROUPS[query.get("group")] ? query.get("group") : "";
  const resSel = el("select", { "aria-label": "Result" }, el("option", { value: "" }, "All results"), el("option", { value: "ok" }, "Allowed"), el("option", { value: "denied" }, "Denied"));
  resSel.value = ["ok", "denied"].includes(query.get("result")) ? query.get("result") : "";
  const sinceSel = el("select", { "aria-label": "Time range" }, Object.entries(AUDIT_SINCE).map(([v, l]) => el("option", { value: v }, l)));
  sinceSel.value = AUDIT_SINCE[query.get("since")] ? query.get("since") : "";
  const filters = () => [["q", search.value.trim()], ["group", groupSel.value], ["result", resSel.value], ["since", sinceSel.value], ["eng", eng]].filter(([, v]) => v);
  const params = (before) => { const p = new URLSearchParams({ limit: AUDIT_PAGE }); for (const [k, v] of filters()) p.set(k, v); if (before) p.set("before", before); return p; };

  let pg = await api("GET", "audit/page?" + params());
  let shown = pg.rows.length;
  const count = el("span", { class: "hint audit-count", role: "status", "aria-live": "polite" });
  const setCount = () => { count.replaceChildren(pg.total ? `Showing ${shown} of ${pg.total}` : "No matching events"); };
  setCount();
  const foot = el("div", { class: "scroll-foot", "aria-live": "polite" });
  const sentinel = el("div", { class: "scroll-sentinel", "aria-hidden": "true" });
  const box = el("section", { class: "card flush busy-box audit-scroll scroll-card" }, auditTable(pg.rows), foot, sentinel);
  let seq = 0, spinTimer, loading = false, failed = false;
  const drawFoot = () => {
    if (loading) foot.replaceChildren(spinner("Loading older events…"));
    else if (failed) foot.replaceChildren(el("span", { class: "hint" }, "Couldn't load older events. "), button("Try again", () => { failed = false; return loadMore(); }, "ghost compact-btn"));
    else if (pg.next) foot.replaceChildren();
    else foot.replaceChildren(shown ? el("span", { class: "hint" }, "End of log") : "");
  };
  const scrollRoot = () => (["auto", "scroll"].includes(getComputedStyle(box).overflowY) ? box : null);
  const nearEnd = () => {
    if (!sentinel.isConnected) return false;
    const r = sentinel.getBoundingClientRect(), root = scrollRoot();
    const bottom = root ? root.getBoundingClientRect().bottom : window.innerHeight;
    return r.top < bottom + 400;
  };
  const loadMore = async () => {
    if (loading || failed || !pg.next) return;
    const my = seq;
    loading = true; drawFoot();
    try {
      const next = await api("GET", "audit/page?" + params(pg.next));
      if (my !== seq) return;
      pg = next;
      const tbody = $("tbody", box);
      if (tbody) tbody.append(...pg.rows.map((a) => auditRow(a)));
      shown += pg.rows.length; setCount();
    } catch (err) {
      if (my !== seq) return;
      failed = true;
    } finally {
      if (my === seq) { loading = false; drawFoot(); }
    }
    if (my === seq && !failed && pg.next && nearEnd()) requestAnimationFrame(loadMore);
  };
  let io;
  const observe = () => {
    if (io) io.disconnect();
    io = new IntersectionObserver((es) => { if (!sentinel.isConnected) { io.disconnect(); return; } if (es.some((x) => x.isIntersecting)) loadMore(); }, { root: scrollRoot(), rootMargin: "0px 0px 400px 0px" });
    io.observe(sentinel);
  };
  drawFoot();
  requestAnimationFrame(observe);
  const wide = matchMedia("(min-width: 901px) and (min-height: 600px)");
  const onWide = () => { if (!box.isConnected) { wide.removeEventListener("change", onWide); return; } observe(); };
  wide.addEventListener("change", onWide);

  const apply = async () => {
    const my = ++seq;
    loading = false; failed = false;
    const p = new URLSearchParams(filters());
    const to = "/audit" + (p.toString() ? "?" + p : "");
    if (here() !== to) history.replaceState(null, "", to);
    clearTimeout(spinTimer);
    spinTimer = setTimeout(() => { if (my === seq) { box.setAttribute("aria-busy", "true"); count.replaceChildren(spinner("Updating…")); } }, LOADING_DELAY);
    try {
      const r = await api("GET", "audit/page?" + params());
      if (my !== seq) return;
      pg = r; shown = r.rows.length;
      box.replaceChildren(auditTable(r.rows), foot, sentinel);
      box.scrollTop = 0;
      setCount(); drawFoot();
      observe();
    } catch (err) {
      if (my !== seq) return;
      pg = { rows: [], next: "", total: 0 }; shown = 0;
      box.replaceChildren(el("div", { class: "empty error-state", role: "alert" }, el("p", { class: "empty-title" }, "Couldn't load events"), el("p", {}, err.message), button("Try again", apply)));
      count.replaceChildren("");
    } finally {
      if (my === seq) { clearTimeout(spinTimer); box.removeAttribute("aria-busy"); }
    }
  };
  let typing;
  search.addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(apply, 300); });
  search.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); clearTimeout(typing); apply(); } });
  for (const s of [groupSel, resSel, sinceSel]) s.addEventListener("change", apply);
  const clearEng = new URLSearchParams(query); clearEng.delete("eng");
  const pg_ = page({ title: "Audit log", actions: [button("Refresh", () => apply())], lead: "Every sign-in, admin action and denied request, newest first. Select an event for its details." },
    el("div", { class: "toolbar" }, el("div", { class: "search-wrap" }, icon("search"), search), groupSel, resSel, sinceSel,
      eng ? el("span", { class: "chip" }, "Engagement: " + eng, el("a", { href: "/audit" + (clearEng.toString() ? "?" + clearEng : ""), "aria-label": "Clear engagement filter" }, "×")) : "",
      count),
    box);
  pg_.classList.add("page-fill");
  return pg_;
}

const verParts = (v) => {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$/.exec(v || "");
  return m ? [+m[1], +m[2], +m[3], m[4] || ""] : null;
};
function verLess(a, b) {
  const x = verParts(a), y = verParts(b);
  if (!x || !y) return false;
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] < y[i];
  if (x[3] === y[3] || !x[3]) return false;
  return !y[3] || x[3] < y[3];
}
async function serverVersions() {
  try { return await api("GET", "versions"); } catch { return null; }
}
const extLink = (href, label) => el("a", { href, target: "_blank", rel: "noopener noreferrer", class: "ext-link" }, label, icon("external", 12));
function releasePageOK(page, site, owner, repo, tag) {
  if (typeof page !== "string" || !page || !site || !owner || !repo || !tag) return false;
  let u, s;
  try { u = new URL(page); s = new URL(site); } catch { return false; }
  if (u.protocol !== "https:" && u.protocol !== "http:") return false;
  if (u.protocol !== s.protocol || u.host !== s.host || u.username || u.password || u.search || u.hash) return false;
  const p = u.pathname.split("/");
  if (p.length !== 6 || p[0] !== "" || p[3] !== "releases" || p[4] !== "tag") return false;
  let seg;
  try { seg = decodeURIComponent(p[5]); } catch { return false; }
  return p[1].toLowerCase() === owner.toLowerCase() && p[2].toLowerCase() === repo.toLowerCase() && seg === tag;
}

async function pageSettings() {
  let v = await api("GET", "settings/updates");
  const versions = el("div", {});
  const status = el("div", { class: "update-status" });
  const prefs = el("div", { class: "mgmt-list" });
  const save = async (patch) => {
    const st = v.settings;
    v = await api("PUT", "settings/updates", { enabled: st.enabled, owner: st.owner, prereleases: st.prereleases, ...patch });
    draw();
  };
  const draw = () => {
    const st = v.settings, latest = v.latest || {}, rec = v.recommended || {};
    const latestCell = (comp) => latest[comp] ? (releasePageOK(latest[comp].page, v.release_site, st.owner, (v.repos || {})[comp], (v.latest_tags || {})[comp]) ? extLink(latest[comp].page, latest[comp].version) : latest[comp].version) : el("span", { class: "hint" }, "—");
    const recCell = (p) => p ? el("span", {}, p.version) : el("span", { class: "hint" }, "—");
    versions.replaceChildren(table(
      [{ label: "Component", cls: "c-main" }, { label: "This server" }, { label: "Recommended for clients" }, { label: "Latest release" }],
      [
        [el("strong", {}, "ss-server"), el("span", {}, v.server_version, v.server_update ? [" ", badge("update available", "warning")] : ""), el("span", { class: "hint" }, "—"), latestCell("server")],
        [el("strong", {}, "ss (CLI)"), el("span", {}, "accepts " + v.min_ss + " and newer"), recCell(rec.ss), latestCell("ss")],
        [el("strong", {}, "Obsidian plugin"), el("span", { class: "hint" }, "installed by ss"), recCell(rec.plugin), latestCell("plugin")],
      ]));
    status.replaceChildren(
      el("p", { class: "hint" }, v.checked_at ? ["Last checked ", when(v.checked_at), st.enabled ? ". Checks again once a day." : ". Daily checks are off."] : (st.enabled ? "Not checked yet. The server checks once a day; use Check now to check right away." : "Never checked. Daily checks are off.")),
      v.last_error ? el("p", { class: "msg error", role: "alert" }, "Last check had problems: " + v.last_error) : "");
    const owner = st.owner;
    prefs.replaceChildren(
      mgmtRow("Daily update check", st.enabled ? "On. Once a day the server asks GitHub for new releases and tells ss and the plugin what to install." : "Off. ss and the plugin are told only what this server already knows. Turn this off for servers without internet access.",
        button(st.enabled ? "Turn off" : "Turn on", () => save({ enabled: !st.enabled }))),
      mgmtRow("Release source", ["Releases are read from ", el("code", {}, `github.com/${owner}`), " (", ["ss", "server", "plugin"].map((k) => (v.repos || {})[k]).filter(Boolean).join(", "), ")", st.prereleases ? ". Pre-releases are included." : "."],
        button("Change…", () => formDialog({
          title: "Release source", body: "The GitHub user or organization that publishes ShadowSync releases.",
          fields: [{ name: "owner", label: "GitHub owner", value: owner, required: true, maxlength: 39 },
            { name: "prereleases", label: "Include pre-releases", type: "checkbox", value: st.prereleases, hint: "Only for testing release candidates." }],
          submitLabel: "Save", onSubmit: async (f) => { await save({ owner: f.owner, prereleases: f.prereleases }); toast("Release source saved"); },
        }))));
  };
  draw();
  let pol = await api("GET", "settings/password");
  const rules = el("div", { class: "mgmt-list" });
  const drawRules = () => rules.replaceChildren(
    mgmtRow("Password rules", ["New passwords need ", pwRules(pol), ". Existing passwords keep working; reset a user's password to make them choose one under the new rules."],
      button("Change…", () => formDialog({
        title: "Password rules", body: `ShadowSync never allows fewer than 6 characters. Longer passwords protect better than character rules: 12 or more is recommended.`,
        fields: [{ name: "min_length", label: "Minimum length", type: "number", min: 6, max: 64, value: pol.min_length, required: true },
          ...[["min_upper", "Minimum uppercase letters"], ["min_lower", "Minimum lowercase letters"], ["min_digits", "Minimum digits"], ["min_symbols", "Minimum symbols"]]
            .map(([name, label]) => ({ name, label, type: "number", min: 0, max: 16, value: pol[name], required: true }))],
        submitLabel: "Save", onSubmit: async (f) => {
          pol = await api("PUT", "settings/password", Object.fromEntries(Object.entries(f).map(([k, v]) => [k, Number(v)])));
          me.password_policy = pol;
          drawRules(); toast("Password rules saved");
        },
      }))));
  drawRules();
  return page({ title: "Settings", lead: "Versions, update checks and password rules for this server.",
    actions: [button("Check now", async () => {
      v = await api("POST", "settings/updates/check", {});
      draw();
      toast(v.last_error ? "Checked GitHub, with problems" : "Checked GitHub", !!v.last_error);
    }, "primary")] },
    psec("Versions", {}, status, el("section", { class: "card flush" }, versions)),
    psec("Update check", {}, prefs),
    psec("Passwords", {}, rules));
}

async function pageAccount(_p, query) {
  const [devices, teams, codes] = await Promise.all([api("GET", "me/devices"), api("GET", "me/teams"), api("GET", "me/enroll-codes")]);
  await load(...(isAdmin() ? ["engagements", "metrics", "operators"] : ["engagements", "metrics"]));
  const u = isAdmin() ? (cache.operators || []).find((x) => x.name === me.username) : null;
  return profilePage({ account: true, name: me.username, u, admin: me.admin, query, devices, codes,
    engs: cache.engagements.filter((g) => me.username in g.members),
    teams: teams.map((t) => ({ name: t.name, engagements: t.engagements, count: t.member_count })) });
}

function sampleData() {
  const now = Date.now();
  const at = (min) => new Date(now + min * 6e4).toISOString();
  const you = me.username, admin = isAdmin();
  const pool = ["alice", "bob", "carol", "dana", "erin"].filter((n) => n !== you);
  const [a, b, c, d] = admin ? pool : [you, ...pool];
  const MiB = 1 << 20;
  const round = (o) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, Math.round(v)]));
  const engs = [
    { id: "acme-corp", members: { [d]: "lead", [a]: "operator", [b]: "operator", [c]: "viewer" }, state: "active", teams: { red: "operator" },
      grants: [[a, "direct", "operator"], [a, "team:red", "operator"], [b, "team:red", "operator"], [c, "direct", "viewer"], [d, "direct", "lead"]] },
    { id: "globex-ext", members: { [a]: "lead", [c]: "viewer" }, state: "active", teams: {}, grants: [[a, "direct", "lead"], [c, "direct", "viewer"]] },
    { id: "initech-2025", members: { [d]: "lead", [b]: "operator" }, state: "archived", teams: {}, grants: [[b, "direct", "operator"], [d, "direct", "lead"]] },
  ].map((g) => ({ ...g, grants: g.grants.sort().map(([operator, source, role]) => ({ operator, source, role })) }));
  const eng = (id, state, members, teams, files, [live, stored, reclaim, archive], wrote, per) => ({ id, state, members, teams, files, live_bytes: Math.round(live * MiB),
    changes: files * 3, last_write: at(-wrote), per_operator_bytes: round(per), stored_bytes: Math.round(stored * MiB), stored_objects: Math.round(files * 1.4),
    reclaimable_bytes: Math.round(reclaim * MiB), archive_bytes: Math.round(archive * MiB), scanned_at: at(-95), encrypted: true });
  const metrics = [
    eng("acme-corp", "active", 4, 1, 128, [46.5, 61.2, 3.4, 0], 4, { [a]: 21.3 * MiB, [b]: 17.9 * MiB, [d]: 7.3 * MiB }),
    eng("globex-ext", "active", 2, 0, 41, [12.8, 15.1, 0.6, 0], 190, { [a]: 12.8 * MiB }),
    { ...eng("initech-2025", "archived", 2, 0, 342, [0, 0, 0, 88.4], 60 * 24 * 41, { [b]: 61 * MiB, [d]: 49 * MiB }), archived_at: at(-60 * 24 * 40), saved_percent: 19.6 },
  ];
  const teams = [{ name: "red", members: [a, b].sort(), engagements: { "acme-corp": "operator" } }];
  const dev = (id, operator, seen, made, ver, platform, plugin) => ({ id, operator, not_after: at(7 * 24 * 60 - seen), revoked: false, created_at: at(-made), last_seen: at(-seen),
    client_version: ver, client_platform: platform, ...(plugin ? { plugin_version: plugin } : {}) });
  const devices = [
    dev("4e1a9c07b3d25f68", a, 6, 60 * 24 * 30, "1.0.1", "linux/amd64", "1.0.1"),
    dev("9b72d0e4c15a8f33", a, 180, 60 * 24 * 12, "1.0.0", "darwin/arm64", "1.0.1"),
    dev("c3f85a1e60d47b92", b, 40, 60 * 24 * 21, "1.0.1", "linux/amd64", "1.0.1"),
    dev("17d6e2b9a04c3f58", b, 60 * 24 * 44, 60 * 24 * 90, "1.0.1", "windows/amd64", ""),
    dev("e85b3c71f29d0a46", d, 75, 60 * 24 * 25, "1.0.1", "linux/arm64", "1.0.1"),
    ...(admin ? [dev("2a90f4d1c7e3b815", you, 15, 60 * 24 * 33, "1.0.1", "darwin/arm64", "1.0.1")] : []),
  ];
  const code = (id, user, device_name, made, left) => ({ id, user, device_name, created_at: at(-made), created_by: "console:" + (admin ? you : user), expires_at: at(left) });
  const codes = [code("5d0c8e2a71f94b36", c, "carol-laptop", 10, 50), code("b47e19a3d6c0f825", a, "kali-vm", 25, 35), code("0f63a8d5e2b17c94", d, "jump-box", 120, 60 * 20)];
  const users = [...new Set([you, a, b, c, d])].sort().map((name) => ({ name, admin: name === you && admin, revoked: false, deleted: false, login: true, must_change: false,
    devices: devices.filter((x) => x.operator === name).length, created_at: at(-60 * 24 * (name === you ? 120 : 60)) }));
  const ev = (min, actor, action, group, more = {}) => ({ ts: at(-min), actor, action, allowed: true, group, ...more });
  const audit = [
    ev(4, a, "put", "update", { device: devices[0].id, engagement: "acme-corp", path: `operators/${a}/notes/web-app.md` }),
    ev(12, "console:?", "console-login", "auth", { path: d, allowed: false, reason: "bad credentials from 203.0.113.24" }),
    ev(10, "console:" + (admin ? you : c), "enroll_code.create", "create", { path: codes[0].id, reason: `for ${c}, expires in 1h0m0s` }),
    ev(40, b, "get", "read", { device: devices[2].id, engagement: "acme-corp", path: "scope.md" }),
    ev(95, b, "broadcast", "other", { device: devices[2].id, engagement: "acme-corp", path: "12", reason: "finding/high" }),
    ev(190, a, "put", "update", { device: devices[1].id, engagement: "globex-ext", path: `operators/${a}/collected/raw/nmap/20261201T0915Z-app.globex.example.xml` }),
    ev(60 * 5, "console:" + d, "console-team-add", "create", { path: "red/" + b }),
    ev(60 * 26, "console:" + a, "console-login", "auth", { path: a }),
    ev(60 * 27, "console:" + a, "console-create-engagement", "create", { path: `globex-ext owner=${a}` }),
  ].sort((x, y) => (x.ts < y.ts ? 1 : -1)).map((e, i, all) => ({ id: 2400 + all.length - i, ...e }));
  const own = (list, key = "operator") => list.filter((x) => x[key] === you);
  const mine = engs.filter((g) => admin || you in g.members);
  const mineM = metrics.filter((m) => mine.some((g) => g.id === m.id));
  const sum = (k) => mineM.reduce((s, m) => s + m[k], 0);
  const rel = (version, repo, extra = {}) => ({ version, page: `https://releases.example/MateoV101/${repo}/releases/tag/v${version}`, published: at(-60 * 24 * 3), ...extra });
  const srv = verParts(me.version) ? me.version : "1.0.0";
  const latest = { plugin: rel("1.0.1", "shadowsync-obsidian-plugin", { min_server: "1.0.0", min_ss: "1.0.0" }), server: rel(srv, "shadowsync-server"), ss: rel("1.0.1", "shadowsync-cli", { min_server: "1.0.0" }) };
  return {
    engagements: mine,
    metrics: { engagements: mineM, totals: { engagements: mineM.length, archived: mineM.filter((m) => m.state === "archived").length,
      live_bytes: sum("live_bytes"), stored_bytes: sum("stored_bytes"), reclaimable_bytes: sum("reclaimable_bytes"), archive_bytes: sum("archive_bytes") } },
    users, teams, audit,
    "engagements/acme-corp/broadcasts": { broadcasts: [
      { id: 10, kind: "note", severity: "info", operator: a, title: "Starting on the customer portal", created_at: at(-300), path: `operators/${a}/status.md` },
      { id: 11, kind: "data", severity: "medium", operator: b, agent: "claude", title: "Subdomain list for acme.example", created_at: at(-160), path: "facts/hosts/acme.example.md" },
      { id: 12, kind: "finding", severity: "high", operator: b, agent: "codex", title: "SQL injection in /api/orders", created_at: at(-95), path: "facts/findings/sqli-orders.md" },
      { id: 13, kind: "data", severity: "high", operator: a, title: "Valid service account for the staging VPN", created_at: at(-20), path: "facts/credentials/svc-staging-vpn.md" },
    ] },
    "audit/page": { rows: audit, total: audit.length, next: 0 },
    directory: { users: users.map((u) => ({ name: u.name })), teams: teams.map((t) => ({ name: t.name, members: t.members })) },
    devices: admin ? devices : own(devices),
    "enroll-codes": admin ? codes : own(codes, "user"),
    "me/devices": own(devices),
    "me/enroll-codes": own(codes, "user"),
    "me/teams": teams.filter((t) => t.members.includes(you)).map((t) => ({ name: t.name, engagements: t.engagements, member_count: t.members.length })),
    versions: { checked_at: at(-180), min_ss: "1.0.0", recommended_plugin: "1.0.1", recommended_ss: "1.0.1", server: srv, server_latest: srv, server_update: false },
    ["devices?operator=" + enc(a)]: devices.filter((x) => x.operator === a),
    ["users/" + enc(a) + "/enroll-codes"]: codes.filter((x) => x.user === a),
    "settings/password": { min_length: 12, min_upper: 0, min_lower: 0, min_digits: 0, min_symbols: 0 },
    "settings/updates": { checked_at: at(-180), last_error: "", latest, latest_tags: { plugin: "v1.0.1", server: "v" + srv, ss: "v1.0.1" }, min_ss: "1.0.0",
      recommended: { plugin: latest.plugin, ss: latest.ss }, release_site: "https://releases.example",
      repos: { plugin: "shadowsync-obsidian-plugin", server: "shadowsync-server", ss: "shadowsync-cli" },
      server_update: false, server_version: srv, settings: { enabled: true, owner: "MateoV101", prereleases: false } },
  };
}

const TOUR_STEPS = {
  admin: [
    { path: "/overview", target: "#content .metrics", title: "Overview",
      text: "Your server at a glance: engagements, operators, devices and storage. Security & health, just below, lists what needs attention, such as denied requests or users without a device." },
    { path: "/engagements", target: "#sidebar a[data-route=engagements]", title: "Engagements",
      text: "Every engagement vault with its owner, members and storage. Open one to manage access, follow its activity, export or archive it." },
    { path: "/engagements/acme-corp", target: "#content .eng-activity", title: "Inside an engagement",
      text: "Activity is the team's feed: findings, data and notes that members and their agents broadcast, newest first, each linked to its note in the vault." },
    { path: "/engagements/acme-corp", target: "#content .eng-people", title: "People and access",
      text: "Add members as operator (read and write) or viewer (read only), or attach a team. The owner can hand the engagement over; Export downloads a copy, and Archive, at the bottom, packs a finished engagement into one encrypted file." },
    { path: "/users", target: "#sidebar a[data-route=users]", title: "Users",
      text: "Create operators, reset passwords, make admins, and block or delete accounts. A new user signs in with a temporary password and then chooses their own." },
    { path: () => "/users/" + tourUser(), target: "#content .stat-tiles", title: "A user's page",
      text: "Everything about one person: their engagements, teams, devices with ss and plugin versions and when each was last seen, pending device codes, and account details. Block (reversible) and Delete (permanent) are at the bottom." },
    { path: "/teams", target: "#sidebar a[data-route=teams]", title: "Teams",
      text: "Group operators into teams, then attach a team to an engagement to give all its members access at once." },
    { path: "/devices", target: "#content .stats", title: "Devices and device codes",
      text: "Every machine that runs ss, with its ss and plugin versions. Add device creates a single-use code; codes not used yet wait under Pending codes. Revoke a lost or retired machine here." },
    { path: "/audit", target: "#sidebar a[data-route=audit]", title: "Audit log",
      text: "Every sign-in, admin action and denied request, newest first. Filter it, and select an event for its details." },
    { path: "/settings", target: "#content .page > .psec:nth-last-child(2)", title: "Settings: updates",
      text: "Once a day the server checks GitHub for new releases and tells ss and the plugin what to install. Turn it off for servers without internet access." },
    { path: "/settings", target: "#content .page > .psec:last-child", title: "Settings: passwords",
      text: "Password rules for everyone: a minimum length (never below 6) and how many uppercase letters, lowercase letters, digits or symbols a new password needs." },
    { target: "#sidebar .sidebar-foot", title: "Your menu",
      text: "Your account and password, the light or dark theme, this tour, and Log out. Docs, just above, has the full guides." },
  ],
  member: [
    { path: "/engagements", target: "#sidebar a[data-route=engagements]", title: "Your engagements",
      text: "The engagements you are on, with their size and last write. Open one to see its files, members and team broadcasts." },
    { path: "/engagements", target: "#content .page-actions", title: "What you can do",
      text: "Anyone can create an engagement and becomes its owner. Owners add members and change roles; operators read and write, viewers only read." },
    { path: "/engagements/acme-corp", target: "#content .eng-activity", title: "Team activity",
      text: "Inside an engagement, Activity shows what members and their agents broadcast: findings, data and notes, each linked to its note in the vault. Your role is shown under People and access." },
    { path: "/devices", target: "#content .stats", title: "Devices",
      text: "The machines you run ss on. Certificates renew themselves; ask an admin to revoke a lost machine." },
    { path: "/devices", target: "#content .page-actions", title: "Link a machine",
      text: "Add device gives you a single-use code. On the new machine, run the ss login command the console shows, then ss open acme-corp to sync the engagement and open it in Obsidian." },
    { path: "/account", target: "#content .page-head", title: "Account",
      text: "Your account information, password, teams, engagements and devices in one place." },
    { target: "#sidebar a[href='/docs/']", title: "Docs",
      text: "Guides for ss, the Obsidian plugin and this console. They open in a new tab." },
    { target: "#sidebar .sidebar-foot", title: "Your menu",
      text: "Your account, the light or dark theme, Take the tour to see this again, and Log out." },
  ],
};

async function saveTour(state) {
  me.tour = state;
  try { await api("POST", "tour", { state }); } catch (err) { toast(err.message, true); }
}

function welcomeDialog(replay = false) {
  let start = false;
  const admin = isAdmin();
  const n = TOUR_STEPS[admin ? "admin" : "member"].length;
  const never = el("input", { type: "checkbox", id: "tour-never" });
  const go = el("button", { type: "button", class: "primary tour-start", onclick: () => { start = true; d.close(); } }, "Start guided tour", icon("arrowRight", 16));
  const d = openDialog({
    title: "Welcome to ShadowSync",
    body: admin ? "Let's get you familiar with the console." : `Hi ${me.username}, let's get you set up.`,
    content: [
      el("p", { class: "tour-desc" }, admin ? "A quick tour of where you manage engagements, users, teams, devices, the audit log and updates."
        : "A quick tour of your engagements, how to link a machine with ss login, and where your account and the docs are."),
      el("p", { class: "tour-meta" }, icon("clock", 14), `About ${Math.max(1, Math.round(n / 5))} minute${Math.round(n / 5) > 1 ? "s" : ""} · ${n} steps`),
      el("hr", { class: "tour-rule" }),
      el("p", { class: "hint" }, "You can restart the tour any time from Take the tour in the sidebar."),
    ],
    actions: [go, el("button", { type: "button", class: "ghost", onclick: () => d.close() }, "Maybe later"),
      replay ? "" : el("label", { class: "tour-never", for: "tour-never" }, never, "Don't show this again")],
    initial: () => go, cls: "tour-welcome",
  });
  d.prepend(el("div", { class: "tour-logo", "aria-hidden": "true" },
    el("img", { class: "logo logo-light", src: "/logo.png", alt: "" }), el("img", { class: "logo logo-dark", src: "/logo-dark.png", alt: "" })));
  d.addEventListener("close", () => { if (start) startTour(); else if (never.checked) saveTour("never"); });
}

const tourUser = () => ["alice", "bob", "carol", "dana", "erin"].find((n) => n !== me.username);
const stepPath = (s) => (typeof s.path === "function" ? s.path() : s.path);
const tourPages = () => new Set(TOUR_STEPS[isAdmin() ? "admin" : "member"].map(stepPath).filter(Boolean));
let endTour = () => {};
function startTour() {
  if (touring) return;
  const counts = [...document.querySelectorAll("[data-count]")].map((c) => [c, c.textContent]);
  setSampleMode(true);
  const steps = TOUR_STEPS[isAdmin() ? "admin" : "member"];
  const narrow = () => matchMedia("(max-width: 900px)").matches;
  const spot = el("div", { class: "tour-spot", "aria-hidden": "true" });
  const count = el("p", { class: "tour-count" });
  const title = el("h2", { id: "tour-t" });
  const text = el("p", { id: "tour-b", class: "dialog-body", "aria-live": "polite" });
  const back = el("button", { type: "button", class: "secondary" }, "Back");
  const next = el("button", { type: "button", class: "primary" }, "Next");
  const end = el("button", { type: "button", class: "ghost" }, "End tour");
  const d = el("dialog", { class: "dialog tour-pop", "aria-labelledby": "tour-t", "aria-describedby": "tour-b" },
    count, title, text, el("div", { class: "dialog-actions" }, end, back, next));
  let i = 0, target = null, busy = false, fresh = true;
  const place = () => {
    if (!target || !target.isConnected) return;
    const r = target.getBoundingClientRect(), pad = 6, gap = 14, W = innerWidth, H = innerHeight;
    spot.style.top = r.top - pad + "px"; spot.style.left = r.left - pad + "px";
    spot.style.width = r.width + 2 * pad + "px"; spot.style.height = r.height + 2 * pad + "px";
    const phone = matchMedia("(max-width: 640px)").matches;
    d.classList.toggle("dock-top", phone && r.top + r.height / 2 > H / 2);
    if (phone) return;
    const pw = d.offsetWidth, ph = d.offsetHeight;
    let left = r.left, top = r.bottom + gap;
    if (r.right + gap + pw <= W - 8) { left = r.right + gap; top = r.top; }
    else if (top + ph > H - 8) top = r.top - gap - ph;
    d.style.left = Math.max(8, Math.min(left, W - pw - 8)) + "px";
    d.style.top = Math.max(8, Math.min(top, H - ph - 8)) + "px";
  };
  const show = async (n) => {
    if (busy) return;
    busy = true;
    try {
      const s = steps[n];
      const sp = stepPath(s);
      if (sp && (fresh || location.pathname !== sp)) {
        if (location.pathname !== sp) history.pushState(null, "", sp);
        fresh = false;
        await render(false);
      }
      if (!touring) return;
      i = n;
      target = $(s.target) || (sp && $(`#sidebar a[href="${sp}"]`)) || $("#content h1");
      const inSidebar = sidebar.contains(target);
      if (narrow() && inSidebar !== sidebar.classList.contains("open")) setMenu(inSidebar);
      count.textContent = `${i + 1} of ${steps.length} · Sample data`;
      title.textContent = s.title;
      text.textContent = s.text;
      back.disabled = i === 0;
      next.textContent = i === steps.length - 1 ? "Finish" : "Next";
      target.scrollIntoView({ block: "nearest" });
      place();
      setTimeout(place, 200);
      next.focus();
    } finally { busy = false; }
  };
  const onScroll = () => place();
  back.addEventListener("click", () => { if (i > 0) show(i - 1); });
  next.addEventListener("click", () => (i === steps.length - 1 ? d.close() : show(i + 1)));
  end.addEventListener("click", () => d.close());
  d.addEventListener("keydown", (e) => {
    if (e.key === "ArrowRight") { e.preventDefault(); next.click(); }
    else if (e.key === "ArrowLeft") { e.preventDefault(); back.click(); }
  });
  const stop = () => {
    if (!touring) return false;
    setSampleMode(false);
    for (const [c, t] of counts) c.textContent = t;
    endTour = () => {};
    if (d.open) d.close();
    d.remove(); spot.remove();
    window.removeEventListener("resize", onScroll);
    document.removeEventListener("scroll", onScroll, true);
    setMenu(false);
    saveTour("done");
    return true;
  };
  endTour = stop;
  d.addEventListener("close", async () => {
    if (!stop()) return;
    await render(false);
    $("#content h1")?.focus();
  });
  window.addEventListener("resize", onScroll);
  document.addEventListener("scroll", onScroll, true);
  document.body.append(spot, d);
  d.showModal();
  show(0);
}
$("#tour-start").addEventListener("click", () => { if (!touring) welcomeDialog(true); });

async function boot(who) {
  const signingIn = !!who;
  try { who = who || (await api("GET", "me")); }
  catch {
    let setup = { needed: false };
    try { setup = await api("GET", "setup"); } catch {  }
    showAuth(setup.needed ? "setup" : "login");
    return;
  }
  me = who;
  $("#who").textContent = me.username;
  $("#who-role").textContent = me.admin ? "Admin" : "Member";
  const sv = $("#server-version");
  if (sv) sv.textContent = me.version ? "ShadowSync " + (verParts(me.version) ? "v" + me.version : me.version) : "";
  document.body.classList.toggle("member", !me.admin);
  if (me.must_change) return showAuth("password");
  if (location.hash.startsWith("/")) history.replaceState(null, "", location.hash.slice(1));
  const after = nextPath();
  if (/^\/docs(\/|$)/.test(after)) return location.replace(after);
  history.replaceState(null, "", after || (isAuthPath(location.pathname) ? "/" : here()));
  showShell();
  resumeJobs();
  await render(false);
  if (signingIn && me.tour === "pending") welcomeDialog();
}

boot();

const autofilled = (f) => { for (const q of [":autofill", ":-webkit-autofill"]) { try { if (f.matches(q)) return true; } catch {  } } return false; };
document.addEventListener("keydown", (e) => {
  if (e.key !== "Enter" || e.defaultPrevented || e.isComposing || !(e.target instanceof HTMLInputElement)) return;
  const form = e.target.form;
  if (!form) return;
  const fields = [...form.querySelectorAll("input:not([type=hidden]):not([type=checkbox]):not([disabled])")];
  const empty = fields.find((f) => f.required && !f.value && !autofilled(f));
  if (empty) {
    e.preventDefault();
    empty.focus();
    return;
  }
  if (form.closest("#auth")) {
    e.preventDefault();
    const submit = form.querySelector("button[type=submit]");
    if (!submit || !submit.disabled) form.requestSubmit(submit || undefined);
  }
});
