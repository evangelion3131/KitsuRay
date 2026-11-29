import { applyTheme, DEFAULT_THEME, loadTheme, THEMES } from "./themes/registry.js";

function loadThemeStylesheets() {
  return Promise.all(Object.values(THEMES).map((theme) => new Promise((resolve, reject) => {
    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = theme.stylesheet;
    link.addEventListener("load", resolve, { once: true });
    link.addEventListener("error", () => reject(new Error(`Не удалось загрузить тему ${theme.stylesheet}`)), { once: true });
    document.head.append(link);
  })));
}

window.vlessThemeReady = Promise.all([loadTheme(), loadThemeStylesheets()])
  .then(([theme]) => {
    window.vlessTheme = applyTheme(theme);
  })
  .catch((error) => {
    console.error("Не удалось применить тему:", error);
    window.vlessTheme = applyTheme(DEFAULT_THEME);
  })
  .finally(() => {
    document.documentElement.dataset.themeReady = "true";
  });
