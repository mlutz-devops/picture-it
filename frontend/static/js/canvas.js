export const WIDTH = 64;
export const HEIGHT = 32;
export const blankGrid = () => Array.from({ length: HEIGHT }, () =>
  Array.from({ length: WIDTH }, () => [0, 0, 0]));

export function colorFromHex(hex) {
  const value = Number.parseInt(hex.slice(1), 16);
  return [value >> 16, (value >> 8) & 255, value & 255];
}

export function pointAt(rect, clientX, clientY) {
  const x = Math.floor((clientX - rect.left) * WIDTH / rect.width);
  const y = Math.floor((clientY - rect.top) * HEIGHT / rect.height);
  return Number.isInteger(x) && Number.isInteger(y) && x >= 0 && x < WIDTH && y >= 0 && y < HEIGHT ? { x, y } : null;
}

export function* line(from, to) {
  let { x, y } = from;
  const dx = Math.abs(to.x - x), dy = -Math.abs(to.y - y);
  const sx = x < to.x ? 1 : -1, sy = y < to.y ? 1 : -1;
  let error = dx + dy;
  for (;;) {
    yield { x, y };
    if (x === to.x && y === to.y) return;
    const twice = 2 * error;
    if (twice >= dy) { error += dy; x += sx; }
    if (twice <= dx) { error += dx; y += sy; }
  }
}

export class Stroke {
  pixels = new Map();
  previous = null;

  constructor(rgb) { this.rgb = rgb; }

  add(point) {
    if (point) {
      for (const { x, y } of line(this.previous ?? point, point)) {
        this.pixels.set(y * WIDTH + x, { x, y, rgb: this.rgb });
      }
    }
    this.previous = point;
  }
}

export class CanvasBoard {
  constructor(canvas, cursor) {
    this.canvas = canvas;
    this.cursor = cursor;
    this.context = canvas.getContext("2d", { alpha: false });
    this.buffer = this.context.createImageData(WIDTH, HEIGHT);
  }

  paint(grid, ...overlays) {
    const { data } = this.buffer;
    for (let y = 0, i = 0; y < HEIGHT; y++) {
      for (let x = 0; x < WIDTH; x++, i++) {
        data.set(grid[y][x], i * 4);
        data[i * 4 + 3] = 255;
      }
    }
    // Submitted strokes stay below the active stroke until their receipts arrive.
    for (const layer of overlays) {
      if (layer) for (const [index, pixel] of layer) data.set(pixel.rgb, index * 4);
    }
    this.context.putImageData(this.buffer, 0, 0);
  }

  point({ clientX, clientY }) { return pointAt(this.canvas.getBoundingClientRect(), clientX, clientY); }

  moveCursor(x, y) {
    this.cursor.style.left = `${x * 100 / WIDTH}%`;
    this.cursor.style.top = `${y * 100 / HEIGHT}%`;
  }
}
