/* Wirewatch live UI controller.
   Single EventSource subscription, incremental DOM updates, zero innerHTML. */

import {
  formatBps,
  formatCount,
  formatSpeed,
  formatTime,
  formatUptime,
  isSlowRJ45,
  lagColor,
  loadRatio,
  portState,
} from './format.js';
import { SwitchFaceplate } from './faceplate.js';
import { PortChart } from './chart.js';
import { drawSpark, pushSpark } from './spark.js';

const el = (id) => document.getElementById(id);

const ui = {
  demoBadge: el('demo-badge'),
  deviceMeta: el('device-meta'),
  livePill: el('live-pill'),
  liveText: el('live-text'),
  versionChip: el('version-chip'),
  alertBanner: el('alert-banner'),
  alertTitle: el('alert-title'),
  alertMessage: el('alert-message'),
  alertLast: el('alert-last'),

  statLinks: el('stat-links'),
  statRx: el('stat-rx'),
  statTx: el('stat-tx'),
  statFaults: el('stat-faults'),
  statFaultsCard: el('stat-faults-card'),

  healthCpu: el('health-cpu'),
  valCpu: el('val-cpu'),
  barCpu: el('bar-cpu'),
  healthMem: el('health-mem'),
  valMem: el('val-mem'),
  barMem: el('bar-mem'),
  healthTemp: el('health-temp'),
  valTemp: el('val-temp'),
  healthFan: el('health-fan'),
  valFan: el('val-fan'),
  healthUptime: el('health-uptime'),
  valUptime: el('val-uptime'),

  detailPanel: el('detail-panel'),
  detailKind: el('detail-kind'),
  detailTitle: el('detail-title'),
  detailAlias: el('detail-alias'),
  detailLagBtn: el('detail-lag-btn'),
  detailStatus: el('detail-status'),
  detailSpeed: el('detail-speed'),
  detailErrors: el('detail-errors'),
  detailDiscards: el('detail-discards'),
  detailRx: el('detail-rx'),
  detailTx: el('detail-tx'),
  detailRxPeak: el('detail-rx-peak'),
  detailTxPeak: el('detail-tx-peak'),

  lagSection: el('lag-section'),
  lagGrid: el('lag-grid'),

  portsCount: el('ports-count'),
  portsBody: el('ports-body'),
  portsEmpty: el('ports-empty'),
  sortTraffic: el('sort-traffic'),
  sortPort: el('sort-port'),
  toggleFree: el('toggle-free'),

  footerUpdated: el('footer-updated'),
};

const app = {
  state: null,
  connected: false,
  lastGoodAt: 0,
  lastSampleTs: 0,
  selectedId: null,
  userSelected: false,
  sortMode: 'traffic', // 'traffic' | 'port'
  showFree: false,
  sparks: new Map(), // portId -> { rx: [], tx: [] }
  rowNodes: new Map(), // portId -> row refs
  lagNodes: new Map(), // lagId -> card refs
  es: null,
};

const faceplate = new SwitchFaceplate(el('faceplate-mount'), el('port-tooltip'), (id) => {
  selectPort(id, true);
});

const chart = new PortChart(el('chart-wrap'), el('chart-status'), ({ peakRx, peakTx }) => {
  ui.detailRxPeak.textContent = peakRx === null ? 'peak –' : `peak ${formatBps(peakRx)}`;
  ui.detailTxPeak.textContent = peakTx === null ? 'peak –' : `peak ${formatBps(peakTx)}`;
});

// Controls
ui.sortTraffic.addEventListener('click', () => setSort('traffic'));
ui.sortPort.addEventListener('click', () => setSort('port'));
ui.toggleFree.addEventListener('click', () => {
  app.showFree = !app.showFree;
  ui.toggleFree.setAttribute('aria-pressed', String(app.showFree));
  if (app.state) renderTable(app.state.ports, getLagMap(app.state.ports), getLagIds(app.state.ports), isDimmed());
});

ui.detailLagBtn.addEventListener('click', () => {
  const lagId = Number(ui.detailLagBtn.dataset.lagId);
  if (lagId) selectPort(lagId, true);
});

document.addEventListener('visibilitychange', () => {
  if (!document.hidden && app.state) {
    chart.syncVisible();
    renderTable(app.state.ports, getLagMap(app.state.ports), getLagIds(app.state.ports), isDimmed());
  }
});

window.addEventListener('beforeunload', () => {
  if (app.es) app.es.close();
  chart.destroy();
});

function setSort(mode) {
  if (app.sortMode === mode) return;
  app.sortMode = mode;
  ui.sortTraffic.setAttribute('aria-pressed', String(mode === 'traffic'));
  ui.sortPort.setAttribute('aria-pressed', String(mode === 'port'));
  if (app.state) renderTable(app.state.ports, getLagMap(app.state.ports), getLagIds(app.state.ports), isDimmed());
}

function isDimmed() {
  return !app.connected || !app.state || !app.state.ok;
}

function getLagIds(ports) {
  return ports.filter((p) => p.kind === 'lag').sort((a, b) => a.id - b.id).map((p) => p.id);
}

function getLagMap(ports) {
  const map = new Map();
  for (const p of ports) {
    if (p.kind === 'lag') map.set(p.id, p);
  }
  return map;
}

function selectPort(id, byUser) {
  app.selectedId = id;
  if (byUser) app.userSelected = true;
  if (!app.state) return;

  const port = app.state.ports.find((p) => p.id === id);
  if (!port) return;

  ui.detailPanel.hidden = false;
  renderDetail(port, getLagMap(app.state.ports), getLagIds(app.state.ports), isDimmed());
  faceplate.update(app.state.ports, {
    selectedId: app.selectedId,
    dimmed: isDimmed(),
    deviceName: app.state.device?.name,
  });
  updateSelectedHighlights();
  chart.select(id);

  if (byUser) {
    const r = ui.detailPanel.getBoundingClientRect();
    if (r.top < 0 || r.bottom > window.innerHeight) {
      ui.detailPanel.scrollIntoView({ behavior: reducedMotion() ? 'auto' : 'smooth', block: 'nearest' });
    }
  }
}

function updateSelectedHighlights() {
  for (const [id, refs] of app.rowNodes.entries()) {
    refs.tr.classList.toggle('selected', id === app.selectedId);
  }
  for (const [id, refs] of app.lagNodes.entries()) {
    refs.card.classList.toggle('selected', id === app.selectedId);
  }
}

function reducedMotion() {
  return window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

function handleState(state) {
  const resumed = app.state && state.ok && (!app.connected || !app.state.ok);
  app.connected = true;
  app.lastMessage = Date.now();
  app.state = state;

  if (state.at && state.at > 0) {
    app.lastGoodAt = state.at;
  }

  // Record sparkline samples (push null gaps when ok:false)
  const sampleTs = state.at > 0 ? Math.floor(state.at / 1000) : Math.floor(Date.now() / 1000);
  const isNewSample = !state.ok || sampleTs > app.lastSampleTs;
  if (state.ok && sampleTs > app.lastSampleTs) {
    app.lastSampleTs = sampleTs;
  }

  const ports = Array.isArray(state.ports) ? state.ports : [];
  if (isNewSample) {
    for (const p of ports) {
      let buf = app.sparks.get(p.id);
      if (!buf) {
        buf = { rx: [], tx: [] };
        app.sparks.set(p.id, buf);
      }
      pushSpark(buf, state.ok ? p.rx_bps : null, state.ok ? p.tx_bps : null);
    }
  }

  // Auto-select busiest linked port once data arrives
  if (!app.userSelected && (app.selectedId === null || !ports.some((p) => p.id === app.selectedId))) {
    const pick = pickDefaultPort(ports);
    if (pick) {
      app.selectedId = pick.id;
      ui.detailPanel.hidden = false;
      chart.select(pick.id);
    }
  }

  if (resumed) chart.reload();

  // Push live point to active uPlot graph
  if (app.selectedId !== null) {
    const sel = ports.find((p) => p.id === app.selectedId);
    if (sel) {
      if (state.ok && state.at > 0) {
        chart.push(sampleTs, sel.rx_bps, sel.tx_bps);
      }
    }
  }

  renderAll();
}

function pickDefaultPort(ports) {
  const physical = ports.filter((p) => p.kind !== 'lag' && p.up);
  if (physical.length === 0) return ports.find((p) => p.kind !== 'lag') || null;
  let best = physical[0];
  let bestLoad = (best.rx_bps || 0) + (best.tx_bps || 0);
  for (const p of physical) {
    const total = (p.rx_bps || 0) + (p.tx_bps || 0);
    if (total > bestLoad) {
      best = p;
      bestLoad = total;
    }
  }
  return best;
}

function renderAll() {
  const s = app.state;
  const dimmed = isDimmed();
  document.body.classList.toggle('is-stale', dimmed);

  if (!s) {
    setLiveStatus('waiting', 'Connecting');
    return;
  }

  // Header
  ui.demoBadge.hidden = !s.demo;
  ui.versionChip.textContent = s.version ? `v${s.version}` : 'v–';
  const name = s.device?.name || '';
  const model = s.device?.model || '';
  ui.deviceMeta.textContent = name && model ? `${name} · ${model}` : name || model || 'Waiting for switch…';

  // Status pill + Alert banner
  if (!app.connected) {
    setLiveStatus('disconnected', 'Disconnected');
    showAlert('Connection lost', 'Reconnecting to Wirewatch server…', app.lastGoodAt);
  } else if (!s.ok) {
    setLiveStatus('stale', 'No live data');
    showAlert('Switch reading failed', s.error || 'Unable to read switch', s.at || app.lastGoodAt);
  } else {
    const iv = s.interval ? ` · ${s.interval}s` : '';
    setLiveStatus('live', `Live${iv}`);
    ui.alertBanner.hidden = true;
  }

  const ports = Array.isArray(s.ports) ? s.ports : [];
  const lagMap = getLagMap(ports);
  const lagIds = getLagIds(ports);

  renderSummary(ports, dimmed);
  renderHealth(s.device, dimmed);
  faceplate.update(ports, {
    selectedId: app.selectedId,
    dimmed,
    deviceName: s.device?.name,
  });

  if (app.selectedId !== null) {
    const sel = ports.find((p) => p.id === app.selectedId);
    if (sel) {
      ui.detailPanel.hidden = false;
      renderDetail(sel, lagMap, lagIds, dimmed);
    }
  }

  renderLAGs(ports, lagIds, dimmed);
  renderTable(ports, lagMap, lagIds, dimmed);

  ui.footerUpdated.textContent = app.lastGoodAt > 0
    ? `Last good reading: ${formatTime(app.lastGoodAt)}`
    : 'No reading yet';
}

function setLiveStatus(state, text) {
  ui.livePill.dataset.state = state;
  ui.liveText.textContent = text;
}

function showAlert(title, message, lastMs) {
  ui.alertTitle.textContent = title;
  ui.alertMessage.textContent = message;
  ui.alertLast.textContent = lastMs > 0 ? `Last good reading: ${formatTime(lastMs)}` : 'No good reading yet';
  ui.alertBanner.hidden = false;
}

function renderSummary(ports, dimmed) {
  const physical = ports.filter((p) => p.kind !== 'lag');
  if (physical.length === 0) {
    ui.statLinks.textContent = '–';
    ui.statRx.textContent = '–';
    ui.statTx.textContent = '–';
    ui.statFaults.textContent = '–';
    ui.statFaultsCard.classList.remove('has-fault');
    return;
  }

  let upCount = 0;
  let rxSum = 0;
  let txSum = 0;
  let allRx = true;
  let allTx = true;
  let faultHour = 0;

  for (const p of physical) {
    if (p.up) upCount++;
    if (p.rx_bps == null) allRx = false;
    else rxSum += p.rx_bps;
    if (p.tx_bps == null) allTx = false;
    else txSum += p.tx_bps;
    faultHour += (p.errors_hour || 0) + (p.discards_hour || 0);
  }

  ui.statLinks.textContent = `${upCount} / ${physical.length}`;
  ui.statRx.textContent = dimmed || !allRx ? '–' : formatBps(rxSum);
  ui.statTx.textContent = dimmed || !allTx ? '–' : formatBps(txSum);
  ui.statFaults.textContent = formatCount(faultHour);
  ui.statFaultsCard.classList.toggle('has-fault', faultHour > 0);
}

function renderHealth(device, dimmed) {
  if (!device) return;

  // CPU
  if (device.cpu_pct === null || device.cpu_pct === undefined) {
    ui.healthCpu.hidden = true;
  } else {
    ui.healthCpu.hidden = false;
    const pct = Math.max(0, Math.min(100, device.cpu_pct));
    ui.valCpu.textContent = dimmed ? '–' : `${pct.toFixed(pct < 10 ? 1 : 0)}%`;
    ui.barCpu.style.width = dimmed ? '0%' : `${pct}%`;
    ui.healthCpu.classList.toggle('warn', pct >= 70 && pct < 90);
    ui.healthCpu.classList.toggle('hot', pct >= 90);
  }

  // Memory
  if (device.memory_pct === null || device.memory_pct === undefined) {
    ui.healthMem.hidden = true;
  } else {
    ui.healthMem.hidden = false;
    const pct = Math.max(0, Math.min(100, device.memory_pct));
    ui.valMem.textContent = dimmed ? '–' : `${pct.toFixed(pct < 10 ? 1 : 0)}%`;
    ui.barMem.style.width = dimmed ? '0%' : `${pct}%`;
    ui.healthMem.classList.toggle('warn', pct >= 85 && pct < 95);
    ui.healthMem.classList.toggle('hot', pct >= 95);
  }

  // Temperature
  if (device.temp_c === null || device.temp_c === undefined) {
    ui.healthTemp.hidden = true;
  } else {
    ui.healthTemp.hidden = false;
    ui.valTemp.textContent = dimmed ? '–' : `${Math.round(device.temp_c)}°C`;
    ui.healthTemp.classList.toggle('warn', device.temp_c >= 60 && device.temp_c < 75);
    ui.healthTemp.classList.toggle('hot', device.temp_c >= 75);
  }

  // Fan
  if (device.fan_rpm === null || device.fan_rpm === undefined) {
    ui.healthFan.hidden = true;
  } else {
    ui.healthFan.hidden = false;
    ui.valFan.textContent = dimmed ? '–' : `${device.fan_rpm} RPM`;
  }

  // Uptime
  if (!device.uptime_s || device.uptime_s <= 0) {
    ui.healthUptime.hidden = true;
  } else {
    ui.healthUptime.hidden = false;
    ui.valUptime.textContent = dimmed ? '–' : formatUptime(device.uptime_s);
  }
}

function renderDetail(p, lagMap, lagIds, dimmed) {
  const st = portState(p);
  ui.detailKind.textContent = p.kind === 'sfp' ? 'SFP+' : p.kind === 'lag' ? 'LACP' : 'RJ45';
  ui.detailTitle.textContent = p.name;
  ui.detailAlias.textContent = p.alias || '';

  if (p.lag && lagMap.has(p.lag)) {
    const lg = lagMap.get(p.lag);
    ui.detailLagBtn.hidden = false;
    ui.detailLagBtn.dataset.lagId = String(lg.id);
    ui.detailLagBtn.textContent = `Group ${lg.name}`;
    ui.detailLagBtn.style.borderColor = lagColor(lg.id, lagIds);
    ui.detailLagBtn.style.color = lagColor(lg.id, lagIds);
  } else {
    ui.detailLagBtn.hidden = true;
  }

  ui.detailStatus.className = `detail-status-pill ${st}`;
  ui.detailStatus.textContent = !p.admin_up
    ? 'Disabled'
    : !p.up
      ? 'No link'
      : isSlowRJ45(p)
        ? `Link up · ${formatSpeed(p.speed_mbps)} (<1G)`
        : 'Link up';

  ui.detailSpeed.textContent = p.up ? `Speed ${formatSpeed(p.speed_mbps)}` : 'Speed –';

  ui.detailErrors.textContent = p.errors_hour > 0
    ? `Errors ${formatCount(p.errors)} (${p.errors_hour} / 1h)`
    : `Errors ${formatCount(p.errors)}`;
  ui.detailErrors.classList.toggle('fault-active', p.errors_hour > 0);

  ui.detailDiscards.textContent = p.discards_hour > 0
    ? `Discards ${formatCount(p.discards)} (${p.discards_hour} / 1h)`
    : `Discards ${formatCount(p.discards)}`;
  ui.detailDiscards.classList.toggle('fault-active', p.discards_hour > 0);

  ui.detailRx.textContent = dimmed ? '–' : formatBps(p.rx_bps);
  ui.detailTx.textContent = dimmed ? '–' : formatBps(p.tx_bps);
}

function renderLAGs(ports, lagIds, dimmed) {
  const lags = ports.filter((p) => p.kind === 'lag').sort((a, b) => a.id - b.id);
  if (lags.length === 0) {
    ui.lagSection.hidden = true;
    return;
  }
  ui.lagSection.hidden = false;

  const byId = new Map(ports.map((p) => [p.id, p]));
  const alive = new Set();

  for (const lag of lags) {
    alive.add(lag.id);
    const color = lagColor(lag.id, lagIds);
    const members = (lag.members || []).map((id) => byId.get(id)).filter(Boolean);
    const upMembers = members.filter((m) => m.up);
    const degraded = members.length === 0 || upMembers.length < members.length || !lag.up;

    let refs = app.lagNodes.get(lag.id);
    if (!refs) {
      refs = createLagCard(lag.id);
      app.lagNodes.set(lag.id, refs);
      ui.lagGrid.appendChild(refs.card);
    }

    refs.card.style.borderLeftColor = color;
    refs.card.classList.toggle('degraded', degraded);
    refs.card.classList.toggle('selected', lag.id === app.selectedId);

    refs.name.textContent = lag.name;
    refs.name.style.color = color;
    refs.alias.textContent = lag.alias || '';

    refs.state.className = `lag-state ${degraded ? 'degraded' : 'ok'}`;
    if (degraded) {
      const downCount = members.length - upMembers.length;
      refs.state.textContent = downCount > 0 ? `Degraded · ${downCount} down` : 'Degraded';
    } else {
      refs.state.textContent = `${upMembers.length}/${members.length} up`;
    }

    refs.totalRx.textContent = `RX ${dimmed ? '–' : formatBps(lag.rx_bps)}`;
    refs.totalTx.textContent = `TX ${dimmed ? '–' : formatBps(lag.tx_bps)}`;
    refs.totalSpd.textContent = lag.up ? formatSpeed(lag.speed_mbps) : '–';

    // Compute share of member traffic
    const sumRx = members.reduce((acc, m) => acc + (m.rx_bps || 0), 0);
    const sumTx = members.reduce((acc, m) => acc + (m.tx_bps || 0), 0);
    // A share of a total that is not complete would be false.
    const complete = !dimmed && upMembers.every((m) => m.rx_bps !== null && m.tx_bps !== null);

    // Sync member rows incrementally
    const memKey = members.map((m) => m.id).join(',');
    if (refs.memKey !== memKey) {
      refs.memKey = memKey;
      refs.membersBox.textContent = '';
      refs.memberRefs = new Map();
      for (const m of members) {
        const mr = createLagMemberRow(m.id);
        refs.memberRefs.set(m.id, mr);
        refs.membersBox.appendChild(mr.row);
      }
    }

    for (const m of members) {
      const mr = refs.memberRefs.get(m.id);
      if (!mr) continue;
      const st = portState(m);
      mr.dot.className = `lag-mem-dot ${st}`;
      mr.label.textContent = m.name;
      if (!m.up) {
        mr.rxFill.style.width = '0%';
        mr.txFill.style.width = '0%';
        mr.pct.className = 'lag-mem-pct down';
        mr.pct.textContent = m.admin_up ? 'DOWN' : 'OFF';
      } else {
        const rxPct = complete && sumRx > 0 ? Math.round((m.rx_bps / sumRx) * 100) : 0;
        const txPct = complete && sumTx > 0 ? Math.round((m.tx_bps / sumTx) * 100) : 0;
        mr.rxFill.style.width = `${rxPct}%`;
        mr.txFill.style.width = `${txPct}%`;
        mr.pct.className = 'lag-mem-pct';
        mr.pct.textContent = complete ? `${rxPct}% / ${txPct}%` : '–';
      }
    }
  }

  // Remove stale cards
  for (const [id, refs] of app.lagNodes.entries()) {
    if (!alive.has(id)) {
      refs.card.remove();
      app.lagNodes.delete(id);
    }
  }
}

function createLagCard(id) {
  const card = document.createElement('div');
  card.className = 'lag-card';
  card.tabIndex = 0;
  card.setAttribute('role', 'button');
  card.addEventListener('click', () => selectPort(id, true));
  card.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      selectPort(id, true);
    }
  });

  const top = document.createElement('div');
  top.className = 'lag-top';
  const ident = document.createElement('div');
  ident.className = 'lag-ident';
  const name = document.createElement('span');
  name.className = 'lag-name';
  const alias = document.createElement('span');
  alias.className = 'lag-alias';
  ident.append(name, alias);
  const state = document.createElement('span');
  state.className = 'lag-state';
  top.append(ident, state);

  const totals = document.createElement('div');
  totals.className = 'lag-totals';
  const totalRx = document.createElement('span');
  totalRx.className = 'lag-total-rx';
  const totalTx = document.createElement('span');
  totalTx.className = 'lag-total-tx';
  const totalSpd = document.createElement('span');
  totalSpd.className = 'lag-total-spd';
  totals.append(totalRx, totalTx, totalSpd);

  const membersBox = document.createElement('div');
  membersBox.className = 'lag-members';

  card.append(top, totals, membersBox);
  return { card, name, alias, state, totalRx, totalTx, totalSpd, membersBox, memKey: '', memberRefs: new Map() };
}

function createLagMemberRow() {
  const row = document.createElement('div');
  row.className = 'lag-member';

  const nameWrap = document.createElement('span');
  nameWrap.className = 'lag-mem-name';
  const dot = document.createElement('span');
  dot.className = 'lag-mem-dot';
  const label = document.createElement('span');
  nameWrap.append(dot, label);

  const bars = document.createElement('div');
  bars.className = 'lag-split-bars';
  const rxTrack = document.createElement('div');
  rxTrack.className = 'lag-split-track';
  const rxFill = document.createElement('div');
  rxFill.className = 'lag-split-fill-rx';
  rxTrack.appendChild(rxFill);
  const txTrack = document.createElement('div');
  txTrack.className = 'lag-split-track';
  const txFill = document.createElement('div');
  txFill.className = 'lag-split-fill-tx';
  txTrack.appendChild(txFill);
  bars.append(rxTrack, txTrack);

  const pct = document.createElement('span');
  pct.className = 'lag-mem-pct';

  row.append(nameWrap, bars, pct);
  return { row, dot, label, rxFill, txFill, pct };
}

function renderTable(ports, lagMap, lagIds, dimmed) {
  const physical = ports.filter((p) => p.kind !== 'lag');
  const activeCount = physical.filter((p) => p.up).length;
  const visible = app.showFree ? physical.slice() : physical.filter((p) => p.up);

  ui.portsCount.textContent = app.showFree
    ? `${activeCount} active · ${physical.length} total`
    : `${activeCount} active`;

  if (app.sortMode === 'traffic') {
    visible.sort((a, b) => {
      if (a.up !== b.up) return a.up ? -1 : 1;
      const ta = (a.rx_bps || 0) + (a.tx_bps || 0);
      const tb = (b.rx_bps || 0) + (b.tx_bps || 0);
      if (tb !== ta) return tb - ta;
      return a.id - b.id;
    });
  } else {
    visible.sort((a, b) => a.id - b.id);
  }

  ui.portsEmpty.hidden = visible.length > 0;
  const visibleIds = new Set(visible.map((p) => p.id));

  // Remove hidden rows from DOM (keep spark buffers for instant return!)
  for (const [id, refs] of app.rowNodes.entries()) {
    if (!visibleIds.has(id)) {
      refs.tr.remove();
      app.rowNodes.delete(id);
    }
  }

  // Upsert rows in exact sorted order without tearing down existing nodes
  let cursor = ui.portsBody.firstChild;
  for (const p of visible) {
    let refs = app.rowNodes.get(p.id);
    if (!refs) {
      refs = createPortRow(p.id);
      app.rowNodes.set(p.id, refs);
    }
    updatePortRow(refs, p, lagMap, lagIds, dimmed);

    if (refs.tr !== cursor) {
      ui.portsBody.insertBefore(refs.tr, cursor);
    } else {
      cursor = cursor.nextSibling;
    }
  }
}

function createPortRow(id) {
  const tr = document.createElement('tr');
  tr.className = 'port-row';
  tr.tabIndex = 0;
  tr.dataset.id = String(id);
  tr.addEventListener('click', () => selectPort(id, true));
  tr.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      selectPort(id, true);
    }
  });

  // Port
  const tdPort = document.createElement('td');
  tdPort.className = 'td-port';
  const portMain = document.createElement('div');
  portMain.className = 'port-cell-main';
  const dot = document.createElement('span');
  dot.className = 'state-dot';
  const name = document.createElement('span');
  const slowChip = document.createElement('span');
  slowChip.className = 'chip-mini chip-slow';
  slowChip.hidden = true;
  const lagChip = document.createElement('span');
  lagChip.className = 'chip-mini chip-lag';
  lagChip.hidden = true;
  portMain.append(dot, name, slowChip, lagChip);
  tdPort.appendChild(portMain);

  // Alias
  const tdAlias = document.createElement('td');
  tdAlias.className = 'td-alias';
  const alias = document.createElement('span');
  alias.className = 'alias-text';
  tdAlias.appendChild(alias);

  // Speed
  const tdSpeed = document.createElement('td');
  tdSpeed.className = 'td-speed';
  const speed = document.createElement('span');
  speed.className = 'speed-val';
  tdSpeed.appendChild(speed);

  // RX
  const tdRx = document.createElement('td');
  tdRx.className = 'td-rx';
  const rxCell = document.createElement('div');
  rxCell.className = 'rate-cell';
  const rxText = document.createElement('span');
  rxText.className = 'rate-text rx';
  const rxTrack = document.createElement('div');
  rxTrack.className = 'rate-bar rx';
  const rxFill = document.createElement('span');
  rxTrack.appendChild(rxFill);
  rxCell.append(rxText, rxTrack);
  tdRx.appendChild(rxCell);

  // TX
  const tdTx = document.createElement('td');
  tdTx.className = 'td-tx';
  const txCell = document.createElement('div');
  txCell.className = 'rate-cell';
  const txText = document.createElement('span');
  txText.className = 'rate-text tx';
  const txTrack = document.createElement('div');
  txTrack.className = 'rate-bar tx';
  const txFill = document.createElement('span');
  txTrack.appendChild(txFill);
  txCell.append(txText, txTrack);
  tdTx.appendChild(txCell);

  // Sparkline
  const tdSpark = document.createElement('td');
  tdSpark.className = 'td-spark';
  const canvas = document.createElement('canvas');
  canvas.className = 'spark-canvas';
  canvas.setAttribute('aria-hidden', 'true');
  tdSpark.appendChild(canvas);

  // Errors
  const tdErr = document.createElement('td');
  tdErr.className = 'td-err';
  const errWrap = document.createElement('div');
  errWrap.className = 'fault-cell';
  const errTotal = document.createElement('span');
  const errHour = document.createElement('span');
  errHour.className = 'fault-hour-badge';
  errHour.hidden = true;
  errWrap.append(errTotal, errHour);
  tdErr.appendChild(errWrap);

  // Discards
  const tdDisc = document.createElement('td');
  tdDisc.className = 'td-disc';
  const discWrap = document.createElement('div');
  discWrap.className = 'fault-cell';
  const discTotal = document.createElement('span');
  const discHour = document.createElement('span');
  discHour.className = 'fault-hour-badge';
  discHour.hidden = true;
  discWrap.append(discTotal, discHour);
  tdDisc.appendChild(discWrap);

  tr.append(tdPort, tdAlias, tdSpeed, tdRx, tdTx, tdSpark, tdErr, tdDisc);
  return {
    tr,
    dot,
    name,
    slowChip,
    lagChip,
    alias,
    speed,
    rxText,
    rxFill,
    txText,
    txFill,
    canvas,
    errTotal,
    errHour,
    discTotal,
    discHour,
  };
}

function updatePortRow(refs, p, lagMap, lagIds, dimmed) {
  const st = portState(p);
  refs.tr.classList.toggle('selected', p.id === app.selectedId);
  refs.tr.classList.toggle('row-inactive', !p.up);
  refs.dot.className = `state-dot ${st}`;
  refs.name.textContent = p.name;

  if (isSlowRJ45(p)) {
    refs.slowChip.hidden = false;
    refs.slowChip.textContent = formatSpeed(p.speed_mbps);
  } else {
    refs.slowChip.hidden = true;
  }

  if (p.lag && lagMap.has(p.lag)) {
    const lg = lagMap.get(p.lag);
    refs.lagChip.hidden = false;
    refs.lagChip.textContent = lg.name;
    refs.lagChip.style.color = lagColor(lg.id, lagIds);
  } else {
    refs.lagChip.hidden = true;
  }

  refs.alias.textContent = p.alias || (!p.admin_up ? 'Disabled' : !p.up ? '—' : '');
  refs.alias.title = p.alias || '';

  refs.speed.textContent = p.up ? formatSpeed(p.speed_mbps) : '–';
  refs.speed.className = `speed-val ${!p.up ? 'off' : isSlowRJ45(p) ? 'slow' : ''}`;

  const showRx = !dimmed && p.rx_bps !== null && p.rx_bps !== undefined;
  const showTx = !dimmed && p.tx_bps !== null && p.tx_bps !== undefined;
  refs.rxText.textContent = showRx ? formatBps(p.rx_bps) : '–';
  refs.rxText.className = `rate-text ${showRx ? 'rx' : 'muted'}`;
  refs.rxFill.style.width = showRx ? `${(loadRatio(p.rx_bps, p.speed_mbps) * 100).toFixed(1)}%` : '0%';

  refs.txText.textContent = showTx ? formatBps(p.tx_bps) : '–';
  refs.txText.className = `rate-text ${showTx ? 'tx' : 'muted'}`;
  refs.txFill.style.width = showTx ? `${(loadRatio(p.tx_bps, p.speed_mbps) * 100).toFixed(1)}%` : '0%';

  if (!document.hidden) {
    drawSpark(refs.canvas, app.sparks.get(p.id), p.speed_mbps, dimmed || !p.up);
  }

  refs.errTotal.textContent = formatCount(p.errors);
  if (p.errors_hour > 0) {
    refs.errHour.hidden = false;
    refs.errHour.textContent = `+${formatCount(p.errors_hour)}/1h`;
  } else {
    refs.errHour.hidden = true;
  }

  refs.discTotal.textContent = formatCount(p.discards);
  if (p.discards_hour > 0) {
    refs.discHour.hidden = false;
    refs.discHour.textContent = `+${formatCount(p.discards_hour)}/1h`;
  } else {
    refs.discHour.hidden = true;
  }
}

function connect() {
  if (app.es) app.es.close();
  const es = new EventSource('api/events');
  app.es = es;

  es.onmessage = (event) => {
    try {
      const data = JSON.parse(event.data);
      handleState(data);
    } catch {
      // Ignore malformed frame safely
    }
  };

  es.onerror = () => {
    app.connected = false;
    renderAll();
    // EventSource auto-reconnects unless the browser closed it permanently.
    if (es.readyState === EventSource.CLOSED) {
      setTimeout(() => {
        if (app.es === es) connect();
      }, 3000);
    }
  };
}

// The server sends something every 15 s at most: a longer silence is a broken connection the browser did not notice.
setInterval(() => {
  if (!app.connected || Date.now() - app.lastMessage < 40000) return;
  app.connected = false;
  renderAll();
  connect();
}, 5000);

connect();
