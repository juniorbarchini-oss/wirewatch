/* What the switch wrote, newest first. It asks for news only while the tab is open. */

import { formatCount } from './format.js';

const REFRESH_MS = 5000;
const TIMEOUT_MS = 15_000;
const MAX_LINES = 2000; // on the page; to go further back, search
const LEVELS = ['emergency', 'alert', 'critical', 'error', 'warning', 'notice', 'info', 'debug'];

function formatMoment(sec) {
  return new Date(sec * 1000).toLocaleString([], {
    month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
  });
}

function span(className, text) {
  const s = document.createElement('span');
  s.className = className;
  s.textContent = text;
  return s;
}

export class LogsView {
  constructor(nodes, visible) {
    this.nodes = nodes;
    this.visible = visible;
    this.lines = []; // newest first
    this.more = false;
    this.asking = null; // the AbortController of the question under way: there is never more than one
    this.drawn = '';
    let typing;
    nodes.search.addEventListener('input', () => {
      clearTimeout(typing);
      typing = setTimeout(() => this.restart(), 250);
    });
    nodes.more.addEventListener('click', () => this.older());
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
      return this.asking === question ? data : null;
    } catch {
      if (this.asking === question) this.note('The logs could not be read', true);
      return null;
    } finally {
      clearTimeout(late);
      if (this.asking === question) this.asking = null;
    }
  }

  async refresh() {
    if (!this.visible() || this.asking) return;
    const data = await this.ask();
    if (!data) return;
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
    if (data.problem) {
      this.note(data.problem, true);
    } else {
      this.note(`Last 30 days · ${formatCount(data.ignored_today)} ignored today`, false);
    }
    this.draw();
  }

  async older() {
    const last = this.lines.at(-1);
    if (!last) return;
    this.asking?.abort();
    const data = await this.ask(last.id);
    if (!data) return;
    this.lines.push(...data.lines);
    this.more = data.more && this.lines.length < MAX_LINES;
    this.draw();
  }

  note(text, bad) {
    this.nodes.note.textContent = text;
    this.nodes.note.classList.toggle('is-bad', bad);
  }

  draw() {
    const { body, empty, more, search } = this.nodes;
    more.hidden = !this.more;
    empty.hidden = this.lines.length > 0;
    empty.textContent = search.value.trim() ? 'Nothing matches.' : 'No logs yet.';
    // Drawing again without news would take away the text somebody is selecting.
    const now = this.lines.map((l) => `${l.id}:${l.count}`).join();
    if (now === this.drawn) return;
    this.drawn = now;
    body.replaceChildren(...this.lines.map((l) => this.row(l)));
  }

  row(l) {
    const tr = document.createElement('tr');
    const cell = (className, ...content) => {
      const td = document.createElement('td');
      td.className = className;
      td.append(...content);
      tr.appendChild(td);
      return td;
    };
    const time = cell('td-l-time mono', formatMoment(l.last));
    if (l.count > 1) time.title = `First at ${formatMoment(l.first)}`;
    const level = l.severity <= 3 ? 'is-error' : l.severity === 4 ? 'is-warning' : '';
    cell('td-l-level', span(`log-level ${level}`, LEVELS[l.severity] ?? '–'));
    cell('td-l-source mono', l.source || '–');
    const text = cell('td-l-text mono', l.text);
    if (l.count > 1) text.append(' ', span('log-count', `×${formatCount(l.count)}`));
    return tr;
  }
}
