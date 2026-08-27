import { copyFile, mkdir } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const source = resolve(here, "../src");
const output = resolve(here, "../../internal/httpapi/ui");

await mkdir(output, { recursive: true });
await Promise.all(
  ["index.html", "app.js", "styles.css"].map((name) =>
    copyFile(resolve(source, name), resolve(output, name)),
  ),
);

console.log(`frontend built into ${output}`);
