import { defineConfig } from "vitest/config";

// Without css, Vitest gives the tests of the style sheets empty files.
export default defineConfig({ test: { css: true } });
