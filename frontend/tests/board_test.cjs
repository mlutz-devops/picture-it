const assert = require("node:assert/strict");
const { test } = require("node:test");

test("scaled pointer coordinates and sparse movement cover the intended pixels", async () => {
  const { WIDTH, pointAt, Stroke, colorFromHex } = await import("../static/js/canvas.js");
  const rect = { left: 10, top: 25, width: 320, height: 160 };
  assert.deepEqual(pointAt(rect, 329.99, 184.99), { x: 63, y: 31 });
  assert.equal(pointAt(rect, 330, 100), null);
  assert.equal(pointAt(rect, 9.9, 25), null);
  const rgb = colorFromHex("#1234fe");
  assert.deepEqual(rgb, [18, 52, 254]);
  const stroke = new Stroke(rgb);
  stroke.add(pointAt(rect, 15, 30));
  stroke.add(pointAt(rect, 45, 30));
  stroke.add(pointAt(rect, 15, 30));
  assert.deepEqual([...stroke.pixels.keys()], [1, 2, 3, 4, 5, 6, 7].map(x => WIDTH + x));
  stroke.add(null);
  stroke.add({ x: 63, y: 31 });
  assert.equal(stroke.pixels.size, 8, "do not draw across out-of-bounds pointer movement");
});

test("canvas renders opaque RGB in row-major order and overlays only the local stroke", async () => {
  const { WIDTH, HEIGHT, blankGrid, CanvasBoard } = await import("../static/js/canvas.js");
  let raster;
  const ctx = {
    createImageData: (w, h) => ({ data: new Uint8ClampedArray(w * h * 4) }),
    putImageData: ({ data }, x, y) => { assert.equal(x + y, 0); raster = data; },
  };
  const cursor = { style: {} };
  const view = new CanvasBoard({ getContext: () => ctx }, cursor);
  const grid = blankGrid();
  grid[0][0] = [2, 4, 8];
  grid[1][2] = [1, 3, 5];
  view.paint(grid, new Map([[WIDTH + 2, { rgb: [50, 60, 70] }]]));
  const rgba = (x, y) => Array.from(raster.slice((y * WIDTH + x) * 4, (y * WIDTH + x) * 4 + 4));
  assert.deepEqual(rgba(0, 0), [2, 4, 8, 255]);
  assert.deepEqual(rgba(2, 1), [50, 60, 70, 255]);
  assert.deepEqual(rgba(WIDTH - 1, HEIGHT - 1), [0, 0, 0, 255]);
  view.paint(grid);
  assert.deepEqual(rgba(2, 1), [1, 3, 5, 255]);
  view.moveCursor(32, 8);
  assert.deepEqual(cursor.style, { left: "50%", top: "25%" });
});

test("only valid server frames are accepted", async () => {
  const { blankGrid } = await import("../static/js/canvas.js");
  const { decodeMessage, websocketURL } = await import("../static/js/socket.js");
  assert.equal(websocketURL({ protocol: "https:", host: "example.com:8443" }), "wss://example.com:8443/ws");
  const grid = blankGrid();
  const frame = { type: "color", grid, enabled: false };
  assert.deepEqual(decodeMessage(JSON.stringify(frame)), frame);
  for (const bad of [null, [], "{", "x".repeat(32769), { ...frame, enabled: 1 }, { ...frame, grid: grid.slice(1) }, { ...frame, grid: null }]) {
    assert.equal(decodeMessage(typeof bad === "string" ? bad : JSON.stringify(bad)), null);
  }
  for (const pixel of [[1, 2], [0, null, 0], [-1, 0, 0], [0, 1.5, 0], [0, 0, 256]]) {
    grid[0][0] = pixel;
    assert.equal(decodeMessage(JSON.stringify(frame)), null);
  }
});

test("reconnect waits for a fresh snapshot, ignores stale events, and does not replay edits", async () => {
  const { blankGrid } = await import("../static/js/canvas.js");
  const { connectBoard } = await import("../static/js/socket.js");
  const sockets = [], states = [], frames = [], errors = [];
  class Socket extends EventTarget {
    readyState = 0;
    sent = [];
    constructor() { super(); sockets.push(this); }
    open() { this.readyState = 1; this.dispatchEvent(new Event("open")); }
    close() { this.readyState = 3; this.dispatchEvent(new Event("close")); }
    send(data) { this.sent.push(JSON.parse(data)); }
    receive(data) { this.dispatchEvent(new MessageEvent("message", { data })); }
  }
  const timers = new Map();
  let clock = 0, id = 0;
  function step() {
    const [key, { at, fn }] = [...timers].sort((a, b) => a[1].at - b[1].at)[0];
    timers.delete(key);
    clock = at;
    fn();
  }
  const link = connectBoard("ws://example/ws", {
    onFrame: frame => frames.push(frame), onStatus: status => states.push(status), onError: err => errors.push(err),
  }, { Socket, now: () => clock, random: () => 1, cancel: timer => timers.delete(timer),
    later(fn, delay) { timers.set(++id, { at: clock + delay, fn }); return id; },
  });
  const snapshot = JSON.stringify({ type: "color", grid: blankGrid(), enabled: false });
  const a = sockets[0];
  a.open();
  assert.deepEqual(a.sent, [{ type: "get_grid" }]);
  a.receive("{");
  assert.equal(link.send({ type: "clear" }), false);
  a.receive(snapshot);
  a.receive('{"type":"error","message":"drawing paused"}');
  assert.deepEqual(errors, ["drawing paused"]);
  assert.equal(link.send({ type: "clear" }), true);
  step();
  assert.deepEqual(a.sent.at(-1), { type: "ping" });
  a.receive('{"type":"pong"}');
  step(); step();
  assert.equal(a.readyState, 1, "heartbeat reply extends timeout");
  step();
  assert.equal(a.readyState, 3);
  assert.match(states.at(-1), /reconnecting/);
  assert.equal(link.send({ type: "clear" }), false);
  step();
  const b = sockets[1];
  b.open();
  a.receive(snapshot);
  assert.equal(frames.length, 1);
  assert.deepEqual(b.sent, [{ type: "get_grid" }]);
  b.receive(snapshot);
  assert.equal(frames.length, 2);
  link.stop();
  assert.equal(timers.size, 0);
});
