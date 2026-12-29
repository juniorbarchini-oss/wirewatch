/* Lightweight Canvas sparkline renderer for port table rows.
   Keeps a fixed-length ring buffer per port and leaves visual gaps for null. */

const COLOR_RX = '#00C8FF';
const COLOR_TX = '#E87A48';
const COLOR_RX_FILL = 'rgba(0, 200, 255, 0.14)';
const COLOR_BASELINE = 'rgba(139, 155, 180, 0.16)';

export const SPARK_CAPACITY = 36;

export function pushSpark(buf, rx, tx) {
  buf.rx.push(typeof rx === 'number' && Number.isFinite(rx) ? rx : null);
  buf.tx.push(typeof tx === 'number' && Number.isFinite(tx) ? tx : null);
  if (buf.rx.length > SPARK_CAPACITY) buf.rx.shift();
  if (buf.tx.length > SPARK_CAPACITY) buf.tx.shift();
}

export function seedSparkFromHistory(buf, history) {
  if (!history || !Array.isArray(history.t) || history.t.length === 0) return;
  const start = Math.max(0, history.t.length - SPARK_CAPACITY);
  buf.rx = history.rx.slice(start).map((v) => (typeof v === 'number' && Number.isFinite(v) ? v : null));
  buf.tx = history.tx.slice(start).map((v) => (typeof v === 'number' && Number.isFinite(v) ? v : null));
}

export function drawSpark(canvas, buf, speedMbps, dimmed) {
  const w = 88;
  const h = 24;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  if (canvas.width !== w * dpr || canvas.height !== h * dpr) {
    canvas.width = w * dpr;
    canvas.height = h * dpr;
  }
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, h);

  // Subtle baseline
  ctx.strokeStyle = COLOR_BASELINE;
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(0, h - 1.5);
  ctx.lineTo(w, h - 1.5);
  ctx.stroke();

  if (!buf || buf.rx.length < 2) return;

  let maxVal = 0;
  for (let i = 0; i < buf.rx.length; i++) {
    if (buf.rx[i] !== null && buf.rx[i] > maxVal) maxVal = buf.rx[i];
    if (buf.tx[i] !== null && buf.tx[i] > maxVal) maxVal = buf.tx[i];
  }
  // Ensure tiny traffic still scales sensibly without exaggerating noise
  const floor = speedMbps && speedMbps >= 1000 ? 500_000 : 100_000;
  const scaleMax = Math.max(maxVal * 1.15, floor);

  const count = SPARK_CAPACITY;
  const offset = count - buf.rx.length;
  const stepX = w / (count - 1);
  const padTop = 2;
  const padBot = 2;
  const usableH = h - padTop - padBot;

  ctx.globalAlpha = dimmed ? 0.35 : 1;

  // Soft fill under RX segments
  drawLine(ctx, buf.rx, offset, stepX, padTop, usableH, scaleMax, COLOR_RX, COLOR_RX_FILL);
  drawLine(ctx, buf.tx, offset, stepX, padTop, usableH, scaleMax, COLOR_TX, null);

  ctx.globalAlpha = 1;
}

function drawLine(ctx, series, offset, stepX, padTop, usableH, scaleMax, stroke, fill) {
  let segStart = -1;
  let lastX = 0;

  const closeFill = (endX) => {
    if (!fill || segStart < 0) return;
    ctx.lineTo(endX, padTop + usableH);
    ctx.lineTo(segStart, padTop + usableH);
    ctx.closePath();
    ctx.fillStyle = fill;
    ctx.fill();
  };

  let inSeg = false;
  ctx.strokeStyle = stroke;
  ctx.lineWidth = 1.4;
  ctx.lineJoin = 'round';
  ctx.lineCap = 'round';

  for (let i = 0; i < series.length; i++) {
    const v = series[i];
    if (v === null) {
      if (inSeg) {
        ctx.stroke();
        closeFill(lastX);
        inSeg = false;
        segStart = -1;
      }
      continue;
    }
    const x = (offset + i) * stepX;
    const y = padTop + usableH - Math.min(1, v / scaleMax) * usableH;
    if (!inSeg) {
      ctx.beginPath();
      ctx.moveTo(x, y);
      segStart = x;
      inSeg = true;
    } else {
      ctx.lineTo(x, y);
    }
    lastX = x;
  }
  if (inSeg) {
    ctx.stroke();
    closeFill(lastX);
  }
}
