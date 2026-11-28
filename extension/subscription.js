import { parseProxyLink } from "./vless.js";

// Подписка (subscription URL). Провайдеры отдают её в разных форматах:
//   A) full config — готовый JSON-конфиг xray (dns/inbounds/outbounds/routing).
//      Именованные конфиги сохраняются как целые профили; безымянные делятся
//      на отдельные серверы по outbound'ам.
//   B) список ссылок — base64 (обычный или URL-safe) либо plain text построчно.
// Определяем формат по содержимому.
//
// Кроме серверов из ответа берём метаданные (как в Happ):
//   profile-title          — название подписки (текст или "base64:...")
//   subscription-userinfo  — "upload=..; download=..; total=..; expire=.."

export function isSubscriptionUrl(s) {
  return /^https?:\/\//i.test((s || "").trim());
}

// --- метаданные из заголовков ---

function headerValue(headers, name) {
  if (!headers || typeof headers !== "object") return "";
  for (const [k, v] of Object.entries(headers)) {
    if (k.toLowerCase() === name) return Array.isArray(v) ? v.join(", ") : String(v ?? "");
  }
  return "";
}

function decodeBase64Utf8(b64) {
  let s = b64.replace(/\s+/g, "").replace(/-/g, "+").replace(/_/g, "/");
  while (s.length % 4) s += "=";
  const bin = atob(s);
  const bytes = Uint8Array.from(bin, (c) => c.charCodeAt(0));
  return new TextDecoder("utf-8").decode(bytes);
}

export function parseTitle(raw) {
  if (!raw) return "";
  let v = String(raw).trim();
  if (/^base64:/i.test(v)) {
    try { v = decodeBase64Utf8(v.slice(7)); } catch { return ""; }
  } else if (/%[0-9a-f]{2}/i.test(v)) {
    try { v = decodeURIComponent(v); } catch { /* оставляем как есть */ }
  }
  return v.trim().slice(0, 80);
}

// → { used, total, expire } | null. total=0 — без лимита, expire=0 — бессрочно.
export function parseUserInfo(raw) {
  if (!raw) return null;
  const o = {};
  for (const part of String(raw).split(";")) {
    const [k, val] = part.split("=");
    if (!k || val == null) continue;
    const n = Number(val.trim());
    if (Number.isFinite(n)) o[k.trim().toLowerCase()] = n;
  }
  if (!("total" in o || "upload" in o || "download" in o || "expire" in o)) return null;
  return {
    used: (o.upload || 0) + (o.download || 0),
    total: o.total || 0,
    expire: o.expire || 0
  };
}

export function parseSubscriptionMeta(headers) {
  return {
    title: parseTitle(headerValue(headers, "profile-title")),
    info: parseUserInfo(headerValue(headers, "subscription-userinfo"))
  };
}

// --- A) full config xray ---

function isXrayConfig(o) {
  return o && typeof o === "object" && Array.isArray(o.outbounds);
}

// Выбираем «боевой» outbound, игнорируя служебные (freedom = прямой трафик,
// blackhole = блокировка, dns = перехват DNS).
const SERVICE = new Set(["freedom", "blackhole", "dns", "loopback"]);
const CONFIG_PROXY_PROTOCOLS = new Set([
  "vless", "vmess", "trojan", "shadowsocks", "socks", "http", "wireguard"
]);

function outboundNodes(outbound) {
  const settings = outbound.settings || {};
  if (Array.isArray(settings.vnext)) return { key: "vnext", nodes: settings.vnext };
  if (Array.isArray(settings.servers)) return { key: "servers", nodes: settings.servers };
  return { key: null, nodes: [] };
}

// Достаём адрес/порт/uuid из сервера outbound — структура зависит от протокола.
function outboundEndpoint(ob, node) {
  return {
    host: node.address || "",
    port: Number(node.port) || 0,
    uuid: node.users?.[0]?.id || node.password || node.id || ""
  };
}

function hysteriaServerFromConfig(outbound, profileName) {
  if (outbound?.protocol !== "hysteria") return null;
  const settings = outbound.settings || {};
  const stream = outbound.streamSettings || {};
  const hysteria = stream.hysteriaSettings || {};
  const tls = stream.tlsSettings || {};
  const address = String(settings.address || "");
  const port = Number(settings.port);
  const version = Number(hysteria.version ?? settings.version ?? 1);
  const auth = String(hysteria.auth ?? hysteria.auth_str ?? "");
  if (!address || !Number.isInteger(port) || port < 1 || port > 65535 || ![1, 2].includes(version)) {
    return null;
  }
  if (version === 2 && !auth) return null;

  const params = new URLSearchParams();
  if (tls.serverName) params.set("sni", tls.serverName);
  if (Array.isArray(tls.alpn) && tls.alpn.length) params.set("alpn", tls.alpn.join(","));
  if (tls.allowInsecure || tls.insecure) params.set("insecure", "1");
  const up = Number(hysteria.upMbps ?? hysteria.up_mbps ?? hysteria.up);
  const down = Number(hysteria.downMbps ?? hysteria.down_mbps ?? hysteria.down);
  if (up > 0) params.set("upmbps", String(up));
  if (down > 0) params.set("downmbps", String(down));
  if (hysteria.obfs) params.set("obfs", String(hysteria.obfs));
  if (hysteria.obfsPassword) params.set("obfs-password", String(hysteria.obfsPassword));

  const host = address.includes(":") && !address.startsWith("[") ? `[${address}]` : address;
  const protocol = version === 2 ? "hysteria2" : "hysteria";
  const name = String(outbound.tag || profileName || `${address}:${port}`);
  const query = params.toString();
  const raw = `${protocol}://${auth ? `${encodeURIComponent(auth)}@` : ""}${host}:${port}` +
    `${query ? `?${query}` : ""}#${encodeURIComponent(name)}`;
  const parsed = parseProxyLink(raw);
  return parsed ? { ...parsed, kind: "link" } : null;
}

function isSingBoxHysteriaProfile(config) {
  const proxies = config.outbounds.filter((outbound) => outbound && !SERVICE.has(outbound.protocol));
  return proxies.length > 0 && proxies.every((outbound) => {
    if (outbound.protocol !== "hysteria") return false;
    const settings = outbound.settings || {};
    const hysteria = outbound.streamSettings?.hysteriaSettings || {};
    return Number(settings.port) > 0 &&
      !!settings.address &&
      Number(hysteria.version ?? settings.version) === 2 &&
      !!(hysteria.auth || hysteria.auth_str);
  });
}

function serversFromConfig(config) {
  const profileName = [config.remarks, config.name]
    .find((name) => typeof name === "string" && name.trim())?.trim();
  if (isSingBoxHysteriaProfile(config)) {
    const firstHysteria = config.outbounds.find((outbound) => outbound?.protocol === "hysteria");
    return [{
      kind: "config",
      configProfile: true,
      name: profileName || String(firstHysteria?.tag || "Hysteria v2"),
      protocol: "hysteria2",
      host: "",
      port: 0,
      config
    }];
  }
  if (profileName) {
    const hasSupportedOutbound = config.outbounds.some((outbound) => {
      if (!outbound || !CONFIG_PROXY_PROTOCOLS.has(outbound.protocol)) return false;
      const { nodes } = outboundNodes(outbound);
      return nodes.some((node) => !!outboundEndpoint(outbound, node).host);
    });
    if (!hasSupportedOutbound) {
      return config.outbounds
        .map((outbound) => hysteriaServerFromConfig(outbound, profileName))
        .filter(Boolean);
    }
    return [{
      kind: "config",
      configProfile: true,
      name: profileName,
      protocol: "xray",
      host: "",
      port: 0,
      config
    }];
  }

  const servers = [];
  config.outbounds.forEach((ob, outboundIndex) => {
    if (!ob || SERVICE.has(ob.protocol)) return;
    if (ob.protocol === "hysteria") {
      const server = hysteriaServerFromConfig(ob, profileName || config.remarks || config.name || "");
      if (server) servers.push(server);
      return;
    }
    if (!CONFIG_PROXY_PROTOCOLS.has(ob.protocol)) return;
    const { key, nodes } = outboundNodes(ob);
    nodes.forEach((node, nodeIndex) => {
      const ep = outboundEndpoint(ob, node);
      if (!ep.host) return;

      const stream = ob.streamSettings || {};
      const endpointName = `${ep.host}:${ep.port}`;
      const outboundName = ob.tag || config.remarks || config.name || endpointName;
      const name = nodes.length > 1
        ? `${outboundName} · ${endpointName}`
        : outboundName;

      servers.push({
        kind: "config",
        name: String(name),
        protocol: ob.protocol || "?",
        host: ep.host,
        port: ep.port,
        uuid: ep.uuid,
        network: stream.network || "tcp",
        security: stream.security || "none",
        outboundTag: ob.tag || "",
        outboundIndex,
        nodeKey: key,
        nodeIndex,
        config
      });
    });
  });
  return servers;
}

// --- B) список ссылок ---

function tryBase64(text) {
  const compact = text.replace(/\s+/g, "");
  if (!compact || !/^[A-Za-z0-9+/\-_=]+$/.test(compact)) return null;
  try {
    let b64 = compact.replace(/-/g, "+").replace(/_/g, "/");
    while (b64.length % 4) b64 += "=";
    const decoded = atob(b64);
    return /:\/\//.test(decoded) ? decoded : null;
  } catch {
    return null;
  }
}

// Только строки, которые целиком являются ссылкой на прокси-конфиг.
// Важно: НЕ хватаем любые "://" внутри JSON (иначе DNS-адрес вроде
// https://8.8.8.8/dns-query принимается за конфиг).
const PROXY_SCHEME = /^[a-z][a-z\d+.-]*:\/\/.+$/i;

function extractLinks(text) {
  return text
    .split(/[\r\n]+/)
    .map((l) => l.trim().replace(/^[-*]\s+/, ""))
    .filter((l) => PROXY_SCHEME.test(l));
}

// --- основной вход ---

// fetchRaw(url) → { ok, body, headers?, error? }. Подписку качает helper, а не
// браузер: провайдер может прятаться за антибот-прокси (DDoS-Guard/Cloudflare),
// который блокирует fetch с браузерным User-Agent. Helper ходит в сеть обычным
// HTTP-клиентом (как curl), и антибот его пропускает.
export async function fetchSubscription(url, fetchRaw) {
  let res;
  try {
    res = await fetchRaw(url);
  } catch (e) {
    throw new Error("не удалось связаться с helper'ом: " + (e?.message || e));
  }
  if (!res || !res.ok) {
    throw new Error(res?.error || "не удалось скачать подписку");
  }

  const meta = parseSubscriptionMeta(res.headers);
  const body = (res.body || "").trim();
  if (!body) throw new Error("подписка пустая");

  // A) пробуем как JSON full config
  let json = null;
  try {
    json = JSON.parse(body);
  } catch { /* не JSON — идём дальше */ }

  if (json) {
    const configs = Array.isArray(json) ? json : [json];
    const parsedConfigs = configs.map((config) => isXrayConfig(config) ? serversFromConfig(config) : []);
    const servers = parsedConfigs.flat();
    if (parsedConfigs.some((parsed) => parsed.length)) {
      const skippedSchemes = new Set();
      configs.forEach((config, index) => {
        if (parsedConfigs[index].length || !isXrayConfig(config)) return;
        for (const outbound of config.outbounds) {
          if (outbound?.protocol && !SERVICE.has(outbound.protocol)) {
            skippedSchemes.add(String(outbound.protocol).toLowerCase());
          }
        }
      });
      return {
        servers,
        skipped: parsedConfigs.filter((parsed) => !parsed.length).length,
        skippedSchemes: [...skippedSchemes],
        total: configs.length,
        format: "xray-config",
        meta
      };
    }
    const protocols = new Set();
    for (const config of configs) {
      if (!isXrayConfig(config)) continue;
      for (const outbound of config.outbounds) {
        if (outbound?.protocol && !SERVICE.has(outbound.protocol)) {
          protocols.add(String(outbound.protocol).toLowerCase());
        }
      }
    }
    throw new Error(
      protocols.size
        ? `получен JSON-конфиг, но ни один outbound не удалось импортировать: ${[...protocols].join(", ")}`
        : "получен JSON, но это не похоже на конфиг Xray"
    );
  }

  // B) список ссылок: base64 или plain text
  const links = extractLinks(tryBase64(body) ?? body);
  if (!links.length) {
    throw new Error("формат подписки не распознан (ни конфиг xray, ни список ссылок)");
  }

  const servers = [];
  const skippedSchemes = new Set();
  for (const link of links) {
    const parsed = parseProxyLink(link);
    if (parsed) servers.push({ ...parsed, kind: "link" });
    else skippedSchemes.add((link.split("://")[0] || "?").toLowerCase());
  }

  if (!servers.length) {
    throw new Error(
      `в подписке ${links.length} конфиг(ов), протокол: ${[...skippedSchemes].join(", ")}. ` +
        `Не удалось разобрать эти ссылки.`
    );
  }

  return {
    servers,
    skipped: links.length - servers.length,
    skippedSchemes: [...skippedSchemes],
    total: links.length,
    format: "links",
    meta
  };
}
