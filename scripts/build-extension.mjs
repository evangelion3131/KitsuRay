import { cp, mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { build } from "vite";

const root = resolve(import.meta.dirname, "..");
const source = resolve(root, "extension");
const output = resolve(root, "dist/extension");

await build({ configFile: resolve(root, "vite.config.js") });
await mkdir(output, { recursive: true });

for (const name of ["_locales", "icons", "themes"]) {
  await cp(resolve(source, name), resolve(output, name), { recursive: true });
}

for (const name of ["manifest.json", "background.js", "panel-content.js", "store.js", "subscription.js", "vless.js", "i18n.js"]) {
  await cp(resolve(source, name), resolve(output, name));
}
