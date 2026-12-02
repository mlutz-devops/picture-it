import { WIDTH, HEIGHT } from "./canvas.js";

const MAX_FRAME = 32768; // Same ceiling as the LED client.
const HEARTBEAT = 15000;
const TIMEOUT = 40000;

export function websocketURL(location) {
  return `${location.protocol === "https:" ? "wss:" : "ws:"}//${location.host}/ws`;
}

export function decodeMessage(data) {
  if (typeof data !== "string" || data.length > MAX_FRAME) return null;
  let frame;
  try { frame = JSON.parse(data); } catch { return null; }
  if (!frame || typeof frame !== "object" || Array.isArray(frame)) return null;
  if (frame.type === "pong") return frame;
  if (frame.type === "patch_done" && Number.isInteger(frame.patchId) && frame.patchId > 0 && frame.patchId <= 0xffffffff) return frame;
  if (frame.type === "error" && typeof frame.message === "string" && frame.message.length <= 200) return frame;
  if (frame.type !== "color" || typeof frame.enabled !== "boolean") return null;
  const { grid } = frame;
  const valid = Array.isArray(grid) && grid.length === HEIGHT && grid.every(row =>
    Array.isArray(row) && row.length === WIDTH && row.every(rgb =>
      Array.isArray(rgb) && rgb.length === 3 && rgb.every(n => Number.isInteger(n) && n >= 0 && n <= 255)));
  return valid ? frame : null;
}

export function connectBoard(url, { onFrame, onStatus, onError, onPatchDone }, {
  Socket = globalThis.WebSocket, later = setTimeout, cancel = clearTimeout, now = Date.now, random = Math.random,
} = {}) {
  let current, timer, reconnect, stopped = false, attempts = 0;

  function retry() {
    onStatus("Disconnected · reconnecting…");
    const cap = Math.min(15000, 500 * 2 ** Math.min(attempts++, 5));
    reconnect = later(connect, cap * (0.75 + random() * 0.25));
  }

  function disconnect(link) {
    if (current !== link) return;
    current = undefined;
    cancel(timer);
    if (link.readySince !== null && now() - link.readySince >= 30000) attempts = 0;
    link.socket.close();
    if (!stopped) retry();
  }

  function write(link, command) {
    if (!link || link.socket.readyState !== 1) return false;
    if (link.socket.bufferedAmount > 128 * 1024) {
      disconnect(link);
      return false;
    }
    try { link.socket.send(JSON.stringify(command)); return true; }
    catch { disconnect(link); return false; }
  }

  function connect() {
    if (stopped) return;
    let socket;
    try { socket = new Socket(url); } catch { retry(); return; }
    const link = { socket, readySince: null, started: now(), last: now() };
    current = link;
    socket.addEventListener("open", () => {
      if (current === link) write(link, { type: "get_grid" });
    });
    socket.addEventListener("message", ({ data }) => {
      if (current !== link) return;
      const frame = decodeMessage(data);
      if (!frame) return;
      link.last = now();
      if (frame.type === "color") {
        link.readySince ??= now();
        onFrame(frame);
      } else if (frame.type === "patch_done") onPatchDone(frame.patchId);
      else if (frame.type === "error") onError(frame.message);
    });
    socket.addEventListener("close", () => disconnect(link));
    socket.addEventListener("error", () => disconnect(link));
    function heartbeat() {
      if (current !== link) return;
      const reference = link.readySince === null ? link.started : link.last;
      if (now() - reference >= TIMEOUT) { disconnect(link); return; }
      write(link, { type: "ping" });
      if (current === link) timer = later(heartbeat, HEARTBEAT);
    }
    timer = later(heartbeat, HEARTBEAT);
  }

  connect();
  return {
    send: (command) => current != null && current.readySince !== null && write(current, command),
    stop() {
      stopped = true;
      cancel(reconnect);
      if (current) disconnect(current);
    },
  };
}
