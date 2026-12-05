const panel = document.getElementById("gif-panel");
const context = panel.getContext("2d");
const dialog = document.getElementById("gif-preview");
const fileInput = document.getElementById("gif-file");
const framing = document.getElementById("gif-framing");
const status = document.getElementById("gif-status");
const play = document.getElementById("gif-play");
let uploading = false;
let generation = 0, decoder, timer, frame;
let offsetX = 0, offsetY = 0, drag;

function center() {
  offsetX = offsetY = 0;
  paint();
}

function paint() {
  play.disabled = !frame || uploading;
  const { width, height } = panel;
  context.fillStyle = "black";
  context.fillRect(0, 0, width, height);
  if (!frame) return;
  const w = frame.displayWidth ?? frame.width;
  const h = frame.displayHeight ?? frame.height;
  const scale = (framing.value === "crop" ? Math.max : Math.min)(width / w, height / h);
  const dw = Math.max(1, Math.round(w * scale)), dh = Math.max(1, Math.round(h * scale));
  const cx = Math.floor((width - dw) / 2), cy = Math.floor((height - dh) / 2);
  // Leave at least one row and column of the image on the panel.
  offsetX = Math.max(1 - dw - cx, Math.min(width - 1 - cx, offsetX));
  offsetY = Math.max(1 - dh - cy, Math.min(height - 1 - cy, offsetY));
  context.imageSmoothingEnabled = false;
  context.drawImage(frame, cx + offsetX, cy + offsetY, dw, dh);
}

function reset() {
  ++generation;
  if (drag && panel.hasPointerCapture(drag.id)) panel.releasePointerCapture(drag.id);
  drag = undefined;
  clearTimeout(timer);
  decoder?.close();
  frame?.close();
  decoder = frame = undefined;
  status.textContent = "";
  paint();
}

async function preview() {
  reset();
  const file = fileInput.files[0];
  if (!file || !dialog.open) return;
  const id = generation;
  function fail(message) {
    if (generation !== id) return;
    reset();
    status.textContent = message;
  }
  if (file.size > 4 * 1024 * 1024) return fail("Choose a GIF of 4 MiB or less.");
  try {
    const data = await file.arrayBuffer();
    const header = new DataView(data);
    if (data.byteLength < 13 || !/^GIF8[79]a$/.test(new TextDecoder().decode(data.slice(0, 6)))) {
      return fail("Choose a GIF file.");
    }
    const pixels = header.getUint16(6, true) * header.getUint16(8, true);
    if (!pixels || pixels > 4_000_000) return fail("Choose a GIF with up to 4 million pixels per frame.");
    const animated = await globalThis.ImageDecoder?.isTypeSupported("image/gif");
    if (id !== generation) return;
    if (!animated) {
      const image = await createImageBitmap(new Blob([data], { type: "image/gif" }));
      if (id !== generation) return image.close();
      frame = image;
      paint();
      status.textContent = "First frame only · this browser does not support animated preview.";
      return;
    }
    decoder = new ImageDecoder({ data, type: "image/gif", preferAnimation: true });
    await decoder.tracks.ready;
    if (id !== generation) return;
    const { frameCount, repetitionCount } = decoder.tracks.selectedTrack;
    if (frameCount > 300 || pixels * frameCount > 64_000_000) return fail("Choose a shorter or smaller GIF.");
    let repeats = 0;
    async function show(index) {
      try {
        const { image } = await decoder.decode({ frameIndex: index });
        if (id !== generation) return image.close();
        frame?.close();
        frame = image;
        paint();
        if (frameCount === 1) return;
        const next = (index + 1) % frameCount;
        if (!next && repeats++ >= repetitionCount) return;
        timer = setTimeout(() => show(next), Math.max(20, (image.duration || 100000) / 1000));
      } catch { fail("Could not decode this GIF."); }
    }
    status.textContent = `${file.name} · ${frameCount} ${frameCount === 1 ? "frame" : "frames"}`;
    await show(0);
  } catch { fail("Could not decode this GIF."); }
}

document.getElementById("gif-tool").addEventListener("click", () => {
  dialog.showModal();
  preview();
});
dialog.addEventListener("close", reset);
fileInput.addEventListener("change", () => {
  offsetX = offsetY = 0;
  preview();
});
play.addEventListener("click", async () => {
  if (!frame || uploading) return;
  const id = generation;
  uploading = true;
  play.disabled = true;
  status.textContent = "Sending GIF…";
  try {
    const query = new URLSearchParams({ framing: framing.value, x: offsetX, y: offsetY });
    const response = await fetch(`/api/gif?${query}`, {
      method: "POST", headers: { "Content-Type": "image/gif" }, body: fileInput.files[0], redirect: "manual",
    });
    // An Access login redirect needs a top-level navigation. Never resend
    // the GIF to the redirect destination or discard the local preview.
    if (response.type === "opaqueredirect" || response.status === 401 || response.status === 403) {
      throw new Error("Upload requires access. Open the board in a new tab, sign in, then retry here.");
    }
    if (response.status !== 204) throw new Error(response.status === 413 ? "GIF exceeds 4 MiB." : (await response.text()).slice(0, 200));
    if (id === generation) dialog.close();
  } catch (error) {
    if (id === generation) status.textContent = `Could not play GIF: ${error.message}`;
  } finally {
    uploading = false;
    play.disabled = !frame;
  }
});
framing.addEventListener("change", center);
document.getElementById("gif-center").addEventListener("click", center);

panel.addEventListener("pointerdown", (event) => {
  if (!frame || drag || event.button !== 0) return;
  panel.setPointerCapture(event.pointerId);
  drag = { id: event.pointerId, x: event.clientX, y: event.clientY, offsetX, offsetY };
});
function moveDrag(event) {
  if (drag?.id !== event.pointerId) return;
  const rect = panel.getBoundingClientRect();
  offsetX = drag.offsetX + Math.round((event.clientX - drag.x) * panel.width / rect.width);
  offsetY = drag.offsetY + Math.round((event.clientY - drag.y) * panel.height / rect.height);
  paint();
}
panel.addEventListener("pointermove", moveDrag);
panel.addEventListener("pointerup", moveDrag);
panel.addEventListener("lostpointercapture", (event) => {
  if (drag?.id === event.pointerId) drag = undefined;
});
panel.addEventListener("keydown", (event) => {
  if (!frame) return;
  switch (event.key) {
    case "ArrowLeft": offsetX--; break;
    case "ArrowRight": offsetX++; break;
    case "ArrowUp": offsetY--; break;
    case "ArrowDown": offsetY++; break;
    default: return;
  }
  event.preventDefault();
  paint();
});
