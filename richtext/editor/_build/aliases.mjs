// Shims for two markdown-it dependencies the editor does not need in full
// (see src/shims). build.mjs and test_gfm.mjs bundle with the same aliases.
export const alias = {
  entities: "./src/shims/entities.ts",
  "linkify-it": "./src/shims/linkify-it.ts",
};
