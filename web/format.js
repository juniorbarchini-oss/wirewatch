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

export function formatBytes(bytes) {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes) || bytes < 0) return '–';
  if (bytes === 0) return '0 B';
  if (bytes >= 1e12) return `${(bytes / 1e12).toFixed(bytes >= 1e13 ? 1 : 2)} TB`;
  if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(bytes >= 1e11 ? 0 : bytes >= 1e10 ? 1 : 2)} GB`;
  if (bytes >= 1e6) return `${(bytes / 1e6).toFixed(bytes >= 1e8 ? 0 : 1)} MB`;
  if (bytes >= 1e3) return `${(bytes / 1e3).toFixed(bytes >= 1e5 ? 0 : 1)} KB`;
  return `${Math.round(bytes)} B`;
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

export function formatDateTimeSec(sec) {
  if (!sec || sec <= 0) return '–';
  const d = new Date(sec * 1000);
  const opts = {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  };
  if (d.getFullYear() !== new Date().getFullYear()) {
    opts.year = 'numeric';
  }
  return d.toLocaleString([], opts);
}

export function formatDayISO(iso) {
  if (!iso) return '';
  const parts = iso.split('-').map(Number);
  if (parts.length !== 3 || parts.some((n) => !Number.isFinite(n))) return iso;
  const d = new Date(parts[0], parts[1] - 1, parts[2]);
  return d.toLocaleDateString([], { year: 'numeric', month: 'short', day: 'numeric' });
}

export function formatRelativeSec(sec, refMs) {
  if (!sec || sec <= 0) return 'never';
  const base = refMs && refMs > 0 ? refMs : Date.now();
  const diff = Math.max(0, Math.floor(base / 1000 - sec));
  if (diff < 90) return 'just now';
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
  const days = Math.floor(diff / 86400);
  if (days < 30) return `${days}d ago`;
  return new Date(sec * 1000).toLocaleDateString([], { month: 'short', day: 'numeric', year: 'numeric' });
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

export function deviceDisplayName(d) {
  return d.name || d.router_name || d.mac;
}
