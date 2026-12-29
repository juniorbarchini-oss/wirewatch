/* SVG Switch Front Panel renderer (incremental updates, zero innerHTML).
   Layout: odd RJ45 ports on top row (1,3..23), even on bottom (2,4..24),
   followed by a divider and SFP+ cages stacked on the right. */

import { formatBps, formatSpeed, isSlowRJ45, lagColor, portState } from './format.js';

const SVG_NS = 'http://www.w3.org/2000/svg';

const COLORS = {
  rx: '#00C8FF',
  tx: '#E87A48',
  up: '#00E599',
  slow: '#F5B742',
  down: '#263241',
  disabled: '#6b3b42',
  fault: '#ff6b63',
};

function svgEl(tag, attrs) {
  const el = document.createElementNS(SVG_NS, tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      el.setAttribute(k, String(v));
    }
  }
  return el;
}

export class SwitchFaceplate {
  constructor(mount, tooltipEl, onSelect) {
    this.mount = mount;
    this.tooltipEl = tooltipEl;
    this.onSelect = onSelect;
    this.layoutKey = '';
    this.svg = null;
    this.nodes = new Map(); // portId -> refs
    this.portsById = new Map();
    this.lagById = new Map();
    this.lagIds = [];
    this.selectedId = null;
    this.hoveredId = null;
    this.dimmed = false;
    this.activeLagHighlight = 0;
  }

  update(ports, { selectedId, dimmed, deviceName }) {
    this.selectedId = selectedId;
    this.dimmed = dimmed;

    const rj45 = ports.filter((p) => p.kind === 'rj45').sort((a, b) => a.number - b.number);
    const sfp = ports.filter((p) => p.kind === 'sfp').sort((a, b) => a.number - b.number);
    const lags = ports.filter((p) => p.kind === 'lag').sort((a, b) => a.id - b.id);

    this.portsById.clear();
    this.lagById.clear();
    for (const p of ports) this.portsById.set(p.id, p);
    for (const l of lags) this.lagById.set(l.id, l);
    this.lagIds = lags.map((l) => l.id);

    const key = [
      rj45.map((p) => p.id).join(','),
      sfp.map((p) => p.id).join(','),
      lags.map((l) => `${l.id}:${(l.members || []).join('.')}`).join(','),
    ].join('|');

    if (key !== this.layoutKey || !this.svg) {
      this.layoutKey = key;
      this.build(rj45, sfp, lags, deviceName);
    } else if (this.chassisLabel) {
      this.chassisLabel.textContent = deviceName || 'Switch';
    }
    if (this.chassisDot) {
      this.chassisDot.setAttribute('fill', dimmed ? COLORS.fault : COLORS.up);
    }

    const activePort = this.selectedId != null ? this.portsById.get(this.selectedId) : null;
    this.activeLagHighlight = activePort
      ? activePort.kind === 'lag'
        ? activePort.id
        : activePort.lag || 0
      : 0;

    for (const p of [...rj45, ...sfp]) {
      this.updatePort(p);
    }

    if (this.hoveredId != null) {
      const hp = this.portsById.get(this.hoveredId);
      if (hp) this.fillTooltip(hp);
    }
  }

  build(rj45, sfp, lags, deviceName) {
    this.mount.textContent = '';
    this.nodes.clear();

    if (rj45.length === 0 && sfp.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'faceplate-empty';
      empty.textContent = 'Waiting for port inventory from switch…';
      this.mount.appendChild(empty);
      this.svg = null;
      return;
    }

    const odd = rj45.filter((p) => p.number % 2 === 1);
    const even = rj45.filter((p) => p.number % 2 === 0);
    const cols = Math.max(odd.length, even.length, 1);

    const earW = 28;
    const padX = 24;
    const portW = 46;
    const portH = 44;
    const colGap = 10;
    const bankExtra = 10; // subtle grouping every 4 columns
    const rowGap = 18;
    const topY = 52;
    const botY = topY + portH + rowGap;

    const colX = (colIdx) => {
      const banks = Math.floor(colIdx / 4);
      return earW + padX + colIdx * (portW + colGap) + banks * bankExtra;
    };

    const rjEndX = colX(cols - 1) + portW;
    const sfpDividerX = rjEndX + 20;
    const sfpStartX = sfpDividerX + 22;
    const sfpW = 62;
    const sfpH = 44;
    const sfpGap = 18;
    const sfpCols = Math.ceil(sfp.length / 2) || 0;
    const sfpEndX = sfpCols > 0 ? sfpStartX + sfpCols * sfpW + Math.max(0, sfpCols - 1) * 12 : rjEndX;
    const totalW = sfpEndX + padX + earW;
    const totalH = botY + portH + 46;

    const svg = svgEl('svg', {
      viewBox: `0 0 ${totalW} ${totalH}`,
      class: 'faceplate-svg',
      role: 'group',
      'aria-label': `Front panel of ${deviceName || 'switch'}`,
    });

    // Defs for brushed metal gradient & disabled hatch
    const defs = svgEl('defs');
    const bodyGrad = svgEl('linearGradient', { id: 'ww-chassis-grad', x1: '0', y1: '0', x2: '0', y2: '1' });
    bodyGrad.appendChild(svgEl('stop', { offset: '0%', 'stop-color': '#18212d' }));
    bodyGrad.appendChild(svgEl('stop', { offset: '18%', 'stop-color': '#121922' }));
    bodyGrad.appendChild(svgEl('stop', { offset: '100%', 'stop-color': '#0b1016' }));
    defs.appendChild(bodyGrad);

    const hatch = svgEl('pattern', {
      id: 'ww-disabled-hatch',
      width: '6',
      height: '6',
      patternUnits: 'userSpaceOnUse',
      patternTransform: 'rotate(45)',
    });
    hatch.appendChild(svgEl('rect', { width: '6', height: '6', fill: '#121014' }));
    hatch.appendChild(svgEl('line', { x1: '0', y1: '0', x2: '0', y2: '6', stroke: '#4a2930', 'stroke-width': '2' }));
    defs.appendChild(hatch);

    svg.appendChild(defs);

    // Rack ears
    for (const ex of [0, totalW - earW]) {
      const ear = svgEl('g', { class: 'fp-ear' });
      ear.appendChild(svgEl('rect', {
        x: ex + 2,
        y: 8,
        width: earW - 4,
        height: totalH - 16,
        rx: 4,
        fill: '#0e141c',
        stroke: '#263241',
        'stroke-width': 1,
      }));
      // Two elongated rack screw slots
      for (const sy of [34, totalH - 46]) {
        ear.appendChild(svgEl('rect', {
          x: ex + 8,
          y: sy,
          width: earW - 16,
          height: 12,
          rx: 6,
          fill: '#05070a',
          stroke: '#1e2937',
          'stroke-width': 1,
        }));
      }
      svg.appendChild(ear);
    }

    // Main chassis body
    svg.appendChild(svgEl('rect', {
      x: earW,
      y: 4,
      width: totalW - earW * 2,
      height: totalH - 8,
      rx: 6,
      fill: 'url(#ww-chassis-grad)',
      stroke: '#273445',
      'stroke-width': 1.25,
    }));

    // Top inner bezel sheen
    svg.appendChild(svgEl('line', {
      x1: earW + 8,
      y1: 5.5,
      x2: totalW - earW - 8,
      y2: 5.5,
      stroke: 'rgba(255,255,255,0.08)',
      'stroke-width': 1,
    }));

    // Silkscreen header strip
    const silkY = 24;
    this.chassisDot = svgEl('circle', { cx: earW + padX + 4, cy: silkY - 4, r: 3.5, fill: '#00E599' });
    svg.appendChild(this.chassisDot);
    this.chassisLabel = svgEl('text', {
      x: earW + padX + 15,
      y: silkY,
      class: 'fp-silk-title',
    });
    this.chassisLabel.textContent = deviceName || 'Switch';
    svg.appendChild(this.chassisLabel);

    const bankLabel = svgEl('text', {
      x: rjEndX,
      y: silkY,
      'text-anchor': 'end',
      class: 'fp-silk-sub',
    });
    bankLabel.textContent = `${rj45.length}× 1G BASE-T`;
    svg.appendChild(bankLabel);

    // Subtle bank divider lines every 4 columns
    for (let c = 4; c < cols; c += 4) {
      const lx = colX(c) - colGap - bankExtra / 2 + 5;
      svg.appendChild(svgEl('line', {
        x1: lx,
        y1: topY - 12,
        x2: lx,
        y2: botY + portH + 12,
        stroke: 'rgba(139,155,180,0.12)',
        'stroke-width': 1,
        'stroke-dasharray': '2 3',
      }));
    }

    // Track port coordinates for LAG brackets
    const coords = new Map();

    // Draw odd row (top) & even row (bottom)
    odd.forEach((p, idx) => {
      const x = colX(idx);
      coords.set(p.id, { x, y: topY, w: portW, h: portH, row: 'top', col: idx });
      svg.appendChild(this.createRJ45Port(p, x, topY, portW, portH, 'top'));
    });

    even.forEach((p, idx) => {
      const x = colX(idx);
      coords.set(p.id, { x, y: botY, w: portW, h: portH, row: 'bot', col: idx });
      svg.appendChild(this.createRJ45Port(p, x, botY, portW, portH, 'bot'));
    });

    // Draw LACP brackets connecting group members
    const bracketLayer = svgEl('g', { class: 'fp-lag-layer' });
    for (const lag of lags) {
      const color = lagColor(lag.id, this.lagIds);
      const members = (lag.members || [])
        .map((id) => ({ id, c: coords.get(id) }))
        .filter((m) => m.c);
      if (members.length === 0) continue;

      const rows = new Set(members.map((m) => m.c.row));
      if (rows.size === 1) {
        const isTop = members[0].c.row === 'top';
        const minX = Math.min(...members.map((m) => m.c.x)) + 2;
        const maxX = Math.max(...members.map((m) => m.c.x + m.c.w)) - 2;
        const midX = (minX + maxX) / 2;
        const by = isTop ? topY - 19 : botY + portH + 20;
        const tickY = isTop ? by + 5 : by - 5;

        const g = svgEl('g', { class: 'fp-lag-bracket', 'data-lag': lag.id });
        const d = `M${minX} ${tickY} L${minX} ${by} L${maxX} ${by} L${maxX} ${tickY}`;
        g.appendChild(svgEl('path', {
          d,
          fill: 'none',
          stroke: color,
          'stroke-width': 1.8,
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          opacity: '0.85',
        }));

        const pillW = Math.max(28, lag.name.length * 7 + 8);
        const pillY = isTop ? by - 11 : by - 1;
        g.appendChild(svgEl('rect', {
          x: midX - pillW / 2,
          y: pillY,
          width: pillW,
          height: 12,
          rx: 3,
          fill: '#0b1016',
          stroke: color,
          'stroke-width': 1,
        }));
        const lbl = svgEl('text', {
          x: midX,
          y: pillY + 9,
          'text-anchor': 'middle',
          fill: color,
          class: 'fp-lag-text',
        });
        lbl.textContent = lag.name;
        g.appendChild(lbl);
        bracketLayer.appendChild(g);
      } else {
        // Mixed rows or SFP+ members: draw small colored tag on each member
        for (const m of members) {
          const isTop = m.c.row === 'top';
          const tagY = isTop ? m.c.y - 21 : m.c.y + m.c.h + 13;
          const lbl = svgEl('text', {
            x: m.c.x + m.c.w / 2,
            y: tagY + 8,
            'text-anchor': 'middle',
            fill: color,
            class: 'fp-lag-text',
          });
          lbl.textContent = lag.name;
          bracketLayer.appendChild(lbl);
        }
      }
    }
    svg.appendChild(bracketLayer);

    // SFP+ Section
    if (sfp.length > 0) {
      svg.appendChild(svgEl('line', {
        x1: sfpDividerX,
        y1: 22,
        x2: sfpDividerX,
        y2: totalH - 22,
        stroke: '#253140',
        'stroke-width': 1,
      }));
      const sfpTitle = svgEl('text', {
        x: sfpStartX + (sfpEndX - sfpStartX) / 2,
        y: silkY,
        'text-anchor': 'middle',
        class: 'fp-silk-sub',
      });
      sfpTitle.textContent = '10G SFP+';
      svg.appendChild(sfpTitle);

      sfp.forEach((p, idx) => {
        const col = Math.floor(idx / 2);
        const row = idx % 2;
        const x = sfpStartX + col * (sfpW + 12);
        const y = row === 0 ? topY : topY + sfpH + sfpGap;
        svg.appendChild(this.createSFPPort(p, x, y, sfpW, sfpH, row === 0 ? 'top' : 'bot'));
      });
    }

    this.mount.appendChild(svg);
    this.svg = svg;
  }

  createRJ45Port(port, x, y, w, h, row) {
    const g = svgEl('g', {
      class: 'fp-port',
      tabindex: '0',
      role: 'button',
      'data-id': port.id,
      transform: `translate(${x} ${y})`,
    });

    const selRing = svgEl('rect', {
      class: 'fp-sel-ring',
      x: -3,
      y: -3,
      width: w + 6,
      height: h + 6,
      rx: 6,
      fill: 'none',
      stroke: '#00C8FF',
      'stroke-width': 1.8,
      opacity: '0',
    });
    g.appendChild(selRing);

    const frame = svgEl('rect', {
      class: 'fp-frame',
      x: 0,
      y: 0,
      width: w,
      height: h,
      rx: 4,
      fill: '#0a0f15',
      stroke: '#263241',
      'stroke-width': 1.3,
    });
    g.appendChild(frame);

    // Subtle RJ45 notch silhouette (top row latch on bottom, bottom row inverted like real switch)
    const latchX = w / 2 - 7;
    const latchY = row === 'top' ? h - 7 : 3;
    g.appendChild(svgEl('rect', {
      x: latchX,
      y: latchY,
      width: 14,
      height: 4,
      rx: 1,
      fill: 'rgba(139,155,180,0.16)',
    }));

    // Live split load bars (RX cyan left, TX amber right) inside the jack bay
    const barAreaY = row === 'top' ? 11 : 12;
    const barAreaH = 22;
    const barW = 11;
    const rxBg = svgEl('rect', { x: 9, y: barAreaY, width: barW, height: barAreaH, rx: 1.5, fill: 'rgba(0,200,255,0.06)' });
    const txBg = svgEl('rect', { x: w - 9 - barW, y: barAreaY, width: barW, height: barAreaH, rx: 1.5, fill: 'rgba(232,122,72,0.06)' });
    const rxBar = svgEl('rect', { x: 9, y: barAreaY + barAreaH, width: barW, height: 0, rx: 1.5, fill: COLORS.rx, class: 'fp-load-bar' });
    const txBar = svgEl('rect', { x: w - 9 - barW, y: barAreaY + barAreaH, width: barW, height: 0, rx: 1.5, fill: COLORS.tx, class: 'fp-load-bar' });
    g.appendChild(rxBg);
    g.appendChild(txBg);
    g.appendChild(rxBar);
    g.appendChild(txBar);

    // Center subtle divider between RX and TX bars
    g.appendChild(svgEl('line', {
      x1: w / 2,
      y1: barAreaY + 2,
      x2: w / 2,
      y2: barAreaY + barAreaH - 2,
      stroke: 'rgba(255,255,255,0.05)',
      'stroke-width': 1,
    }));

    // Disabled X overlay
    const disabledX = svgEl('g', { class: 'fp-disabled-x', opacity: '0' });
    disabledX.appendChild(svgEl('line', { x1: 12, y1: 12, x2: w - 12, y2: h - 12, stroke: '#9f525a', 'stroke-width': 2, 'stroke-linecap': 'round' }));
    disabledX.appendChild(svgEl('line', { x1: w - 12, y1: 12, x2: 12, y2: h - 12, stroke: '#9f525a', 'stroke-width': 2, 'stroke-linecap': 'round' }));
    g.appendChild(disabledX);

    // Link LED
    const led = svgEl('circle', {
      class: 'fp-led',
      cx: 8,
      cy: row === 'top' ? 6 : h - 6,
      r: 2.6,
      fill: COLORS.down,
    });
    g.appendChild(led);

    // Fault indicator dot (top-right / bottom-right, shown only when 1h errors or discards > 0)
    const faultDot = svgEl('circle', {
      class: 'fp-fault-dot',
      cx: w - 7,
      cy: row === 'top' ? 6 : h - 6,
      r: 2.5,
      fill: COLORS.fault,
      opacity: '0',
    });
    g.appendChild(faultDot);

    // Slow speed pill (e.g. 100M on RJ45)
    const speedBadge = svgEl('text', {
      class: 'fp-speed-badge',
      x: w / 2,
      y: row === 'top' ? 8.5 : h - 3.5,
      'text-anchor': 'middle',
      fill: COLORS.slow,
    });
    g.appendChild(speedBadge);

    // LAG bottom/top accent bar
    const lagStrip = svgEl('rect', {
      class: 'fp-lag-strip',
      x: 2,
      y: row === 'top' ? -1.5 : h - 0.5,
      width: w - 4,
      height: 2,
      rx: 1,
      opacity: '0',
    });
    g.appendChild(lagStrip);

    // Silkscreen port number
    const numY = row === 'top' ? -6 : h + 13;
    const num = svgEl('text', {
      x: w / 2,
      y: numY,
      'text-anchor': 'middle',
      class: 'fp-port-num',
    });
    num.textContent = String(port.number);
    g.appendChild(num);

    const title = svgEl('title');
    g.appendChild(title);

    this.attachEvents(g, port.id);
    this.nodes.set(port.id, { g, frame, led, rxBar, txBar, barAreaY, barAreaH, disabledX, faultDot, speedBadge, lagStrip, selRing, title });
    return g;
  }

  createSFPPort(port, x, y, w, h, row) {
    const g = svgEl('g', {
      class: 'fp-port fp-port-sfp',
      tabindex: '0',
      role: 'button',
      'data-id': port.id,
      transform: `translate(${x} ${y})`,
    });

    const selRing = svgEl('rect', {
      class: 'fp-sel-ring',
      x: -3,
      y: -3,
      width: w + 6,
      height: h + 6,
      rx: 6,
      fill: 'none',
      stroke: '#00C8FF',
      'stroke-width': 1.8,
      opacity: '0',
    });
    g.appendChild(selRing);

    const frame = svgEl('rect', {
      class: 'fp-frame',
      x: 0,
      y: 0,
      width: w,
      height: h,
      rx: 4,
      fill: '#0b1017',
      stroke: '#304055',
      'stroke-width': 1.4,
    });
    g.appendChild(frame);

    // Metallic SFP inner rail
    g.appendChild(svgEl('rect', {
      x: 4,
      y: 11,
      width: w - 8,
      height: 22,
      rx: 2,
      fill: '#070b10',
      stroke: 'rgba(139,155,180,0.18)',
      'stroke-width': 1,
    }));

    const barAreaY = 13;
    const barAreaH = 18;
    const barW = 19;
    const rxBar = svgEl('rect', { x: 8, y: barAreaY + barAreaH, width: barW, height: 0, rx: 1.5, fill: COLORS.rx, class: 'fp-load-bar' });
    const txBar = svgEl('rect', { x: w - 8 - barW, y: barAreaY + barAreaH, width: barW, height: 0, rx: 1.5, fill: COLORS.tx, class: 'fp-load-bar' });
    g.appendChild(rxBar);
    g.appendChild(txBar);

    const disabledX = svgEl('g', { class: 'fp-disabled-x', opacity: '0' });
    disabledX.appendChild(svgEl('line', { x1: 18, y1: 12, x2: w - 18, y2: h - 12, stroke: '#9f525a', 'stroke-width': 2, 'stroke-linecap': 'round' }));
    disabledX.appendChild(svgEl('line', { x1: w - 18, y1: 12, x2: 18, y2: h - 12, stroke: '#9f525a', 'stroke-width': 2, 'stroke-linecap': 'round' }));
    g.appendChild(disabledX);

    const led = svgEl('circle', {
      class: 'fp-led',
      cx: 8,
      cy: row === 'top' ? 6 : h - 6,
      r: 2.6,
      fill: COLORS.down,
    });
    g.appendChild(led);

    const faultDot = svgEl('circle', {
      class: 'fp-fault-dot',
      cx: w - 8,
      cy: row === 'top' ? 6 : h - 6,
      r: 2.5,
      fill: COLORS.fault,
      opacity: '0',
    });
    g.appendChild(faultDot);

    const speedBadge = svgEl('text', {
      class: 'fp-speed-badge',
      x: w / 2,
      y: row === 'top' ? 8.5 : h - 3.5,
      'text-anchor': 'middle',
      fill: '#7de8be',
    });
    g.appendChild(speedBadge);

    const lagStrip = svgEl('rect', {
      class: 'fp-lag-strip',
      x: 2,
      y: row === 'top' ? -1.5 : h - 0.5,
      width: w - 4,
      height: 2,
      rx: 1,
      opacity: '0',
    });
    g.appendChild(lagStrip);

    const numY = row === 'top' ? -6 : h + 13;
    const num = svgEl('text', {
      x: w / 2,
      y: numY,
      'text-anchor': 'middle',
      class: 'fp-port-num',
    });
    num.textContent = `SFP+${port.number}`;
    g.appendChild(num);

    const title = svgEl('title');
    g.appendChild(title);

    this.attachEvents(g, port.id);
    this.nodes.set(port.id, { g, frame, led, rxBar, txBar, barAreaY, barAreaH, disabledX, faultDot, speedBadge, lagStrip, selRing, title });
    return g;
  }

  attachEvents(g, id) {
    g.addEventListener('click', () => this.onSelect(id));
    g.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        this.onSelect(id);
      }
    });
    g.addEventListener('pointerenter', (e) => {
      this.hoveredId = id;
      const p = this.portsById.get(id);
      if (p) this.showTooltip(p, e.clientX, e.clientY);
    });
    g.addEventListener('pointermove', (e) => {
      if (this.hoveredId === id) this.moveTooltip(e.clientX, e.clientY);
    });
    g.addEventListener('pointerleave', () => {
      if (this.hoveredId === id) {
        this.hoveredId = null;
        this.hideTooltip();
      }
    });
    g.addEventListener('focus', () => {
      const p = this.portsById.get(id);
      if (p) {
        const rect = g.getBoundingClientRect();
        this.hoveredId = id;
        this.showTooltip(p, rect.left + rect.width / 2, rect.top);
      }
    });
    g.addEventListener('blur', () => {
      if (this.hoveredId === id) {
        this.hoveredId = null;
        this.hideTooltip();
      }
    });
  }

  updatePort(p) {
    const refs = this.nodes.get(p.id);
    if (!refs) return;

    const st = portState(p);
    const isSel = p.id === this.selectedId;
    const isLagPeer = this.activeLagHighlight !== 0 && p.lag === this.activeLagHighlight;

    refs.g.dataset.state = st;
    refs.selRing.setAttribute('opacity', isSel ? '1' : isLagPeer ? '0.45' : '0');
    refs.selRing.setAttribute('stroke', isSel ? '#00C8FF' : lagColor(p.lag, this.lagIds));

    if (st === 'disabled') {
      refs.frame.setAttribute('fill', 'url(#ww-disabled-hatch)');
      refs.frame.setAttribute('stroke', '#572d34');
      refs.led.setAttribute('fill', COLORS.disabled);
      refs.disabledX.setAttribute('opacity', '1');
    } else if (st === 'down') {
      refs.frame.setAttribute('fill', '#090e14');
      refs.frame.setAttribute('stroke', '#1f2a37');
      refs.led.setAttribute('fill', COLORS.down);
      refs.disabledX.setAttribute('opacity', '0');
    } else if (st === 'slow') {
      refs.frame.setAttribute('fill', this.dimmed ? '#111418' : '#17130a');
      refs.frame.setAttribute('stroke', this.dimmed ? '#524426' : '#c9932e');
      refs.led.setAttribute('fill', this.dimmed ? '#6e5b34' : COLORS.slow);
      refs.disabledX.setAttribute('opacity', '0');
    } else {
      refs.frame.setAttribute('fill', this.dimmed ? '#0c1218' : '#0b1817');
      refs.frame.setAttribute('stroke', this.dimmed ? '#24453d' : '#1f8f69');
      refs.led.setAttribute('fill', this.dimmed ? '#2a6b55' : COLORS.up);
      refs.disabledX.setAttribute('opacity', '0');
    }

    // Load bars
    const hasSpeed = p.up && p.speed_mbps > 0 && !this.dimmed;
    const rxRatio = hasSpeed && p.rx_bps !== null ? Math.min(1, p.rx_bps / (p.speed_mbps * 1e6)) : 0;
    const txRatio = hasSpeed && p.tx_bps !== null ? Math.min(1, p.tx_bps / (p.speed_mbps * 1e6)) : 0;
    const rxH = p.up && p.rx_bps !== null && !this.dimmed ? Math.max(2, rxRatio * refs.barAreaH) : 0;
    const txH = p.up && p.tx_bps !== null && !this.dimmed ? Math.max(2, txRatio * refs.barAreaH) : 0;

    refs.rxBar.setAttribute('y', String(refs.barAreaY + refs.barAreaH - rxH));
    refs.rxBar.setAttribute('height', String(rxH));
    refs.txBar.setAttribute('y', String(refs.barAreaY + refs.barAreaH - txH));
    refs.txBar.setAttribute('height', String(txH));

    // Speed badge for slow RJ45 or active SFP+
    if (isSlowRJ45(p)) {
      refs.speedBadge.textContent = formatSpeed(p.speed_mbps);
    } else if (p.kind === 'sfp' && p.up) {
      refs.speedBadge.textContent = formatSpeed(p.speed_mbps);
    } else {
      refs.speedBadge.textContent = '';
    }

    // LAG strip
    if (p.lag) {
      refs.lagStrip.setAttribute('fill', lagColor(p.lag, this.lagIds));
      refs.lagStrip.setAttribute('opacity', '0.9');
    } else {
      refs.lagStrip.setAttribute('opacity', '0');
    }

    // Recent fault dot (1h only)
    const hasRecentFault = (p.errors_hour || 0) > 0 || (p.discards_hour || 0) > 0;
    refs.faultDot.setAttribute('opacity', hasRecentFault ? '1' : '0');

    const label = this.describePort(p);
    refs.title.textContent = label;
    refs.g.setAttribute('aria-label', label);
    refs.g.setAttribute('aria-pressed', isSel ? 'true' : 'false');
  }

  describePort(p) {
    const bits = [p.name];
    if (p.alias) bits.push(p.alias);
    if (!p.admin_up) bits.push('disabled');
    else if (!p.up) bits.push('no link');
    else {
      bits.push(formatSpeed(p.speed_mbps));
      bits.push(`RX ${this.dimmed ? '–' : formatBps(p.rx_bps)}`);
      bits.push(`TX ${this.dimmed ? '–' : formatBps(p.tx_bps)}`);
    }
    if (p.lag && this.lagById.has(p.lag)) bits.push(this.lagById.get(p.lag).name);
    if (p.errors_hour > 0) bits.push(`${p.errors_hour} errors/1h`);
    if (p.discards_hour > 0) bits.push(`${p.discards_hour} discards/1h`);
    return bits.join(' · ');
  }

  showTooltip(p, x, y) {
    this.fillTooltip(p);
    this.tooltipEl.hidden = false;
    this.moveTooltip(x, y);
  }

  fillTooltip(p) {
    const el = this.tooltipEl;
    el.textContent = '';

    const head = document.createElement('div');
    head.className = 'tt-head';
    const name = document.createElement('strong');
    name.textContent = p.name;
    head.appendChild(name);
    const st = document.createElement('span');
    st.className = `tt-state tt-${portState(p)}`;
    st.textContent = !p.admin_up ? 'Disabled' : !p.up ? 'No link' : formatSpeed(p.speed_mbps);
    head.appendChild(st);
    el.appendChild(head);

    if (p.alias) {
      const alias = document.createElement('div');
      alias.className = 'tt-alias';
      alias.textContent = p.alias;
      el.appendChild(alias);
    }

    if (p.lag && this.lagById.has(p.lag)) {
      const lg = this.lagById.get(p.lag);
      const lrow = document.createElement('div');
      lrow.className = 'tt-lag';
      lrow.textContent = `LACP group ${lg.name}${lg.alias ? ` · ${lg.alias}` : ''}`;
      el.appendChild(lrow);
    }

    if (p.up) {
      const rates = document.createElement('div');
      rates.className = 'tt-rates';

      const rxLine = document.createElement('div');
      rxLine.className = 'tt-rx';
      rxLine.textContent = `RX in: ${this.dimmed ? '–' : formatBps(p.rx_bps)}`;
      const txLine = document.createElement('div');
      txLine.className = 'tt-tx';
      txLine.textContent = `TX out: ${this.dimmed ? '–' : formatBps(p.tx_bps)}`;

      rates.appendChild(rxLine);
      rates.appendChild(txLine);
      el.appendChild(rates);
    }

    if (p.errors_hour > 0 || p.discards_hour > 0) {
      const f = document.createElement('div');
      f.className = 'tt-fault';
      f.textContent = `Last hour: ${p.errors_hour} err · ${p.discards_hour} disc`;
      el.appendChild(f);
    }
  }

  moveTooltip(x, y) {
    const el = this.tooltipEl;
    if (el.hidden) return;
    const pad = 14;
    const rect = el.getBoundingClientRect();
    let left = x + pad;
    let top = y - rect.height - pad;
    if (left + rect.width > window.innerWidth - 10) left = x - rect.width - pad;
    if (left < 10) left = 10;
    if (top < 10) top = y + pad;
    el.style.transform = `translate3d(${Math.round(left)}px, ${Math.round(top)}px, 0)`;
  }

  hideTooltip() {
    this.tooltipEl.hidden = true;
  }
}
