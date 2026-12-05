import { blankGrid, CanvasBoard, colorFromHex, Stroke, WIDTH, HEIGHT } from "./canvas.js";
import { connectBoard, websocketURL } from "./socket.js";

const $ = (id) => document.getElementById(id);
const canvas = $("grid");
const view = new CanvasBoard(canvas, $("cursor"));
const status = $("status");
const [pen, eraser, picker, clear, mode] = [$("pen"), $("eraser"), $("color-picker"), $("clear"), $("dw")];
let grid = blankGrid();
let ready = false;
let enabled = false;
let gif = false;
let connection = "Connecting…";
let tool = "pen";
let active;
const pending = new Map();
let nextPatch = 1;
let animation;

function draw() {
  if (animation !== undefined) return;
  animation = requestAnimationFrame(() => {
    animation = undefined;
    view.paint(grid, ...pending.values(), active?.stroke.pixels);
  });
}

const canDraw = () => ready && !enabled && !gif;
const ink = () => tool === "eraser" ? [0, 0, 0] : colorFromHex(picker.value);

function cancelStroke() {
  if (!active) return;
  const { id } = active;
  active = undefined;
  if (canvas.hasPointerCapture(id)) canvas.releasePointerCapture(id);
  draw();
}

function controls(message) {
  for (const button of [pen, eraser, picker, clear]) button.disabled = !canDraw();
  canvas.setAttribute("aria-disabled", String(!canDraw()));
  mode.disabled = !ready;
  $("gif-stop").hidden = !gif;
  $("gif-stop").disabled = !ready;
  mode.setAttribute("aria-pressed", String(enabled));
  status.textContent = message ?? (ready ? (gif ? "GIF on board · drawing paused" : enabled ? "Date & Weather · drawing paused" : "Connected · ready to draw") : connection);
}

function selectTool(name) {
  tool = name;
  pen.setAttribute("aria-pressed", String(name === "pen"));
  eraser.setAttribute("aria-pressed", String(name === "eraser"));
}

const transport = connectBoard(websocketURL(location), {
  onFrame(frame) {
    const changed = !ready || frame.enabled !== enabled || Boolean(frame.gif) !== gif;
    ready = true;
    grid = frame.grid;
    enabled = frame.enabled;
    gif = Boolean(frame.gif);
    if (gif || enabled) {
      pending.clear();
      cancelStroke();
    }
    if (changed) controls();
    draw();
  },
  onStatus(value) {
    ready = false;
    connection = value;
    pending.clear();
    cancelStroke();
    draw();
    controls();
  },
  onError: (message) => controls(message),
  onPatchDone(id) { if (pending.delete(id)) draw(); },
});

function send(command) {
  const sent = transport.send(command);
  controls(sent ? undefined : "Not sent · wait for the board to reconnect");
  return sent;
}

canvas.addEventListener("pointerdown", (event) => {
  if (!canDraw() || active || event.button !== 0) return;
  const point = view.point(event);
  if (!point) return;
  event.preventDefault();
  canvas.focus({ preventScroll: true });
  canvas.setPointerCapture(event.pointerId);
  active = { id: event.pointerId, stroke: new Stroke(ink()) };
  active.stroke.add(point);
  draw();
});

function extend(event) {
  for (const sample of event.getCoalescedEvents?.() ?? []) active.stroke.add(view.point(sample));
  active.stroke.add(view.point(event));
}

canvas.addEventListener("pointermove", (event) => {
  if (active?.id !== event.pointerId) return;
  extend(event);
  draw();
});

canvas.addEventListener("pointerup", (event) => {
  if (active?.id !== event.pointerId) return;
  extend(event);
  const pixels = active.stroke.pixels;
  const patchId = nextPatch;
  nextPatch = patchId === 0xffffffff ? 1 : patchId + 1;
  cancelStroke();
  if (send({ type: "patch", patchId, pixels: [...pixels.values()] })) pending.set(patchId, pixels);
});

for (const action of ["pointercancel", "lostpointercapture"]) {
  canvas.addEventListener(action, ({ pointerId }) => {
    if (active?.id === pointerId) cancelStroke();
  });
}

const directions = { ArrowUp: [0, -1], ArrowDown: [0, 1], ArrowLeft: [-1, 0], ArrowRight: [1, 0] };
let x = 0, y = 0;
canvas.addEventListener("keydown", (event) => {
  if (event.key === "Escape") cancelStroke();
  if (Object.hasOwn(directions, event.key)) {
    const [dx, dy] = directions[event.key];
    event.preventDefault();
    x = Math.max(0, Math.min(WIDTH - 1, x + dx));
    y = Math.max(0, Math.min(HEIGHT - 1, y + dy));
    view.moveCursor(x, y);
    $("position").textContent = `Column ${x + 1}, row ${y + 1}`;
  }
  if (event.key === " " || event.key === "Enter") {
    event.preventDefault();
    if (canDraw() && !event.repeat) send({ type: "patch", pixels: [{ x, y, rgb: ink() }] });
  }
});

pen.addEventListener("click", () => selectTool("pen"));
eraser.addEventListener("click", () => selectTool("eraser"));
picker.addEventListener("input", () => selectTool("pen"));
clear.addEventListener("click", () => { if (canDraw()) send({ type: "clear" }); });
mode.addEventListener("click", () => { if (ready) send({ type: "dw_toggle", enabled: !enabled }); });
$("gif-stop").addEventListener("click", () => { if (ready && gif) send({ type: "gif_stop" }); });
$("arrow").addEventListener("click", (event) => {
  const expanded = $("tools").classList.toggle("expanded");
  event.currentTarget.setAttribute("aria-expanded", String(expanded));
});

view.moveCursor(0, 0);
selectTool("pen");
controls();
draw();
