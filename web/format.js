/* Format helpers — pure, zero side effects. */

const UNITS = [
  { scale: 1e9, label: 'Gbps' },
  { scale: 1e6, label: 'Mbps' },
  { scale: 1e3, label: 'Kbps' },
  { scale: 1, label: 'bps' },
];

export function formatBps(bps) {
  if (bps === null || bps === undefined || !Number.isFinite(bps) || bps < 0) {
    return '–';
  }
  if (bps === 0) return '0 bps';
  if (bps >= 1e9) return `${(bps / 1e9).toFixed(bps >= 1e10 ? 1 : 2)} Gbps`;
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(bps >= 1e8 ? 0 : bps >= 1e7 ? 1 : 2)} Mbps`;
  if (bps >= 1e3) return `${(bps / 1e3).toFixed(bps >= 1e5 ? 0 : 1)} Kbps`;
  return `${Math.round(bps)} bps`;
}

export function formatBpsShort(bps) {
  if (bps === null || bps === undefined || !Number.isFinite(bps) || bps < 0) return '–';
  if (bps >= 1e9) return `${(bps / 1e9).toFixed(bps >= 1e10 ? 0 : 1)}G`;
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(bps >= 1e7 ? 0 : 1)}M`;
  if (bps >= 1e3) return `${Math.round(bps / 1e3)}K`;
  return `${Math.round(bps)}`;
}

export function pickAxisUnit(maxBps) {
  if (!Number.isFinite(maxBps) || maxBps <= 0) return UNITS[2];
  for (const u of UNITS) {
    if (maxBps >= u.scale) return u;
  }
  return UNITS[3];
}

export function formatSpeed(mbps) {
  if (!mbps || mbps <= 0) return '–';
  if (mbps >= 1000 && mbps % 1000 === 0) return `${mbps / 1000}G`;
  if (mbps >= 1000) return `${(mbps / 1000).toFixed(1)}G`;
  return `${mbps}M`;
}

export function formatCount(n) {
  if (n === null || n === undefined || !Number.isFinite(n)) return '–';
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
  if (n >= 1e4) return `${(n / 1e3).toFixed(1)}k`;
  return String(Math.round(n));
}

export function formatUptime(secs) {
  if (!Number.isFinite(secs) || secs <= 0) return '–';
  const d = Math.floor(secs / 86400);
  const h = Math.floor((secs % 86400) / 3600);
  const m = Math.floor((secs % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

export function formatTime(ms) {
  if (!ms || ms <= 0) return 'none';
  const d = new Date(ms);
  return d.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function formatAge(ms) {
  if (!ms || ms <= 0) return 'never';
  const secs = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (secs < 60) return `${secs}s ago`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ago`;
  const hrs = Math.floor(mins / 60);
  return `${hrs}h ago`;
}

export function loadRatio(bps, speedMbps) {
  if (bps === null || bps === undefined || !Number.isFinite(bps) || !speedMbps || speedMbps <= 0) {
    return 0;
  }
  const cap = speedMbps * 1e6;
  return Math.max(0, Math.min(1, bps / cap));
}

export function isSlowRJ45(port) {
  return port.kind === 'rj45' && port.up && port.speed_mbps > 0 && port.speed_mbps < 1000;
}

export function lagColor(lagId, lagIds) {
  const palette = ['#a78bfa', '#2fd0b5', '#6cb8f0', '#f472b6', '#fbbf24'];
  const idx = lagIds.indexOf(lagId);
  return palette[(idx >= 0 ? idx : lagId) % palette.length];
}

export function portState(port) {
  if (!port.admin_up) return 'disabled';
  if (!port.up) return 'down';
  if (isSlowRJ45(port)) return 'slow';
  return 'up';
}
