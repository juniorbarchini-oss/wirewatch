/* uPlot history chart for the selected port.
   Supports live 1h streaming plus 24h / 7d / 30d / 1y ranges with peak bands,
   gap preservation (null), AbortController, ResizeObserver, and 503 degradation. */

import uPlot from './vendor/uPlot.esm.js';
import { formatBps, formatBpsShort, formatDateTimeSec } from './format.js';

const RANGE_SECS = {
  '1h': 3600,
  '24h': 86400,
  '7d': 7 * 86400,
  '30d': 30 * 86400,
  '1y': 365 * 86400,
};

const RANGE_LABELS = {
  '1h': '1-hour live history',
  '24h': '24-hour history',
  '7d': '7-day history',
  '30d': '30-day history',
  '1y': '1-year history',
};

const COLOR_RX = '#00C8FF';
const COLOR_TX = '#E87A48';
const COLOR_RX_PEAK = 'rgba(0, 200, 255, 0.42)';
const COLOR_TX_PEAK = 'rgba(232, 122, 72, 0.42)';
const COLOR_RX_FILL = 'rgba(0, 200, 255, 0.13)';
const COLOR_TX_FILL = 'rgba(232, 122, 72, 0.10)';
const COLOR_RX_BAND = 'rgba(0, 200, 255, 0.15)';
const COLOR_TX_BAND = 'rgba(232, 122, 72, 0.14)';
const COLOR_GRID = 'rgba(139, 155, 180, 0.11)';
const COLOR_AXIS = '#7c8ba1';

export class PortChart {
  constructor(container, statusEl, { onStats, onMeta, onDbUnavailable }) {
    this.container = container;
    this.statusEl = statusEl;
    this.onStats = onStats;
    this.onMeta = onMeta;
    this.onDbUnavailable = onDbUnavailable;
    this.portId = null;
    this.range = '1h';
    this.hasPeaks = false;
    this.plot = null;
    this.abort = null;
    this.refreshTimer = null;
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

  async select(portId, range = this.range, force = false) {
    if (!RANGE_SECS[range]) range = '1h';
    if (!force && this.portId === portId && this.range === range && this.plot) return;

    this.portId = portId;
    this.range = range;
    this.clearRefreshTimer();

    if (this.abort) {
      this.abort.abort();
      this.abort = null;
    }

    const isLive = range === '1h';
    this.hasPeaks = !isLive;
    this.data = isLive ? [[], [], []] : [[], [], [], [], []];
    this.destroyPlot();
    this.showStatus(`Loading ${RANGE_LABELS[range]}…`);
    this.onMeta?.({ range, note: '', unavailable: false });

    await this.fetchAndRender(portId, range, false);
    this.scheduleLongRefresh();
  }

  async fetchAndRender(portId, range, silent) {
    this.abort?.abort();
    const controller = new AbortController();
    this.abort = controller;
    const isLive = range === '1h';
    const url = isLive
      ? `api/history?port=${encodeURIComponent(portId)}`
      : `api/history?port=${encodeURIComponent(portId)}&range=${encodeURIComponent(range)}`;

    try {
      const res = await fetch(url, {
        signal: controller.signal,
        cache: 'no-store',
      });
      if (res.status === 503 && !isLive) {
        if (this.portId !== portId || this.range !== range) return;
        this.onDbUnavailable?.();
        this.data = [[], [], [], [], []];
        this.destroyPlot();
        this.showStatus('Long-range history unavailable (no database)');
        this.onMeta?.({ range, note: '', unavailable: true });
        this.emitStats();
        return;
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const h = await res.json();
      if (this.portId !== portId || this.range !== range) return;

      const tArr = Array.isArray(h.t) ? h.t.slice() : [];
      const rxArr = Array.isArray(h.rx) ? h.rx.map(cleanVal) : [];
      const txArr = Array.isArray(h.tx) ? h.tx.map(cleanVal) : [];

      if (isLive) {
        const live = this.data; // points received while history was loading
        this.hasPeaks = false;
        this.data = [tArr, rxArr, txArr];
        const last = this.data[0].at(-1) ?? 0;
        if (live.length === 3) {
          live[0].forEach((t, i) => {
            if (t > last) {
              this.data[0].push(t);
              this.data[1].push(live[1][i]);
              this.data[2].push(live[2][i]);
            }
          });
        }
        this.trim();
      } else {
        const rxMax = Array.isArray(h.rx_max) ? h.rx_max.map(cleanVal) : rxArr.slice();
        const txMax = Array.isArray(h.tx_max) ? h.tx_max.map(cleanVal) : txArr.slice();
        this.hasPeaks = true;
        // Series order: t, rxAvg, rxMax, txAvg, txMax
        this.data = [tArr, rxArr, rxMax, txArr, txMax];
      }

      if (this.data[0].length < 2) {
        this.destroyPlot();
        this.showStatus(isLive ? 'Collecting live points…' : 'Not enough data for this range yet');
      } else {
        if (silent && this.plot) {
          this.plot.setData(this.data);
        } else {
          this.rebuild();
        }
        this.hideStatus();
      }

      this.emitMeta();
      this.emitStats();
    } catch (err) {
      if (err && err.name === 'AbortError') return;
      if (this.portId !== portId || this.range !== range) return;
      if (!silent) {
        this.data = isLive ? [[], [], []] : [[], [], [], [], []];
        this.destroyPlot();
        this.showStatus(isLive ? 'History unavailable — waiting for live samples' : 'History unavailable');
        this.emitStats();
      }
    } finally {
      if (this.abort === controller) this.abort = null;
    }
  }

  /* After a cut: the server has what this page missed, gaps included. */
  reload() {
    if (this.portId === null) return;
    if (this.range === '1h') {
      this.select(this.portId, '1h', true);
    } else {
      this.fetchAndRender(this.portId, this.range, true);
    }
  }

  push(tsSec, rx, tx) {
    if (this.portId === null || this.range !== '1h' || !Number.isFinite(tsSec)) return;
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
    this.emitMeta();
    this.emitStats();
  }

  syncVisible() {
    if (this.plot && this.data[0].length > 0) {
      this.plot.setData(this.data);
      this.fit();
    }
    if (this.range !== '1h' && this.portId !== null) {
      this.fetchAndRender(this.portId, this.range, true);
    }
  }

  scheduleLongRefresh() {
    this.clearRefreshTimer();
    if (this.range === '1h' || this.portId === null) return;
    this.refreshTimer = setInterval(() => {
      if (document.hidden || this.portId === null || this.range === '1h') return;
      this.fetchAndRender(this.portId, this.range, true);
    }, 60_000);
  }

  clearRefreshTimer() {
    if (this.refreshTimer) {
      clearInterval(this.refreshTimer);
      this.refreshTimer = null;
    }
  }

  trim() {
    if (this.range !== '1h') return;
    const t = this.data[0];
    if (t.length === 0) return;
    const cutoff = t[t.length - 1] - RANGE_SECS['1h'];
    let drop = 0;
    while (drop < t.length && t[drop] < cutoff) drop++;
    if (drop > 0) {
      for (const col of this.data) col.splice(0, drop);
    }
  }

  emitMeta() {
    const t = this.data[0];
    if (!t || t.length === 0) {
      this.onMeta?.({ range: this.range, note: 'No stored data yet', unavailable: false });
      return;
    }
    let firstTs = null;
    for (let i = 0; i < t.length; i++) {
      if (this.data[1][i] !== null || (this.hasPeaks ? this.data[3][i] !== null : this.data[2][i] !== null)) {
        firstTs = t[i];
        break;
      }
    }
    if (firstTs === null) {
      this.onMeta?.({ range: this.range, note: 'No readings yet', unavailable: false });
      return;
    }
    const lastTs = t[t.length - 1];
    const span = RANGE_SECS[this.range];
    const actualSpan = lastTs - firstTs;
    let note = '';
    if (this.range === '1h') {
      note = actualSpan < 3000 ? `Live · data since ${formatDateTimeSec(firstTs)}` : 'Live · last 1 hour';
    } else if (actualSpan < span * 0.85) {
      note = `Limited history · data since ${formatDateTimeSec(firstTs)}`;
    } else {
      note = `Avg & peak · since ${formatDateTimeSec(firstTs)} (refreshes 1m)`;
    }
    this.onMeta?.({ range: this.range, note, unavailable: false });
  }

  emitStats() {
    const rxCol = this.hasPeaks ? this.data[2] : this.data[1];
    const txCol = this.hasPeaks ? this.data[4] : this.data[2];
    let peakRx = null;
    let peakTx = null;
    for (let i = 0; i < (rxCol?.length || 0); i++) {
      const r = rxCol[i];
      const x = txCol[i];
      if (r !== null && (peakRx === null || r > peakRx)) peakRx = r;
      if (x !== null && (peakTx === null || x > peakTx)) peakTx = x;
    }
    this.onStats?.({ peakRx, peakTx });
  }

  size() {
    const w = Math.max(260, Math.floor(this.container.clientWidth) - 4);
    const h = w < 460 ? 186 : 182;
    return { width: w, height: h };
  }

  fit() {
    if (!this.plot) return;
    this.plot.setSize(this.size());
  }

  destroyPlot() {
    if (this.plot) {
      this.plot.destroy();
      this.plot = null;
    }
  }

  axisTickFormatter(range) {
    return (_u, vals) => {
      const span = vals.length > 1 ? vals[vals.length - 1] - vals[0] : 0;
      const step = vals.length > 1 ? vals[1] - vals[0] : 0;
      return vals.map((v) => {
        const d = new Date(v * 1000);
        if (range === '1h') {
          const opts = { hour12: false, hour: '2-digit', minute: '2-digit' };
          if (step > 0 && step < 60) opts.second = '2-digit';
          return d.toLocaleTimeString([], opts);
        }
        if (range === '24h') {
          if (d.getHours() === 0 && d.getMinutes() === 0) {
            return d.toLocaleDateString([], { month: 'short', day: 'numeric' });
          }
          return d.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit' });
        }
        if (range === '7d') {
          if (span < 2 * 86400) {
            return d.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit', hour12: false });
          }
          return d.toLocaleDateString([], { weekday: 'short', day: 'numeric' });
        }
        if (range === '30d') {
          return d.toLocaleDateString([], { month: 'short', day: 'numeric' });
        }
        const mon = d.toLocaleDateString([], { month: 'short' });
        const yr = String(d.getFullYear()).slice(-2);
        return span > 180 * 86400 ? `${mon} '${yr}` : `${mon} ${d.getDate()}`;
      });
    };
  }

  legendTimeFormatter(range) {
    return (_u, v) => {
      if (v == null) return '–';
      const d = new Date(v * 1000);
      if (range === '1h') {
        return d.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit' });
      }
      if (range === '30d' || range === '1y') {
        return d.toLocaleString([], { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false });
      }
      return d.toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false });
    };
  }

  rebuild() {
    this.destroyPlot();
    const { width, height } = this.size();
    const hasPeaks = this.hasPeaks;

    const series = [
      {
        label: 'Time',
        value: this.legendTimeFormatter(this.range),
      },
      hasPeaks
        ? {
            label: 'RX avg',
            stroke: COLOR_RX,
            width: 1.8,
            spanGaps: false,
            value: (_u, v) => (v == null ? '–' : formatBps(v)),
          }
        : {
            label: 'RX (in)',
            stroke: COLOR_RX,
            fill: COLOR_RX_FILL,
            width: 2,
            spanGaps: false,
            value: (_u, v) => (v == null ? '–' : formatBps(v)),
          },
    ];

    if (hasPeaks) {
      series.push({
        label: 'RX peak',
        stroke: COLOR_RX_PEAK,
        width: 1,
        dash: [3, 3],
        spanGaps: false,
        value: (_u, v) => (v == null ? '–' : formatBps(v)),
      });
      series.push({
        label: 'TX avg',
        stroke: COLOR_TX,
        width: 1.8,
        spanGaps: false,
        value: (_u, v) => (v == null ? '–' : formatBps(v)),
      });
      series.push({
        label: 'TX peak',
        stroke: COLOR_TX_PEAK,
        width: 1,
        dash: [3, 3],
        spanGaps: false,
        value: (_u, v) => (v == null ? '–' : formatBps(v)),
      });
    } else {
      series.push({
        label: 'TX (out)',
        stroke: COLOR_TX,
        fill: COLOR_TX_FILL,
        width: 2,
        spanGaps: false,
        value: (_u, v) => (v == null ? '–' : formatBps(v)),
      });
    }

    const opts = {
      width,
      height,
      padding: [10, 26, 0, 0],
      cursor: {
        drag: { x: false, y: false },
        points: {
          size: 6,
          width: 2,
          fill: (_u, si) => {
            if (hasPeaks) return si <= 2 ? COLOR_RX : COLOR_TX;
            return si === 1 ? COLOR_RX : COLOR_TX;
          },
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
          space: 84,
          values: this.axisTickFormatter(this.range),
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
      series,
      bands: hasPeaks
        ? [
            { series: [2, 1], fill: COLOR_RX_BAND },
            { series: [4, 3], fill: COLOR_TX_BAND },
          ]
        : [],
    };

    const data = this.data[0].length > 0
      ? this.data
      : hasPeaks
        ? [[Math.floor(Date.now() / 1000)], [null], [null], [null], [null]]
        : [[Math.floor(Date.now() / 1000)], [null], [null]];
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
    this.clearRefreshTimer();
    if (this.abort) this.abort.abort();
    if (this.resizeRaf) cancelAnimationFrame(this.resizeRaf);
    this.ro.disconnect();
    this.destroyPlot();
  }
}

function cleanVal(v) {
  return typeof v === 'number' && Number.isFinite(v) && v >= 0 ? v : null;
}
