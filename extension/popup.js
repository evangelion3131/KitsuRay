import { parseProxyLink, shortUuid } from "./vless.js";
import { isSubscriptionUrl } from "./subscription.js";
import {
  DEFAULT_SETTINGS, loadAll, mutate, migrate, sanitizeSettings,
  serverKey, metaKey, pingId, findServer, subName, serverMetadata, normalizeBypassHost,
  normalizeProxyMode
} from "./store.js";
import {
  DEFAULT_THEME, THEMES, applyTheme, normalizeTheme, saveTheme
} from "./themes/registry.js";
import { setLanguage, currentLanguage } from "./i18n.js";
import { createElement as reactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { Button as GlisseButton } from "glisse";

const $ = (id) => document.getElementById(id);
const statusDot = $("statusDot");
const shortcutHint = $("shortcutHint");
const settingsBtn = $("settingsBtn");
const appView = $("appView");
const settingsView = $("settingsView");
const onboard = $("onboard");
const toggleBtn = $("toggleBtn");
const heroStatus = $("heroStatus");
const heroName = $("heroName");
const heroMeta = $("heroMeta");
const systemProxyCard = $("systemProxyCard");
const systemProxyDesc = $("systemProxyDesc");
const ipBtn = $("ipBtn");
const ipResult = $("ipResult");
const siteBypassBtn = $("siteBypassBtn");
const siteBypassInfo = $("siteBypassInfo");
const errorLine = $("errorLine");
const linkInput = $("linkInput");
const addBtn = $("addBtn");
const pasteAddBtn = $("pasteAddBtn");
const listHead = $("listHead");
const sortSelect = $("sortSelect");
const refreshAllBtn = $("refreshAllBtn");
const pingAllBtn = $("pingAllBtn");
const speedAllBtn = $("speedAllBtn");
const serverList = $("serverList");
const toasts = $("toasts");
const obDownload = $("obDownload");
const obRecheck = $("obRecheck");
const obHint = $("obHint");
const obStepInstall = $("obStepInstall");
const obStepRestart = $("obStepRestart");
const optAutoUpdate = $("optAutoUpdate");
const optLanguage = $("optLanguage");
const optInterval = $("optInterval");
const optUpdateOnStart = $("optUpdateOnStart");
const optAutoConnect = $("optAutoConnect");
const optCore = $("optCore");
const optLeakProtection = $("optLeakProtection");
const optShowTech = $("optShowTech");
const optSpeedTestMB = $("optSpeedTestMB");
const optSpeedTimeoutSeconds = $("optSpeedTimeoutSeconds");
const optSpeedTestWorkers = $("optSpeedTestWorkers");
const bypassHostInput = $("bypassHostInput");
const bypassHostAddBtn = $("bypassHostAddBtn");
const bypassHostsList = $("bypassHostsList");
const refreshNowBtn = $("refreshNowBtn");
const exportBtn = $("exportBtn");
const importToggleBtn = $("importToggleBtn");
const importBox = $("importBox");
const importText = $("importText");
const importApplyBtn = $("importApplyBtn");
const resetBtn = $("resetBtn");
const helperVersionValue = $("helperVersionValue");
const extensionVersionValue = $("extensionVersionValue");
const versionWarning = $("versionWarning");
const themeModeOptions = [...document.querySelectorAll('input[name="themeMode"]')];
const themeGrid = $("themeGrid");
const panelToken = new URLSearchParams(location.search).get("token");
let themeChoices = [];
const NATIVE_HOST_NAME = "com.kitsuray.helper";
const LEGACY_NATIVE_HOST_NAME = "com.vless.eevee.helper";
const NATIVE_PROTOCOL_VERSION = 1;
let nativeMessageId = 0;

function notifyEmbeddedPanel(action, state = {}) {
  if (!panelToken || window.parent === window) return;
  window.parent.postMessage({
    channel: "kitsuray-inline-panel",
    token: panelToken,
    action,
    ...state
  }, "*");
}

// ---------- состояние ----------

let data = {
  subs: [], manual: [], selected: null, favorites: [],
  settings: { ...DEFAULT_SETTINGS }, ui: { expanded: {} }
};
let pings = { running: false, results: {} }; // storage.session, пишет background
let speeds = { running: false, results: {} };
let refreshing = new Set();                  // id подписок, которые сейчас обновляются
let connected = false;
let activeServer = null;
let currentSiteHost = "";
let bypassBusy = false;
let busy = false;
let systemProxyBusy = false;
let systemProxyAvailable = true;
let proxyMode = "browser";
let inSettings = false;
let appLoading = true;
let renamingId = null;
let favSet = new Set();
let versionCheckId = 0;
let storageSyncId = 0;
let syncedHelperLanguage = "";
let helperLanguageSync = null;
let selectedTheme = DEFAULT_THEME;
let savedTheme = DEFAULT_THEME;
let themeSaveQueue = Promise.resolve();
let themeSelectionId = 0;

// ---------- иконки ----------

const ICONS = {
  chevron: '<path d="M9 6l6 6-6 6"/>',
  heart: '<path d="M20.8 4.6a5.5 5.5 0 0 0-7.8 0L12 5.7l-1.1-1.1a5.5 5.5 0 0 0-7.8 7.8l1.1 1.1L12 21l7.8-7.5a5.5 5.5 0 0 0 1-8.9z"/>',
  link: '<path d="M10 13a4 4 0 0 0 5.7.3l2-2a4 4 0 0 0-5.7-5.7l-1.1 1.1"/><path d="M14 11a4 4 0 0 0-5.7-.3l-2 2A4 4 0 0 0 12 18.4l1.1-1.1"/>',
  enter: '<path d="M9 10l-4 4 4 4"/><path d="M5 14h10a4 4 0 0 0 4-4V5"/>',
  clipboard: '<rect x="5" y="6" width="14" height="15" rx="2"/><path d="M9 6V4h6v2"/><path d="M9 11h6M9 15h6"/>',
  refresh: '<path d="M20 11a8 8 0 1 0-2.3 5.7"/><path d="M20 4v7h-7"/>',
  sliders: '<path d="M4 7h10"/><circle cx="17" cy="7" r="2.5"/><path d="M20 17H10"/><circle cx="7" cy="17" r="2.5"/>',
  pencil: '<path d="M4 20h4L18.5 9.5a2.1 2.1 0 0 0-3-3L5 17z"/>',
  trash: '<path d="M5 7h14"/><path d="M9 7V5h6v2"/><path d="M7 7l1 12h8l1-12"/>',
  star: '<path d="M12 4l2.4 5 5.4.7-4 3.8 1 5.4L12 16.3 7.2 18.9l1-5.4-4-3.8 5.4-.7z"/>',
  bolt: '<path d="M13 3L5 14h6l-1 7 8-11h-6z"/>',
  sort: '<path d="M8 5v14"/><path d="M5 16l3 3 3-3"/><path d="M16 19V5"/><path d="M13 8l3-3 3 3"/>',
  speed: '<path d="M3 13a9 9 0 1 1 18 0"/><path d="M12 13l4-4"/><path d="M5 18h14"/>',
  close: '<path d="M6 6l12 12M18 6L6 18"/>',
  minimize: '<path d="M5 12h14"/>',
  back: '<path d="M15 6l-6 6 6 6"/>'
};

const icon = (name) => `<svg viewBox="0 0 24 24" aria-hidden="true">${ICONS[name]}</svg>`;

function h(tag, cls, text) {
  if (tag === "button" && cls !== "theme-choice") {
    return createGlisseButton({
      className: cls,
      size: cls === "ping" || cls === "speed" ? "sm" : "md",
      children: text
    });
  }
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text != null) n.textContent = text;
  return n;
}

function createGlisseButton({ className, size = "md", children, title, ariaLabel, iconName, destructive = false }) {
  const iconNode = iconName
    ? reactElement("svg", {
      viewBox: "0 0 24 24",
      fill: "none",
      stroke: "currentColor",
      strokeWidth: 2,
      strokeLinecap: "round",
      strokeLinejoin: "round",
      "aria-hidden": true,
      dangerouslySetInnerHTML: { __html: ICONS[iconName] }
    })
    : undefined;
  const markup = renderToStaticMarkup(reactElement(GlisseButton, {
    type: "button",
    className,
    size,
    title,
    "aria-label": ariaLabel,
    destructive,
    icon: iconNode,
    children
  }));
  const template = document.createElement("template");
  template.innerHTML = markup;
  const button = template.content.firstElementChild;
  if (!(button instanceof HTMLButtonElement)) {
    throw new Error("Glisse did not render a button element.");
  }
  return button;
}

function iconBtn(name, title, cls, onClick) {
  const b = createGlisseButton({
    className: `glisse-icon-btn ${cls || ""}`.trim(),
    size: "sm",
    title,
    ariaLabel: title,
    iconName: name,
    destructive: cls?.split(/\s+/).includes("danger")
  });
  b.addEventListener("click", (e) => {
    e.stopPropagation();
    onClick(e);
  });
  return b;
}

function setControlValue(control, value) {
  const next = String(value);
  control.value = next;
  if (control.dataset.glisseControl) {
    control.dispatchEvent(new CustomEvent("glisse-sync", { detail: { value: next } }));
  }
}

function setControlChecked(control, checked) {
  control.checked = checked;
  if (control.dataset.glisseControl) {
    control.dispatchEvent(new CustomEvent("glisse-sync", { detail: { checked } }));
  }
}

function setControlDisabled(control, disabled) {
  control.disabled = disabled;
  if (control.dataset.glisseControl) {
    control.dispatchEvent(new CustomEvent("glisse-sync", { detail: { disabled } }));
  }
}

// ---------- мелкие помощники ----------

function plural(n, [one, few, many]) {
  if (currentLanguage() === "en") {
    if (one === "сервер") return n === 1 ? "server" : "servers";
    if (one === "день") return n === 1 ? "day" : "days";
    return n === 1 ? one : many;
  }
  const m10 = n % 10;
  const m100 = n % 100;
  if (m10 === 1 && m100 !== 11) return one;
  if (m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14)) return few;
  return many;
}

function fmtBytes(n) {
  const units = currentLanguage() === "en"
    ? ["B", "KB", "MB", "GB", "TB"]
    : ["Б", "КБ", "МБ", "ГБ", "ТБ"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v >= 100 || i === 0 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

function rel(ts) {
  if (!ts) return "никогда";
  const s = Math.max(0, (Date.now() - ts) / 1000);
  if (s < 60) return "только что";
  if (s < 3600) return currentLanguage() === "en"
    ? `${Math.floor(s / 60)} min ago` : `${Math.floor(s / 60)} мин назад`;
  if (s < 86400) return currentLanguage() === "en"
    ? `${Math.floor(s / 3600)} hr ago` : `${Math.floor(s / 3600)} ч назад`;
  return currentLanguage() === "en"
    ? `${Math.floor(s / 86400)} days ago` : `${Math.floor(s / 86400)} дн. назад`;
}

const sameRef = (a, b) => !!a && !!b && a.src === b.src && a.key === b.key;

const SPEED_STATUS_LABELS = {
  config_invalid: "Некорректная конфигурация ядра",
  unsupported_by_core: "Ядро не поддерживает этот транспорт",
  server_unavailable: "Сервер недоступен",
  handshake_failed: "Ошибка рукопожатия с сервером",
  upstream_failed: "Соединение прервано до ответа",
  proxy_unreachable: "Локальный прокси ядра недоступен",
  timeout: "Истекло время ожидания",
  rate_limited: "Слишком много запросов",
  core_failed: "Не удалось запустить ядро",
  network_error: "Ошибка сети"
};

function cleanSpeedErrorText(value) {
  const entities = {
    "&quot;": "\"", "&#34;": "\"", "&apos;": "'", "&#39;": "'",
    "&lt;": "<", "&gt;": ">", "&amp;": "&"
  };
  let text = String(value || "").replace(/\u001b\[[0-?]*[ -/]*[@-~]/g, "");
  for (let pass = 0; pass < 2; pass++) {
    text = text.replace(/&(?:quot|apos|lt|gt|amp|#34|#39);/g, (entity) => entities[entity] || entity);
  }
  return text
    .replace(/\bhttps?:\/\/[^\s"'<>]+/gi, "[адрес]")
    .replace(/(?:~|[A-Za-z]:[\\/]|\/(?:home|Users|tmp|var|etc|opt|root)\/)[^\s"'<>]+/g, "[путь]")
    .replace(/\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b/g, "[адрес]")
    .replace(/\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}(?::\d{1,5})?\b/gi, "[адрес]")
    .replace(/\s+/g, " ")
    .trim()
    .slice(-500);
}

function speedStatusLabel(result) {
  return SPEED_STATUS_LABELS[result?.category] ||
    SPEED_STATUS_LABELS[result?.status] ||
    "Не удалось измерить скорость";
}

async function send(msg) {
  try {
    return (await chrome.runtime.sendMessage(msg)) || { ok: false, error: "нет ответа от расширения" };
  } catch (e) {
    return { ok: false, error: e?.message || String(e) };
  }
}

function toast(text, { kind = "info", action = null, ms } = {}) {
  const el = h("div", `toast ${kind}`);
  el.append(h("span", "", text));
  let timer = null;
  const close = () => {
    clearTimeout(timer);
    el.remove();
  };
  if (action) {
    const b = h("button", "toast-action", action.label);
    b.addEventListener("click", () => {
      action.run();
      close();
    });
    el.append(b);
  }
  toasts.append(el);
  while (toasts.children.length > 3) toasts.firstChild.remove();
  timer = setTimeout(close, ms ?? (kind === "error" ? 6500 : action ? 7000 : 3500));
}

function reportConnectionError(error, fallback) {
  const message = error || fallback;
  errorLine.textContent = message;
  toast(message, { kind: "error" });
}

// ---------- данные ----------

function groups() {
  const list = data.subs.map((sub) => ({
    id: sub.id, sub, name: subName(sub), servers: sub.servers || []
  }));
  if (data.manual.length) list.push({ id: "manual", sub: null, name: "Вручную", servers: data.manual });
  return list;
}

const selectedServer = () => findServer(data, data.selected);

// Если выбранного сервера нет (первый запуск, подписку удалили или обновили) — берём первый.
function ensureSelection() {
  if (selectedServer()) return;
  const g = groups().find((x) => x.servers.length);
  const ref = g ? { src: g.id, key: serverKey(g.servers[0]) } : null;
  if (sameRef(ref, data.selected) || (!ref && !data.selected)) return;
  data.selected = ref;
  mutate(["selected"], (d) => {
    if (!findServer(d, d.selected)) d.selected = ref;
  });
}

// ---------- запуск ----------

init();

async function init() {
  await window.vlessThemeReady;
  await migrate();
  data = await loadAll();
  setLanguage(data.settings.language);
  selectedTheme = normalizeTheme(window.vlessTheme);
  savedTheme = selectedTheme;
  renderThemeChoices();
  updateThemeControls();
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => applyTheme(selectedTheme));
  document.querySelectorAll("[data-icon]").forEach((n) => { n.innerHTML = icon(n.dataset.icon); });
  $("aboutVersion").textContent = "v" + chrome.runtime.getManifest().version;
  setupShortcutHint();
  setupOnboarding();
  bindEvents();
  await checkHelperAndRoute();
}

function setupShortcutHint() {
  const platform = (navigator.userAgentData?.platform || navigator.platform || "").toLowerCase();
  if (!/mac/.test(platform)) return;
  shortcutHint.textContent = "Opt + Shift + V";
  shortcutHint.title = "Сочетание клавиш для открытия: Option+Shift+V";
}

function sendNativeCommand(hostName, cmd, payload) {
  return new Promise((resolve) => {
    let port;
    let settled = false;
    let timer;
    const id = ++nativeMessageId;
    let onMessage;
    let onDisconnect;
    const finish = (result) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      if (port) {
        port.onMessage.removeListener(onMessage);
        port.onDisconnect.removeListener(onDisconnect);
        port.disconnect();
      }
      resolve(result);
    };

    try {
      port = chrome.runtime.connectNative(hostName);
    } catch (error) {
      finish({ ok: false, error: error?.message || String(error) });
      return;
    }

    onMessage = (message) => {
      if (message?.id !== id) return;
      if (message.protocolVersion != null && message.protocolVersion !== NATIVE_PROTOCOL_VERSION) {
        finish({ ok: false, error: `Несовместимая версия протокола helper: ${message.protocolVersion}` });
        return;
      }
      finish(message);
    };
    onDisconnect = () => {
      finish({ ok: false, error: chrome.runtime.lastError?.message || "helper disconnected" });
    };
    port.onMessage.addListener(onMessage);
    port.onDisconnect.addListener(onDisconnect);
    timer = setTimeout(() => finish({ ok: false, error: "helper не отвечает (таймаут)" }), 4000);
    try {
      port.postMessage({ id, cmd, ...payload, protocolVersion: NATIVE_PROTOCOL_VERSION });
    } catch (error) {
      finish({ ok: false, error: error?.message || String(error) });
    }
  });
}

async function saveLanguageDirectly(language) {
  let result = await sendNativeCommand(NATIVE_HOST_NAME, "uiLanguage", { language });
  if (
    !result.ok &&
    /native messaging host.*(?:not found|does not exist|not registered)/i.test(result.error || "")
  ) {
    result = await sendNativeCommand(LEGACY_NATIVE_HOST_NAME, "uiLanguage", { language });
  }
  return result;
}

// Определяем, установлен ли helper: "status" отвечает — значит есть.
async function checkHelperAndRoute() {
  const status = await send({ cmd: "helperStatus" });
  if (!status.ok) {
    enterOnboarding();
    return;
  }
  const themeResult = await send({ cmd: "saveTheme", theme: selectedTheme });
  if (!themeResult.ok) console.warn("Не удалось синхронизировать тему с helper:", themeResult.error);
  await syncHelperLanguage(data.settings.language);
  await enterApp();
}

async function syncHelperLanguage(language) {
  const helperLanguage = language === "ru" ? "ru" : "en";
  if (syncedHelperLanguage === helperLanguage) return { ok: true };
  if (helperLanguageSync?.language === helperLanguage) return helperLanguageSync.promise;
  const promise = send({ cmd: "saveLanguage", language: helperLanguage }).then((result) => {
    if (!result.ok && result.error === "unknown cmd") {
      console.warn("Фоновый обработчик расширения устарел; синхронизирую язык напрямую с helper.");
      return saveLanguageDirectly(helperLanguage).then((directResult) => {
        if (directResult.ok) {
          syncedHelperLanguage = language;
          return directResult;
        }
        console.warn("Could not sync language with helper:", directResult.error);
        toast(helperLanguage === "en"
          ? `Desktop UI language could not be synchronized: ${directResult.error || "no response"}`
          : `Не удалось синхронизировать язык приложений: ${directResult.error || "нет ответа"}`,
        { kind: "error" });
        return directResult;
      });
    }
    if (result.ok) {
      syncedHelperLanguage = language;
      return result;
    }
    console.warn("Could not sync language with helper:", result.error);
    toast(helperLanguage === "en"
      ? `Desktop UI language could not be synchronized: ${result.error || "no response"}`
      : `Не удалось синхронизировать язык приложений: ${result.error || "нет ответа"}`,
    { kind: "error" });
    return result;
  });
  helperLanguageSync = { language: helperLanguage, promise };
  try {
    return await promise;
  } finally {
    if (helperLanguageSync?.promise === promise) helperLanguageSync = null;
  }
}

async function enterApp() {
  onboard.hidden = true;
  settingsBtn.hidden = false;
  setView(inSettings ? "settings" : "main");
  appLoading = true;
  render();

  await migrate();
  const [d, local, session] = await Promise.all([
    loadAll(),
    chrome.storage.local.get("state"),
    chrome.storage.session.get(["pings", "speeds", "refreshing"])
  ]);
  data = d;
  proxyMode = normalizeProxyMode(d.proxyMode);
  currentSiteHost = await readCurrentSiteHost();
  connected = !!local.state?.connected;
  activeServer = local.state?.server || null;
  errorLine.textContent = local.state?.error || "";
  const helperStatus = await send({ cmd: "helperStatus" });
  const proxyStatus = await send({ cmd: "systemProxyStatus" });
  systemProxyAvailable = !!helperStatus.ok && !!proxyStatus.ok;
  if (proxyStatus.ok) proxyMode = normalizeProxyMode(proxyStatus.proxyMode);
  pings = session.pings || pings;
  speeds = session.speeds || speeds;
  refreshing = new Set(session.refreshing || []);
  appLoading = false;
  ensureSelection();
  render();
}

async function readCurrentSiteHost() {
  try {
    const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
    return normalizeBypassHost(tab?.url) || "";
  } catch (error) {
    console.error("Не удалось определить текущий сайт:", error);
    return "";
  }
}

function enterOnboarding() {
  appView.hidden = true;
  settingsView.hidden = true;
  onboard.hidden = false;
  settingsBtn.hidden = true;
}

function setView(name) {
  inSettings = name === "settings";
  appView.hidden = inSettings;
  settingsView.hidden = !inSettings;
  settingsBtn.setAttribute("aria-pressed", String(inSettings));
  settingsBtn.title = inSettings ? "Закрыть настройки" : "Настройки";
  if (inSettings) {
    updateThemeControls();
    syncSettingsUI();
    refreshComponentVersions();
  }
}

function renderThemeChoices() {
  themeChoices = Object.entries(THEMES).map(([name, definition]) => {
    const choice = h("button", "theme-choice");
    choice.type = "button";
    choice.dataset.themeChoice = name;
    choice.setAttribute("aria-pressed", "false");

    const preview = h("span", "theme-preview");
    preview.dataset.theme = name;
    preview.dataset.themeMode = definition.mode;
    preview.setAttribute("aria-hidden", "true");
    const miniTop = h("span", "mini-top");
    const miniBody = h("span", "mini-body");
    miniBody.append(h("i"), h("b"), h("small"));
    preview.append(miniTop, miniBody);

    choice.append(
      preview,
      h("span", "theme-choice-title", definition.label),
      h("span", "theme-choice-copy", definition.description)
    );
    choice.addEventListener("click", () => {
      selectedTheme = normalizeTheme({ name, mode: definition.mode });
      updateThemeControls();
      saveSelectedTheme();
    });
    return choice;
  });
  themeGrid.replaceChildren(...themeChoices);
}

function updateThemeControls() {
  selectedTheme = applyTheme(selectedTheme);
  for (const choice of themeChoices) {
    const themeName = choice.dataset.themeChoice;
    const theme = themeName === selectedTheme.name ? selectedTheme : normalizeTheme({ name: themeName });
    choice.setAttribute("aria-pressed", String(themeName === selectedTheme.name));
    const preview = choice.querySelector(".theme-preview");
    preview.dataset.themeMode = theme.mode;
  }
  const supportsMode = THEMES[selectedTheme.name].mode === "system";
  for (const option of themeModeOptions) {
    option.disabled = !supportsMode;
    option.checked = option.value === (supportsMode ? selectedTheme.mode : THEMES[selectedTheme.name].mode);
  }
}

function saveSelectedTheme() {
  const theme = { ...selectedTheme };
  const selectionId = ++themeSelectionId;
  themeSaveQueue = themeSaveQueue.catch(() => {}).then(async () => {
    try {
      let result = await send({ cmd: "persistTheme", theme });
      if (!result.ok && result.error === "unknown cmd") {
        console.warn("Фоновый обработчик темы устарел; сохраняю напрямую из popup.");
        result = { ok: true, theme: await saveTheme(theme) };
      }
      if (!result.ok) throw new Error(result.error || "storage unavailable");
      savedTheme = normalizeTheme(result.theme);
      const helperResult = await send({ cmd: "saveTheme", theme: savedTheme });
      if (!helperResult.ok && selectionId === themeSelectionId) {
        toast(`Оформление сохранено, но не передано helper'у: ${helperResult.error || "нет ответа"}`, { kind: "error" });
      }
    } catch (error) {
      if (selectionId === themeSelectionId) {
        selectedTheme = savedTheme;
        updateThemeControls();
        toast(`Не удалось сохранить оформление: ${error?.message || String(error)}`, { kind: "error" });
      } else {
        console.error("Не удалось сохранить выбранное оформление:", error);
      }
    }
  });
  return themeSaveQueue;
}

async function refreshComponentVersions() {
  const checkId = ++versionCheckId;
  const extensionVersion = chrome.runtime.getManifest().version;
  helperVersionValue.textContent = "Проверяю…";
  extensionVersionValue.textContent = `v${extensionVersion}`;
  versionWarning.hidden = true;
  const result = await send({ cmd: "componentVersions" });
  if (checkId !== versionCheckId || !inSettings) return;
  if (!result.ok || !result.helperVersion) {
    helperVersionValue.textContent = "не определена";
    versionWarning.textContent = `Не удалось получить версию helper: ${result.error || "нет ответа"}`;
    versionWarning.hidden = false;
    return;
  }
  helperVersionValue.textContent = `v${result.helperVersion}`;
  if (result.helperVersion !== extensionVersion) {
    versionWarning.textContent = "Версии helper и расширения не совпадают. Обновите компонент, версия которого отличается.";
    versionWarning.hidden = false;
  }
}

// Настраивает тексты/ссылку под ОС и вешает «Проверить снова».
function setupOnboarding() {
  const plat = (navigator.userAgentData?.platform || navigator.platform || "").toLowerCase();
  const isWindows = /win/.test(plat);
  const isLinux = /linux|x11/.test(plat);

  obDownload.href = "https://github.com/evangelion3131/vless-extension/releases/latest";
  obDownload.textContent = isWindows
    ? "Скачать для Windows"
    : isLinux ? "Скачать для Linux" : "Скачать для macOS";
  obStepInstall.textContent = isWindows
    ? "Запустите install-windows.ps1 из папки."
    : isLinux
      ? "Запустите install-linux.sh из папки."
      : "Запустите install-macos.sh из папки.";
  obStepRestart.innerHTML = isWindows
    ? "<b>Перезапустите Chrome полностью</b> — закройте все окна и откройте заново, иначе helper не подхватится."
    : isLinux
      ? "<b>Перезапустите Chrome полностью</b> — закройте все окна и откройте заново, иначе helper не подхватится."
      : "<b>Перезапустите Chrome полностью</b> — <b>Cmd+Q</b> и откройте заново, иначе helper не подхватится.";

  obRecheck.addEventListener("click", async () => {
    obHint.textContent = "Проверяю…";
    obRecheck.disabled = true;
    const status = await send({ cmd: "helperStatus" });
    obRecheck.disabled = false;
    if (status.ok) {
      obHint.textContent = "";
      await enterApp();
    } else {
      obHint.textContent = "Helper пока не найден. Установили приложение и перезапустили Chrome?";
    }
  });
}

// ---------- отрисовка ----------

function render() {
  // пока пользователь переименовывает подписку, не пересоздаём поле ввода
  if (renamingId && document.activeElement?.classList.contains("rename-input")) return;
  renderStatus();
  renderList();
  if (inSettings) syncSettingsUI();
}

function renderStatus() {
  statusDot.classList.toggle("on", connected);
  const label = connected ? "Отключить" : "Подключить";
  toggleBtn.title = label;
  toggleBtn.setAttribute("aria-label", label);
  toggleBtn.classList.toggle("on", connected);
  toggleBtn.classList.toggle("busy", busy);

  const sel = selectedServer();
  toggleBtn.disabled = busy || (!connected && !sel);

  heroStatus.textContent = busy ? "Подождите…" : connected ? "Подключено" : "Не подключено";
  heroStatus.classList.toggle("on", connected && !busy);
  heroStatus.classList.toggle("off", !connected && !busy);
  heroStatus.classList.toggle("busy", busy);

  const cur = connected && activeServer ? activeServer : sel;
  heroName.classList.toggle("skeleton", appLoading);
  if (appLoading) {
    heroName.textContent = "";
    heroName.setAttribute("aria-label", "Загрузка выбранного сервера");
  } else {
    heroName.textContent = cur ? cur.name : "Сервер не выбран";
    heroName.removeAttribute("aria-label");
  }
  let meta = cur
    ? (cur.configProfile ? "Профиль Xray" : `${cur.host}:${cur.port}`)
    : groups().length ? "Выберите сервер справа" : "Добавьте подписку справа";
  const r = data.selected && pings.results[pingId(data.selected)];
  if (cur && sel && r?.state === "done" && metaKey(cur) === metaKey(sel)) meta += ` · ${r.ms} мс`;
  heroMeta.textContent = meta;
  const checked = proxyMode === "system";
  systemProxyCard.setAttribute("aria-checked", String(checked));
  systemProxyCard.setAttribute("aria-busy", String(systemProxyBusy));
  systemProxyCard.disabled = systemProxyBusy || !systemProxyAvailable || (!connected && proxyMode !== "system");
  if (systemProxyBusy) {
    systemProxyDesc.textContent = checked ? "Отключаем…" : "Включаем…";
  } else if (!systemProxyAvailable) {
    systemProxyDesc.textContent = "Helper недоступен";
  } else if (checked) {
    systemProxyDesc.textContent = "Весь трафик системы";
  } else if (!connected) {
    systemProxyDesc.textContent = "Сначала подключитесь к серверу";
  } else {
    systemProxyDesc.textContent = "Только браузер";
  }

  renderSiteBypass();
  notifyEmbeddedPanel("status", { connected });
}

function renderSiteBypass() {
  if (appLoading) {
    siteBypassBtn.disabled = true;
    siteBypassInfo.textContent = "";
    siteBypassInfo.classList.add("skeleton");
    siteBypassInfo.setAttribute("aria-label", "Загрузка исключения для текущего сайта");
    return;
  }
  siteBypassInfo.classList.remove("skeleton");
  siteBypassInfo.removeAttribute("aria-label");
  const host = currentSiteHost;
  const hosts = data.settings.bypassHosts;
  const inherited = host
    ? hosts.filter((entry) => host !== entry && host.endsWith(`.${entry}`)).sort((a, b) => b.length - a.length)[0]
    : "";
  const builtIn = host === "localhost" || host === "127.0.0.1" || host === "[::1]";

  if (!host) {
    siteBypassBtn.textContent = "Добавить текущий сайт в исключения";
    siteBypassBtn.disabled = true;
    siteBypassInfo.textContent = "Недоступно на служебных страницах браузера";
  } else if (builtIn || inherited) {
    siteBypassBtn.textContent = "Сайт уже идет напрямую";
    siteBypassBtn.disabled = true;
    siteBypassInfo.textContent = builtIn
      ? `${host} уже обходит прокси`
      : `Исключение настроено для ${inherited}`;
  } else {
    const exact = hosts.includes(host);
    siteBypassBtn.textContent = exact
      ? "Убрать сайт из исключений"
      : "Добавить текущий сайт в исключения";
    siteBypassBtn.disabled = bypassBusy;
    siteBypassInfo.textContent = exact
      ? `${host} и его поддомены идут напрямую`
      : `${host} и его поддомены будут идти напрямую`;
  }
  if (bypassBusy && host && !builtIn && !inherited) siteBypassBtn.disabled = true;
}

function renderScanButton(button, kind, groupsList, scan) {
  const refs = groupsList.flatMap((group) =>
    group.servers.map((server) => ({ src: group.id, key: serverKey(server) }))
  );
  const total = refs.length;
  const completed = refs.filter((ref) => {
    const state = scan.results[pingId(ref)]?.state;
    return state === "done" || state === "error";
  }).length;

  button.classList.toggle("scan-running", scan.running);
  button.disabled = !scan.running && !total;
  button.dataset.icon = kind;

  if (scan.running) {
    button.textContent = "";
    button.innerHTML = icon(kind === "ping" ? "bolt" : "speed");
    button.title = "Остановить сканирование";
    button.setAttribute("aria-label", "Остановить сканирование");
  } else {
    button.innerHTML = icon(kind === "ping" ? "bolt" : "speed");
    button.title = kind === "ping"
      ? "Измерить задержку всех серверов"
      : "Измерить скорость всех серверов";
    button.setAttribute("aria-label", button.title);
  }
}

function renderList() {
  const gs = groups();
  favSet = new Set(data.favorites);

  listHead.hidden = !gs.length;
  setControlValue(sortSelect, data.settings.sort);

  const anyRefreshing = refreshing.size > 0;
  refreshAllBtn.classList.toggle("spin", anyRefreshing);
  refreshAllBtn.disabled = anyRefreshing || !data.subs.length;
  renderScanButton(pingAllBtn, "ping", gs, pings);
  renderScanButton(speedAllBtn, "speed", gs, speeds);

  const top = serverList.scrollTop;
  if (!gs.length) {
    serverList.replaceChildren(emptyState());
    return;
  }
  serverList.replaceChildren(...gs.map(buildGroup));
  serverList.scrollTop = top;
}

function groupScanRunning(g, kind) {
  const scan = kind === "speed" ? speeds : pings;
  return g.servers.some((server) => {
    const ref = { src: g.id, key: serverKey(server) };
    const state = scan.results[pingId(ref)]?.state;
    return state === "queued" || state === "measuring";
  });
}

function configureGroupScanButton(button, g, kind) {
  const running = groupScanRunning(g, kind);
  button.classList.toggle("scan-running", running);
  if (!running) {
    button.innerHTML = icon(kind === "ping" ? "bolt" : "speed");
    button.title = kind === "ping"
      ? "Измерить задержку серверов группы"
      : "Измерить скорость серверов группы";
    button.setAttribute("aria-label", button.title);
    return;
  }

  const refs = g.servers.map((server) => ({ src: g.id, key: serverKey(server) }));
  const scan = kind === "speed" ? speeds : pings;
  const completed = refs.filter((ref) => {
    const state = scan.results[pingId(ref)]?.state;
    return state === "done" || state === "error";
  }).length;
  button.textContent = `${completed}/${refs.length}`;
  button.title = "Остановить сканирование";
  button.setAttribute("aria-label", "Остановить сканирование");
  button.dataset.count = `${completed}/${refs.length}`;
  button.dataset.icon = kind;
}

function bindScanStopHover(button) {
  button.addEventListener("mouseenter", () => {
    if (!button.classList.contains("scan-running")) return;
    button.textContent = "Стоп";
    button.classList.add("scan-stop");
  });
  button.addEventListener("mouseleave", () => {
    if (!button.classList.contains("scan-running")) return;
    button.textContent = button.dataset.count || "";
    button.classList.remove("scan-stop");
  });
}

function emptyState() {
  const d = h("div", "empty");
  d.append(
    h("strong", "", "Серверов пока нет"),
    document.createElement("br"),
    "Вставьте ссылку на подписку или ссылку на прокси в поле выше"
  );

  const referral = h("article", "referral-card");
  const referralHeading = h("div", "referral-heading");
  referralHeading.append(
    h("strong", "referral-brand", "Your.VPN"),
    h("span", "referral-disclosure", "Реклама")
  );
  referral.append(
    referralHeading,
    h("p", "referral-copy", "Ещё нет подписки? Подберите подходящую на Your.VPN")
  );

  const benefits = [
    { label: "7 дней бесплатно", highlight: true },
    { label: "VLESS · Hysteria", highlight: false },
    { label: "10+ локаций", highlight: false },
    { label: "80+ серверов", highlight: false }
  ];
  const benefitList = h("div", "referral-benefits");
  benefitList.append(...benefits.map(({ label, highlight }) => {
    const chip = h("span", `referral-benefit${highlight ? " referral-benefit-highlight" : ""}`, label);
    if (!highlight) return chip;
    const row = h("div", "referral-benefit-featured");
    row.append(chip);
    return row;
  }));
  referral.append(benefitList);

  const actions = h("div", "referral-actions");
  for (const [label, href, style] of [
    ["Открыть сайт", "https://app.helpnotes.org/auth/register?ref_code=1784767683", "primary"],
    ["Telegram-бот", "https://t.me/OutlineVPNfreebot?start=1784767683", ""]
  ]) {
    const link = h("a", style ? `referral-link ${style}` : "referral-link", label);
    link.href = href;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    actions.append(link);
  }
  referral.append(actions);
  d.append(referral);
  return d;
}

function buildGroup(g) {
  const open = !!data.ui.expanded[g.id];
  const root = h("div", "group" + (open ? " open" : ""));
  root.dataset.id = g.id;

  // --- заголовок ---
  const head = h("div", "group-head");
  head.tabIndex = 0;
  head.setAttribute("role", "button");
  head.setAttribute("aria-expanded", String(open));

  const chev = h("span", "chev");
  chev.innerHTML = icon("chevron");

  const info = h("div", "group-info");
  const title = h("div", "group-title");
  if (renamingId === g.id) {
    title.append(renameInput(g));
  } else {
    const name = h("span", "group-name", g.name);
    name.title = g.name;
    title.append(name);
  }
  const n = g.servers.length;
  title.append(h("span", "group-count", `${n} ${plural(n, ["сервер", "сервера", "серверов"])}`));

  const subLine = h("div", "group-sub");
  const sub = g.sub;
  if (!sub) {
    subLine.textContent = "Добавлены вручную";
  } else if (refreshing.has(sub.id)) {
    subLine.textContent = "Обновляется…";
  } else if (sub.error) {
    subLine.classList.add("error");
    subLine.textContent = `Не удалось обновить: ${sub.error}`;
    subLine.title = sub.error + (sub.updatedAt ? ` · последнее удачное обновление ${rel(sub.updatedAt)}` : "");
  } else {
    const skipped = sub.skipped
      ? ` · пропущено ${sub.skipped}${sub.skippedSchemes?.length ? `: ${sub.skippedSchemes.join(", ")}` : ""}`
      : "";
    subLine.textContent = `Обновлено ${rel(sub.updatedAt)}${skipped}`;
  }
  info.append(title, subLine);
  if (sub?.info) {
    const q = buildQuota(sub.info);
    if (q) info.append(q);
  }

  const actions = h("div", "group-actions");
  if (sub) {
    actions.append(iconBtn("pencil", "Переименовать", "", () => startRename(g.id)));
    const rb = iconBtn("refresh", "Обновить подписку", refreshing.has(sub.id) ? "spin" : "", () => refreshOne(sub.id));
    rb.disabled = refreshing.has(sub.id);
    actions.append(rb);
  }
  const pg = iconBtn("bolt", "Измерить задержку серверов группы", "", () => {
    if (groupScanRunning(g, "ping")) {
      send({ cmd: "pingStop" });
      return;
    }
    pingRefs(g.servers.map((s) => ({ src: g.id, key: serverKey(s) })));
  });
  pg.disabled = !n;
  configureGroupScanButton(pg, g, "ping");
  bindScanStopHover(pg);
  actions.append(pg);
  const sp = iconBtn("speed", "Измерить скорость серверов группы", "", () => {
    if (groupScanRunning(g, "speed")) {
      send({ cmd: "speedStop" });
      return;
    }
    speedRefs(g.servers.map((s) => ({ src: g.id, key: serverKey(s) })));
  });
  sp.disabled = !n;
  configureGroupScanButton(sp, g, "speed");
  bindScanStopHover(sp);
  actions.append(sp);
  if (sub) actions.append(iconBtn("trash", "Удалить подписку", "danger", () => deleteSub(sub.id)));

  head.append(chev, info, actions);
  head.addEventListener("click", () => toggleGroup(g.id, root, head));
  head.addEventListener("keydown", (e) => {
    if (e.target === head && (e.key === "Enter" || e.key === " ")) {
      e.preventDefault();
      toggleGroup(g.id, root, head);
    }
  });

  // --- список серверов ---
  const wrap = h("div", "group-body-wrap");
  const body = h("div", "group-body");
  const inner = h("div", "group-body-inner");
  if (!n) inner.append(h("div", "group-empty", sub ? "В подписке нет серверов" : "Пусто"));
  for (const s of sortedServers(g)) inner.append(buildRow(g, s));
  body.append(inner);
  wrap.append(body);

  const progress = buildScanProgress(g);
  if (progress) root.append(head, progress, wrap);
  else root.append(head, wrap);
  return root;
}

function buildScanProgress(g) {
  const refs = g.servers.map((s) => ({ src: g.id, key: serverKey(s) }));
  if (!refs.length) return null;

  const pingStates = refs.map((ref) => pings.results[pingId(ref)]?.state);
  const speedStates = refs.map((ref) => speeds.results[pingId(ref)]?.state);
  const pingActive = pingStates.some((state) => state === "queued" || state === "measuring");
  const speedActive = speedStates.some((state) => state === "queued" || state === "measuring");

  const kind = speedActive ? "speed" : "ping";
  const states = kind === "speed" ? speedStates : pingStates;
  const completed = states.filter((state) => state === "done" || state === "error").length;
  const active = states.filter((state) => state === "measuring" || state === "queued").length;
  const isScanning = pingActive || speedActive;
  const percent = isScanning ? Math.max(0, Math.min(100, (completed / refs.length) * 100)) : 0;

  const progress = h("div", "scan-progress");
  progress.classList.add(kind);
  progress.setAttribute("role", "progressbar");
  progress.setAttribute("aria-label", kind === "speed" ? "Сканирование скорости" : "Сканирование пинга");
  progress.setAttribute("aria-valuemin", "0");
  progress.setAttribute("aria-valuemax", String(refs.length));
  progress.setAttribute("aria-valuenow", String(completed));

  const label = h("div", "scan-progress-label");
  label.append(
    h("span", "", kind === "speed" ? "Сканирование скорости" : "Сканирование пинга"),
    h("span", "", `${completed} из ${refs.length}${active ? ` · осталось ${active}` : ""}`)
  );

  const track = h("div", "scan-progress-track");
  const fill = h("div", "scan-progress-fill");
  fill.style.width = `${percent}%`;
  track.append(fill);
  progress.append(label, track);
  return progress;
}

function buildQuota(info) {
  const q = h("div", "quota");
  const used = info.used || 0;
  if (info.total > 0) {
    const pct = Math.min(100, (used / info.total) * 100);
    const bar = h("div", "quota-bar");
    const fill = h("div", "quota-fill");
    fill.style.width = `${pct}%`;
    bar.append(fill);
    q.append(bar, h("span", "", `${fmtBytes(used)} из ${fmtBytes(info.total)}`));
    if (pct >= 100) q.classList.add("danger");
    else if (pct >= 85) q.classList.add("warn");
  } else if (used > 0) {
    q.append(h("span", "", `${fmtBytes(used)} · без лимита`));
  }
  if (info.expire > 0) {
    const days = Math.ceil((info.expire * 1000 - Date.now()) / 864e5);
    const e = h("span", "exp");
    if (days <= 0) {
      e.textContent = "срок истёк";
      e.classList.add("danger");
    } else {
      e.textContent = currentLanguage() === "en"
        ? `${days} ${plural(days, ["день", "дня", "дней"])} remaining`
        : `ещё ${days} ${plural(days, ["день", "дня", "дней"])}`;
      if (days <= 3) e.classList.add("warn");
    }
    e.title = currentLanguage() === "en"
      ? `Expires on ${new Date(info.expire * 1000).toLocaleDateString("en-US")}`
      : `Действует до ${new Date(info.expire * 1000).toLocaleDateString("ru-RU")}`;
    q.append(e);
  }
  return q.childElementCount ? q : null;
}

// Избранные — сверху; без замера серверы остаются после измеренных.
function sortedServers(g) {
  const sort = data.settings.sort;
  const list = g.servers.map((s, i) => {
    const id = pingId({ src: g.id, key: serverKey(s) });
    const ping = pings.results[id];
    const speed = speeds.results[id];
    return {
      s, i,
      fav: favSet.has(serverKey(s)),
      ms: ping?.state === "done" ? ping.ms : Infinity,
      mbps: speed?.state === "done" ? speed.mbps : -Infinity
    };
  });
  list.sort((a, b) =>
    (Number(b.fav) - Number(a.fav)) ||
    (sort === "ping" && a.ms !== b.ms ? (a.ms < b.ms ? -1 : 1) : 0) ||
    (sort === "speed" && a.mbps !== b.mbps ? (a.mbps > b.mbps ? -1 : 1) : 0) ||
    (a.i - b.i)
  );
  return list.map((x) => x.s);
}

function buildRow(g, s) {
  const key = serverKey(s);
  const ref = { src: g.id, key };
  const isSel = connected && activeServer
    ? metaKey(s) === metaKey(activeServer)
    : sameRef(data.selected, ref);

  const row = h("div", "server" + (isSel ? " selected" : ""));
  row.tabIndex = 0;
  row.setAttribute("role", "button");
  row.title = s.name;
  row.append(h("span", "radio"));

  const info = h("div", "info");
  info.append(h("div", "name", s.name));
  if (data.settings.showTech) {
    if (s.configProfile) {
      info.append(h("div", "meta", "Полный профиль Xray"));
    } else {
      const proto = s.protocol || "vless";
      info.append(h("div", "meta",
        `${s.host}:${s.port} · ${proto}/${s.network}/${s.security}` +
        (s.uuid ? ` · ${shortUuid(s.uuid)}` : "")));
    }
  }
  row.append(info);

  const isFav = favSet.has(key);
  row.append(iconBtn("star", isFav ? "Убрать из избранного" : "В избранное",
    "fav-btn" + (isFav ? " on" : ""), () => toggleFavorite(key)));
  if (g.id === "manual") {
    row.append(iconBtn("close", "Удалить сервер", "danger", () => removeManual(s)));
  }

  const metrics = h("div", "metrics");
  const metricActions = h("div", "metric-actions");
  const ping = h("button", "ping");
  const r = pings.results[pingId(ref)];
  const hasPingMetric = ["done", "measuring", "error"].includes(r?.state);
  if (r?.state === "done") {
    ping.textContent = `${r.ms} мс`;
    ping.classList.add(r.ms < 300 ? "good" : r.ms < 1000 ? "slow" : "bad");
    ping.title = `${r.ms} мс через туннель. Нажмите, чтобы измерить снова`;
  } else if (r?.state === "measuring") {
    ping.textContent = "…";
    ping.classList.add("wait");
    ping.disabled = true;
    ping.title = "Измеряю…";
  } else if (r?.state === "queued") {
    ping.classList.add("idle");
    ping.innerHTML = icon("bolt");
    ping.disabled = true;
    ping.title = "В очереди на замер";
  } else if (r?.state === "error") {
    ping.textContent = "×";
    ping.classList.add("bad");
    ping.title = (r.err || "Не удалось измерить") + ". Нажмите, чтобы повторить";
  } else {
    ping.classList.add("idle");
    ping.innerHTML = icon("bolt");
    ping.title = "Измерить задержку через туннель";
  }
  ping.addEventListener("click", (e) => {
    e.stopPropagation();
    pingRefs([ref]);
  });

  const speed = h("button", "speed");
  const speedResult = speeds.results[pingId(ref)];
  const hasSpeedMetric = ["done", "measuring", "error"].includes(speedResult?.state);
  if (speedResult?.state === "done") {
    speed.textContent = `${Number(speedResult.mbps).toLocaleString(currentLanguage() === "en" ? "en-US" : "ru-RU", { maximumFractionDigits: 1 })} ${currentLanguage() === "en" ? "Mbps" : "Мбит"}`;
    speed.classList.add("good");
    speed.title = "Скорость скачивания через туннель. Нажмите, чтобы измерить снова";
  } else if (speedResult?.state === "measuring") {
    speed.textContent = "…";
    speed.classList.add("wait");
    speed.disabled = true;
    speed.title = "Измеряю скорость…";
  } else if (speedResult?.state === "queued") {
    speed.classList.add("idle");
    speed.innerHTML = icon("speed");
    speed.disabled = true;
    speed.title = "В очереди на тест скорости";
  } else if (speedResult?.state === "error") {
    speed.textContent = "×";
    speed.classList.add("bad");
    const statusLabel = speedStatusLabel(speedResult);
    const detail = cleanSpeedErrorText(speedResult.err);
    speed.title = `${statusLabel}${detail ? `: ${detail}` : ""}. Нажмите для подробностей`;
    speed.setAttribute("aria-label", speed.title);
  } else {
    speed.classList.add("idle");
    speed.innerHTML = icon("speed");
    speed.title = `Измерить скорость скачивания (${data.settings.speedTestMB} МБ)`;
  }
  speed.addEventListener("click", (e) => {
    e.stopPropagation();
    if (speedResult?.state === "error") {
      const message = speed.title.replace(/\. Нажмите для подробностей$/, "");
      toast(message, {
        kind: "error",
        action: { label: "Повторить", run: () => speedRefs([ref]) }
      });
      return;
    }
    speedRefs([ref]);
  });

  const separator = h("span", "metric-separator", "·");
  if (hasSpeedMetric) metrics.append(speed);
  else if (!speedResult) metricActions.append(speed);
  if (hasSpeedMetric && hasPingMetric) metrics.append(separator);
  if (hasPingMetric) metrics.append(ping);
  else if (!r) metricActions.append(ping);
  if (metricActions.childElementCount) row.append(metricActions);
  if (metrics.childElementCount) {
    metrics.classList.add("has-value");
    row.append(metrics);
  }

  row.addEventListener("click", () => selectServer(ref, s));
  row.addEventListener("keydown", (e) => {
    if (e.target === row && e.key === "Enter") selectServer(ref, s);
  });
  return row;
}

function toggleGroup(id, root, head) {
  const open = !root.classList.contains("open");
  root.classList.toggle("open", open); // анимация идёт на живом элементе
  head.setAttribute("aria-expanded", String(open));
  data.ui.expanded[id] = open;
  mutate(["ui"], (d) => { d.ui.expanded[id] = open; });
}

// ---------- переименование подписки ----------

function renameInput(g) {
  const inp = h("input", "rename-input");
  inp.type = "text";
  inp.value = g.name;
  inp.maxLength = 60;
  inp.spellcheck = false;
  inp.addEventListener("click", (e) => e.stopPropagation());
  inp.addEventListener("keydown", (e) => {
    e.stopPropagation();
    if (e.key === "Enter") {
      e.preventDefault();
      commitRename(g.id, inp.value);
    } else if (e.key === "Escape") {
      cancelRename();
    }
  });
  inp.addEventListener("blur", () => commitRename(g.id, inp.value));
  return inp;
}

function startRename(id) {
  renamingId = id;
  render();
  const inp = serverList.querySelector(".rename-input");
  inp?.focus();
  inp?.select();
}

function commitRename(id, value) {
  if (renamingId !== id) return;
  renamingId = null;
  const name = value.trim();
  const sub = data.subs.find((s) => s.id === id);
  if (sub) sub.customName = !name || name === sub.autoName ? "" : name;
  render();
  mutate(["subs"], (d) => {
    const s = d.subs.find((x) => x.id === id);
    if (s) s.customName = !name || name === s.autoName ? "" : name;
  });
}

function cancelRename() {
  renamingId = null;
  render();
}

// ---------- действия со списком ----------

function toggleFavorite(key) {
  const on = !favSet.has(key);
  data.favorites = on ? [...data.favorites, key] : data.favorites.filter((k) => k !== key);
  render();
  mutate(["favorites"], (d) => {
    const set = new Set(d.favorites);
    if (on) set.add(key); else set.delete(key);
    d.favorites = [...set];
  });
}

function connectMessage(server, ref) {
  return {
    cmd: "connect",
    ...(server.kind === "config" ? { config: server.config } : { link: server.raw }),
    server: serverMetadata(server),
    ref
  };
}

function isXrayCompatibilityError(error) {
  return /^\s*(?:конфиг\s+xray:\s*)?Xray(?:\s+не поддерживает|:\s*транспорт)/i.test(String(error || ""));
}

function suggestedCoreForError(error) {
  const message = String(error || "");
  if (data.settings.core === "xray" && isXrayCompatibilityError(message)) return "sing-box";
  if (data.settings.core === "sing-box" && /\b(?:xhttp|splithttp)\b/i.test(message)) return "mihomo";
  if (
    data.settings.core === "sing-box" &&
    /^\s*(?:конфиг\s+sing-box:\s*)?готовый профиль Xray/i.test(message)
  ) return "xray";
  return "";
}

async function switchCoreAndConnect(server, ref, core) {
  if (busy) return;
  busy = true;
  errorLine.textContent = "";
  render();
  try {
    if (!await saveSetting({ core })) return;
    const result = await send(connectMessage(server, ref));
    if (result.ok) {
      connected = true;
      activeServer = result.server || serverMetadata(server);
      data.selected = ref;
      mutate(["selected"], (d) => { d.selected = ref; });
    } else {
      reportConnectionError(result.error, "не удалось подключиться");
    }
  } catch (error) {
    reportConnectionError(error?.message || String(error), "не удалось подключиться");
  } finally {
    busy = false;
    render();
  }
}

async function connectWithCoreSuggestion(server, ref) {
  const result = await send(connectMessage(server, ref));
  const targetCore = result.ok ? "" : suggestedCoreForError(result.error);
  if (!targetCore) return result;
  toast(
    `Конфигурация несовместима с ${data.settings.core === "xray" ? "Xray" : "sing-box"}.`,
    {
      kind: "error",
      ms: 10000,
      action: {
        label: `Переключить на ${targetCore}`,
        run: () => switchCoreAndConnect(server, ref, targetCore)
      }
    }
  );
  return result;
}

async function selectServer(ref, server) {
  if (busy) return;
  const same = connected && activeServer && metaKey(server) === metaKey(activeServer);
  if (!connected || same) {
    data.selected = ref;
    render();
    mutate(["selected"], (d) => { d.selected = ref; });
    return;
  }
  // подключены к другому серверу — переключаемся сразу
  errorLine.textContent = "";
  busy = true;
  render();
  try {
    const res = await connectWithCoreSuggestion(server, ref);
    if (res.ok) {
      connected = true;
      activeServer = res.server || serverMetadata(server);
      data.selected = ref;
      mutate(["selected"], (d) => { d.selected = ref; });
    } else {
      reportConnectionError(res.error, "не удалось подключиться");
    }
  } catch (error) {
    reportConnectionError(error?.message || String(error), "не удалось подключиться");
  } finally {
    busy = false;
    render();
  }
}

async function removeManual(s) {
  if (connected && activeServer && metaKey(s) === metaKey(activeServer)) {
    toast("Сначала отключитесь от этого сервера");
    return;
  }
  const key = serverKey(s);
  let idx = -1;
  let wasSelected = false;
  await mutate(["manual", "selected"], (d) => {
    idx = d.manual.findIndex((x) => serverKey(x) === key);
    if (idx < 0) return;
    d.manual.splice(idx, 1);
    if (d.selected?.src === "manual" && d.selected.key === key) {
      wasSelected = true;
      d.selected = null;
    }
  });
  if (idx < 0) return;
  toast(`Удалён: ${s.name}`, {
    action: {
      label: currentLanguage() === "en" ? "Undo" : "Отменить",
      run: () => mutate(["manual", "selected"], (d) => {
        d.manual.splice(Math.min(idx, d.manual.length), 0, s);
        if (wasSelected && !d.selected) d.selected = { src: "manual", key };
      })
    }
  });
}

async function deleteSub(id) {
  const sub = data.subs.find((s) => s.id === id);
  if (!sub) return;
  const name = subName(sub);
  let idx = -1;
  let wasSelected = null;
  let wasOpen = false;
  await mutate(["subs", "selected", "ui"], (d) => {
    idx = d.subs.findIndex((s) => s.id === id);
    if (idx < 0) return;
    d.subs.splice(idx, 1);
    wasOpen = !!d.ui.expanded[id];
    delete d.ui.expanded[id];
    if (d.selected?.src === id) {
      wasSelected = d.selected;
      d.selected = null;
    }
  });
  if (idx < 0) return;
  toast(`Подписка «${name}» удалена`, {
    action: {
      label: currentLanguage() === "en" ? "Undo" : "Отменить",
      run: () => mutate(["subs", "selected", "ui"], (d) => {
        d.subs.splice(Math.min(idx, d.subs.length), 0, sub);
        d.ui.expanded[id] = wasOpen;
        if (wasSelected && !d.selected) d.selected = wasSelected;
      })
    }
  });
}

async function refreshOne(id) {
  const res = await send({ cmd: "refreshSub", id });
  const sub = data.subs.find((s) => s.id === id);
  if (res.ok) {
    const subscriptionName = sub ? subName(sub) : currentLanguage() === "en" ? "Subscription" : "Подписка";
    const skipped = res.skipped
      ? currentLanguage() === "en"
        ? `, skipped ${res.skipped}${res.skippedSchemes?.length ? ` (${res.skippedSchemes.join(", ")})` : ""}`
        : `, пропущено ${res.skipped}${res.skippedSchemes?.length ? ` (${res.skippedSchemes.join(", ")})` : ""}`
      : "";
    toast(`${subscriptionName}: ${res.count} ${plural(res.count, ["сервер", "сервера", "серверов"])}${skipped}`, { kind: "success" });
  } else {
    toast(res.error || "Не удалось обновить подписку", { kind: "error" });
  }
}

async function refreshAll() {
  if (!data.subs.length) {
    toast("Подписок пока нет");
    return;
  }
  const res = await send({ cmd: "refreshAll" });
  if (!res.ok) {
    toast(res.error || "Не удалось обновить подписки", { kind: "error" });
    return;
  }
  const results = res.results || [];
  const bad = results.filter((r) => !r.ok);
  if (!bad.length) {
    toast(`Обновлено подписок: ${results.length}`, { kind: "success" });
  } else {
    toast(`Не удалось обновить ${bad.length} из ${results.length}: ${bad[0].error}`, { kind: "error" });
  }
}

async function pingRefs(refs) {
  if (!refs.length) return;
  const res = await send({ cmd: "pingStart", refs });
  if (!res.ok) toast(res.error || "Не удалось запустить замер", { kind: "error" });
}

async function speedRefs(refs) {
  if (!refs.length) return;
  const res = await send({ cmd: "speedStart", refs });
  if (!res.ok) toast(res.error || "Не удалось запустить тест скорости", { kind: "error" });
}

// ---------- добавление ----------

async function addFromInput() {
  const value = linkInput.value.trim();
  if (!value) return;

  const parsed = parseProxyLink(value);
  if (!parsed && isSubscriptionUrl(value)) {
    addBtn.disabled = true;
    const res = await send({ cmd: "addSub", url: value });
    addBtn.disabled = false;
    if (res.ok) {
      const syncId = ++storageSyncId;
      const latest = await loadAll();
      if (syncId === storageSyncId) {
        data = latest;
        proxyMode = normalizeProxyMode(latest.proxyMode);
        ensureSelection();
        render();
      }
      setControlValue(linkInput, "");
      toast(
        res.existed
          ? `Эта подписка уже добавлена — обновил список (${res.count})`
          : `Добавлена подписка «${res.name}»: ${res.count} ${plural(res.count, ["сервер", "сервера", "серверов"])}`,
        { kind: "success" }
      );
      setTimeout(() => {
        serverList.querySelector(`[data-id="${res.id}"]`)?.scrollIntoView({ block: "nearest", behavior: "smooth" });
      }, 80);
    } else {
      toast(res.error || "Не удалось загрузить подписку", { kind: "error" });
    }
    return;
  }

  if (!parsed) {
    const scheme = value.match(/^([a-z][a-z\d+.-]*):\/\//i)?.[1];
    toast(
      scheme
        ? `Не удалось разобрать proxy-ссылку «${scheme}»`
        : "Нужна ссылка-подписка (https://…) или поддерживаемая ссылка прокси",
      { kind: "error" }
    );
    return;
  }
  const server = { ...parsed, kind: "link" };
  const key = serverKey(server);
  let added = false;
  await mutate(["manual", "selected", "ui"], (d) => {
    if (d.manual.some((m) => m.raw === server.raw)) return;
    d.manual.push(server);
    d.selected = { src: "manual", key };
    d.ui.expanded.manual = true;
    added = true;
  });
  setControlValue(linkInput, "");
  toast(added ? `Добавлен: ${parsed.name}` : "Этот сервер уже добавлен", { kind: added ? "success" : "info" });
}

async function addFromClipboard() {
  if (pasteAddBtn.disabled) return;
  pasteAddBtn.disabled = true;
  try {
    const value = (await navigator.clipboard.readText()).trim();
    if (!value) {
      toast("Буфер обмена пуст", { kind: "info" });
      return;
    }
    setControlValue(linkInput, value);
    await addFromInput();
  } catch (error) {
    toast(`Не удалось прочитать буфер обмена: ${error?.message || String(error)}`, { kind: "error" });
  } finally {
    pasteAddBtn.disabled = false;
  }
}

// ---------- подключение ----------

async function onToggle() {
  errorLine.textContent = "";
  busy = true;
  render();
  try {
    if (!connected) {
      const srv = selectedServer();
      if (!srv) return;
      const res = await connectWithCoreSuggestion(srv, data.selected);
      if (res.ok) {
        connected = true;
        activeServer = res.server || serverMetadata(srv);
      } else {
        reportConnectionError(res.error, "не удалось подключиться");
      }
    } else {
      const res = await send({ cmd: "disconnect" });
      connected = false;
      activeServer = res.server || activeServer;
      if (!res.ok) reportConnectionError(res.error, "не удалось отключиться");
    }
  } finally {
    busy = false;
    render();
  }
}

async function toggleSystemProxy() {
  if (systemProxyBusy || !systemProxyAvailable) return;
  const target = proxyMode === "system" ? "browser" : "system";
  if (target === "system" && !connected) return;
  systemProxyBusy = true;
  render();
  try {
    const result = await send({ cmd: "setProxyMode", proxyMode: target });
    if (!result.ok) {
      toast(result.error || "Не удалось изменить системный прокси", { kind: "error" });
      return;
    }
    proxyMode = normalizeProxyMode(result.proxyMode);
  } finally {
    systemProxyBusy = false;
    render();
  }
}

async function checkIp() {
  ipResult.textContent = "проверяю…";
  try {
    const r = await fetch("https://api.ipify.org?format=json", { cache: "no-store" });
    const j = await r.json();
    ipResult.textContent = `Текущий IP браузера: ${j.ip}`;
  } catch {
    ipResult.textContent = "не удалось проверить IP";
  }
}

// ---------- настройки ----------

function syncSettingsUI() {
  const s = data.settings;
  setControlValue(optLanguage, s.language);
  setControlChecked(optAutoUpdate, s.autoUpdate);
  setControlValue(optInterval, s.intervalHours);
  setControlChecked(optUpdateOnStart, s.updateOnStart);
  setControlChecked(optAutoConnect, s.autoConnect);
  setControlValue(optCore, s.core);
  setControlChecked(optLeakProtection, s.leakProtection);
  setControlChecked(optShowTech, s.showTech);
  setControlValue(optSpeedTestMB, s.speedTestMB);
  setControlValue(optSpeedTimeoutSeconds, s.speedTimeoutSeconds);
  setControlValue(optSpeedTestWorkers, s.speedTestWorkers);

  for (const control of [optInterval, optUpdateOnStart]) {
    setControlDisabled(control, !s.autoUpdate);
    control.closest(".row").classList.toggle("disabled", !s.autoUpdate);
  }
  refreshNowBtn.disabled = refreshing.size > 0 || !data.subs.length;
  setControlDisabled(bypassHostInput, bypassBusy);
  bypassHostAddBtn.disabled = bypassBusy;
  renderBypassHosts();
}

function renderBypassHosts() {
  bypassHostsList.replaceChildren(...data.settings.bypassHosts.map((host) => {
    const row = h("div", "bypass-entry");
    const label = h("span", "bypass-host", host);
    label.title = `${host} и его поддомены`;
    const remove = iconBtn("trash", `Удалить исключение ${host}`, "bypass-remove", () => removeBypassHost(host));
    remove.disabled = bypassBusy;
    row.append(label, remove);
    return row;
  }));
}

function hasBypassCoverage(host, hosts) {
  return hosts.some((entry) => host === entry || host.endsWith(`.${entry}`));
}

async function persistBypassHosts(hosts, message) {
  if (bypassBusy) return false;
  bypassBusy = true;
  render();
  try {
    data.settings = await mutate(["settings"], (d) => {
      d.settings = sanitizeSettings({ ...d.settings, bypassHosts: hosts });
      return d.settings;
    });
    render();
    const res = await send({ cmd: "updateProxyRules" });
    if (!res.ok) {
      toast(`Список сохранён, но прокси не обновлён: ${res.error || "ошибка настройки"}`, { kind: "error" });
      return false;
    }
    toast(message, { kind: "success" });
    return true;
  } catch (error) {
    toast(`Не удалось сохранить исключения: ${error?.message || String(error)}`, { kind: "error" });
    return false;
  } finally {
    bypassBusy = false;
    render();
  }
}

async function toggleCurrentSiteBypass() {
  const host = currentSiteHost;
  if (!host || bypassBusy) return;
  const hosts = data.settings.bypassHosts;
  if (hosts.includes(host)) {
    await persistBypassHosts(hosts.filter((entry) => entry !== host), `Исключение удалено: ${host}`);
  } else if (!hasBypassCoverage(host, hosts)) {
    await persistBypassHosts([...hosts, host], `Добавлено исключение: ${host}`);
  }
}

async function addBypassHost() {
  const host = normalizeBypassHost(bypassHostInput.value);
  if (!host) {
    toast("Введите корректный домен или HTTP(S)-адрес", { kind: "error" });
    return;
  }
  if (hasBypassCoverage(host, data.settings.bypassHosts)) {
    toast(`${host} уже покрыт существующим исключением`);
    return;
  }
  const saved = await persistBypassHosts([...data.settings.bypassHosts, host], `Добавлено исключение: ${host}`);
  if (saved) setControlValue(bypassHostInput, "");
}

async function removeBypassHost(host) {
  if (bypassBusy) return;
  await persistBypassHosts(
    data.settings.bypassHosts.filter((entry) => entry !== host),
    `Исключение удалено: ${host}`
  );
}

async function saveSetting(patch) {
  const previous = data.settings;
  data.settings = sanitizeSettings({ ...data.settings, ...patch });
  render();
  try {
    data.settings = await mutate(["settings"], (d) => {
      d.settings = sanitizeSettings({ ...d.settings, ...patch });
      return d.settings;
    });
    render();
    return true;
  } catch (error) {
    data.settings = previous;
    render();
    toast(`Не удалось сохранить настройку: ${error?.message || String(error)}`, { kind: "error" });
    return false;
  }
}

function buildBackup() {
  return {
    app: "KitsuRay",
    version: 1,
    exportedAt: new Date().toISOString(),
    subs: data.subs.map((s) => ({
      url: s.fragment ? `${s.url}#${encodeURIComponent(s.fragment)}` : s.url,
      customName: s.customName || ""
    })),
    manual: data.manual.map((s) => s.raw).filter(Boolean),
    favorites: data.favorites,
    settings: data.settings
  };
}

async function copyBackup() {
  const text = JSON.stringify(buildBackup(), null, 2);
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const ta = h("textarea");
    ta.value = text;
    document.body.append(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
  }
  toast("Резервная копия скопирована в буфер обмена", { kind: "success" });
}

async function applyBackup() {
  let parsed;
  try {
    parsed = JSON.parse(importText.value);
  } catch {
    toast("Не получилось прочитать копию: это не JSON", { kind: "error" });
    return;
  }
  const res = await send({ cmd: "importBackup", data: parsed });
  if (!res.ok) {
    toast(res.error || "Не удалось восстановить копию", { kind: "error" });
    return;
  }
  importText.value = "";
  importBox.hidden = true;
  toast(`Добавлено: подписок ${res.addedSubs}, серверов ${res.addedManual}`, { kind: "success" });
}

async function undoReset(snapshot) {
  const res = await send({ cmd: "undoReset", snapshot });
  if (!res.ok) {
    toast(res.error || "Не удалось отменить сброс", { kind: "error" });
    return;
  }
  try {
    const [restored, session, local] = await Promise.all([
      loadAll(),
      chrome.storage.session.get(["pings", "speeds", "refreshing"]),
      chrome.storage.local.get("state")
    ]);
    data = restored;
    pings = session.pings || { running: false, results: {} };
    speeds = session.speeds || { running: false, results: {} };
    refreshing = new Set(session.refreshing || []);
    connected = !!local.state?.connected;
    activeServer = local.state?.server || null;
    errorLine.textContent = local.state?.error || "";
    ensureSelection();
    render();
    toast("Сброс отменён", { kind: "success" });
  } catch (error) {
    toast(`Данные восстановлены, но окно не удалось обновить: ${error?.message || String(error)}`, { kind: "error" });
  }
}

async function onReset() {
  const res = await send({ cmd: "resetAll" });
  if (!res.ok) {
    toast(res.error || "Не удалось сбросить данные", { kind: "error" });
    return;
  }
  storageSyncId++;
  data.subs = [];
  data.manual = [];
  data.selected = null;
  data.favorites = [];
  data.settings = { ...DEFAULT_SETTINGS };
  data.ui = { expanded: {} };
  connected = false;
  activeServer = null;
  errorLine.textContent = "";
  pings = { running: false, results: {} };
  speeds = { running: false, results: {} };
  refreshing = new Set();
  ensureSelection();
  render();
  toast(
    res.warning
      ? `Данные сброшены, но подключение не удалось остановить: ${res.warning}`
      : "Данные сброшены",
    {
      kind: res.warning ? "error" : "success",
      action: { label: currentLanguage() === "en" ? "Undo" : "Отменить", run: () => undoReset(res.undoSnapshot) }
    }
  );
}

// ---------- события ----------

function bindEvents() {
  toggleBtn.addEventListener("click", onToggle);
  systemProxyCard.addEventListener("click", toggleSystemProxy);
  ipBtn.addEventListener("click", checkIp);
  siteBypassBtn.addEventListener("click", toggleCurrentSiteBypass);
  bypassHostAddBtn.addEventListener("click", addBypassHost);
  bypassHostInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") addBypassHost();
  });
  addBtn.addEventListener("click", addFromInput);
  pasteAddBtn.addEventListener("click", addFromClipboard);
  linkInput.addEventListener("keydown", (e) => { if (e.key === "Enter") addFromInput(); });

  sortSelect.addEventListener("change", () => saveSetting({ sort: sortSelect.value }));
  refreshAllBtn.addEventListener("click", refreshAll);
  pingAllBtn.addEventListener("click", () => {
    if (pings.running) {
      send({ cmd: "pingStop" });
      return;
    }
    pingRefs(groups().flatMap((g) => g.servers.map((s) => ({ src: g.id, key: serverKey(s) }))));
  });
  speedAllBtn.addEventListener("click", () => {
    if (speeds.running) {
      send({ cmd: "speedStop" });
      return;
    }
    speedRefs(groups().flatMap((g) => g.servers.map((s) => ({ src: g.id, key: serverKey(s) }))));
  });

  for (const button of [pingAllBtn, speedAllBtn]) {
    button.addEventListener("mouseenter", () => {
      if (!button.classList.contains("scan-running")) return;
      button.textContent = "Стоп";
      button.classList.add("scan-stop");
    });
    button.addEventListener("mouseleave", () => {
      if (!button.classList.contains("scan-running")) return;
      button.innerHTML = icon(button.dataset.icon === "ping" ? "bolt" : "speed");
      button.classList.remove("scan-stop");
    });
  }

  settingsBtn.addEventListener("click", () => setView(inSettings ? "main" : "settings"));
  $("panelMinimizeBtn").addEventListener("click", () => notifyEmbeddedPanel("minimize"));
  $("panelCloseBtn").addEventListener("click", () => notifyEmbeddedPanel("close"));
  $("settingsBack").addEventListener("click", () => setView("main"));
  for (const option of themeModeOptions) {
    option.addEventListener("change", () => {
      if (!option.checked) return;
      selectedTheme = normalizeTheme({ ...selectedTheme, mode: option.value });
      updateThemeControls();
      saveSelectedTheme();
    });
  }
  optAutoUpdate.addEventListener("change", () => saveSetting({ autoUpdate: optAutoUpdate.checked }));
  optLanguage.addEventListener("change", async () => {
    const language = optLanguage.value;
    if (!await saveSetting({ language })) return;
    setLanguage(language);
    render();
    await syncHelperLanguage(language);
  });
  optInterval.addEventListener("change", () => saveSetting({ intervalHours: Number(optInterval.value) }));
  optUpdateOnStart.addEventListener("change", () => saveSetting({ updateOnStart: optUpdateOnStart.checked }));
  optAutoConnect.addEventListener("change", () => saveSetting({ autoConnect: optAutoConnect.checked }));
  optCore.addEventListener("change", () => saveSetting({ core: optCore.value }));
  optLeakProtection.addEventListener("change", async () => {
    if (!await saveSetting({ leakProtection: optLeakProtection.checked })) return;
    const res = await send({ cmd: "updateProxyRules" });
    if (!res.ok) toast(`Настройка сохранена, но защита не применена: ${res.error || "ошибка настройки"}`, { kind: "error" });
  });
  optShowTech.addEventListener("change", () => saveSetting({ showTech: optShowTech.checked }));
  optSpeedTestMB.addEventListener("change", () => saveSetting({ speedTestMB: Number(optSpeedTestMB.value) }));
  optSpeedTimeoutSeconds.addEventListener("change", () => saveSetting({ speedTimeoutSeconds: Number(optSpeedTimeoutSeconds.value) }));
  optSpeedTestWorkers.addEventListener("change", () => saveSetting({ speedTestWorkers: Number(optSpeedTestWorkers.value) }));
  refreshNowBtn.addEventListener("click", refreshAll);
  exportBtn.addEventListener("click", copyBackup);
  importToggleBtn.addEventListener("click", () => {
    importBox.hidden = !importBox.hidden;
    if (!importBox.hidden) importText.focus();
  });
  importApplyBtn.addEventListener("click", applyBackup);
  resetBtn.addEventListener("click", onReset);

  chrome.storage.onChanged.addListener(onStorageChanged);
}

async function onStorageChanged(changes, area) {
  if (area === "session") {
    if (changes.pings) pings = changes.pings.newValue || { running: false, results: {} };
    if (changes.speeds) speeds = changes.speeds.newValue || { running: false, results: {} };
    if (changes.refreshing) refreshing = new Set(changes.refreshing.newValue || []);
    render();
    return;
  }
  if (area !== "local") return;

  const syncId = ++storageSyncId;
  try {
    const [latest, local] = await Promise.all([
      loadAll(),
      chrome.storage.local.get("state")
    ]);
    if (syncId !== storageSyncId) return;

    const languageChanged = latest.settings.language !== currentLanguage();
    data = latest;
    proxyMode = normalizeProxyMode(latest.proxyMode);
    if (languageChanged) {
      setLanguage(latest.settings.language);
      await syncHelperLanguage(latest.settings.language);
    }
    if (changes.state) {
      const state = local.state || {};
      connected = !!state.connected;
      activeServer = state.server || null;
      errorLine.textContent = state.error || "";
    }
    ensureSelection();
    render();
  } catch (error) {
    console.error("Не удалось синхронизировать хранилище:", error);
  }
}
