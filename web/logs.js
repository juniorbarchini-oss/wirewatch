/* What the switch wrote, newest first. It asks for news only while the tab is open. */

import { formatCount } from './format.js';

const REFRESH_MS = 5000;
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
    this.asked = 0; // answers to an older question are thrown away
    this.drawn = '';
    let typing;
    nodes.search.addEventListener('input', () => {
      clearTimeout(typing);
      typing = setTimeout(() => this.restart(), 250);
    });
    nodes.more.addEventListener('click', () => this.older());
    setInterval(() => this.refresh(), REFRESH_MS);
  }

  async enabled() {
    try {
      const res = await fetch('api/logs');
      return res.ok && (await res.json()).enabled;
    } catch {
      return false;
    }
  }

  restart() {
    this.asked++;
    this.lines = [];
    this.more = false;
    this.refresh();
  }

  async ask(before) {
    const question = ++this.asked;
    const params = new URLSearchParams();
    const text = this.nodes.search.value.trim();
    if (text) params.set('q', text);
    if (before) params.set('before', before);
    try {
      const res = await fetch(`api/logs?${params}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      return question === this.asked ? data : null;
    } catch {
      if (question === this.asked) this.note('The logs could not be read', true);
      return null;
    }
  }

  async refresh() {
    if (!this.visible() || this.loadingOlder) return;
    const data = await this.ask();
    if (!data) return;
    const oldest = data.lines.at(-1)?.id ?? 0;
    // With more news than fit in one answer there would be a hole: start again from the newest.
    const joined = this.lines.length > 0 && data.lines.length > 0 && oldest <= this.lines[0].id;
    const rest = joined ? this.lines.filter((l) => l.id < oldest) : [];
    if (rest.length === 0) this.more = data.more;
    this.lines = [...data.lines, ...rest];
    if (data.problem) {
      this.note(data.problem, true);
    } else {
      this.note(`Last 30 days · ${formatCount(data.ignored_today)} ignored today`, false);
    }
    this.draw();
  }

  async older() {
    const last = this.lines.at(-1);
    if (!last || this.loadingOlder) return;
    this.loadingOlder = true;
    const data = await this.ask(last.id);
    this.loadingOlder = false;
    if (!data) return;
    this.lines.push(...data.lines);
    this.more = data.more;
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
