/* uPlot live 1-hour history chart for the selected port.
   Manages history fetching (AbortController), gap preservation (null),
   bounded sliding window, and responsive ResizeObserver. */

import uPlot from './vendor/uPlot.esm.js';
import { formatBps, formatBpsShort } from './format.js';

const WINDOW_SECS = 3600;
const COLOR_RX = '#00C8FF';
const COLOR_TX = '#E87A48';
const COLOR_RX_FILL = 'rgba(0, 200, 255, 0.13)';
const COLOR_TX_FILL = 'rgba(232, 122, 72, 0.10)';
const COLOR_GRID = 'rgba(139, 155, 180, 0.11)';
const COLOR_AXIS = '#7c8ba1';

export class PortChart {
  constructor(container, statusEl, onStats) {
    this.container = container;
    this.statusEl = statusEl;
    this.onStats = onStats;
    this.portId = null;
    this.plot = null;
    this.abort = null;
    this.data = [[], [], []];
    this.resizeRaf = 0;

    this.ro = new ResizeObserver(() => {
      if (this.resizeRaf) return;
      this.resizeRaf = requestAnimationFrame(() => {
        this.resizeRaf = 0;
        this.fit();
      });
    });
    this.ro.observe(this.container);
  }

  async select(portId) {
    if (this.portId === portId && this.plot) return;
    this.portId = portId;
    if (this.abort) {
      this.abort.abort();
      this.abort = null;
    }
    this.data = [[], [], []];
    this.destroyPlot();
    this.showStatus('Loading 1-hour history…');

    const controller = new AbortController();
    this.abort = controller;
    try {
      const res = await fetch(`api/history?port=${encodeURIComponent(portId)}`, {
        signal: controller.signal,
        cache: 'no-store',
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const h = await res.json();
      if (this.portId !== portId) return;
      const live = this.data; // what arrived while the history was on its way
      this.data = [
        Array.isArray(h.t) ? h.t.slice() : [],
        Array.isArray(h.rx) ? h.rx.map(cleanVal) : [],
        Array.isArray(h.tx) ? h.tx.map(cleanVal) : [],
      ];
      const last = this.data[0].at(-1) ?? 0;
      live[0].forEach((t, i) => {
        if (t > last) live.forEach((column, c) => this.data[c].push(column[i]));
      });
      this.trim();
      this.rebuild();
      if (this.data[0].length < 2) {
        this.showStatus('Collecting live points…');
      } else {
        this.hideStatus();
      }
      this.emitStats();
    } catch (err) {
      if (err && err.name === 'AbortError') return;
      if (this.portId !== portId) return;
      this.data = [[], [], []];
      this.destroyPlot();
      this.showStatus('History unavailable — waiting for live samples');
      this.emitStats();
    } finally {
      if (this.abort === controller) this.abort = null;
    }
  }

  /* After a cut: the server has what this page missed, gaps included. */
  reload() {
    const id = this.portId;
    if (id === null) return;
    this.portId = null;
    this.select(id);
  }

  push(tsSec, rx, tx) {
    if (this.portId === null || !Number.isFinite(tsSec)) return;
    const t = this.data[0];
    const last = t.length > 0 ? t[t.length - 1] : -1;
    const r = cleanVal(rx);
    const x = cleanVal(tx);

    if (tsSec === last) {
      this.data[1][t.length - 1] = r;
      this.data[2][t.length - 1] = x;
    } else if (tsSec > last) {
      t.push(tsSec);
      this.data[1].push(r);
      this.data[2].push(x);
    } else {
      return;
    }

    this.trim();
    if (!this.plot) {
      if (t.length >= 2) this.rebuild();
    } else if (!document.hidden) {
      this.plot.setData(this.data);
    }
    if (t.length >= 2) this.hideStatus();
    this.emitStats();
  }

  syncVisible() {
    if (this.plot && this.data[0].length > 0) {
      this.plot.setData(this.data);
      this.fit();
    }
  }

  trim() {
    const t = this.data[0];
    if (t.length === 0) return;
    const cutoff = t[t.length - 1] - WINDOW_SECS;
    let drop = 0;
    while (drop < t.length && t[drop] < cutoff) drop++;
    if (drop > 0) {
      this.data[0].splice(0, drop);
      this.data[1].splice(0, drop);
      this.data[2].splice(0, drop);
    }
  }

  emitStats() {
    let peakRx = null;
    let peakTx = null;
    for (let i = 0; i < this.data[1].length; i++) {
      const r = this.data[1][i];
      const x = this.data[2][i];
      if (r !== null && (peakRx === null || r > peakRx)) peakRx = r;
      if (x !== null && (peakTx === null || x > peakTx)) peakTx = x;
    }
    this.onStats({ peakRx, peakTx });
  }

  size() {
    const w = Math.max(260, Math.floor(this.container.clientWidth) - 4);
    const h = w < 460 ? 190 : 196;
    return { width: w, height: h };
  }

  fit() {
    if (!this.plot) return;
    const s = this.size();
    this.plot.setSize(s);
  }

  destroyPlot() {
    if (this.plot) {
      this.plot.destroy();
      this.plot = null;
    }
  }

  rebuild() {
    this.destroyPlot();
    const { width, height } = this.size();

    const opts = {
      width,
      height,
      padding: [10, 24, 0, 0],
      cursor: {
        drag: { x: false, y: false },
        points: {
          size: 7,
          width: 2,
          fill: (_u, si) => (si === 1 ? COLOR_RX : COLOR_TX),
          stroke: '#090c10',
        },
      },
      legend: {
        show: true,
        live: true,
      },
      scales: {
        x: { time: true },
        y: {
          auto: true,
          range: (_u, _min, max) => {
            const top = Number.isFinite(max) && max > 0 ? max * 1.14 : 1000;
            return [0, top];
          },
        },
      },
      axes: [
        {
          stroke: COLOR_AXIS,
          font: '11px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
          grid: { show: true, stroke: COLOR_GRID, width: 1, dash: [3, 4] },
          ticks: { show: true, stroke: COLOR_GRID, size: 4 },
          space: 80,
          values: (_u, vals) =>
            vals.map((v) => {
              const d = new Date(v * 1000);
              const time = { hour12: false, hour: '2-digit', minute: '2-digit' };
              // With little history the lines are closer than a minute.
              if (vals.length > 1 && vals[1] - vals[0] < 60) time.second = '2-digit';
              return d.toLocaleTimeString([], time);
            }),
        },
        {
          stroke: COLOR_AXIS,
          font: '11px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
          size: 56,
          space: 36,
          grid: { show: true, stroke: COLOR_GRID, width: 1, dash: [3, 4] },
          ticks: { show: false },
          values: (_u, vals) => vals.map((v) => (v === 0 ? '0' : formatBpsShort(v))),
        },
      ],
      series: [
        {
          label: 'Time',
          value: (_u, v) =>
            v == null
              ? '–'
              : new Date(v * 1000).toLocaleTimeString([], {
                  hour12: false,
                  hour: '2-digit',
                  minute: '2-digit',
                  second: '2-digit',
                }),
        },
        {
          label: 'RX (in)',
          stroke: COLOR_RX,
          fill: COLOR_RX_FILL,
          width: 2,
          spanGaps: false,
          value: (_u, v) => (v == null ? '–' : formatBps(v)),
        },
        {
          label: 'TX (out)',
          stroke: COLOR_TX,
          fill: COLOR_TX_FILL,
          width: 2,
          spanGaps: false,
          value: (_u, v) => (v == null ? '–' : formatBps(v)),
        },
      ],
    };

    const data = this.data[0].length > 0 ? this.data : [[Math.floor(Date.now() / 1000)], [null], [null]];
    this.plot = new uPlot(opts, data, this.container);
  }

  showStatus(msg) {
    this.statusEl.textContent = msg;
    this.statusEl.hidden = false;
  }

  hideStatus() {
    this.statusEl.hidden = true;
  }

  destroy() {
    if (this.abort) this.abort.abort();
    if (this.resizeRaf) cancelAnimationFrame(this.resizeRaf);
    this.ro.disconnect();
    this.destroyPlot();
  }
}

function cleanVal(v) {
  return typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : null;
}
