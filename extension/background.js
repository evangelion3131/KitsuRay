// Service worker: связь с локальным helper'ом (Native Messaging), управление
// chrome.proxy, обновление подписок и очередь замеров пинга.
// Прокси меняется ТОЛЬКО в Chrome (scope: "regular"), система не затрагивается.

import { fetchSubscription, isSubscriptionUrl } from "./subscription.js";
import { parseProxyLink } from "./vless.js";
import { saveTheme as persistTheme } from "./themes/registry.js";
import {
  loadAll, mutate, withLock, migrate, createSub, hostName, sanitizeSettings,
  serverKey, looseKey, pingId, findServer, serverMetadata, subName
} from "./store.js";

const HOST_NAME = "com.kitsuray.helper";
const LEGACY_HOST_NAME = "com.vless.eevee.helper";
const NATIVE_PROTOCOL_VERSION = 1;
const ALARM = "subs-tick";
const TICK_MINUTES = 15;            // как часто проверяем, не пора ли обновить подписки
const RETRY_MS = 15 * 60 * 1000;    // после неудачи повторяем не чаще
const LATENCY_TIMEOUT_MS = 20000;
const SPEED_HELPER_TIMEOUT_MS = 360000;
const MAX_CONCURRENT_MEASUREMENTS = 8;

let nativePort = null; // держит service worker живым, пока соединение открыто (Chrome 116+)
let nativeHostName = HOST_NAME;
let pending = new Map(); // id -> request
let msgId = 0;
let syncTimer = null;
let trayCatalogSyncQueue = Promise.resolve();

// ---------- helper (Native Messaging) ----------

function connectHelper(hostName = HOST_NAME) {
  if (nativePort) return nativePort;
  nativeHostName = hostName;
  nativePort = chrome.runtime.connectNative(hostName);

  nativePort.onMessage.addListener((msg) => {
    if (msg && msg.id != null && pending.has(msg.id)) {
      if (msg.protocolVersion != null && msg.protocolVersion !== NATIVE_PROTOCOL_VERSION) {
        msg = { id: msg.id, ok: false, error: `Несовместимая версия протокола helper: ${msg.protocolVersion}` };
      }
      pending.get(msg.id).resolve(msg);
      pending.delete(msg.id);
    }
  });

  nativePort.onDisconnect.addListener(async () => {
    const err = chrome.runtime.lastError?.message || "helper disconnected";
    nativePort = null;
    clearInterval(syncTimer);
    syncTimer = null;
    const retryOnLegacyHost = [];
    for (const [id, request] of pending) {
      if (nativeHostName === HOST_NAME && isMissingNativeHost(err) && !request.usingLegacyHost) {
        request.usingLegacyHost = true;
        pending.delete(id);
        retryOnLegacyHost.push([id, request]);
      } else {
        pending.delete(id);
        request.resolve({ ok: false, error: err });
      }
    }
    for (const [id, request] of retryOnLegacyHost) {
      sendPendingRequest(id, request, LEGACY_HOST_NAME);
    }
    try {
      await preserveProxyOnHelperFailure(err);
    } catch (error) {
      console.error("Не удалось сохранить fail-closed прокси после сбоя helper:", error);
    }
  });

  return nativePort;
}

function isMissingNativeHost(error) {
  return /native messaging host.*(?:not found|does not exist|not registered)/i.test(error);
}

function sendPendingRequest(id, request, hostName) {
  let port;
  try {
    port = connectHelper(hostName);
  } catch (error) {
    pending.delete(id);
    request.resolve({ ok: false, error: String(error) });
    return;
  }
  pending.set(id, request);
  try {
    port.postMessage({ id, cmd: request.cmd, ...request.payload, protocolVersion: NATIVE_PROTOCOL_VERSION });
  } catch (error) {
    pending.delete(id);
    request.resolve({ ok: false, error: "не удалось отправить команду helper'у: " + String(error) });
  }
}

function callHelper(cmd, payload = {}, timeoutMs = 15000) {
  return new Promise((resolve) => {
    const id = ++msgId;
    const request = { resolve, cmd, payload, usingLegacyHost: false };
    pending.set(id, request);
    setTimeout(() => {
      if (pending.has(id)) {
        pending.delete(id);
        resolve({ ok: false, error: "helper не отвечает (таймаут)" });
      }
    }, timeoutMs);
    sendPendingRequest(id, request, HOST_NAME);
  });
}

// ---------- прокси и состояние ----------

async function applyProxy(port) {
  const { settings, proxyMode } = await loadAll();
  if (settings.leakProtection) await applyLeakProtection();
  else await restoreLeakProtection();
  if (proxyMode === "system") {
    return applySystemProxy(port);
  }
  return applyBrowserProxy(port);
}

async function applyBrowserProxy(port) {
  const { settings } = await loadAll();
  await chrome.proxy.settings.set({
    value: {
      mode: "fixed_servers",
      rules: {
        singleProxy: { scheme: "socks5", host: "127.0.0.1", port },
        bypassList: proxyBypassList(settings.bypassHosts)
      }
    },
    scope: "regular"
  });
  const applied = await chrome.proxy.settings.get({ incognito: false });
  if (
    applied.levelOfControl !== "controlled_by_this_extension" ||
    !proxyMatches(applied, port)
  ) {
    throw new Error("браузер не применил локальный SOCKS5-прокси");
  }
}

function proxyMatches(details, port) {
  const proxy = details.value?.rules?.singleProxy;
  return details.value?.mode === "fixed_servers" &&
    proxy?.scheme === "socks5" &&
    proxy.host === "127.0.0.1" &&
    proxy.port === port;
}

async function applySystemProxy(port) {
  const enabled = await callHelper("sysproxy.enable", { host: "127.0.0.1", port }, 10000);
  if (!enabled.ok) {
    throw new Error(enabled.error || "не удалось включить системный прокси");
  }
  try {
    await applyChromeSystemProxy();
  } catch (error) {
    await callHelper("sysproxy.disable", {}, 10000);
    throw error;
  }
  return enabled;
}

async function applyChromeSystemProxy() {
  await chrome.proxy.settings.set({
    value: { mode: "system" },
    scope: "regular"
  });
  const applied = await chrome.proxy.settings.get({ incognito: false });
  if (applied.levelOfControl !== "controlled_by_this_extension" ||
      applied.value?.mode !== "system") {
    throw new Error("браузер не применил режим системного прокси");
  }
}

async function disableSystemProxy() {
  return callHelper("sysproxy.disable", {}, 10000);
}

async function ensureProxy(port) {
  const { settings, proxyMode } = await loadAll();
  if (settings.leakProtection) await applyLeakProtection();
  else await restoreLeakProtection();
  const current = await chrome.proxy.settings.get({ incognito: false });
  if (proxyMode === "system") {
    if (current.levelOfControl !== "controlled_by_this_extension" || current.value?.mode !== "system") {
      await applyChromeSystemProxy();
    }
    return;
  }
  if (
    current.levelOfControl !== "controlled_by_this_extension" ||
    !proxyMatches(current, port)
  ) {
    await applyProxy(port);
  }
}

function proxyBypassList(hosts) {
  const entries = ["localhost", "127.0.0.1"];
  for (const host of hosts) {
    entries.push(host);
    const isIP = host.startsWith("[") || /^\d{1,3}(?:\.\d{1,3}){3}$/.test(host);
    if (!isIP && host.includes(".")) entries.push(`*.${host}`);
  }
  return [...new Set(entries)];
}

async function updateProxyRules() {
  const { state = {} } = await chrome.storage.local.get("state");
  if (!state.connected || !state.socksPort) {
    await restoreLeakProtection();
    return { ok: true, active: false };
  }
  await applyProxy(state.socksPort);
  return { ok: true, active: true };
}

async function clearProxy() {
  const { proxyMode } = await loadAll();
  if (proxyMode === "system") {
    await disableSystemProxy();
  }
  await chrome.proxy.settings.clear({ scope: "regular" });
  await restoreLeakProtection();
}

function leakProtectionSettings() {
  const network = chrome.privacy?.network;
  if (!network?.networkPredictionEnabled || !network?.webRTCIPHandlingPolicy) {
    throw new Error("браузер не предоставляет API защиты DNS/WebRTC");
  }
  return [
    { setting: network.networkPredictionEnabled, value: false, name: "DNS-предзагрузка" },
    { setting: network.webRTCIPHandlingPolicy, value: "disable_non_proxied_udp", name: "WebRTC" }
  ];
}

async function applyLeakProtection() {
  const settings = leakProtectionSettings();
  const { privacyProtectionActive } = await chrome.storage.local.get("privacyProtectionActive");
  if (!privacyProtectionActive) {
    await chrome.storage.local.set({ privacyProtectionActive: true });
  }
  try {
    for (const entry of settings) {
      const current = await entry.setting.get({});
      if (!["controllable_by_this_extension", "controlled_by_this_extension"].includes(current.levelOfControl)) {
        throw new Error(`${entry.name}: настройка недоступна для управления (${current.levelOfControl})`);
      }
      if (current.value === entry.value && current.levelOfControl === "controlled_by_this_extension") continue;
      await entry.setting.set({ value: entry.value, scope: "regular" });
      const applied = await entry.setting.get({});
      if (applied.value !== entry.value || applied.levelOfControl !== "controlled_by_this_extension") {
        throw new Error(`${entry.name}: браузер не применил выбранную настройку`);
      }
    }
  } catch (error) {
    try {
      await restoreLeakProtection();
    } catch (restoreError) {
      throw new Error(`не удалось включить защиту (${error?.message || error}); не удалось восстановить настройки (${restoreError?.message || restoreError})`);
    }
    throw new Error(`не удалось включить защиту DNS/WebRTC: ${error?.message || error}`);
  }
}

async function restoreLeakProtection() {
  const { privacyProtectionActive } = await chrome.storage.local.get("privacyProtectionActive");
  if (!privacyProtectionActive) return;
  const settings = leakProtectionSettings();
  for (const entry of settings) {
    await entry.setting.clear({ scope: "regular" });
  }
  await chrome.storage.local.remove("privacyProtectionActive");
}

async function preserveProxyOnHelperFailure(error) {
  const { state = {} } = await chrome.storage.local.get("state");
  if (!state.connected || !state.socksPort) {
    await clearProxy();
    await setState({ connected: false, socksPort: null, server: null, error });
    return;
  }
  let detail = `Связь с helper потеряна; прокси оставлен включённым для защиты от утечки: ${error}`;
  try {
    const { proxyMode } = await loadAll();
    if (proxyMode === "system") await applyChromeSystemProxy();
    else await applyBrowserProxy(state.socksPort);
  } catch (proxyError) {
    detail += `; не удалось подтвердить защиту прокси: ${proxyError?.message || proxyError}`;
  }
  await setState({ error: detail });
}

async function setState(patch) {
  const { state = {} } = await chrome.storage.local.get("state");
  if (Object.keys(patch).every((key) => JSON.stringify(state[key]) === JSON.stringify(patch[key]))) {
    updateBadge(state);
    return state;
  }
  const next = { ...state, ...patch };
  await chrome.storage.local.set({ state: next });
  updateBadge(next);
  return next;
}

function updateBadge(state) {
  const connected = !!state?.connected;
  chrome.action.setBadgeText({ text: connected ? "ON" : "" });
  chrome.action.setBadgeBackgroundColor({ color: "#2f9e6e" });
  chrome.action.setTitle({
    title: connected
      ? state.server?.name ? `KitsuRay — ${state.server.name}` : "KitsuRay — подключено"
      : "KitsuRay — выключено"
  });
}

function startSyncTimer() {
  if (syncTimer) return;
  syncTimer = setInterval(() => {
    syncGlobalState().catch((e) => console.error("Не удалось синхронизировать подключение:", e));
  }, 1000);
}

async function syncGlobalState(res) {
  res ||= await callHelper("status", {}, 4000);
  if (!res.ok) {
    await preserveProxyOnHelperFailure(res.error || "helper не отвечает");
    return res;
  }

  const clientConnected =
    typeof res.clientConnected === "boolean"
      ? res.clientConnected
      : res.state === "running";
  const connected = clientConnected && !!res.port;
  const { state = {} } = await chrome.storage.local.get("state");
  const server = res.server || null;
  let sharedProxyMode;
  try {
    sharedProxyMode = await syncSharedProxyMode();
  } catch (error) {
    console.warn("Не удалось синхронизировать системный прокси с tray:", error);
    const stored = await loadAll();
    sharedProxyMode = stored.proxyMode;
  }

  if (connected) {
    if (sharedProxyMode === "system") await applyChromeSystemProxy();
    else await ensureProxy(res.port);
    await setState({ connected: true, socksPort: res.port, server, error: null });
  } else {
    if (sharedProxyMode === "system") {
      await applyChromeSystemProxy();
    } else {
      const { privacyProtectionActive } = await chrome.storage.local.get("privacyProtectionActive");
      if (state.connected || state.socksPort != null || privacyProtectionActive) {
        await clearProxy();
      } else {
        const current = await chrome.proxy.settings.get({ incognito: false });
        if (current.levelOfControl === "controlled_by_this_extension" &&
            ["system", "fixed_servers"].includes(current.value?.mode)) {
          await clearProxy();
        }
      }
    }
    await setState({ connected: false, socksPort: null, server, error: null });
  }
  return res;
}

async function syncSharedProxyMode() {
  const result = await callHelper("sysproxy.status", {}, 4000);
  if (!result.ok) throw new Error(result.error || "не удалось получить состояние системного прокси");
  const state = result.sysproxyState;
  const managed = !!state?.enabled && Number.isInteger(state.ownerPid) && state.ownerPid > 0;
  const mode = managed ? "system" : "browser";
  await persistProxyMode(mode);
  return mode;
}

// ---------- подключение ----------

// config → готовый Xray-профиль; link → proxy-ссылка, разобранная helper'ом
async function doConnect({ config, link, server, ref }) {
  const { settings } = await loadAll();
  const payload = { core: settings.core, ...(config ? { config } : { link }) };
  payload.server = server;
  // Verify outbound traffic before replacing an existing working core session.
  const probe = await callHelper("latency", payload, LATENCY_TIMEOUT_MS);
  if (!probe.ok) {
    const error = `Проверка соединения через сервер не прошла: ${probe.error || "нет ответа через туннель"}`;
    await setState({ error });
    return { ok: false, error };
  }

  const res = await callHelper("start", payload);
  if (res.ok && res.port) {
    try {
      await applyProxy(res.port);
    } catch (error) {
      const stopped = await callHelper("stop");
      const { state = {} } = await chrome.storage.local.get("state");
      if (state.connected && state.socksPort) {
        await setState({ error: `Не удалось применить прокси-защиту: ${error?.message || error}` });
      } else if (stopped.ok) {
        await clearProxy();
        await setState({ connected: false, socksPort: null, server: null, error: error?.message || String(error) });
      } else {
        await setState({ connected: false, socksPort: null, server: null, error: `Не удалось настроить защиту и остановить ядро: ${error?.message || error}; ${stopped.error || "helper не ответил"}` });
      }
      return { ok: false, error: error?.message || String(error) };
    }
    const shown = res.server || server || null;
    await setState({ connected: true, socksPort: res.port, server: shown, error: null });
    startSyncTimer();
    if (ref) await chrome.storage.local.set({ lastConnected: ref });
    return { ok: true, port: res.port, server: shown };
  }
  const error = res.error || "неизвестная ошибка";
  const { state = {} } = await chrome.storage.local.get("state");
  if (state.connected && state.socksPort) {
    let detail = `Не удалось переключить ядро/сервер; прокси оставлен включённым: ${error}`;
    const status = await callHelper("status", {}, 4000);
    if (status.ok) {
      const clientConnected = typeof status.clientConnected === "boolean"
        ? status.clientConnected
        : status.state === "running";
      if (clientConnected && status.port === state.socksPort) {
        try {
          await applyProxy(state.socksPort);
        } catch (proxyError) {
          detail += `; не удалось подтвердить защиту прокси: ${proxyError?.message || proxyError}`;
        }
        await setState({ error: detail });
      } else {
        await clearProxy();
        await setState({ connected: false, socksPort: null, server: status.server || null, error });
      }
    } else {
      detail += `; не удалось проверить состояние текущего соединения: ${status.error || "helper не ответил"}`;
      try {
        await applyProxy(state.socksPort);
      } catch (proxyError) {
        detail += `; не удалось подтвердить защиту прокси: ${proxyError?.message || proxyError}`;
      }
      await setState({ error: detail });
    }
  } else {
    await clearProxy();
    await setState({ connected: false, socksPort: null, server: null, error });
  }
  return { ok: false, error };
}

async function doDisconnect() {
  const res = await callHelper("stop");
  await clearProxy();
  await setState({
    connected: false,
    socksPort: null,
    server: res.server || null,
    error: res.ok ? null : res.error || "не удалось отключиться"
  });
  return { ok: res.ok, error: res.error || null, server: res.server || null };
}

async function setProxyMode(mode) {
  const target = mode === "system" ? "system" : "browser";
  const { proxyMode } = await loadAll();
  if (proxyMode === target) return { ok: true, proxyMode: target };
  const { state = {} } = await chrome.storage.local.get("state");
  if (!state.connected || !state.socksPort) {
    if (target === "browser" && proxyMode === "system") {
      const disabled = await disableSystemProxy();
      if (!disabled.ok) {
        return { ok: false, error: disabled.error || "не удалось отключить системный прокси", proxyMode };
      }
      await chrome.proxy.settings.clear({ scope: "regular" });
      await restoreLeakProtection();
      await persistProxyMode(target);
      await setState({ error: null });
      return { ok: true, proxyMode: target };
    }
    return { ok: false, error: "ядро не запущено", proxyMode };
  }

  if (target === "system") {
    try {
      await applySystemProxy(state.socksPort);
      await persistProxyMode(target);
    } catch (error) {
      const rollbackError = await restoreBrowserProxy(state.socksPort);
      const detail = error?.message || String(error);
      return {
        ok: false,
        error: rollbackError ? `${detail}; не удалось восстановить режим браузера: ${rollbackError}` : detail,
        proxyMode
      };
    }
  } else {
    const disabled = await disableSystemProxy();
    if (!disabled.ok) {
      return { ok: false, error: disabled.error || "не удалось отключить системный прокси", proxyMode };
    }
    try {
      await applyBrowserProxy(state.socksPort);
      await persistProxyMode(target);
    } catch (error) {
      const rollbackError = await applySystemProxy(state.socksPort).then(() => null, (rollback) =>
        rollback?.message || String(rollback)
      );
      const detail = error?.message || String(error);
      return {
        ok: false,
        error: rollbackError ? `${detail}; не удалось восстановить системный прокси: ${rollbackError}` : detail,
        proxyMode
      };
    }
  }

  await setState({ error: null });
  return { ok: true, proxyMode: target };
}

async function persistProxyMode(mode) {
  if ((await loadAll()).proxyMode === mode) return;
  await mutate(["proxyMode"], async (data) => {
    if (data.proxyMode !== mode) data.proxyMode = mode;
  });
}

async function restoreBrowserProxy(port) {
  try {
    const disabled = await disableSystemProxy();
    if (!disabled.ok) throw new Error(disabled.error || "не удалось отключить системный прокси");
    await applyBrowserProxy(port);
    return null;
  } catch (error) {
    return error?.message || String(error);
  }
}

async function autoConnect() {
  const { lastConnected } = await chrome.storage.local.get("lastConnected");
  const server = findServer(await loadAll(), lastConnected);
  if (!server) return;
  await doConnect({
    config: server.kind === "config" ? server.config : undefined,
    link: server.kind === "config" ? undefined : server.raw,
    server: serverMetadata(server),
    ref: lastConnected
  });
}

// ---------- подписки ----------

const refreshJobs = new Map(); // id -> Promise
let subscriptionResetGeneration = 0;

function publishRefreshing() {
  return chrome.storage.session.set({ refreshing: [...refreshJobs.keys()] });
}

const fetchViaHelper = (url) => callHelper("fetchSub", { url }, 20000);

// Обновляет одну подписку. Параллельные вызовы для одной подписки склеиваются.
function refreshSub(id) {
  if (refreshJobs.has(id)) return refreshJobs.get(id);
  const generation = subscriptionResetGeneration;
  const job = doRefresh(id, generation).finally(() => {
    refreshJobs.delete(id);
    publishRefreshing();
  });
  refreshJobs.set(id, job);
  publishRefreshing();
  return job;
}

async function doRefresh(id, generation) {
  if (generation !== subscriptionResetGeneration) {
    return { ok: false, error: "данные сброшены" };
  }
  const { subs } = await loadAll();
  const sub = subs.find((s) => s.id === id);
  if (!sub) return { ok: false, error: "подписка не найдена" };

  try {
    const parsed = await fetchSubscription(sub.url, fetchViaHelper);
    if (generation !== subscriptionResetGeneration) {
      return { ok: false, error: "данные сброшены" };
    }
    const now = Date.now();
    await mutate(["subs", "selected"], (d) => {
      const s = d.subs.find((x) => x.id === id);
      if (!s) return;
      const prevSel = d.selected?.src === id
        ? s.servers.find((sv) => serverKey(sv) === d.selected.key)
        : null;

      s.servers = parsed.servers;
      s.updatedAt = now;
      s.lastAttemptAt = now;
      s.error = "";
      s.info = parsed.meta.info;
      s.skipped = parsed.skipped;
      s.skippedSchemes = parsed.skippedSchemes;
      s.total = parsed.total;
      // название: #фрагмент ссылки → profile-title → домен
      s.autoName = s.fragment || parsed.meta.title || hostName(s.url);

      // выбор пользователя переживает обновление; при переименовании ищем по host:port
      if (d.selected?.src === id) {
        const same =
          s.servers.find((sv) => serverKey(sv) === d.selected.key) ||
          (prevSel && s.servers.find((sv) => looseKey(sv) === looseKey(prevSel)));
        d.selected = same ? { src: id, key: serverKey(same) } : null;
      }
    });
    return {
      ok: true,
      count: parsed.servers.length,
      skipped: parsed.skipped,
      skippedSchemes: parsed.skippedSchemes,
      total: parsed.total
    };
  } catch (e) {
    const error = e?.message || String(e);
    await mutate(["subs"], (d) => {
      const s = d.subs.find((x) => x.id === id);
      if (s) {
        s.error = error;
        s.lastAttemptAt = Date.now();
      }
    });
    return { ok: false, error };
  }
}

async function addSub(raw) {
  if (!isSubscriptionUrl(raw)) return { ok: false, error: "Нужна ссылка вида https://…" };
  const fresh = createSub(raw);

  // Подписка появляется в списке сразу (развёрнутой), пока идёт загрузка.
  const existing = await mutate(["subs", "ui"], (d) => {
    const found = d.subs.find((s) => s.url === fresh.url);
    if (found) {
      d.ui.expanded[found.id] = true;
      return { id: found.id, hadServers: (found.servers || []).length > 0 };
    }
    d.subs.push(fresh);
    d.ui.expanded[fresh.id] = true;
    return null;
  });

  const existingId = existing?.id || null;
  const id = existingId || fresh.id;
  const res = await refreshSub(id);

  if (!res.ok && (!existingId || !existing.hadServers)) {
    // Пустая или неудачно загруженная запись не считается валидной подпиской.
    // Удаляем её, чтобы повторная попытка с тем же URL была новой, а не "уже добавленной".
    await mutate(["subs", "ui"], (d) => {
      d.subs = d.subs.filter((s) => s.id !== id);
      delete d.ui.expanded[id];
    });
    return res;
  }
  const sub = (await loadAll()).subs.find((s) => s.id === id);
  return { ...res, id, existed: !!existingId && !!existing.hadServers, name: sub ? subName(sub) : "" };
}

async function refreshAll({ onlyDue }) {
  const { subs, settings } = await loadAll();
  const now = Date.now();
  const interval = settings.intervalHours * 3600 * 1000;
  const ids = subs
    .filter((s) =>
      !onlyDue ||
      (now - (s.updatedAt || 0) >= interval && now - (s.lastAttemptAt || 0) >= RETRY_MS))
    .map((s) => s.id);

  const results = [];
  for (const id of ids) results.push(await refreshSub(id)); // по очереди — helper не заваливаем
  return { ok: true, results };
}

async function autoUpdateTick() {
  const { settings } = await loadAll();
  if (!settings.autoUpdate) return;
  await refreshAll({ onlyDue: true });
}

async function ensureAlarm() {
  const alarm = await chrome.alarms.get(ALARM);
  if (!alarm) chrome.alarms.create(ALARM, { delayInMinutes: 1, periodInMinutes: TICK_MINUTES });
}

// ---------- очередь замеров ----------
// Замеры идут в фоне: popup можно закрыть, результаты лежат в storage.session.

let pingsP = null;
let speedsP = null;
let measurementQueue = [];
const activeMeasurements = new Map();
const cancelledMeasurements = new Set();

function getPings() {
  pingsP ||= (async () => {
    const d = await chrome.storage.session.get("pings");
    return resetUnfinishedTests(d.pings || { running: false, results: {} });
  })();
  return pingsP;
}

function getSpeeds() {
  speedsP ||= (async () => {
    const d = await chrome.storage.session.get("speeds");
    return resetUnfinishedTests(d.speeds || { running: false, results: {} });
  })();
  return speedsP;
}

function resetUnfinishedTests(state) {
  state.running = false;
  for (const [id, result] of Object.entries(state.results)) {
    if (result.state === "measuring" || result.state === "queued") delete state.results[id];
  }
  return state;
}

const savePings = (p) => chrome.storage.session.set({ pings: p });
const saveSpeeds = (s) => chrome.storage.session.set({ speeds: s });

function measurementKey(kind, ref) {
  return `${kind}:${pingId(ref)}`;
}

function hasPendingMeasurements(kind) {
  return measurementQueue.some((item) => item.kind === kind) ||
    [...activeMeasurements.values()].some((item) => item.kind === kind);
}

async function enqueueMeasurements(kind, refs) {
  const state = kind === "speed" ? await getSpeeds() : await getPings();
  let added = false;
  for (const ref of refs) {
    const id = pingId(ref);
    const key = measurementKey(kind, ref);
    if (
      state.results[id]?.state === "measuring" ||
      activeMeasurements.has(key) ||
      measurementQueue.some((item) => measurementKey(item.kind, item.ref) === key)
    ) continue;
    measurementQueue.push({ kind, ref });
    state.results[id] = { state: "queued" };
    added = true;
  }
  if (!added) return;
  state.running = true;
  await saveMeasurementState(kind, state);
  pumpMeasurementQueue();
}

async function saveMeasurementState(kind, state) {
  return kind === "speed" ? saveSpeeds(state) : savePings(state);
}

async function getMeasurementState(kind) {
  return kind === "speed" ? getSpeeds() : getPings();
}

function pumpMeasurementQueue() {
  while (activeMeasurements.size < MAX_CONCURRENT_MEASUREMENTS && measurementQueue.length) {
    const item = measurementQueue.shift();
    activeMeasurements.set(measurementKey(item.kind, item.ref), item);
    runMeasurement(item);
  }
}

async function runMeasurement({ kind, ref }) {
  const id = pingId(ref);
  const key = measurementKey(kind, ref);
  let state;
  try {
    state = await getMeasurementState(kind);
    const currentData = await loadAll();
    const server = findServer(currentData, ref);
    if (!server) {
      delete state.results[id];
      return;
    }

    state.results[id] = { state: "measuring" };
    await saveMeasurementState(kind, state);

    const payload = {
      core: currentData.settings.core,
      ...(server.kind === "config"
        ? { config: server.config, server: serverMetadata(server) }
        : { link: server.raw }),
      ...(kind === "speed"
        ? {
            speedTestMB: currentData.settings.speedTestMB,
            speedTimeoutSeconds: currentData.settings.speedTimeoutSeconds,
            speedTestWorkers: currentData.settings.speedTestWorkers
          }
        : {})
    };
    const timeoutMs = kind === "speed"
      ? SPEED_HELPER_TIMEOUT_MS
      : LATENCY_TIMEOUT_MS;
    const res = await callHelper(
      kind === "speed" ? "speed" : "latency",
      payload,
      timeoutMs
    );
    if (cancelledMeasurements.delete(key)) {
      delete state.results[id];
    } else {
      state.results[id] = kind === "speed"
        ? res.ok && Number.isFinite(res.speedMbps) && res.speedMbps > 0
          ? { state: "done", mbps: res.speedMbps, at: Date.now() }
          : {
              state: "error",
              status: res.speedStatus || "",
              category: res.speedCategory || "",
              err: res.speedReason || res.error || "нет ответа"
            }
        : res.ok && typeof res.ms === "number"
          ? { state: "done", ms: Math.round(res.ms), at: Date.now() }
          : { state: "error", err: res.error || "нет ответа" };
    }
  } catch (error) {
    state ||= await getMeasurementState(kind);
    if (cancelledMeasurements.delete(key)) {
      delete state.results[id];
    } else {
      state.results[id] = kind === "speed"
        ? { state: "error", category: "core_failed", err: error?.message || String(error) }
        : { state: "error", err: error?.message || String(error) };
    }
  } finally {
    activeMeasurements.delete(key);
    state ||= await getMeasurementState(kind);
    state.running = hasPendingMeasurements(kind);
    await saveMeasurementState(kind, state);
    pumpMeasurementQueue();
  }
}

async function stopMeasurements(kind) {
  const state = await getMeasurementState(kind);
  measurementQueue = measurementQueue.filter((item) => {
    if (item.kind !== kind) return true;
    delete state.results[pingId(item.ref)];
    return false;
  });
  const active = [...activeMeasurements.values()].filter((item) => item.kind === kind);
  for (const item of active) {
    cancelledMeasurements.add(measurementKey(item.kind, item.ref));
  }
  state.running = hasPendingMeasurements(kind);
  await saveMeasurementState(kind, state);
  if (active.length && kind === "speed") await callHelper("cancelSpeed", {}, 5000);
}

// ---------- резервная копия и сброс ----------

const RESET_LOCAL_KEYS = [
  "subs", "manual", "selected", "favorites", "settings", "ui",
  "lastConnected", "state", "privacyProtectionActive"
];
const RESET_SESSION_KEYS = ["pings", "speeds", "refreshing"];
const RESET_UNDO_TTL_MS = 7000;

async function importBackup(data) {
  if (!data || !["KitsuRay", "vless-eevee"].includes(data.app)) {
    return { ok: false, error: "Это не резервная копия KitsuRay" };
  }
  let addedSubs = 0;
  let addedManual = 0;

  await mutate(["subs", "manual", "favorites", "settings", "ui"], (d) => {
    for (const item of data.subs || []) {
      if (!item || !isSubscriptionUrl(item.url)) continue;
      const sub = createSub(item.url);
      if (d.subs.some((s) => s.url === sub.url)) continue;
      sub.customName = String(item.customName || "").slice(0, 60);
      d.subs.push(sub);
      d.ui.expanded[sub.id] = false;
      addedSubs++;
    }
    for (const link of data.manual || []) {
      const parsed = parseProxyLink(link);
      if (!parsed || d.manual.some((m) => m.raw === parsed.raw)) continue;
      d.manual.push({ ...parsed, kind: "link" });
      addedManual++;
    }
    d.favorites = [...new Set([...d.favorites, ...(Array.isArray(data.favorites) ? data.favorites : [])])];
    if (data.settings) d.settings = sanitizeSettings({ ...d.settings, ...data.settings });
  });

  if (addedSubs) refreshAll({ onlyDue: false }); // подтянуть серверы новых подписок
  return { ok: true, addedSubs, addedManual };
}

async function resetAll() {
  subscriptionResetGeneration++;
  refreshJobs.clear();
  return withLock(async () => {
    const localSnapshot = await chrome.storage.local.get(null);
    const sessionSnapshot = await chrome.storage.session.get(RESET_SESSION_KEYS);
    for (const key of ["pings", "speeds"]) {
      if (sessionSnapshot[key]) {
        sessionSnapshot[key] = cleanMeasurementSnapshot(sessionSnapshot[key]);
      }
    }
    delete sessionSnapshot.refreshing;

    let warning = "";
    if (localSnapshot.state?.connected) {
      const disconnected = await doDisconnect();
      if (!disconnected.ok) warning = disconnected.error || "не удалось остановить подключение";
    } else {
      await clearProxy();
    }

    await chrome.storage.local.remove(RESET_LOCAL_KEYS);
    await stopMeasurements("ping");
    await stopMeasurements("speed");
    const p = await getPings();
    p.results = {};
    await savePings(p);
    const s = await getSpeeds();
    s.results = {};
    await saveSpeeds(s);
    await chrome.storage.session.remove("refreshing");

    const undoSnapshot = {
      id: crypto.randomUUID(),
      expiresAt: Date.now() + RESET_UNDO_TTL_MS,
      local: { ...localSnapshot },
      session: sessionSnapshot,
      baseline: {
        local: await chrome.storage.local.get(null),
        session: await chrome.storage.session.get(RESET_SESSION_KEYS)
      }
    };
    delete undoSnapshot.local.privacyProtectionActive;
    if (undoSnapshot.local.state) {
      undoSnapshot.local.state = {
        ...undoSnapshot.local.state,
        connected: false,
        socksPort: null,
        error: warning || null
      };
    }
    return { ok: true, undoSnapshot, warning };
  });
}

function cleanMeasurementSnapshot(state) {
  const clean = {
    ...state,
    running: false,
    results: { ...(state.results || {}) }
  };
  for (const [id, result] of Object.entries(clean.results)) {
    if (result.state === "measuring" || result.state === "queued") delete clean.results[id];
  }
  return clean;
}

function stableStorageValue(value) {
  if (Array.isArray(value)) return value.map(stableStorageValue);
  if (!value || typeof value !== "object") return value;
  return Object.fromEntries(
    Object.keys(value).sort().map((key) => [key, stableStorageValue(value[key])])
  );
}

async function undoReset(snapshot) {
  if (
    !snapshot || typeof snapshot !== "object" || !snapshot.id ||
    !Number.isFinite(snapshot.expiresAt) ||
    !snapshot.local || typeof snapshot.local !== "object" ||
    !snapshot.session || typeof snapshot.session !== "object" ||
    !snapshot.baseline?.local || !snapshot.baseline?.session
  ) {
    return { ok: false, error: "данные для отмены сброса не найдены" };
  }
  if (Date.now() > snapshot.expiresAt) {
    return { ok: false, error: "время для отмены сброса истекло" };
  }

  return withLock(async () => {
    const [localNow, sessionNow] = await Promise.all([
      chrome.storage.local.get(null),
      chrome.storage.session.get(RESET_SESSION_KEYS)
    ]);
    if (
      JSON.stringify(stableStorageValue(localNow)) !== JSON.stringify(stableStorageValue(snapshot.baseline.local)) ||
      JSON.stringify(stableStorageValue(sessionNow)) !== JSON.stringify(stableStorageValue(snapshot.baseline.session))
    ) {
      return { ok: false, error: "данные изменились после сброса — отмена недоступна" };
    }

    await chrome.storage.local.set(snapshot.local);
    await chrome.storage.session.remove(RESET_SESSION_KEYS);
    if (Object.keys(snapshot.session).length) {
      await chrome.storage.session.set(snapshot.session);
    }
    pingsP = null;
    speedsP = null;
    await clearProxy();
    return { ok: true };
  });
}

// ---------- сообщения из popup ----------

chrome.action.onClicked.addListener((tab) => {
  if (typeof tab.id !== "number") {
    console.warn("Не удалось открыть панель KitsuRay: у активной вкладки нет ID.");
    return;
  }
  chrome.scripting.executeScript({
    target: { tabId: tab.id },
    files: ["panel-content.js"]
  }).catch((error) => {
    console.error("Не удалось встроить панель KitsuRay в активную вкладку:", error);
  });
});

chrome.runtime.onMessage.addListener((req, _sender, sendResponse) => {
  handleMessage(req).then(sendResponse, (e) =>
    sendResponse({ ok: false, error: e?.message || String(e) })
  );
  return true; // async response
});

async function handleMessage(req) {
  switch (req.cmd) {
    case "connect":
      return doConnect({ config: req.config, link: req.link, server: req.server, ref: req.ref });
    case "disconnect":
      return doDisconnect();
    case "setProxyMode":
      return setProxyMode(req.proxyMode);
    case "systemProxyStatus": {
      const mode = await syncSharedProxyMode();
      startSyncTimer();
      return { ok: true, proxyMode: mode };
    }
    case "helperStatus": {
      const res = await callHelper("status", {}, 4000);
      await syncGlobalState(res);
      if (res.ok) startSyncTimer();
      return res;
    }
    case "componentVersions": {
      const helper = await callHelper("version", {}, 4000);
      return {
        ok: helper.ok,
        helperVersion: helper.version || "",
        extensionVersion: chrome.runtime.getManifest().version,
        error: helper.error || ""
      };
    }
    case "persistTheme": {
      const theme = await persistTheme(req.theme);
      return { ok: true, theme };
    }
    case "saveTheme":
      return callHelper("uiTheme", { themeName: req.theme?.name, themeMode: req.theme?.mode }, 4000);
    case "saveLanguage":
      return callHelper("uiLanguage", { language: req.language }, 4000);
    case "addSub":
      return addSub(req.url);
    case "refreshSub":
      return refreshSub(req.id);
    case "refreshAll":
      return refreshAll({ onlyDue: false });
    case "pingStart":
      await enqueueMeasurements("ping", req.refs || []);
      return { ok: true };
    case "pingStop":
      await stopMeasurements("ping");
      return { ok: true };
    case "speedStart":
      await enqueueMeasurements("speed", req.refs || []);
      return { ok: true };
    case "speedStop":
      await stopMeasurements("speed");
      return { ok: true };
    case "updateProxyRules":
      return updateProxyRules();
    case "importBackup": {
      const res = await importBackup(req.data);
      if (res.ok) await updateProxyRules();
      return res;
    }
    case "resetAll": {
      const res = await resetAll();
      if (res.ok) await updateProxyRules();
      return res;
    }
    case "undoReset":
      return undoReset(req.snapshot);
    case "fetchSub":
      return callHelper("fetchSub", { url: req.url }, 20000);
    case "latency":
      return callHelper(
        "latency",
        req.config ? { config: req.config, server: req.server } : { link: req.link },
        LATENCY_TIMEOUT_MS
      );
    default:
      return { ok: false, error: "unknown cmd" };
  }
}

// ---------- жизненный цикл ----------

async function startupRoutine() {
  await migrate();
  await queueTrayCatalogSync();
  await reportExtensionVersion();
  const status = await syncGlobalState(); // общий helper мог остаться подключённым
  if (status.ok) startSyncTimer();

  const { settings } = await loadAll();
  const { state = {} } = await chrome.storage.local.get("state");
  if (status.ok && !state.connected && settings.autoConnect) await autoConnect();
  if (settings.autoUpdate && settings.updateOnStart) await refreshAll({ onlyDue: false });
}

async function reportExtensionVersion() {
  const res = await callHelper("extensionVersion", {
    version: chrome.runtime.getManifest().version
  }, 5000);
  if (!res.ok) console.warn("Не удалось сообщить helper версию расширения:", res.error);
}

function queueTrayCatalogSync() {
  trayCatalogSyncQueue = trayCatalogSyncQueue
    .catch(() => {})
    .then(syncTrayCatalogSnapshot);
  return trayCatalogSyncQueue;
}

async function syncTrayCatalogSnapshot() {
  const profile = await mutate(["trayProfileId"], (data) => {
    if (!data.trayProfileId) data.trayProfileId = crypto.randomUUID();
    return data.trayProfileId;
  });
  const data = await loadAll();
  const servers = [
    ...data.subs.flatMap((sub) =>
      (sub.servers || []).map((server) => ({ server, source: sub.id })
      )),
    ...data.manual.map((server) => ({ server, source: "manual" }))
  ].map(({ server, source }) => ({
    key: serverKey(server),
    looseKey: looseKey(server),
    source,
    name: server.name,
    kind: server.kind === "config" ? "config" : "link",
    raw: server.raw || "",
    config: server.config || null,
    core: data.settings.core,
    metadata: serverMetadata(server),
    speedTestMB: data.settings.speedTestMB,
    speedTimeoutSeconds: data.settings.speedTimeoutSeconds,
    speedTestWorkers: data.settings.speedTestWorkers
  }));
  const browser = navigator.userAgentData?.brands?.map((brand) => brand.brand).join(", ") ||
    navigator.userAgent;
  const result = await callHelper("trayCatalog.sync", {
    profile: { profileId: profile, browser, servers }
  }, 20000);
  if (!result.ok) {
    console.warn("Не удалось синхронизировать каталог tray:", result.error);
  }
}

chrome.runtime.onStartup.addListener(() => {
  startupRoutine().catch((e) => console.error("startup:", e));
});

chrome.runtime.onInstalled.addListener(() => {
  migrate()
    .then(() => queueTrayCatalogSync())
    .catch((error) => console.error("Не удалось подготовить профиль tray:", error));
  ensureAlarm();
  reportExtensionVersion().catch((e) => console.error("extension version:", e));
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === ALARM) autoUpdateTick().catch((e) => console.error("auto-update:", e));
});

// Включили автообновление или сократили интервал — проверяем сразу.
chrome.storage.onChanged.addListener((changes, area) => {
  if (area !== "local") return;
  if (["subs", "manual", "settings"].some((key) => changes[key])) {
    queueTrayCatalogSync().catch((error) =>
      console.error("Не удалось обновить tray-каталог:", error)
    );
  }
  if (changes.settings) {
    const o = sanitizeSettings(changes.settings.oldValue);
    const n = sanitizeSettings(changes.settings.newValue);
    if (n.autoUpdate && (!o.autoUpdate || n.intervalHours < o.intervalHours)) {
      autoUpdateTick().catch(() => {});
    }
  }
});

// Будильники Chrome не обязаны переживать перезапуск браузера — проверяем при каждом пробуждении.
ensureAlarm();
migrate().catch(() => {});

chrome.runtime.onSuspend.addListener(() => {
  doDisconnect().catch((error) =>
    console.error("Не удалось очистить прокси при suspend:", error)
  );
});
