(() => {
  const hostId = "kitsuray-inline-panel";
  const controllerKey = "__kitsurayInlinePanel";
  const channel = "kitsuray-inline-panel";
  const existing = document.getElementById(hostId);
  const currentController = window[controllerKey];

  if (existing && currentController?.host === existing && existing.isConnected) {
    currentController.restore();
    return;
  }
  currentController?.dispose();
  existing?.remove();

  const token = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  const host = document.createElement("div");
  host.id = hostId;
  for (const [property, value] of Object.entries({
    all: "initial",
    position: "fixed",
    inset: "0",
    zIndex: "2147483647",
    pointerEvents: "none"
  })) {
    host.style.setProperty(property.replace(/[A-Z]/g, (letter) => `-${letter.toLowerCase()}`), value, "important");
  }
  const shadow = host.attachShadow({ mode: "closed" });
  const style = document.createElement("style");
  style.textContent = `
    :host {
      position: fixed;
      inset: 0;
      z-index: 2147483647;
      pointer-events: none;
    }
    iframe {
      position: fixed;
      top: 12px;
      right: 12px;
      width: min(800px, calc(100vw - 24px));
      height: min(600px, calc(100vh - 24px));
      border: 0;
      border-radius: 14px;
      background: transparent;
      box-shadow: 0 16px 48px rgba(0, 0, 0, 0.38);
      -webkit-backdrop-filter: blur(18px) saturate(135%);
      backdrop-filter: blur(18px) saturate(135%);
      pointer-events: auto;
    }
    button {
      all: unset;
      position: fixed;
      top: 12px;
      right: 12px;
      width: 44px;
      height: 44px;
      display: grid;
      place-items: center;
      border: 1px solid rgba(255, 255, 255, 0.24);
      border-radius: 14px;
      background: rgba(25, 28, 34, 0.9);
      box-shadow: 0 8px 26px rgba(0, 0, 0, 0.32);
      color: #fff;
      font: 700 17px/1 system-ui, sans-serif;
      cursor: pointer;
      pointer-events: auto;
    }
    button:focus-visible {
      outline: 2px solid #fff;
      outline-offset: 3px;
    }
    .status {
      position: absolute;
      right: -2px;
      bottom: -2px;
      width: 11px;
      height: 11px;
      border: 2px solid rgba(25, 28, 34, 0.95);
      border-radius: 50%;
      background: #e5484d;
    }
    button[data-connected="true"] .status {
      background: #25c26e;
    }
    button[hidden],
    iframe[hidden] {
      display: none;
    }
  `;
  const frame = document.createElement("iframe");
  frame.title = "KitsuRay";
  frame.setAttribute("allow", "clipboard-read");
  frame.src = `${chrome.runtime.getURL("popup.html")}?embed=1&token=${encodeURIComponent(token)}`;

  const bubble = document.createElement("button");
  bubble.type = "button";
  bubble.setAttribute("aria-label", "Open KitsuRay");
  bubble.title = "Open KitsuRay";
  bubble.innerHTML = '<span aria-hidden="true">K</span><span class="status"></span>';
  bubble.hidden = true;
  bubble.addEventListener("click", restore);

  function setConnected(connected) {
    bubble.dataset.connected = String(Boolean(connected));
    const state = connected ? "connected" : "disconnected";
    bubble.setAttribute("aria-label", `KitsuRay, ${state}. Open panel`);
    bubble.title = `KitsuRay, ${state}. Open panel`;
  }

  function restore() {
    frame.hidden = false;
    bubble.hidden = true;
  }

  function minimize() {
    frame.hidden = true;
    bubble.hidden = false;
    bubble.focus({ preventScroll: true });
  }

  function onMessage(event) {
    if (event.source !== frame.contentWindow) return;
    const message = event.data;
    if (message?.channel !== channel || message.token !== token) return;
    if (message.action === "close") {
      dispose();
    } else if (message.action === "minimize") {
      minimize();
    } else if (message.action === "status" && typeof message.connected === "boolean") {
      setConnected(message.connected);
    }
  }

  function onStorageChanged(changes, area) {
    if (area === "local" && changes.state) {
      setConnected(Boolean(changes.state.newValue?.connected));
    }
  }

  function dispose() {
    window.removeEventListener("message", onMessage);
    chrome.storage.onChanged.removeListener(onStorageChanged);
    host.remove();
    delete window[controllerKey];
  }

  shadow.append(style, frame, bubble);
  window.addEventListener("message", onMessage);
  chrome.storage.onChanged.addListener(onStorageChanged);
  document.documentElement.append(host);
  window[controllerKey] = { dispose, restore, host };

  chrome.storage.local.get("state").then(({ state }) => {
    setConnected(Boolean(state?.connected));
  }).catch((error) => {
    console.warn("Не удалось прочитать состояние подключения для панели KitsuRay:", error);
  });
})();
