const LINK_SCHEMES = new Set([
  "vless", "vmess", "trojan", "ss", "shadowsocks", "ssr", "shadowsocksr",
  "socks", "socks5", "socks5h", "http", "https",
  "hy2", "hysteria", "hysteria2", "tuic", "anytls"
]);

function decodeBase64(value) {
  const normalized = value.replace(/-/g, "+").replace(/_/g, "/");
  const padded = normalized + "=".repeat((4 - normalized.length % 4) % 4);
  const bytes = Uint8Array.from(atob(padded), (char) => char.charCodeAt(0));
  return new TextDecoder().decode(bytes);
}

function safeDecode(value) {
  try { return decodeURIComponent(value); } catch { return value; }
}

function linkName(value, fallback) {
  const hash = value.indexOf("#");
  return hash < 0 ? fallback : safeDecode(value.slice(hash + 1)) || fallback;
}

function endpoint(host, port, raw, fields = {}) {
  const numberPort = Number(port);
  if (!host || !Number.isInteger(numberPort) || numberPort < 1 || numberPort > 65535) return null;
  return { raw, host, port: numberPort, ...fields };
}

function parseURLLink(link, protocol) {
  let url;
  try {
    url = new URL("http://" + link.slice(protocol.length + 3));
  } catch {
    return null;
  }
  const host = url.hostname;
  const defaultPort = [
    "vless", "trojan", "hysteria", "hysteria2", "hy2", "tuic", "anytls"
  ].includes(protocol) || (protocol === "https" && url.username) ? 443 : 0;
  const port = Number(url.port || defaultPort);
  const query = url.searchParams;
  const name = linkName(link, `${host}:${port}`);
  const tls = query.get("security") === "tls" || query.get("tls") === "1" ||
    protocol === "trojan" || protocol === "hysteria" ||
    protocol === "https" || protocol === "hysteria2" || protocol === "hy2" ||
    protocol === "tuic" || protocol === "anytls";
  const uuid = protocol === "tuic" || protocol === "vless" ? safeDecode(url.username) : "";
  const username = safeDecode(url.username);
  let password = safeDecode(url.password || (
    protocol === "trojan" || protocol.startsWith("hysteria") ||
    protocol === "hy2" || protocol === "anytls" ? url.username : ""
  ));
  if ((protocol === "hy2" || protocol === "hysteria2") && url.password) {
    password = `${safeDecode(url.username)}:${safeDecode(url.password)}`;
  }
  if (
    (["trojan", "hysteria2", "hy2", "anytls"].includes(protocol) && !password) ||
    (["tuic", "vless"].includes(protocol) && !uuid) ||
    (protocol === "tuic" && !password)
  ) return null;
  return endpoint(host, port, link, {
    protocol,
    name,
    uuid,
    username,
    password,
    network: protocol === "hysteria" ? (query.get("protocol") || "udp") : (query.get("type") || "tcp"),
    security: tls ? "tls" : (query.get("security") || "none"),
    sni: query.get("sni") || query.get("peer") || "",
    fingerprint: query.get("fp") || "",
    publicKey: query.get("pbk") || "",
    shortId: query.get("sid") || ""
  });
}

function parseVMess(link) {
  try {
    const data = JSON.parse(decodeBase64(link.slice("vmess://".length).split("#", 1)[0]));
    const host = String(data.add || "");
    const port = Number(data.port);
    const uuid = String(data.id || "");
    if (!uuid) return null;
    return endpoint(host, port, link, {
      protocol: "vmess",
      name: String(data.ps || `${host}:${port}`),
      uuid,
      alterId: Number(data.aid) || 0,
      cipher: String(data.scy || "auto"),
      network: String(data.net || "tcp"),
      security: data.tls === "tls" ? "tls" : "none",
      sni: String(data.sni || data.host || ""),
      fingerprint: String(data.fp || ""),
      wsPath: String(data.path || ""),
      wsHost: String(data.host || "")
    });
  } catch {
    return null;
  }
}

function parseShadowsocks(link, scheme = "ss") {
  const content = link.slice(scheme.length + 3);
  const withoutName = content.split("#", 1)[0];
  const at = withoutName.lastIndexOf("@");
  let auth;
  let server;
  let query = "";

  if (at >= 0) {
    auth = withoutName.slice(0, at);
    server = withoutName.slice(at + 1);
    const queryIndex = server.indexOf("?");
    if (queryIndex >= 0) {
      query = server.slice(queryIndex);
      server = server.slice(0, queryIndex);
    }
    if (!auth.includes(":")) {
      try { auth = decodeBase64(safeDecode(auth)); } catch { return null; }
    }
  } else {
    let decoded;
    try { decoded = decodeBase64(withoutName); } catch { return null; }
    const decodedAt = decoded.lastIndexOf("@");
    if (decodedAt < 0) return null;
    auth = decoded.slice(0, decodedAt);
    server = decoded.slice(decodedAt + 1);
  }

  const separator = auth.indexOf(":");
  if (separator <= 0 || !auth.slice(separator + 1)) return null;
  let address;
  try {
    address = new URL(`http://${server}${query}`);
  } catch {
    return null;
  }
  const host = address.hostname;
  const port = Number(address.port);
  const name = linkName(link, `${host}:${port}`);
  return endpoint(host, port, link, {
    protocol: "ss",
    name,
    method: safeDecode(auth.slice(0, separator)),
    password: safeDecode(auth.slice(separator + 1)),
    plugin: address.searchParams.get("plugin") || "",
    network: "tcp",
    security: "none"
  });
}

function parseShadowsocksR(link, scheme = "ssr") {
  try {
    const decoded = decodeBase64(link.slice(scheme.length + 3).split("#", 1)[0]);
    const [main, queryString = ""] = decoded.split("/?", 2);
    let fields;
    if (main.startsWith("[")) {
      const end = main.indexOf("]:");
      if (end < 0) return null;
      fields = [main.slice(1, end), ...main.slice(end + 2).split(":")];
    } else {
      fields = main.split(":");
    }
    if (fields.length < 6) return null;
    const [host, port, protocol, method, obfs, encodedPassword] = fields;
    const query = new URLSearchParams(queryString);
    const password = decodeBase64(encodedPassword);
    if (!host || !protocol || !method || !obfs || !password) return null;
    const name = query.get("remarks")
      ? decodeBase64(query.get("remarks"))
      : linkName(link, `${host}:${port}`);
    return endpoint(host, port, link, {
      protocol: "ssr",
      name,
      method,
      password,
      ssrProtocol: protocol,
      obfs,
      obfsParam: query.get("obfsparam") ? decodeBase64(query.get("obfsparam")) : "",
      protocolParam: query.get("protoparam") ? decodeBase64(query.get("protoparam")) : "",
      network: "tcp",
      security: "none"
    });
  } catch {
    return null;
  }
}

export function parseProxyLink(link) {
  if (typeof link !== "string") return null;
  const trimmed = link.trim();
  const scheme = trimmed.slice(0, trimmed.indexOf("://")).toLowerCase();
  if (!LINK_SCHEMES.has(scheme)) return null;

  if (scheme === "vmess") return parseVMess(trimmed);
  if (scheme === "ss" || scheme === "shadowsocks") return parseShadowsocks(trimmed, scheme);
  if (scheme === "ssr" || scheme === "shadowsocksr") return parseShadowsocksR(trimmed, scheme);
  return parseURLLink(trimmed, scheme);
}

export function parseVless(link) {
  const parsed = parseProxyLink(link);
  return parsed?.protocol === "vless" ? parsed : null;
}

export function shortUuid(uuid) {
  return uuid.length > 13 ? uuid.slice(0, 8) + "…" + uuid.slice(-4) : uuid;
}
