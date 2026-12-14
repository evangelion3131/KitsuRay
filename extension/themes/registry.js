export const THEMES = {
  classic: { label: "Classic", description: "Тёмное оформление", mode: "dark", stylesheet: "themes/classic.css" },
  macos: { label: "System", description: "Светлая или тёмная, как в системе", mode: "system", stylesheet: "themes/macos.css" },
  "gamer-neon": { label: "Neon", description: "Тёмная с фиолетовым неоном", mode: "dark", stylesheet: "themes/gamer-neon.css" },
  anime: { label: "Pastel", description: "Пастельные градиенты и спарклы", mode: "light", stylesheet: "themes/anime.css" },
  midnight: { label: "Midnight", description: "Глубокий ночной интерфейс с контурами и лунным свечением", mode: "dark", stylesheet: "themes/midnight.css" },
  aurora: { label: "Aurora", description: "Холодное северное сияние с стеклянными панелями", mode: "dark", stylesheet: "themes/aurora.css" },
  sunset: { label: "Sunset", description: "Тёплый закатный интерфейс с золотыми акцентами", mode: "dark", stylesheet: "themes/sunset.css" },
  mono: { label: "Mono", description: "Чёрно-белый минимализм", mode: "system", stylesheet: "themes/mono.css" }
};

export const DEFAULT_THEME = { name: "macos", mode: "light" };
const THEME_STORAGE_KEY = "uiTheme";

async function readStoredTheme(area, label) {
  if (!area || typeof area.get !== "function") {
    console.warn(`${label} недоступно; использую другой источник темы.`);
    return null;
  }
  try {
    const stored = await area.get(THEME_STORAGE_KEY);
    return stored[THEME_STORAGE_KEY] || null;
  } catch (error) {
    console.warn(`Не удалось прочитать тему из ${label}:`, error);
    return null;
  }
}

export function normalizeTheme(value) {
  const name = THEMES[value?.name] ? value.name : DEFAULT_THEME.name;
  const allowedMode = ["system", "light", "dark"].includes(value?.mode) ? value.mode : THEMES[name].mode;
  const mode = THEMES[name].mode === "system" ? allowedMode : THEMES[name].mode;
  return { name, mode };
}

export function applyTheme(value) {
  const theme = normalizeTheme(value);
  const root = document.documentElement;
  root.dataset.theme = theme.name;
  root.dataset.themeMode = theme.mode;
  const systemMode = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  root.dataset.themeSystem = systemMode;
  document.body?.setAttribute("data-theme", theme.mode === "system" ? systemMode : theme.mode);
  if (!document.body) {
    document.addEventListener("DOMContentLoaded", () => {
      document.body?.setAttribute("data-theme", theme.mode === "system" ? systemMode : theme.mode);
    }, { once: true });
  }
  return theme;
}

export async function loadTheme() {
  const [synced, local] = await Promise.all([
    readStoredTheme(globalThis.chrome?.storage?.sync, "chrome.storage.sync"),
    readStoredTheme(globalThis.chrome?.storage?.local, "chrome.storage.local")
  ]);
  if (!synced && !local) return DEFAULT_THEME;
  const localIsNewer = local && Number(local.revision || 0) > Number(synced?.revision || 0);
  return normalizeTheme(localIsNewer ? local : synced || local);
}

export async function saveTheme(value) {
  const theme = normalizeTheme(value);
  const syncArea = globalThis.chrome?.storage?.sync;
  const localArea = globalThis.chrome?.storage?.local;
  const [synced, local] = await Promise.all([
    readStoredTheme(syncArea, "chrome.storage.sync"),
    readStoredTheme(localArea, "chrome.storage.local")
  ]);
  const storedTheme = {
    ...theme,
    revision: Math.max(Date.now(), Number(synced?.revision || 0) + 1, Number(local?.revision || 0) + 1)
  };
  let syncSaved = false;
  if (syncArea && typeof syncArea.set === "function") {
    try {
      await syncArea.set({ [THEME_STORAGE_KEY]: storedTheme });
      syncSaved = true;
    } catch (error) {
      console.warn("Не удалось синхронизировать тему, сохраняю локально:", error);
    }
  } else {
    console.warn("chrome.storage.sync недоступно, сохраняю тему локально.");
  }
  if (localArea && typeof localArea.set === "function") {
    try {
      await localArea.set({ [THEME_STORAGE_KEY]: storedTheme });
    } catch (error) {
      if (!syncSaved) throw error;
      console.warn("Тема синхронизирована, но локальную копию сохранить не удалось:", error);
    }
  } else if (!syncSaved) {
    throw new Error("chrome.storage.local недоступно, тема не сохранена.");
  }
  return theme;
}
