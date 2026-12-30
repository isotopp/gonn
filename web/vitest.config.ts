import { defineConfig } from "vitest/config";

export default defineConfig({
  // Some tests compare what a page says with the handbook, which is beside web/.
  server: { fs: { allow: [".."] } },
  // Without css, Vitest gives the tests of the style sheets empty files.
  test: { css: true },
});
