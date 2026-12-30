/* What the switch wrote, newest first. It asks for news only while the tab is open. */

import { formatCount } from './format.js';

const REFRESH_MS = 5000;
const TIMEOUT_MS = 15_000;
const MAX_LINES = 2000; // on the page; to go further back, search
const LEVELS = ['emergency', 'alert', 'critical', 'error', 'warning', 'notice', 'info', 'debug'];

const FILTER_LABELS = {
  all: 'entries',
  important: 'important events',
  links: 'link events',
  lacp: 'LACP events',
  issues: 'warnings or errors',
};

const RE_LINK_DOWN = /\blink\s+down\b|\bdown\s+link\b|\binterface\s+\S+\s+down\b|\bline\s+protocol.*\bdown\b/i;
const RE_LINK_UP = /\blink\s+up\b|\bup\s+link\b|\binterface\s+\S+\s+up\b|\bline\s+protocol.*\bup\b/i;
const RE_LACP_SOURCE = /^(dot3ad|lacp|lag|po\d+)$/i;
const RE_LACP_TEXT = /\b(lacp|dot3ad|port[- ]?channel|lag\s*\d+|po\d+)\b/i;
const RE_IFACE = /\b(?:Gi|Te|Fo|Tw|Fa|Eth|Po)\d+(?:\/\d+)*\b/g;

function formatMoment(sec) {
  return new Date(sec * 1000).toLocaleString([], {
    month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
  });
}

function formatClock(sec) {
  return new Date(sec * 1000).toLocaleTimeString([], {
    hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
  });
}

function dayKey(sec) {
  const d = new Date(sec * 1000);
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
}

function formatDayHeading(sec, now = new Date()) {
  const d = new Date(sec * 1000);
  const startToday = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const startThat = new Date(d.getFullYear(), d.getMonth(), d.getDate());
  const diffDays = Math.round((startToday - startThat) / 86_400_000);
  const shortDate = d.toLocaleDateString([], { month: 'short', day: 'numeric' });
  if (diffDays === 0) return { primary: 'Today', secondary: shortDate };
  if (diffDays === 1) return { primary: 'Yesterday', secondary: shortDate };
  const opts = { weekday: 'short', month: 'short', day: 'numeric' };
  if (d.getFullYear() !== now.getFullYear()) opts.year = 'numeric';
  return { primary: d.toLocaleDateString([], opts), secondary: '' };
}

function classifyLog(l) {
  const text = l.text || '';
  const source = l.source || '';
  const sev = Number.isInteger(l.severity) ? l.severity : 6;
  const isLinkDown = RE_LINK_DOWN.test(text);
  const isLinkUp = !isLinkDown && RE_LINK_UP.test(text);
  const isLacp = RE_LACP_SOURCE.test(source) || RE_LACP_TEXT.test(text);
  const isError = sev <= 3;
  const isWarning = sev === 4;
  const isIssue = isError || isWarning;
  const isLink = isLinkDown || isLinkUp;
  const isImportant = isIssue || isLink || isLacp;

  let tone = 'info';
  let label = LEVELS[sev] ?? '–';
  let tag = '';

  if (isLinkDown) {
    tone = 'link-down';
    label = 'link down';
    if (isLacp) tag = 'LACP';
  } else if (isLinkUp) {
    tone = 'link-up';
    label = 'link up';
    if (isLacp) tag = 'LACP';
  } else if (isError) {
    tone = 'error';
    if (isLacp) tag = 'LACP';
  } else if (isWarning) {
    tone = 'warning';
    if (isLacp) tag = 'LACP';
  } else if (isLacp) {
    tone = 'lacp';
    label = 'LACP';
  } else if (sev === 5) {
    tone = 'notice';
  }

  return { tone, label, tag, isLink, isLacp, isIssue, isImportant };
}

function matchesFilter(meta, filter) {
  if (filter === 'important') return meta.isImportant;
  if (filter === 'links') return meta.isLink;
  if (filter === 'lacp') return meta.isLacp;
  if (filter === 'issues') return meta.isIssue;
  return true;
}

function span(className, text) {
  const s = document.createElement('span');
  s.className = className;
  s.textContent = text;
  return s;
}

function appendMessage(target, text, highlightPorts) {
  if (!highlightPorts || !text) {
    target.append(text || '');
    return;
  }
  RE_IFACE.lastIndex = 0;
  let last = 0;
  let match;
  while ((match = RE_IFACE.exec(text)) !== null) {
    if (match.index > last) target.append(text.slice(last, match.index));
    target.append(span('log-iface', match[0]));
    last = RE_IFACE.lastIndex;
  }
  if (last < text.length) target.append(text.slice(last));
}

export class LogsView {
  constructor(nodes, visible) {
    this.nodes = nodes;
    this.visible = visible;
    this.lines = []; // newest first
    this.more = false;
    this.asking = null; // the AbortController of the question under way: there is never more than one
    this.drawn = '';
    this.filter = 'all';
    this.loaded = false;
    this.problem = '';
    this.error = '';
    this.loadingOlder = false;
    this.view = nodes.body.closest('#view-logs') || document;
    this.problemBox = this.view.querySelector('#logs-problem');
    this.problemText = this.view.querySelector('#logs-problem-text');
    this.errorBox = this.view.querySelector('#logs-error');
    this.errorText = this.view.querySelector('#logs-error-text');
    this.retryBtn = this.view.querySelector('#logs-retry');
    this.scope = this.view.querySelector('#logs-scope');
    this.footer = this.view.querySelector('#logs-footer');
    this.cap = this.view.querySelector('#logs-cap');
    this.filterBtns = Array.from(this.view.querySelectorAll('.logs-filter-btn'));
    this.countEls = new Map(
      Array.from(this.view.querySelectorAll('[data-count]')).map((el) => [el.dataset.count, el]),
    );

    let typing;
    nodes.search.addEventListener('input', () => {
      clearTimeout(typing);
      typing = setTimeout(() => this.restart(), 250);
    });
    nodes.more.addEventListener('click', () => this.older());
    this.retryBtn?.addEventListener('click', () => this.refresh());
    for (const btn of this.filterBtns) {
      btn.addEventListener('click', () => {
        this.filter = btn.dataset.filter || 'all';
        for (const b of this.filterBtns) b.setAttribute('aria-pressed', String(b === btn));
        this.draw();
      });
    }
    setInterval(() => this.refresh(), REFRESH_MS);
  }

  async whenEnabled(show) {
    try {
      const res = await fetch('api/logs');
      if (res.status === 503) return; // no database
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      if ((await res.json()).enabled) show();
    } catch {
      setTimeout(() => this.whenEnabled(show), 30_000);
    }
  }

  restart() {
    this.asking?.abort();
    this.asking = null;
    this.lines = [];
    this.more = false;
    this.loaded = false;
    this.error = '';
    this.draw();
    this.refresh();
  }

  async ask(before) {
    const question = new AbortController();
    this.asking = question;
    const late = setTimeout(() => question.abort(), TIMEOUT_MS);
    const params = new URLSearchParams();
    const text = this.nodes.search.value.trim();
    if (text) params.set('q', text);
    if (before) params.set('before', before);
    try {
      const res = await fetch(`api/logs?${params}`, { signal: question.signal });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      if (this.asking === question) this.error = '';
      return this.asking === question ? data : null;
    } catch {
      if (this.asking === question) {
        this.error = 'The logs could not be read.';
        this.note('The logs could not be read', true);
      }
      return null;
    } finally {
      clearTimeout(late);
      if (this.asking === question) this.asking = null;
    }
  }

  async refresh() {
    if (!this.visible() || this.asking) return;
    const data = await this.ask();
    if (!data) {
      this.draw();
      return;
    }
    const oldest = data.lines.at(-1)?.id ?? 0;
    // With more news than fit in one answer there would be a hole: start again from the newest.
    const joined = data.more && this.lines.length > 0 && oldest <= this.lines[0].id;
    const rest = joined ? this.lines.filter((l) => l.id < oldest) : [];
    if (rest.length === 0) this.more = data.more;
    this.lines = [...data.lines, ...rest];
    if (this.lines.length > MAX_LINES) {
      this.lines.length = MAX_LINES;
      this.more = false;
    }
    this.loaded = true;
    this.problem = data.problem || '';
    this.note(`Last 30 days · ${formatCount(data.ignored_today)} ignored today`, false);
    this.draw();
  }

  async older() {
    const last = this.lines.at(-1);
    if (!last) return;
    this.asking?.abort();
    this.loadingOlder = true;
    this.updateFooter();
    try {
      const data = await this.ask(last.id);
      if (!data) {
        this.draw();
        return;
      }
      this.lines.push(...data.lines);
      this.more = data.more && this.lines.length < MAX_LINES;
      this.draw();
    } finally {
      this.loadingOlder = false;
      this.updateFooter();
    }
  }

  note(text, bad) {
    this.nodes.note.textContent = text;
    this.nodes.note.classList.toggle('is-bad', bad);
  }

  updateBanners() {
    const showErrorBanner = !!this.error && this.lines.length > 0;
    if (this.problemBox && this.problemText) {
      this.problemBox.hidden = !this.problem || showErrorBanner || (!!this.error && this.lines.length === 0);
      this.problemText.textContent = this.problem;
    }
    if (this.errorBox && this.errorText) {
      this.errorBox.hidden = !showErrorBanner;
      this.errorText.textContent = this.error;
    }
  }

  updateCounts(counts) {
    for (const [key, el] of this.countEls.entries()) {
      const val = counts[key] ?? 0;
      el.textContent = formatCount(val);
      el.classList.toggle('is-zero', val === 0 && key !== 'all');
    }
  }

  updateFooter() {
    const { more } = this.nodes;
    const total = this.lines.length;
    const atCap = total >= MAX_LINES;
    more.hidden = !this.more;
    more.disabled = this.loadingOlder;
    more.textContent = this.loadingOlder ? 'Loading…' : 'Load older';
    if (this.cap) {
      if (atCap) {
        this.cap.textContent = `Showing ${formatCount(MAX_LINES)} loaded (limit) · search to go further back`;
      } else if (this.more) {
        this.cap.textContent = `${formatCount(total)} loaded · older entries available`;
      } else if (total > 0) {
        this.cap.textContent = `${formatCount(total)} loaded · end of results`;
      } else {
        this.cap.textContent = '';
      }
    }
    if (this.footer) {
      this.footer.hidden = !this.more && total === 0;
    }
  }

  renderEmpty(total, shown) {
    const { empty, search } = this.nodes;
    const q = search.value.trim();
    if (shown > 0) {
      empty.hidden = true;
      return;
    }
    empty.hidden = false;
    const nodes = [];
    if (!this.loaded && this.asking) {
      nodes.push(span('logs-empty-title', q ? `Searching for “${q}”…` : 'Loading switch logs…'));
    } else if (this.error && total === 0) {
      nodes.push(span('logs-empty-title', 'Logs could not be loaded.'));
      nodes.push(span('logs-empty-hint', 'Check the connection or try again.'));
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'btn-mini';
      btn.textContent = 'Retry';
      btn.addEventListener('click', () => this.refresh());
      nodes.push(btn);
    } else if (total === 0 && q) {
      nodes.push(span('logs-empty-title', `No logs matching “${q}”.`));
      nodes.push(span('logs-empty-hint', 'Try a shorter term or clear the search.'));
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'btn-mini';
      btn.textContent = 'Clear search';
      btn.addEventListener('click', () => {
        search.value = '';
        this.restart();
      });
      nodes.push(btn);
    } else if (total > 0 && this.filter !== 'all') {
      const label = FILTER_LABELS[this.filter] || 'matching events';
      nodes.push(span('logs-empty-title', `No ${label} in the ${formatCount(total)} loaded entries.`));
      nodes.push(
        span(
          'logs-empty-hint',
          this.more
            ? 'Quick filters apply only to loaded entries. Load older or use search for all 30 days.'
            : 'Quick filters apply only to loaded entries.',
        ),
      );
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'btn-mini';
      btn.textContent = 'Show all loaded';
      btn.addEventListener('click', () => {
        this.filter = 'all';
        for (const b of this.filterBtns) b.setAttribute('aria-pressed', String(b.dataset.filter === 'all'));
        this.draw();
      });
      nodes.push(btn);
    } else {
      nodes.push(span('logs-empty-title', 'No logs yet.'));
    }
    empty.replaceChildren(...nodes);
  }

  draw() {
    const { body, search } = this.nodes;
    const classified = this.lines.map((l) => ({ line: l, meta: classifyLog(l) }));
    const counts = { all: classified.length, important: 0, links: 0, lacp: 0, issues: 0 };
    for (const item of classified) {
      if (item.meta.isImportant) counts.important++;
      if (item.meta.isLink) counts.links++;
      if (item.meta.isLacp) counts.lacp++;
      if (item.meta.isIssue) counts.issues++;
    }
    this.updateBanners();
    this.updateCounts(counts);

    const visibleItems = this.filter === 'all'
      ? classified
      : classified.filter((item) => matchesFilter(item.meta, this.filter));

    const q = search.value.trim();
    if (this.scope) {
      if (this.filter !== 'all') {
        this.scope.textContent = `Filtering loaded: ${formatCount(visibleItems.length)} of ${formatCount(classified.length)}`;
        this.scope.classList.add('is-active');
      } else if (classified.length > 0) {
        this.scope.textContent = q
          ? `${formatCount(classified.length)} loaded · server search`
          : `${formatCount(classified.length)} loaded · quick filters are local`;
        this.scope.classList.remove('is-active');
      } else {
        this.scope.textContent = '';
        this.scope.classList.remove('is-active');
      }
    }

    this.updateFooter();
    this.renderEmpty(classified.length, visibleItems.length);

    // Drawing again without news would take away the text somebody is selecting.
    const todayKey = dayKey(Math.floor(Date.now() / 1000));
    const now = `${this.filter}|${todayKey}|${visibleItems.map((it) => `${it.line.id}:${it.line.count}`).join()}`;
    if (now === this.drawn) return;
    this.drawn = now;

    if (visibleItems.length === 0) {
      body.replaceChildren();
      return;
    }

    const dayTotals = new Map();
    for (const it of visibleItems) {
      const k = dayKey(it.line.last);
      let stat = dayTotals.get(k);
      if (!stat) {
        stat = { total: 0, important: 0, sec: it.line.last };
        dayTotals.set(k, stat);
      }
      stat.total++;
      if (it.meta.isImportant) stat.important++;
    }

    const refNow = new Date();
    const frag = [];
    let currentDay = '';
    for (const it of visibleItems) {
      const k = dayKey(it.line.last);
      if (k !== currentDay) {
        currentDay = k;
        frag.push(this.dayRow(dayTotals.get(k), refNow));
      }
      frag.push(this.row(it.line, it.meta));
    }
    body.replaceChildren(...frag);
  }

  dayRow(stat, refNow) {
    const tr = document.createElement('tr');
    tr.className = 'log-day-row';
    const td = document.createElement('td');
    td.colSpan = 4;
    const bar = document.createElement('div');
    bar.className = 'log-day-bar';
    const heading = formatDayHeading(stat.sec, refNow);
    const left = document.createElement('div');
    left.className = 'log-day-left';
    left.append(span('log-day-label', heading.primary));
    if (heading.secondary) left.append(span('log-day-date', heading.secondary));
    const right = document.createElement('div');
    right.className = 'log-day-meta';
    const parts = [];
    if (stat.important > 0 && this.filter === 'all') {
      parts.push(span('log-day-important', `${formatCount(stat.important)} important`));
    }
    parts.push(span('log-day-total', `${formatCount(stat.total)} ${stat.total === 1 ? 'entry' : 'entries'}`));
    right.append(...parts);
    bar.append(left, right);
    td.append(bar);
    tr.append(td);
    return tr;
  }

  row(l, meta) {
    const tr = document.createElement('tr');
    tr.className = `log-row is-${meta.tone}`;
    const cell = (className, ...content) => {
      const td = document.createElement('td');
      td.className = className;
      td.append(...content);
      tr.appendChild(td);
      return td;
    };
    const time = cell('td-l-time mono', formatClock(l.last));
    time.title = l.count > 1
      ? `Last at ${formatMoment(l.last)} · First at ${formatMoment(l.first)}`
      : formatMoment(l.last);

    const badgeWrap = document.createElement('div');
    badgeWrap.className = 'log-badges';
    badgeWrap.append(span(`log-level is-${meta.tone}`, meta.label));
    if (meta.tag) badgeWrap.append(span('log-tag-lacp', meta.tag));
    cell('td-l-level', badgeWrap);

    cell('td-l-source mono', l.source || '–');

    const text = cell('td-l-text mono');
    appendMessage(text, l.text, meta.isImportant || meta.tone === 'notice');
    if (l.count > 1) {
      const repeat = span('log-count', `×${formatCount(l.count)}`);
      repeat.title = `Repeated ${formatCount(l.count)} times (${formatClock(l.first)} – ${formatClock(l.last)})`;
      text.append(' ', repeat);
    }
    return tr;
  }
}
