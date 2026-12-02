const assert = require("node:assert/strict");
const { readFileSync, existsSync } = require("node:fs");
const { resolve } = require("node:path");
const { test } = require("node:test");

test("template references existing local static assets", () => {
  const html = readFileSync(resolve(__dirname, "../templates/index.html"), "utf8");
  const assets = [...html.matchAll(/(?:src|href)=["'](\/static\/[^"'?#]+)/g)];
  assert.ok(assets.length > 0);
  for (const [, asset] of assets) {
    assert.ok(existsSync(resolve(__dirname, `..${asset}`)), `missing asset: ${asset}`);
  }
});

test("favicon files retain their expected formats", () => {
  const ico = readFileSync(resolve(__dirname, "../static/images/favicon.ico"));
  assert.deepEqual([...ico.subarray(0, 4)], [0, 0, 1, 0]);
  const svg = readFileSync(resolve(__dirname, "../static/images/favicon.svg"), "utf8");
  assert.match(svg, /<svg\b/);
});
