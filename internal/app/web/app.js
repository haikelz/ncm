const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...children) => {
  const e = Object.assign(document.createElement(tag), props);
  e.append(...children);
  return e;
};
const option = (value, text = value) => el("option", { value, textContent: text });

let catalog;
let status;
let colors;
let macros;
let keymap;
let savedKeymap; // what the keyboard has; keymap includes unsaved edits
const unknown = "Unknown:"; // before an action that NCM keeps but cannot name
let tab = "light";
let selectedKey = null;
let macroIndex = -1;
let busy = false;

async function api(method, path, body) {
  const raw = body instanceof Blob || body === undefined;
  const r = await fetch("/api/" + path, { method, body: raw ? body : JSON.stringify(body) }).catch(() => {
    throw new Error("NCM is no longer running. Close this page and open NCM again.");
  });

  const data = await r.json();
  if (!r.ok) throw new Error(data.error);

  return data;
}

let toastTimer;
function toast(text) {
  $("toast").textContent = text;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => ($("toast").textContent = ""), 6000);
}

function notice(text, retry) {
  $("notice").hidden = !text;
  $("notice").firstElementChild.textContent = text ?? "";
  $("retry").hidden = !retry;
}

function setBusy(on) {
  busy = on;
  $("panels").disabled = on || !status || Boolean(status.writeBlocked);
}

async function change(done, work) {
  if (busy) return;

  setBusy(true);
  try {
    await work();
    toast(done);
  } catch (e) {
    await loadStatus();
    toast(e.message);
  } finally {
    setBusy(false);
  }
}

async function loadStatus() {
  try {
    status = await api("GET", "status");
    notice(status.writeBlocked);
  } catch (e) {
    status = null;
    notice(e.message, true);
  }
  showDevice();
}

function showDevice() {
  $("device").textContent = status
    ? `${status.dongle ? "2.4G dongle · firmware" : "Firmware"} ${status.version} · profile ${status.profile + 1}`
    : "Not connected";
}

async function load() {
  setBusy(true);
  await loadStatus();
  let contents = {};
  if (status) {
    fillSettings();
    try {
      contents = await api("GET", "contents");
    } catch (e) {
      // Without the real contents, saving would replace them with an empty page.
      status = null;
      showDevice();
      notice(e.message, true);
    }
  }
  keymap = contents.keymap ?? {};
  savedKeymap = { ...keymap };
  macros = contents.macros ?? [];
  colors = contents.colors ?? {};
  macroIndex = macros.length ? 0 : -1;
  setBusy(false);
  drawBoard();
  drawMacros();
  if (!status) return;

  const b = await api("GET", "battery").catch(() => null);
  if (b) $("device").textContent += ` · battery ${b.percent}%${b.charging ? ", charging" : ""}`;
}

function fillSettings() {
  for (const form of [$("light-form"), $("system-form"), $("show-form")]) {
    for (const [name, value] of Object.entries(status.settings)) {
      const field = form.elements[name];
      if (!field) continue;
      if (field.type === "checkbox") field.checked = value;
      else field.value = value;
    }
  }
  $("screen-form").elements.frameMs.value ||= status.settings.frameMs;
  showLightFields();
}

function readForm(form) {
  const out = {};
  for (const f of form.elements) {
    if (!f.name || (f.type === "radio" && !f.checked)) continue;
    if (f.type === "checkbox") out[f.name] = f.checked;
    else if (f.value !== "") out[f.name] = f.type === "color" ? f.value : Number(f.value);
  }
  return out;
}

// Board

const slot = () => $("light-form").elements.colorSlot.value || "0";
const isCustom = () => Number($("light-form").elements.mode.value) === catalog.customMode;

const shortName = (action) => (action.startsWith(unknown) ? "Unknown" : action);

function drawBoard() {
  const [left, top, width, height] = [82, 7, 513, 206];
  $("board").replaceChildren(
    ...catalog.keys.map((k) => {
      const action = tab === "keys" ? keymap[k.id] : undefined;
      const b = el("button", { type: "button", className: "key", textContent: shortName(action ?? k.label) });
      b.dataset.id = k.id;
      b.title = action ? `${k.default}: ${shortName(action)}` : k.default;
      b.setAttribute("aria-label", b.title);
      b.classList.toggle("changed", Boolean(action));
      if (tab === "keys") b.setAttribute("aria-pressed", k.id === selectedKey);
      Object.assign(b.style, {
        left: `${((k.x - left) / width) * 100}%`,
        top: `${((k.y - top) / height) * 100}%`,
        width: `${(k.w / width) * 100}%`,
        height: `${(k.h / height) * 100}%`,
      });
      const color = tab === "light" && isCustom() && colors[slot()]?.[k.id];
      if (color) {
        const [r, g, bl] = [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16));
        b.style.background = color;
        b.style.color = r * 0.3 + g * 0.6 + bl * 0.1 > 130 ? "#000" : "#fff";
      }
      return b;
    }),
  );
}

$("board").addEventListener("click", (e) => {
  const id = Number(e.target.closest(".key")?.dataset.id ?? NaN);
  if (Number.isNaN(id)) return;
  if (tab === "keys") {
    selectedKey = id;
    showKey();
  } else if (tab === "light" && isCustom()) {
    (colors[slot()] ??= {})[id] = $("brush").value;
  } else {
    return;
  }

  drawBoard();
  $("board").querySelector(`[data-id="${id}"]`).focus();
});

// Lighting

function showLightFields() {
  $("slot-field").hidden = $("paint").hidden = !isCustom();
}
$("light-form").addEventListener("input", () => {
  showLightFields();
  drawBoard();
});
$("light-form").addEventListener("submit", (e) => {
  e.preventDefault();
  change("Lighting applied.", () => api("PUT", "settings", readForm(e.target)));
});
const paintAll = (color) => {
  colors[slot()] = Object.fromEntries(catalog.keys.map((k) => [k.id, color]));
  drawBoard();
};
$("fill").onclick = () => paintAll($("brush").value);
$("wipe").onclick = () => paintAll("#000000");
$("save-colors").onclick = () =>
  change("The keyboard shows your colors.", async () => {
    await api("PUT", `colors/${slot()}`, colors[slot()] ?? {});
    await api("PUT", "settings", readForm($("light-form")));
  });

// Live lights and live display

async function setUpLive(form, path, controls, started, stopped) {
  const off = "off";
  const part = (name) => form.querySelector("." + name);
  let live = await api("GET", path);
  let timer;

  const showHelp = () => {
    const chosen = form.elements.source.value;
    part("help").textContent = live.sources.find((s) => s.id === chosen)?.help ?? "";
  };
  const show = (now) => {
    if (now.running !== live.running) form.elements.source.value = now.running || off;
    live = now;
    const source = live.sources.find((s) => s.id === live.running);
    part("state").textContent = source ? `${source.name} controls the ${controls} now.` : live.problem;
    showHelp();
    clearTimeout(timer);
    if (live.running) timer = setTimeout(watch, 2000);
  };
  const watch = async () =>
    show(await api("GET", path).catch((e) => ({ ...live, running: "", problem: e.message })));

  part("sources").append(...chips("source", [{ id: off, name: "Off" }, ...live.sources]));
  form.elements.source.value = live.running || off;
  show(live);
  form.addEventListener("input", showHelp);
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const chosen = form.elements.source.value;
    const source = chosen === off ? "" : chosen;
    change(source ? started : stopped, async () => show(await api("PUT", path, { source })));
  });
  return watch;
}

// Keys

const factory = (id) => catalog.keys.find((k) => k.id === id).default;

function showKey() {
  const f = $("key-form").elements;
  const isFn = factory(selectedKey) === "Fn";

  $("key-form").hidden = isFn;
  $("key-hint").hidden = !isFn;
  $("key-hint").textContent = isFn
    ? "Fn cannot be changed, because its shortcuts are the way back without NCM."
    : "";
  $("key-name").textContent = `${factory(selectedKey)} key`;
  const macroGroup = el(
    "optgroup",
    { label: "Macros" },
    ...macros.map((m) => option("Macro:" + m.name, m.name)),
  );
  const saved = savedKeymap[selectedKey];
  f.action.replaceChildren(
    ...(saved?.startsWith(unknown) ? [option(saved, "Unknown to NCM, kept as it is")] : []),
    ...catalog.actions.map((g) => el("optgroup", { label: g.name }, ...g.actions.map((a) => option(a)))),
    macroGroup,
  );
  let action = keymap[selectedKey] ?? factory(selectedKey);
  f.modifier.value = "";
  if (action.startsWith("Macro:")) {
    const [, name, trigger = "normal"] = action.split(":");
    const times = trigger.match(/^x(\d+)$/)?.[1];
    f.trigger.value = times ? "count" : trigger;
    f.count.value = times ?? 2;
    action = "Macro:" + name;
  } else if (action.includes("+")) {
    [f.modifier.value, action] = action.split("+");
  }
  f.action.value = action;
  showKeyFields();
}

function showKeyFields() {
  const f = $("key-form").elements;
  const macro = f.action.value.startsWith("Macro:");

  $("trigger-field").hidden = !macro;
  $("count-field").hidden = !macro || f.trigger.value !== "count";
  const usable = catalog.actions
    .filter((g) => !["Modifiers", "Media", "System"].includes(g.name))
    .some((g) => g.actions.includes(f.action.value));
  f.modifier.disabled = !usable;
  if (!usable) f.modifier.value = "";
}

$("key-form").addEventListener("input", () => {
  showKeyFields();
  const f = $("key-form").elements;
  let action = f.action.value;
  if (action.startsWith("Macro:"))
    action += ":" + (f.trigger.value === "count" ? "x" + (f.count.value || 1) : f.trigger.value);
  else if (f.modifier.value) action = `${f.modifier.value}+${action}`;
  if (action === factory(selectedKey)) delete keymap[selectedKey];
  else keymap[selectedKey] = action;
  drawBoard();
});
$("key-form").addEventListener("submit", (e) => e.preventDefault());
$("key-default").onclick = () => {
  delete keymap[selectedKey];
  showKey();
  drawBoard();
};
const saveKeys = (done) =>
  change(done, async () => {
    await api("PUT", "keymap", keymap);
    savedKeymap = { ...keymap };
  });
$("save-keys").onclick = () => saveKeys("Keymap saved.");
$("reset-keys").onclick = () => {
  if (!confirm("Set every key back to its factory action?")) return;

  keymap = {};
  if (selectedKey !== null) showKey();
  drawBoard();
  saveKeys("Every key is back to its factory action.");
};

// Rules

let rules;
let rulesStatus;
const ruleKeys = () => catalog.keys.filter((k) => k.default !== "Fn");
const labeled = (text, field) => el("label", {}, text, field);
const picker = (value, options, set) => {
  const s = el("select", {}, ...options);
  s.value = value;
  s.onchange = () => set(s.value);
  return s;
};
const keyPicker = (value, set) =>
  picker(
    value,
    ruleKeys().map((k) => option(k.id, k.default)),
    (v) => set(Number(v)),
  );
const removeButton = (what, remove) => {
  const b = el("button", { type: "button", className: "remove", textContent: "×" });
  b.setAttribute("aria-label", "Remove " + what);
  b.onclick = () => {
    remove();
    drawRules();
  };
  return b;
};

function actionPicker(action, set) {
  const cut = action.indexOf("+");
  let [modifier, key] = cut < 0 ? ["", action] : [action.slice(0, cut), action.slice(cut + 1)];
  const update = () => set(modifier ? `${modifier}+${key}` : key);
  const modifiers = catalog.actions.find((g) => g.name === "Modifiers").actions;
  const groups = catalog.actions.map((g) =>
    el("optgroup", { label: g.name }, ...g.actions.filter((a) => a !== "Fn").map((a) => option(a))),
  );
  const keys = picker(key, groups, (v) => ((key = v), update()));
  const withKey = picker(
    modifier,
    [option("", "No modifier"), ...modifiers.map((m) => option(m))],
    (v) => ((modifier = v), update()),
  );
  withKey.setAttribute("aria-label", "With");
  keys.setAttribute("aria-label", "Action");
  return el("span", { className: "pair" }, withKey, keys);
}

function keyRows(keys) {
  const rows = Object.entries(keys).map(([id, action]) =>
    el(
      "li",
      {},
      keyPicker(id, (next) => {
        if (next in keys) toast("That key is already in this list.");
        else {
          delete keys[id];
          keys[next] = action;
        }
        drawRules();
      }),
      "→",
      actionPicker(action, (next) => (keys[id] = next)),
      removeButton(factory(Number(id)), () => delete keys[id]),
    ),
  );
  const add = el("button", { type: "button", textContent: "Add a key" });
  add.onclick = () => {
    const free = ruleKeys().find((k) => !(k.id in keys));
    if (free) keys[free.id] = free.default;
    drawRules();
  };
  return el("div", {}, el("ul", { className: "key-rows" }, ...rows), add);
}

function drawHold(hold) {
  const isLayer = Boolean(hold.keys);
  const job = picker(
    isLayer ? "layer" : "key",
    [option("key", "Another key"), option("layer", "A layer")],
    (v) => {
      if (v === "layer") {
        delete hold.hold;
        hold.keys = {};
      } else {
        delete hold.keys;
        hold.hold = "LCtrl";
      }
      drawRules();
    },
  );
  return el(
    "div",
    { className: "rule" },
    el(
      "div",
      { className: "row" },
      labeled(
        "Key",
        keyPicker(hold.key, (v) => ((hold.key = v), (hold.tap = factory(v)), drawRules())),
      ),
      labeled(
        "Tapped",
        actionPicker(hold.tap, (v) => (hold.tap = v)),
      ),
      labeled("Held", job),
      isLayer
        ? ""
        : labeled(
            "Held key",
            actionPicker(hold.hold, (v) => (hold.hold = v)),
          ),
      removeButton(`held key ${factory(hold.key)}`, () => rules.holds.splice(rules.holds.indexOf(hold), 1)),
    ),
    isLayer ? keyRows(hold.keys) : "",
  );
}

function drawApp(app) {
  const name = el("input", { value: app.app, placeholder: "org.gnome.Nautilus", autocomplete: "off" });
  name.setAttribute("list", "open-apps");
  name.onchange = () => (app.app = name.value.trim());
  const sets = Array.from({ length: catalog.colorSlots }, (_, i) => option(i, `Color set ${i + 1}`));
  return el(
    "div",
    { className: "rule" },
    el(
      "div",
      { className: "row" },
      labeled("App", name),
      labeled(
        "Lights",
        picker(app.colors ?? "", [option("", "Normal lighting"), ...sets], (v) => {
          if (v === "") delete app.colors;
          else app.colors = Number(v);
        }),
      ),
      removeButton(`app ${app.app || "without a name"}`, () => rules.apps.splice(rules.apps.indexOf(app), 1)),
    ),
    keyRows((app.keys ??= {})),
  );
}

const focusHelp = {
  missing: "GNOME does not tell programs which app is in front. NCM's small GNOME extension does.",
  login: "The extension is installed. Log out and in again, and GNOME will load it.",
  unsupported: "App rules work on the GNOME desktop only. Held keys work on every desktop.",
};
function drawRules() {
  $("holds").replaceChildren(...rules.holds.map(drawHold));
  $("apps").replaceChildren(...rules.apps.map(drawApp));
}
function drawRulesStatus() {
  const { supported, allowed, running, problem, focus, apps } = rulesStatus;
  $("allow").hidden = allowed;
  $("rules-unsupported").hidden = supported;
  $("rules-body").hidden = !supported;
  $("focus-setup").hidden = !(focus in focusHelp);
  $("focus-setup").firstElementChild.textContent = focusHelp[focus] ?? "";
  $("install-focus").hidden = focus !== "missing";
  $("open-apps").replaceChildren(...(apps ?? []).map((a) => option(a.id, a.name)));
  $("rules-state").textContent = [running ? "Your key rules are on." : "Your key rules are off.", problem]
    .filter(Boolean)
    .join(" ");
  $("toggle-rules").textContent = running ? "Turn key rules off" : "Turn key rules on";
}
async function loadRules() {
  rulesStatus = await api("GET", "rules");
  drawRulesStatus();
}
async function changeRules(done, work) {
  await change(done, work);
  await loadRules().catch((e) => toast(e.message));
}
const saveRules = () => api("PUT", "rules", rules);
$("add-hold").onclick = () => {
  const free = ruleKeys().find((k) => !rules.holds.some((h) => h.key === k.id) && k.default === "CapsLock");
  const key = free ?? ruleKeys().find((k) => !rules.holds.some((h) => h.key === k.id));
  rules.holds.push({ key: key.id, tap: key.default, hold: "LCtrl" });
  drawRules();
};
$("add-app").onclick = () => {
  rules.apps.push({ app: "", keys: {} });
  drawRules();
  $("apps").lastElementChild.querySelector("input").focus();
};
$("save-rules").onclick = () => changeRules("Rules saved.", saveRules);
$("toggle-rules").onclick = () => {
  const on = !rulesStatus.running;
  changeRules(on ? "Key rules are on." : "Key rules are off.", async () => {
    if (on) await saveRules();
    await api("PUT", "rules/on", on);
    if (!on) return;

    await new Promise((done) => setTimeout(done, 1000));
    await loadRules();
    if (!rulesStatus.running) throw new Error(rulesStatus.problem);
  });
};
$("allow-keys").onclick = () =>
  changeRules("NCM may change typed keys now.", () => api("POST", "rules/allow"));
$("install-focus").onclick = () =>
  changeRules("Extension installed. Log out and in again to load it.", () => api("POST", "focus"));

// Macros

// Browser key codes that differ from NCM's action names.
const codeNames = {
  Escape: "Esc",
  ControlLeft: "LCtrl",
  ControlRight: "RCtrl",
  ShiftLeft: "LShift",
  ShiftRight: "RShift",
  AltLeft: "LAlt",
  AltRight: "RAlt",
  MetaLeft: "LWin",
  MetaRight: "RWin",
  ContextMenu: "Menu",
  BracketLeft: "LeftBracket",
  BracketRight: "RightBracket",
  ArrowUp: "Up",
  ArrowDown: "Down",
  ArrowLeft: "Left",
  ArrowRight: "Right",
};
const keyName = (code) => codeNames[code] ?? code.replace(/^(Key|Digit)/, "").replace(/^Numpad/, "Num");

let recording = false;
let lastEvent = 0;
function setRecording(on) {
  recording = on;
  lastEvent = 0;
  $("record").textContent = on ? "Stop recording" : "Record keys";
  $("record").classList.toggle("on", on);
}
function recordKey(e) {
  if (!recording) return;

  e.preventDefault();
  if (e.repeat) return;

  const input = keyName(e.code);
  const events = macros[macroIndex].events;
  if (!catalog.actions.some((g) => !["Media", "System"].includes(g.name) && g.actions.includes(input)))
    return;
  if (lastEvent) events.at(-1).delayMs = Math.min(65535, Math.round(e.timeStamp - lastEvent));
  lastEvent = e.timeStamp;
  events.push({ input, down: e.type === "keydown", delayMs: 0 });
  drawMacros();
}
addEventListener("keydown", recordKey);
addEventListener("keyup", recordKey);

function drawMacros() {
  $("macro-list").replaceChildren(
    ...macros.map((m, i) => {
      const b = el("button", {
        type: "button",
        textContent: m.name,
        onclick: () => {
          setRecording(false);
          macroIndex = i;
          drawMacros();
        },
      });
      b.setAttribute("aria-current", i === macroIndex);
      return el("li", {}, b);
    }),
  );
  const used = macros.reduce((n, m) => n + 6 + 4 * m.events.length, 16);
  $("macro-size").textContent = status ? `${used} of ${status.macroBytes} bytes used.` : "";

  const m = macros[macroIndex];
  $("macro-edit").hidden = !m;
  $("macro-empty").hidden = Boolean(m);
  if (!m) return;

  if (document.activeElement !== $("macro-name")) $("macro-name").value = m.name;
  $("events").replaceChildren(
    ...m.events.map((e, i) => {
      const delay = el("input", {
        type: "number",
        min: 0,
        max: 65535,
        value: e.delayMs,
        oninput: () => (e.delayMs = Number(delay.value)),
      });
      delay.setAttribute("aria-label", `Delay for event ${i + 1}`);
      const remove = el("button", {
        type: "button",
        textContent: "Remove",
        onclick: () => {
          m.events.splice(i, 1);
          drawMacros();
        },
      });
      return el(
        "tr",
        {},
        el("td", { textContent: shortName(e.input) }),
        el("td", { textContent: e.down ? "Press" : "Release" }),
        el("td", {}, delay),
        el("td", {}, remove),
      );
    }),
  );
}

$("add-macro").onclick = () => {
  setRecording(false);
  let n = 1;
  while (macros.some((m) => m.name === `Macro ${n}`)) n++;
  macroIndex = macros.push({ name: `Macro ${n}`, events: [] }) - 1;
  drawMacros();
  $("macro-name").focus();
};
$("macro-name").addEventListener("input", (e) => {
  const from = macros[macroIndex].name;
  const to = e.target.value.replaceAll(":", "");
  macros[macroIndex].name = to;
  for (const map of [keymap, savedKeymap]) {
    for (const [id, a] of Object.entries(map)) {
      if (a.startsWith("Macro:") && a.split(":")[1] === from)
        map[id] = a.replace(`Macro:${from}`, () => `Macro:${to}`);
    }
  }
  drawMacros();
});
$("record").onclick = (e) => {
  setRecording(!recording);
  e.currentTarget.blur();
};
$("delete-macro").onclick = () => {
  const name = macros[macroIndex].name;
  const actions = [...Object.values(keymap), ...Object.values(savedKeymap)];
  if (actions.some((a) => a.startsWith("Macro:") && a.split(":")[1] === name)) {
    toast(`A key still runs ${name}. Change that key and save the keymap first.`);
    return;
  }

  setRecording(false);
  macros.splice(macroIndex, 1);
  macroIndex = Math.min(macroIndex, macros.length - 1);
  drawMacros();
};
$("save-macros").onclick = () => {
  setRecording(false);
  change("Macros saved.", () => api("PUT", "macros", { macros, keymap: savedKeymap }));
};

// Display

const blank = () => new Uint8Array(1024);
let frames = [blank()];
let frameAt = 0;
let playTimer;
let source = null; // the imported picture: { blob, url, width, height }
const middle = { x: 0.5, y: 0.5, zoom: 1 };
let area = middle; // the part of it the display shows, in the terms of noir.Area
const undoStack = [];

// remember saves the state before an edit, including an import that replaces a drawing.
function remember() {
  undoStack.push({ frames: frames.map((f) => f.slice()), frameAt, source, area });
  if (undoStack.length > 50) undoStack.shift();
}
function drawFrame() {
  const ctx = $("preview").getContext("2d");
  const img = ctx.createImageData(128, 64);
  const f = frames[frameAt];

  for (let x = 0; x < 128; x++) {
    for (let y = 0; y < 64; y++) {
      const v = f[x * 8 + (y >> 3)] & (0x80 >> (y & 7)) ? 255 : 0;
      img.data.set([v, v, v, 255], (y * 128 + x) * 4);
    }
  }
  ctx.putImageData(img, 0, 0);
  $("frame-at").textContent = `Frame ${frameAt + 1} of ${frames.length}`;
  $("undo").disabled = !undoStack.length;
  $("frame-prev").disabled =
    $("frame-next").disabled =
    $("play").disabled =
    $("frame-delete").disabled =
      frames.length < 2;
  $("frame-copy").disabled = frames.length >= catalog.maxFrames;
}
function step(by) {
  frameAt = (frameAt + by + frames.length) % frames.length;
  drawFrame();
}
function play(on) {
  clearTimeout(playTimer);
  playTimer = undefined;
  $("play").textContent = on ? "Pause" : "Play";
  const tick = () => {
    const wait = Math.max(20, Number($("screen-form").elements.frameMs.value));
    playTimer = setTimeout(() => {
      step(1);
      tick();
    }, wait);
  };
  if (on) tick();
}
function edit(work) {
  play(false);
  remember();
  work();
  drawFrame();
}

// readable lets the browser decode a picture, so every format it knows works, and photos keep the
// rotation the camera recorded. GIFs go to NCM unchanged to keep their frames.
async function readable(file) {
  try {
    let blob = file;
    if (file.type !== "image/gif") {
      const b = await createImageBitmap(file);
      const scale = Math.min(1, 2048 / Math.max(b.width, b.height));
      const c = el("canvas", {
        width: Math.max(1, Math.round(b.width * scale)),
        height: Math.max(1, Math.round(b.height * scale)),
      });
      c.getContext("2d").drawImage(b, 0, 0, c.width, c.height);
      blob = await new Promise((done) => c.toBlob(done));
    }

    const url = URL.createObjectURL(blob);
    const img = el("img", { src: url });
    await img.decode();
    return { blob, url, width: img.naturalWidth, height: img.naturalHeight };
  } catch {
    throw new Error(`${file.name} is not a picture this app can read.`);
  }
}

// convert turns the picture into frames. One conversion runs at a time. Changes made meanwhile,
// such as while dragging, start one more with the newest settings.
let converting = false;
let wanted = false;
let epoch = 0;
async function convert() {
  wanted = true;
  if (converting) return;

  converting = true;
  while (wanted) {
    wanted = false;
    const run = epoch;
    try {
      const p = await toFrames(source, area);
      if (run !== epoch) continue;
      frames = p.frames;
      frameAt = Math.min(frameAt, frames.length - 1);
      drawFrame();
    } catch (e) {
      if (run === epoch) toast(e.message);
    }
  }
  converting = false;
}
async function toFrames(from, part) {
  const f = $("screen-form").elements;
  const query = new URLSearchParams({
    fit: f.fit.value,
    threshold: f.threshold.value,
    invert: f.invert.checked ? 1 : 0,
    dither: f.dither.checked ? 1 : 0,
    ...part,
  });
  const p = await api("POST", "screen/preview?" + query, from.blob);
  return {
    frameMs: p.frameMs,
    frames: p.frames.map((b) => Uint8Array.from(atob(b), (c) => c.charCodeAt(0))),
  };
}

async function importPicture(file) {
  const run = ++epoch;
  try {
    const next = await readable(file);
    const p = await toFrames(next, middle);
    if (run !== epoch) return;
    if (p.frameMs) $("screen-form").elements.frameMs.value = p.frameMs;

    edit(() => {
      frames = p.frames;
      frameAt = 0;
      source = next;
      area = middle;
    });
    showArea();
    play(frames.length > 1 && !matchMedia("(prefers-reduced-motion: reduce)").matches);
  } catch (e) {
    if (run === epoch) toast(e.message);
  }
}
$("screen-form").addEventListener("change", (e) => {
  const file = $("screen-form").elements.file.files[0];
  if (e.target.name === "file") return file && importPicture(file);
  if (!source || !["fit", "threshold", "dither", "invert"].includes(e.target.name)) return;

  remember();
  showArea();
  convert();
});

// Picture area

// areaSize is the width and height of the area as shares of the picture's.
const areaSize = (zoom) => [
  Math.min(1, (2 * source.height) / source.width) / zoom,
  Math.min(1, source.width / 2 / source.height) / zoom,
];

function showArea() {
  $("area").hidden = !source || $("screen-form").elements.fit.value !== "fill";
  if ($("area").hidden) return;
  if ($("area-picture").src !== source.url) $("area-picture").src = source.url;
  $("area-box").style.aspectRatio = `${source.width} / ${source.height}`;
  $("area-box").style.width = `min(100%, ${(18 * source.width) / source.height}rem)`;
  const [w, h] = areaSize(area.zoom);
  Object.assign($("area-frame").style, {
    left: `${(area.x - w / 2) * 100}%`,
    top: `${(area.y - h / 2) * 100}%`,
    width: `${w * 100}%`,
    height: `${h * 100}%`,
  });
  $("area-zoom").value = area.zoom;
}

let areaUndo; // changes of the area in a row are one undo step
function setArea({ x = area.x, y = area.y, zoom = area.zoom }) {
  zoom = Math.min(catalog.maxZoom, Math.max(1, zoom));
  const [w, h] = areaSize(zoom);
  const next = {
    x: Math.min(1 - w / 2, Math.max(w / 2, x)),
    y: Math.min(1 - h / 2, Math.max(h / 2, y)),
    zoom,
  };
  if (next.x === area.x && next.y === area.y && next.zoom === area.zoom) return;
  if (!areaUndo || undoStack.at(-1) !== areaUndo) {
    remember();
    areaUndo = undoStack.at(-1);
  }
  area = next;
  showArea();
  convert();
}

// One pointer moves the area, or resizes it from a corner. Two pointers pinch.
const touches = new Map();
let resizing = false;
const pointOn = (e) => {
  const r = $("area-box").getBoundingClientRect();
  return { x: (e.clientX - r.left) / r.width, y: (e.clientY - r.top) / r.height };
};
function touchState() {
  const p = [...touches.values()];
  const r = $("area-box").getBoundingClientRect();
  const mean = (k) => p.reduce((n, t) => n + t[k], 0) / p.length;
  return {
    x: mean("x"),
    y: mean("y"),
    spread: p.length > 1 ? Math.hypot((p[0].x - p[1].x) * r.width, (p[0].y - p[1].y) * r.height) : 0,
  };
}
$("area-box").addEventListener("pointerdown", (e) => {
  if (e.button) return;

  $("area-box").setPointerCapture(e.pointerId);
  const at = pointOn(e);
  const [w, h] = areaSize(area.zoom);
  touches.set(e.pointerId, at);
  resizing = touches.size === 1 && e.target.tagName === "I";
  const inside = Math.abs(at.x - area.x) <= w / 2 && Math.abs(at.y - area.y) <= h / 2;
  if (touches.size === 1 && !resizing && !inside) setArea(at);
});
$("area-box").addEventListener("pointermove", (e) => {
  if (!touches.has(e.pointerId)) return;

  const from = touchState();
  touches.set(e.pointerId, pointOn(e));
  const to = touchState();
  if (resizing && touches.size === 1) {
    const [w, h] = areaSize(1);
    setArea({
      zoom: 1 / Math.max(Math.abs(to.x - area.x) / (w / 2), Math.abs(to.y - area.y) / (h / 2), 0.01),
    });
  } else {
    setArea({
      x: area.x + to.x - from.x,
      y: area.y + to.y - from.y,
      zoom: from.spread && to.spread ? (area.zoom * to.spread) / from.spread : area.zoom,
    });
  }
});
$("area-box").addEventListener("lostpointercapture", (e) => touches.delete(e.pointerId));
$("area-box").addEventListener(
  "wheel",
  (e) => {
    e.preventDefault();
    // Browsers report a touchpad pinch as small wheel steps with Ctrl.
    const steps = e.deltaY * (e.deltaMode ? 30 : 1) * (e.ctrlKey ? 5 : 1);
    setArea({ zoom: area.zoom * Math.exp(-steps * 0.002) });
  },
  { passive: false },
);
// The Mac's web view reports a touchpad pinch with its own events.
let pinchFrom = 1;
$("area-box").addEventListener("gesturestart", (e) => {
  e.preventDefault();
  pinchFrom = area.zoom;
});
$("area-box").addEventListener("gesturechange", (e) => {
  e.preventDefault();
  setArea({ zoom: pinchFrom * e.scale });
});
$("area-frame").addEventListener("keydown", (e) => {
  const by = 0.02;
  const move = { ArrowLeft: [-by, 0], ArrowRight: [by, 0], ArrowUp: [0, -by], ArrowDown: [0, by] }[e.key];
  if (move) setArea({ x: area.x + move[0], y: area.y + move[1] });
  else if (e.key === "+" || e.key === "=") setArea({ zoom: area.zoom * 1.1 });
  else if (e.key === "-") setArea({ zoom: area.zoom / 1.1 });
  else return;
  e.preventDefault();
});
$("area-zoom").addEventListener("input", (e) => setArea({ zoom: Number(e.target.value) }));
$("area-reset").onclick = () => setArea(middle);

$("screen-form").addEventListener("submit", (e) => {
  e.preventDefault();
  change("The display shows your image.", async () => {
    await api("PUT", "screen", {
      frames: frames.map((f) => btoa(String.fromCharCode(...f))),
      frameMs: Number(e.target.elements.frameMs.value),
    });
    watchDisplay();
    $("show-form").elements.screen.value = catalog.screens.at(-1).id;
  });
});
$("show-form").addEventListener("submit", (e) => {
  e.preventDefault();
  change("The display switched.", () => api("PUT", "settings", readForm(e.target)));
});

let lastPoint = null;
function drawTo(e) {
  const size = Number($("pen-size").value);
  const on = $("pen").value === "1";
  const f = frames[frameAt];
  const to = [e.offsetX, e.offsetY].map((v, i) =>
    Math.floor((v / [$("preview").clientWidth, $("preview").clientHeight][i]) * [128, 64][i]),
  );
  const from = lastPoint ?? to;
  const steps = Math.max(1, Math.abs(to[0] - from[0]), Math.abs(to[1] - from[1]));
  for (let s = 0; s <= steps; s++) {
    const [cx, cy] = [0, 1].map(
      (i) => Math.round(from[i] + ((to[i] - from[i]) * s) / steps) - ((size - 1) >> 1),
    );
    for (let x = Math.max(0, cx); x < Math.min(128, cx + size); x++) {
      for (let y = Math.max(0, cy); y < Math.min(64, cy + size); y++) {
        const bit = 0x80 >> (y & 7);
        if (on) f[x * 8 + (y >> 3)] |= bit;
        else f[x * 8 + (y >> 3)] &= ~bit;
      }
    }
  }
  lastPoint = to;
  drawFrame();
}
$("preview").addEventListener("pointerdown", (e) => {
  if (e.button) return;

  e.target.setPointerCapture(e.pointerId);
  lastPoint = null;
  edit(() => drawTo(e));
});
$("preview").addEventListener("pointermove", (e) => lastPoint && drawTo(e));
$("preview").addEventListener("lostpointercapture", () => (lastPoint = null));

$("undo").onclick = () => {
  play(false);
  epoch++; // a conversion still running must not bring back what was undone
  ({ frames, frameAt, source, area } = undoStack.pop());
  showArea();
  drawFrame();
};
$("frame-prev").onclick = () => {
  play(false);
  step(-1);
};
$("frame-next").onclick = () => {
  play(false);
  step(1);
};
$("play").onclick = () => play(!playTimer);
$("frame-copy").onclick = () => edit(() => frames.splice(++frameAt, 0, frames[frameAt - 1].slice()));
$("frame-clear").onclick = () => edit(() => (frames[frameAt] = blank()));
$("frame-delete").onclick = () =>
  edit(() => {
    frames.splice(frameAt, 1);
    frameAt = Math.min(frameAt, frames.length - 1);
  });
$("frame-save").onclick = () =>
  $("preview").toBlob(async (b) => {
    try {
      toast("Saved to " + (await api("POST", "screen/save", b)).path);
    } catch (e) {
      toast(e.message);
    }
  });

// Settings

$("system-form").addEventListener("submit", (e) => {
  e.preventDefault();
  change("Settings applied.", () => api("PUT", "settings", readForm(e.target)));
});
$("clock").onclick = () => change("Display clock set.", () => api("PUT", "clock"));
$("backup").onclick = async () => {
  try {
    toast("Saved to " + (await api("POST", "backup")).path);
  } catch (e) {
    toast(e.message);
  }
};
$("restore").addEventListener("change", async (e) => {
  const file = e.target.files[0];
  e.target.value = "";
  if (
    !file ||
    !confirm(`Restore ${file.name}? This replaces the current settings, keymap, macros and color sets.`)
  )
    return;

  await change("Backup restored.", () => api("PUT", "restore", file));
  load();
});

$("save-setup").onclick = async () => {
  try {
    toast("Saved to " + (await api("POST", "setup")).path);
  } catch (e) {
    toast(e.message);
  }
};
$("use-setup").addEventListener("change", async (e) => {
  const file = e.target.files[0];
  e.target.value = "";
  if (
    !file ||
    !confirm(`Use ${file.name}? This replaces your lights, keys and macros. NCM saves a backup first.`)
  )
    return;

  await change("The keyboard has the new setup.", () => api("PUT", "setup", file));
  load();
});

// NCM itself

let about;
async function loadAbout() {
  about = await api("GET", "app");
  for (const [name, on] of Object.entries(about.options)) $("ncm-form").elements[name].checked = on;
  $("login").checked = about.opensAtLogin;
  $("window-options").hidden = !about.window;
  $("version").textContent = about.version ? `This is NCM ${about.version}.` : "This NCM has no version.";
}

async function checkUpdate() {
  const update = await api("GET", "app/update");
  $("update").hidden = !update.version;
  if (update.version) {
    $("update").firstElementChild.textContent = `NCM ${update.version} is out.`;
    $("update").lastElementChild.href = update.url;
  }

  return update.version;
}

$("ncm-form").addEventListener("submit", (e) => e.preventDefault());
$("ncm-form").addEventListener("change", async (e) => {
  const { id, name, checked } = e.target;
  try {
    await (id === "login" ? api("PUT", "app/login", checked) : api("PUT", "app", { [name]: checked }));
    toast("Saved.");
  } catch (err) {
    e.target.checked = !checked;
    toast(err.message);
    return;
  }

  if (name === "dongle" && (!status || status.dongle)) load();
});
$("check-update").onclick = async (e) => {
  e.target.disabled = true;
  try {
    if (!(await checkUpdate())) toast("You have the newest version.");
  } catch (err) {
    toast(err.message);
  } finally {
    e.target.disabled = false;
  }
};
$("quit").onclick = () => api("POST", "app/quit").catch((e) => toast(e.message));

// Tabs

const tabs = [...document.querySelectorAll("[role=tab]")];
function showTab(id) {
  tab = tabs.some((t) => t.id === "tab-" + id) ? id : "light";
  if (tab !== "macros") setRecording(false);
  for (const t of tabs) {
    const on = t.id === "tab-" + tab;
    t.setAttribute("aria-selected", on);
    t.tabIndex = on ? 0 : -1;
    $(t.getAttribute("aria-controls")).hidden = !on;
  }
  $("panels").hidden = tab === "ncm";
  if (tab === "keys" && selectedKey !== null) showKey();
  drawBoard();
}
document
  .querySelector("[role=tablist]")
  .addEventListener("click", (e) => e.target.role === "tab" && (location.hash = e.target.id.slice(4)));
document.querySelector("[role=tablist]").addEventListener("keydown", (e) => {
  const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
  if (!step) return;

  const next = tabs.at((tabs.findIndex((t) => t.ariaSelected === "true") + step) % tabs.length);
  next.focus();
  next.click();
});
addEventListener("hashchange", () => showTab(location.hash.slice(1)));

$("retry").onclick = load;

try {
  catalog = await api("GET", "catalog");
} catch (e) {
  notice(e.message);
  $("device").textContent = "Not connected";
  throw e;
}

const chips = (name, list) =>
  list.map((m) =>
    el("label", {}, el("input", { type: "radio", name, value: m.id }), el("span", { textContent: m.name })),
  );
$("modes").append(...chips("mode", catalog.modes));
$("screens").append(...chips("screen", catalog.screens));
await setUpLive($("live-form"), "live", "lights", "Live lights are on.", "Your saved lighting is back.");
rulesStatus = await api("GET", "rules");
rules = { holds: rulesStatus.rules.holds ?? [], apps: rulesStatus.rules.apps ?? [] };
drawRules();
drawRulesStatus();
const watchDisplay = await setUpLive(
  $("live-display-form"),
  "live-display",
  "display",
  "The live display is on.",
  "The live display is off. The last picture stays.",
);
$("light-form").elements.colorSlot.append(
  ...Array.from({ length: catalog.colorSlots }, (_, i) => option(i, i + 1)),
);
$("key-form").elements.modifier.append(
  option("", "No modifier"),
  ...catalog.actions.find((g) => g.name === "Modifiers").actions.map((a) => option(a)),
);
$("area-zoom").max = catalog.maxZoom;
await loadAbout().catch((e) => toast(e.message));
if (about?.options.checkUpdates) checkUpdate().catch(() => {}); // being offline is no problem here
await load();
showTab(location.hash.slice(1));
drawFrame();
