/* Device list & inline naming UI helpers (zero innerHTML, refresh-safe edits). */

import { deviceDisplayName, formatRelativeSec } from './format.js';

const MAX_NAME = 40;

export function devicesForPort(devices, port, lagMap) {
  if (!port || !Array.isArray(devices)) return { list: [], groupLabel: '' };
  const targetId = port.lag && lagMap.has(port.lag) ? port.lag : port.id;
  const groupLabel = port.lag && lagMap.has(port.lag) ? lagMap.get(port.lag).name : '';
  const list = devices.filter((d) => d.port === targetId);
  return { list, groupLabel };
}

export function portDeviceSummary(devices, port, lagMap) {
  const { list, groupLabel } = devicesForPort(devices, port, lagMap);
  if (list.length === 0) return { text: '–', count: 0, online: 0, unnamed: 0, groupLabel };
  const online = list.filter((d) => d.online).length;
  const unnamed = list.filter((d) => !d.name).length;
  if (list.length === 1) {
    return { text: deviceDisplayName(list[0]), count: 1, online, unnamed, groupLabel, single: list[0] };
  }
  return {
    text: `${list.length} devices`,
    count: list.length,
    online,
    unnamed,
    groupLabel,
  };
}

export class DeviceEditorController {
  constructor(onRename) {
    this.onRename = onRename; // async (mac, name) => { ok, error }
    this.editing = null; // { scope, mac, draft, error, saving }
  }

  isEditing(scope, mac) {
    return !!this.editing && this.editing.scope === scope && this.editing.mac === mac;
  }

  isEditingScope(scope) {
    return !!this.editing && this.editing.scope === scope;
  }

  /* What an editor on screen looks like. If it is the same, a refresh leaves it alone. */
  key() {
    const ed = this.editing;
    return ed ? JSON.stringify([ed.scope, ed.mac, ed.saving, ed.error]) : '';
  }

  onScreen(container, devices) {
    const el = container.querySelector('.dev-editor');
    return !!el && !!this.editing && el.dataset.key === this.key() && devices.some((d) => d.mac === this.editing.mac);
  }

  start(scope, device, rerender) {
    this.editing = {
      scope,
      mac: device.mac,
      draft: device.name || '',
      error: '',
      saving: false,
    };
    rerender();
  }

  cancel(rerender) {
    this.editing = null;
    rerender();
  }

  async save(rerender) {
    const ed = this.editing;
    if (!ed || ed.saving) return;
    const trimmed = ed.draft.trim();
    if ([...trimmed].length > MAX_NAME) {
      ed.error = `Up to ${MAX_NAME} characters`;
      rerender();
      return;
    }
    ed.saving = true;
    ed.error = '';
    rerender();
    const res = await this.onRename(ed.mac, trimmed);
    if (this.editing !== ed) return; // cancelled, or another one is open
    if (res.ok) {
      this.editing = null;
    } else {
      ed.saving = false;
      ed.error = res.error || 'Could not save name';
    }
    rerender();
  }
}

export function buildInlineEditor(editor, scope, device, rerender) {
  const ed = editor.editing;
  const wrap = document.createElement('div');
  wrap.className = 'dev-editor';
  wrap.dataset.key = editor.key();

  const row = document.createElement('div');
  row.className = 'dev-editor-row';

  const input = document.createElement('input');
  input.type = 'text';
  input.className = 'dev-input';
  input.maxLength = MAX_NAME;
  input.placeholder = device.router_name || 'Device name (empty to clear)';
  input.value = ed.draft;
  input.disabled = ed.saving;
  input.setAttribute('aria-label', `Name for ${device.mac}`);

  input.addEventListener('input', () => {
    if (editor.editing && editor.editing.mac === device.mac) {
      editor.editing.draft = input.value;
    }
  });
  input.addEventListener('keydown', (e) => {
    e.stopPropagation();
    if (e.key === 'Enter') {
      e.preventDefault();
      editor.save(rerender);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      editor.cancel(rerender);
    }
  });

  const saveBtn = document.createElement('button');
  saveBtn.type = 'button';
  saveBtn.className = 'btn-mini btn-save';
  saveBtn.textContent = ed.saving ? '…' : 'Save';
  saveBtn.disabled = ed.saving;
  saveBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    editor.save(rerender);
  });

  const cancelBtn = document.createElement('button');
  cancelBtn.type = 'button';
  cancelBtn.className = 'btn-mini btn-cancel';
  cancelBtn.textContent = 'Cancel';
  cancelBtn.disabled = ed.saving;
  cancelBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    editor.cancel(rerender);
  });

  row.append(input, saveBtn, cancelBtn);
  wrap.appendChild(row);

  if (ed.error) {
    const err = document.createElement('div');
    err.className = 'dev-error';
    err.textContent = ed.error;
    wrap.appendChild(err);
  }

  queueMicrotask(() => {
    if (!ed.saving) {
      input.focus();
      input.setSelectionRange(input.value.length, input.value.length);
    }
  });

  return wrap;
}

export function renderPortDevices(container, devices, { editor, refMs, rerender }) {
  // Never clobber an active inline input during background refreshes
  if (editor.onScreen(container, devices || [])) {
    return;
  }

  container.textContent = '';
  if (!devices || devices.length === 0) {
    const empty = document.createElement('div');
    empty.className = 'dev-empty';
    empty.textContent = 'No devices learned on this port.';
    container.appendChild(empty);
    return;
  }

  // Sort online first, then unnamed first or alpha
  const sorted = devices.slice().sort((a, b) => {
    if (a.online !== b.online) return a.online ? -1 : 1;
    return deviceDisplayName(a).toLowerCase().localeCompare(deviceDisplayName(b).toLowerCase());
  });

  for (const d of sorted) {
    const item = document.createElement('div');
    item.className = `detail-dev-row ${d.online ? 'online' : 'offline'}${!d.name ? ' unnamed' : ''}`;

    const dot = document.createElement('span');
    dot.className = `dev-dot ${d.online ? 'online' : 'offline'}`;
    dot.title = d.online ? 'Online' : 'Offline';

    const main = document.createElement('div');
    main.className = 'detail-dev-main';

    if (editor.isEditing('detail', d.mac)) {
      main.appendChild(buildInlineEditor(editor, 'detail', d, rerender));
    } else {
      const nameLine = document.createElement('div');
      nameLine.className = 'detail-dev-name-line';

      const name = document.createElement('span');
      name.className = `detail-dev-name${!d.name && !d.router_name ? ' is-mac' : ''}`;
      name.textContent = deviceDisplayName(d);
      nameLine.appendChild(name);

      if (!d.name) {
        const tag = document.createElement('span');
        tag.className = 'chip-mini chip-unnamed';
        tag.textContent = d.router_name ? 'router' : 'unnamed';
        nameLine.appendChild(tag);
      }

      if (d.name && d.router_name && d.router_name !== d.name) {
        const rn = document.createElement('span');
        rn.className = 'detail-dev-sub';
        rn.textContent = `(${d.router_name})`;
        nameLine.appendChild(rn);
      }

      const metaLine = document.createElement('div');
      metaLine.className = 'detail-dev-meta';
      const macSpan = document.createElement('span');
      macSpan.className = 'mono';
      macSpan.textContent = d.mac;
      metaLine.appendChild(macSpan);

      if (d.ip) {
        const ipSpan = document.createElement('span');
        ipSpan.className = 'mono';
        ipSpan.textContent = d.ip;
        metaLine.appendChild(ipSpan);
      }

      const seenSpan = document.createElement('span');
      seenSpan.textContent = d.online ? 'online' : `last seen ${formatRelativeSec(d.last_seen, refMs)}`;
      metaLine.appendChild(seenSpan);

      main.append(nameLine, metaLine);
    }

    item.append(dot, main);

    if (!editor.isEditing('detail', d.mac)) {
      const editBtn = document.createElement('button');
      editBtn.type = 'button';
      editBtn.className = 'btn-mini btn-edit';
      editBtn.textContent = d.name ? 'Rename' : 'Name';
      editBtn.setAttribute('aria-label', `${d.name ? 'Rename' : 'Name'} ${deviceDisplayName(d)}`);
      editBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        editor.start('detail', d, rerender);
      });
      item.appendChild(editBtn);
    }

    container.appendChild(item);
  }
}

export function renderDevicesTable(tbody, emptyEl, devices, { query, filter, editor, refMs, rerender, onSelectPort }) {
  // Never replace the active inline editor mid-typing
  if (editor.onScreen(tbody, devices || [])) {
    return;
  }

  const q = (query || '').trim().toLowerCase();
  const filtered = (devices || []).filter((d) => {
    if (filter === 'unnamed' && d.name) return false;
    if (filter === 'online' && !d.online) return false;
    if (!q) return true;
    const hay = `${d.name || ''} ${d.router_name || ''} ${d.mac || ''} ${d.ip || ''} ${d.port_name || ''}`.toLowerCase();
    return hay.includes(q);
  });

  tbody.textContent = '';
  emptyEl.hidden = filtered.length > 0;
  if (filtered.length === 0) {
    emptyEl.textContent = q || filter !== 'all' ? 'No matching devices.' : 'No devices recorded yet.';
    return;
  }

  for (const d of filtered) {
    const tr = document.createElement('tr');
    tr.className = `dev-row ${d.online ? 'online' : 'offline'}${!d.name ? ' unnamed' : ''}`;

    // Status
    const tdStatus = document.createElement('td');
    tdStatus.className = 'td-dev-status';
    const dot = document.createElement('span');
    dot.className = `dev-dot ${d.online ? 'online' : 'offline'}`;
    const stTxt = document.createElement('span');
    stTxt.className = 'dev-status-text';
    stTxt.textContent = d.online ? 'Online' : formatRelativeSec(d.last_seen, refMs);
    tdStatus.append(dot, stTxt);

    // Name (inline editable)
    const tdName = document.createElement('td');
    tdName.className = 'td-dev-name';
    if (editor.isEditing('list', d.mac)) {
      tdName.appendChild(buildInlineEditor(editor, 'list', d, rerender));
    } else {
      const wrap = document.createElement('div');
      wrap.className = 'dev-name-cell';
      const lbl = document.createElement('span');
      lbl.className = d.name ? 'dev-name-val' : d.router_name ? 'dev-name-router' : 'dev-name-empty';
      lbl.textContent = d.name || d.router_name || 'Unnamed';
      wrap.appendChild(lbl);

      if (!d.name) {
        const tag = document.createElement('span');
        tag.className = 'chip-mini chip-unnamed';
        tag.textContent = d.router_name ? 'router' : 'no name';
        wrap.appendChild(tag);
      } else if (d.router_name && d.router_name !== d.name) {
        const rn = document.createElement('span');
        rn.className = 'detail-dev-sub';
        rn.textContent = d.router_name;
        wrap.appendChild(rn);
      }
      tdName.appendChild(wrap);
    }

    // MAC
    const tdMac = document.createElement('td');
    tdMac.className = 'td-dev-mac mono';
    tdMac.textContent = d.mac;

    // IP
    const tdIp = document.createElement('td');
    tdIp.className = 'td-dev-ip mono';
    tdIp.textContent = d.ip || '–';

    // Port
    const tdPort = document.createElement('td');
    tdPort.className = 'td-dev-port';
    if (d.port) {
      const pbtn = document.createElement('button');
      pbtn.type = 'button';
      pbtn.className = 'port-link-btn mono';
      pbtn.textContent = d.port_name || String(d.port);
      pbtn.addEventListener('click', () => onSelectPort(d.port));
      tdPort.appendChild(pbtn);
    } else {
      const gone = document.createElement('span');
      gone.className = 'muted-text mono';
      gone.textContent = d.port_name ? `${d.port_name} (gone)` : '–';
      tdPort.appendChild(gone);
    }

    // Action
    const tdAct = document.createElement('td');
    tdAct.className = 'td-dev-act';
    if (!editor.isEditing('list', d.mac)) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'btn-mini btn-edit';
      btn.textContent = d.name ? 'Rename' : 'Name';
      btn.setAttribute('aria-label', `${d.name ? 'Rename' : 'Name'} ${deviceDisplayName(d)}`);
      btn.addEventListener('click', () => editor.start('list', d, rerender));
      tdAct.appendChild(btn);
    }

    tr.append(tdStatus, tdName, tdMac, tdIp, tdPort, tdAct);
    tbody.appendChild(tr);
  }
}
