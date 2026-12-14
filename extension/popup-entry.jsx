import { createElement, useLayoutEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { flushSync } from "react-dom";
import { Button, Glass, Input, Select } from "glisse";
import { translateText } from "./i18n.js";

const embeddedPanel = new URLSearchParams(location.search).get("embed") === "1";
if (embeddedPanel) document.documentElement.dataset.embedded = "true";

const BACKDROP_CROP_OFFSET_X = -300; // CSS px; positive values sample farther right.

const iconPaths = {
  enter: '<path d="M9 10l-4 4 4 4"/><path d="M5 14h10a4 4 0 0 0 4-4V5"/>',
  clipboard: '<rect x="5" y="6" width="14" height="15" rx="2"/><path d="M9 6V4h6v2"/><path d="M9 11h6M9 15h6"/>',
  close: '<path d="m18 6-12 12M6 6l12 12"/>',
  minimize: '<path d="M5 12h14"/>',
  refresh: '<path d="M20 11a8 8 0 1 0-2.3 5.7"/><path d="M20 4v7h-7"/>',
  sliders: '<path d="M4 7h10"/><circle cx="17" cy="7" r="2.5"/><path d="M20 17H10"/><circle cx="7" cy="17" r="2.5"/>',
  bolt: '<path d="M13 3L5 14h6l-1 7 8-11h-6z"/>',
  speed: '<path d="M3 13a9 9 0 1 1 18 0"/><path d="M12 13l4-4"/><path d="M5 18h14"/>'
};

function icon(name) {
  const paths = iconPaths[name];
  if (!paths) return null;
  return createElement("svg", {
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 2,
    strokeLinecap: "round",
    strokeLinejoin: "round",
    "aria-hidden": true,
    dangerouslySetInnerHTML: { __html: paths }
  });
}

function makeHost(element) {
  const host = document.createElement("span");
  host.style.display = "contents";
  element.replaceWith(host);
  return host;
}

function BridgeInput({ host, props, initialValue }) {
  const [value, setValue] = useState(initialValue);
  const [disabled, setDisabled] = useState(props.disabled);

  useLayoutEffect(() => {
    const control = host.querySelector("input");
    const sync = (event) => {
      if (typeof event.detail?.value === "string") {
        control.value = event.detail.value;
        setValue(event.detail.value);
      }
      if (typeof event.detail?.disabled === "boolean") setDisabled(event.detail.disabled);
    };
    control.value = value;
    control.addEventListener("glisse-sync", sync);
    return () => control.removeEventListener("glisse-sync", sync);
  }, [host]);

  return createElement(Input, {
    ...props,
    value,
    disabled,
    "data-glisse-control": "input",
    onValueChange: (next) => {
      setValue(next);
      const control = host.querySelector("input");
      control.value = next;
    }
  });
}

function BridgeSelect({ host, props, initialValue, sourceItems }) {
  const [value, setValue] = useState(initialValue);
  const [languageRevision, setLanguageRevision] = useState(0);
  const [disabled, setDisabled] = useState(props.disabled);

  useLayoutEffect(() => {
    const control = host.querySelector("select");
    const sync = (event) => {
      if (typeof event.detail?.value === "string") {
        control.value = event.detail.value;
        setValue(event.detail.value);
      }
      if (typeof event.detail?.disabled === "boolean") setDisabled(event.detail.disabled);
    };
    const updateLanguage = () => setLanguageRevision((revision) => revision + 1);
    control.value = value;
    control.addEventListener("glisse-sync", sync);
    document.addEventListener("kitsuray-language-change", updateLanguage);
    return () => {
      control.removeEventListener("glisse-sync", sync);
      document.removeEventListener("kitsuray-language-change", updateLanguage);
    };
  }, [host]);

  const items = sourceItems.map(({ optionValue, label, disabled }) => ({
    value: optionValue,
    label: translateText(label),
    disabled
  }));
  void languageRevision;

  return createElement(Select, {
    ...props,
    items,
    value,
    disabled,
    "data-glisse-control": "select",
    onValueChange: (next) => {
      setValue(next);
      const control = host.querySelector("select");
      control.value = next;
    }
  });
}

function BridgeRefreshButton({ host, props }) {
  const [loading, setLoading] = useState(false);
  const [disabled, setDisabled] = useState(props.disabled);

  useLayoutEffect(() => {
    const control = host.querySelector("button");
    const observer = new MutationObserver(() => {
      setLoading(control.classList.contains("spin"));
      setDisabled(control.disabled);
    });
    observer.observe(control, { attributes: true, attributeFilter: ["class", "disabled"] });
    return () => observer.disconnect();
  }, [host]);

  return createElement(Button, {
    ...props,
    className: loading ? "glisse-refresh spin" : "glisse-refresh",
    disabled,
    loading
  });
}

function mountButton(element) {
  const host = makeHost(element);
  const props = {
    id: element.id || undefined,
    type: element.getAttribute("type") || "button",
    title: element.title || undefined,
    "aria-label": element.getAttribute("aria-label") || undefined,
    "aria-pressed": element.getAttribute("aria-pressed") || undefined,
    "data-icon": element.dataset.icon,
    className: ["addBtn", "pasteAddBtn"].includes(element.id)
      ? "subscription-action"
      : element.id === "bypassHostAddBtn"
      ? "bypass-add-action"
      : ["panelMinimizeBtn", "panelCloseBtn"].includes(element.id)
      ? "panel-window-control"
      : element.id === "refreshAllBtn"
      ? "glisse-refresh"
      : ["pingAllBtn", "speedAllBtn"].includes(element.id) ? "scan-control" : undefined,
    disabled: element.disabled,
    size: ["addBtn", "pasteAddBtn"].includes(element.id)
      ? "lg"
      : element.classList.contains("small") || element.classList.contains("icon-btn") ? "sm" : "md",
    variant: element.id === "addBtn" ? "filled" : "glass",
    destructive: element.classList.contains("danger"),
    icon: icon(element.dataset.icon)
  };
  const children = element.innerHTML;
  if (children) props.children = createElement("span", { dangerouslySetInnerHTML: { __html: children } });
  const root = createRoot(host);
  const Component = element.id === "refreshAllBtn" ? BridgeRefreshButton : Button;
  const componentProps = Component === BridgeRefreshButton ? { host, props } : props;
  flushSync(() => root.render(createElement(Component, componentProps)));
  return host.querySelector("button");
}

function mountInput(input) {
  const host = makeHost(input);
  const props = {};
  for (const name of ["id", "type", "placeholder", "aria-label", "title", "spellcheck", "disabled"]) {
    if (input.hasAttribute(name)) {
      props[name === "spellcheck" ? "spellCheck" : name] =
        name === "disabled" ? input.disabled : input.getAttribute(name);
    }
  }
  if (input.id === "linkInput") props.size = "lg";
  if (input.id === "bypassHostInput") props.size = "sm";
  if (input.type === "text" && !props["aria-label"]) {
    props["aria-label"] = input.id === "linkInput" ? "Subscription URL or proxy link" : input.placeholder;
  }
  const root = createRoot(host);
  flushSync(() => root.render(createElement(BridgeInput, {
    host,
    props,
    initialValue: input.value
  })));
}

function mountSelect(select) {
  const host = makeHost(select);
  const props = { size: "sm" };
  for (const name of ["id", "aria-label", "title", "disabled", "name"]) {
    if (select.hasAttribute(name)) {
      props[name] = name === "disabled" ? select.disabled : select.getAttribute(name);
    }
  }
  if (select.classList.contains("setting-select")) props.className = "setting-select";
  if (select.classList.contains("sort-select")) {
    props.className = "sort-select";
  }
  const sourceItems = [...select.options].map((option) => ({
    optionValue: option.value,
    label: option.textContent,
    disabled: option.disabled
  }));
  const root = createRoot(host);
  flushSync(() => root.render(createElement(BridgeSelect, {
    host,
    props,
    initialValue: select.value,
    sourceItems
  })));
}

function mountGlass(element) {
  const host = makeHost(element);
  const root = createRoot(host);
  flushSync(() => root.render(createElement(Glass, {
    id: element.id || undefined,
    className: "hero-glass",
    dangerouslySetInnerHTML: { __html: element.innerHTML }
  })));
}

function mountGlisseControls() {
  for (const input of [...document.querySelectorAll('input[type="text"]')]) {
    if (input.closest(".theme-mode-control")) continue;
    mountInput(input);
  }

  for (const select of [...document.querySelectorAll("select")]) mountSelect(select);

  for (const button of [...document.querySelectorAll("button")]) {
    if (button.classList.contains("power") || button.classList.contains("system-proxy-card")) continue;
    mountButton(button);
  }

  const serverCard = document.querySelector(".hero-server:not(.system-proxy-card)");
  if (serverCard) mountGlass(serverCard);
}

function trackFocusModality() {
  const root = document.documentElement;
  root.dataset.inputModality = "keyboard";
  document.addEventListener("pointerdown", () => {
    root.dataset.inputModality = "pointer";
  }, true);
  document.addEventListener("keydown", (event) => {
    const target = event.target;
    if (
      event.key === "Tab"
      || event.key === "Enter"
      || event.key === " "
      || (target instanceof HTMLSelectElement && event.key.startsWith("Arrow"))
    ) {
      root.dataset.inputModality = "keyboard";
    }
  }, true);
}

async function capturePageBackdrop() {
  const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true });
  if (typeof tab?.windowId !== "number") {
    throw new Error("No active tab is available for the popup backdrop.");
  }
  const image = await chrome.tabs.captureVisibleTab(tab.windowId, {
    format: "jpeg",
    quality: 70
  });
  const screenshot = new Image();
  screenshot.src = image;
  await screenshot.decode();

  let popupScreenX = window.screenX;
  let stableFrames = 0;
  for (let frame = 0; frame < 8 && stableFrames < 2; frame += 1) {
    await new Promise((resolve) => requestAnimationFrame(resolve));
    const nextScreenX = window.screenX;
    if (nextScreenX === popupScreenX) {
      stableFrames += 1;
    } else {
      popupScreenX = nextScreenX;
      stableFrames = 0;
    }
  }
  const browserWindow = await chrome.windows.get(tab.windowId);

  const scale = window.devicePixelRatio || 1;
  const width = screenshot.naturalWidth / scale;
  const height = screenshot.naturalHeight / scale;
  const windowLeft = Number.isFinite(browserWindow.left) ? browserWindow.left : 0;
  const offsetX = Math.max(0, Math.min(
    popupScreenX - windowLeft + BACKDROP_CROP_OFFSET_X,
    width - window.innerWidth
  ));

  document.documentElement.style.setProperty("--page-backdrop", `url("${image}")`);
  document.documentElement.style.setProperty("--page-backdrop-position", `-${offsetX}px 0`);
  document.documentElement.style.setProperty("--page-backdrop-size", `${width}px ${height}px`);
}

trackFocusModality();
mountGlisseControls();
if (!embeddedPanel) {
  void capturePageBackdrop().catch((error) => {
    console.warn("Could not capture the active tab for the popup backdrop:", error);
  });
}
await import("./popup.js");
