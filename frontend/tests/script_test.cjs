const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { resolve } = require("node:path");
const { test } = require("node:test");
const vm = require("node:vm");

function setup() {
  const messages = [];
  const element = { addEventListener() {} };
  class WebSocket {
    static OPEN = 1;
    readyState = WebSocket.OPEN;
    addEventListener() {}
    send(message) { messages.push(JSON.parse(message)); }
  }
  const context = vm.createContext({
    WebSocket,
    window: { location: { protocol: "http:", host: "localhost" } },
    document: {
      querySelector: () => element,
      querySelectorAll: () => [],
      getElementById: () => element,
      body: {},
    },
    fetch: async () => ({ json: async () => ({ main: { temp: 72 }, weather: [{ id: 800 }] }) }),
  });
  const source = readFileSync(resolve(__dirname, "../static/js/script.js"), "utf8");
  vm.runInContext(source.replace(/^import .*;\n/, ""), context);
  vm.runInContext(`
    getGrid = () => [[[0, 0, 0]]];
    drawSymbol = () => {};
    drawString = () => {};
    clearString = () => {};
    centerX = centerY = centerStringX = () => 0;
    colors = {};
  `, context);
  return { messages, run: (code) => vm.runInContext(code, context) };
}

test("date frames send grid updates while manual updates remain blocked", () => {
  const { messages, run } = setup();
  run("showData = true; updateGrid();");
  assert.equal(messages.length, 0);
  run("drawDate();");
  assert.deepEqual(messages, [{ type: "color", grid: [[[0, 0, 0]]] }]);
});

test("weather frames send grid updates", async () => {
  const { messages, run } = setup();
  await run('showData = true; lastDwMode = false; getWeather("newark");');
  assert.deepEqual(messages, [{ type: "color", grid: [[[0, 0, 0]]] }]);
});

test("pending weather responses do not publish after the mode changes", async () => {
  for (const state of ["showData = false", "lastDwMode = true"]) {
    const { messages, run } = setup();
    await run(`showData = true; lastDwMode = false;
      const pending = getWeather("newark"); ${state}; pending;`);
    assert.equal(messages.length, 0);
  }
});

test("manual drawing still publishes, but closed sockets do not", () => {
  const { messages, run } = setup();
  run("updateGrid(); socket.readyState = 3; updateGrid(); updateGrid(true);");
  assert.equal(messages.length, 1);
});

test("sprite highlights retain the old background color without filling their surroundings", () => {
  const context = vm.createContext({});
  const source = readFileSync(resolve(__dirname, "../static/js/symbols.js"), "utf8");
  vm.runInContext(source.replaceAll("export const", "const"), context);
  const run = (code) => vm.runInContext(code, context);
  for (const [name, row, column, index] of [
    ["snowman", 7, 10, 11],
    ["moon", 1, 12, 4],
    ["cloud", 2, 6, 5],
    ["raincloud", 2, 6, 5],
    ["snowcloud", 2, 6, 5],
    ["suncloud", 7, 6, 5],
  ]) {
    assert.equal(run(`symbols.${name}[${row}][${column}]`), index);
    assert.equal(run(`symbols.${name}[0][0]`), 0);
  }
  assert.equal(run("colors.snowman[10]"), "#f1f1f1");
  assert.equal(run("colors.moon[3]"), "#f1f1f1");
  assert.equal(run("symbols.snowman[10][9]"), 2, "keep the snowman's eyes black");
});
