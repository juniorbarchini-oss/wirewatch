/* Port data usage view (bytes today, this month, last month).
   Totals sum physical ports only so LACP groups and members are never double-counted.
   Direction: RX = into switch (device upload), TX = out to device (device download). */

import { formatBytes, formatDayISO, lagColor } from './format.js';

export function renderUsageView({
  usageData,
  ports,
  lagIds,
  sortMode,
  summaryEl,
  sinceEl,
  tbody,
  emptyEl,
  onSelectPort,
}) {
  const byId = new Map((usageData?.ports || []).map((u) => [u.id, u]));
  const physical = (ports || []).filter((p) => p.kind !== 'lag');
  const lags = (ports || []).filter((p) => p.kind === 'lag').sort((a, b) => a.id - b.id);

  sinceEl.textContent = usageData?.since
    ? `Counting since ${formatDayISO(usageData.since)}`
    : 'No usage recorded yet';

  // Compute totals across PHYSICAL ports only (no LACP double-counting!)
  const totals = {
    today: { rx: 0, tx: 0 },
    month: { rx: 0, tx: 0 },
    last_month: { rx: 0, tx: 0 },
  };
  for (const p of physical) {
    const u = byId.get(p.id);
    if (!u) continue;
    totals.today.rx += u.today?.rx || 0;
    totals.today.tx += u.today?.tx || 0;
    totals.month.rx += u.month?.rx || 0;
    totals.month.tx += u.month?.tx || 0;
    totals.last_month.rx += u.last_month?.rx || 0;
    totals.last_month.tx += u.last_month?.tx || 0;
  }

  summaryEl.textContent = '';
  for (const [label, bucket] of [
    ['Today', totals.today],
    ['This Month', totals.month],
    ['Last Month', totals.last_month],
  ]) {
    const card = document.createElement('div');
    card.className = 'usage-total-card';
    const lbl = document.createElement('span');
    lbl.className = 'stat-label';
    lbl.textContent = `${label} · all ports`;
    const big = document.createElement('span');
    big.className = 'usage-total-sum mono';
    big.textContent = formatBytes(bucket.rx + bucket.tx);
    const split = document.createElement('div');
    split.className = 'usage-total-split mono';
    const dn = document.createElement('span');
    dn.className = 'u-tx';
    dn.textContent = `↓ ${formatBytes(bucket.tx)}`;
    const up = document.createElement('span');
    up.className = 'u-rx';
    up.textContent = `↑ ${formatBytes(bucket.rx)}`;
    split.append(dn, up);
    card.append(lbl, big, split);
    summaryEl.appendChild(card);
  }

  const metric = (p) => {
    const u = byId.get(p.id);
    if (!u) return 0;
    if (sortMode === 'today') return (u.today?.rx || 0) + (u.today?.tx || 0);
    if (sortMode === 'last_month') return (u.last_month?.rx || 0) + (u.last_month?.tx || 0);
    return (u.month?.rx || 0) + (u.month?.tx || 0);
  };

  const rows = physical.filter((p) => p.up || metric(p) > 0);
  if (sortMode === 'port') {
    rows.sort((a, b) => a.id - b.id);
  } else {
    rows.sort((a, b) => metric(b) - metric(a) || a.id - b.id);
  }

  tbody.textContent = '';
  emptyEl.hidden = rows.length > 0 || lags.length > 0;
  if (rows.length === 0 && lags.length === 0) return;

  const lagMap = new Map(lags.map((l) => [l.id, l]));

  for (const p of rows) {
    tbody.appendChild(buildUsageRow(p, byId.get(p.id), lagMap, lagIds, false, onSelectPort));
  }

  if (lags.length > 0) {
    const divRow = document.createElement('tr');
    divRow.className = 'usage-divider-row';
    const td = document.createElement('td');
    td.colSpan = 5;
    td.textContent = 'LACP groups (aggregate — excluded from totals above)';
    divRow.appendChild(td);
    tbody.appendChild(divRow);

    for (const lg of lags) {
      tbody.appendChild(buildUsageRow(lg, byId.get(lg.id), lagMap, lagIds, true, onSelectPort));
    }
  }
}

function buildUsageRow(p, u, lagMap, lagIds, isLag, onSelectPort) {
  const tr = document.createElement('tr');
  tr.className = `usage-row${isLag ? ' is-lag' : ''}`;
  tr.tabIndex = 0;
  tr.addEventListener('click', () => onSelectPort(p.id));
  tr.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onSelectPort(p.id);
    }
  });

  const tdPort = document.createElement('td');
  tdPort.className = 'td-u-port';
  const main = document.createElement('div');
  main.className = 'port-cell-main';
  const name = document.createElement('span');
  name.textContent = p.name;
  main.appendChild(name);
  if (isLag) {
    const chip = document.createElement('span');
    chip.className = 'chip-mini chip-lag';
    chip.style.color = lagColor(p.id, lagIds);
    chip.textContent = 'LACP';
    main.appendChild(chip);
  } else if (p.lag && lagMap.has(p.lag)) {
    const lg = lagMap.get(p.lag);
    const chip = document.createElement('span');
    chip.className = 'chip-mini chip-lag';
    chip.style.color = lagColor(lg.id, lagIds);
    chip.textContent = lg.name;
    main.appendChild(chip);
  }
  tdPort.appendChild(main);

  const tdAlias = document.createElement('td');
  tdAlias.className = 'td-u-alias';
  tdAlias.textContent = p.alias || '–';

  tr.append(
    tdPort,
    tdAlias,
    buildBucketCell(u?.today, 'Today'),
    buildBucketCell(u?.month, 'This month'),
    buildBucketCell(u?.last_month, 'Last month'),
  );
  return tr;
}

function buildBucketCell(bucket, label) {
  const td = document.createElement('td');
  td.className = 'td-u-bucket';
  td.dataset.label = label;
  const rx = bucket?.rx || 0;
  const tx = bucket?.tx || 0;
  const box = document.createElement('div');
  box.className = 'usage-cell mono';
  const dn = document.createElement('span');
  dn.className = tx > 0 ? 'u-tx' : 'u-zero';
  dn.textContent = `↓ ${formatBytes(tx)}`;
  const up = document.createElement('span');
  up.className = rx > 0 ? 'u-rx' : 'u-zero';
  up.textContent = `↑ ${formatBytes(rx)}`;
  box.append(dn, up);
  td.appendChild(box);
  return td;
}
