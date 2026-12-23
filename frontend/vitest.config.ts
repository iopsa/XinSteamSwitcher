import { defineConfig } from "vitest/config";
import { svelte } from "@sveltejs/vite-plugin-svelte";
import { localeValueArrays } from "./vite-plugin-locale-values";
import { yamlAsJson } from "./vite-plugin-yaml";

export default defineConfig({
  plugins: [yamlAsJson(), localeValueArrays(), svelte()],
  resolve: {
    // Component tests mount real components (jsdom), so Svelte must resolve
    // its browser build; the server build's mount() throws.
    conditions: ["browser"],
  },
  test: {
    include: ["src/**/*.test.ts"],
  },
});
