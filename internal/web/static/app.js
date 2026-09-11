// ─── SparkX Frontend ─────────────────────────────────────────────────────────

class SpeedTracker {
  constructor(windowMs = 3000) {
    this.windowMs = windowMs;
    this.samples = [];
  }
  record(bytes) {
    const now = Date.now();
    this.samples.push({ bytes, ts: now });
    this.samples = this.samples.filter(s => s.ts > now - this.windowMs);
  }
  bytesPerSecond() {
    if (this.samples.length < 2) return 0;
    const first = this.samples[0];
    const last = this.samples[this.samples.length - 1];
    const dt = (last.ts - first.ts) / 1000;
    if (dt === 0) return 0;
    return (last.bytes - first.bytes) / dt;
  }
}

class SparkXApp {
  constructor() {
    this.ws = null;
    this.sessionID = null;
    this.serverName = '';
    this.tunnelURL = '';
    this.selectedPeer = null;
    this.peers = [];
    this.transfers = new Map();   // id -> transfer object
    this.receivedFiles = [];
    this.pendingRequest = null;
    this.pendingFiles = new Map(); // transferID -> Array<File> (held until accepted)
    this.reconnectDelay = 1000;

    // Save settings
    this.autoSave = localStorage.getItem('sparkx_autosave') !== 'false'; // default ON
    this.saveDirHandle = null;  // File System Access API directory handle
    this.saveDirName = localStorage.getItem('sparkx_savedir_name') || '';

    this.initDOM();
    this.initEvents();
    this.connect();
  }

  initDOM() {
    this.els = {
      connStatus: document.getElementById('connStatus'),
      tunnelLink: document.getElementById('tunnelLink'),
      copyBtn: document.getElementById('copyBtn'),
      deviceName: document.getElementById('deviceName'),
      peerList: document.getElementById('peerList'),
      webClientList: document.getElementById('webClientList'),
      peerCount: document.getElementById('peerCount'),
      webCount: document.getElementById('webCount'),
      dropZone: document.getElementById('dropZone'),
      dropHint: document.getElementById('dropHint'),
      fileInput: document.getElementById('fileInput'),
      sendList: document.getElementById('sendList'),
      recvList: document.getElementById('recvList'),
      receivedList: document.getElementById('receivedList'),
      modalOverlay: document.getElementById('modalOverlay'),
      modalBody: document.getElementById('modalBody'),
      btnAccept: document.getElementById('btnAccept'),
      btnReject: document.getElementById('btnReject'),
      toasts: document.getElementById('toasts'),
      autoSaveToggle: document.getElementById('autoSaveToggle'),
      saveDirLabel: document.getElementById('saveDirLabel'),
      changeDirBtn: document.getElementById('changeDirBtn'),
      clearSendBtn: document.getElementById('clearSendBtn'),
      clearRecvBtn: document.getElementById('clearRecvBtn'),
      mobileTabs: document.getElementById('mobileTabs'),
      sidebarPanel: document.getElementById('sidebarPanel'),
      sendPanel: document.getElementById('sendPanel'),
      recvPanel: document.getElementById('recvPanel'),
    };
    this.updateSaveUI();
    this.initMobileTabs();
  }

  initEvents() {
    this.els.copyBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      navigator.clipboard.writeText(this.tunnelURL).then(() => this.toast('Tunnel URL copied!', 'success'));
    });

    let nameTimer;
    this.els.deviceName.addEventListener('input', () => {
      clearTimeout(nameTimer);
      nameTimer = setTimeout(() => this.sendWS('set_name', { name: this.els.deviceName.value }), 500);
    });

    const dz = this.els.dropZone;
    dz.addEventListener('click', () => {
      if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }
      this.els.fileInput.click();
    });
    dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('drag-over'); });
    dz.addEventListener('dragleave', () => dz.classList.remove('drag-over'));
    dz.addEventListener('drop', (e) => {
      e.preventDefault();
      dz.classList.remove('drag-over');
      if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }
      if (e.dataTransfer.files.length > 0) this.sendFiles(e.dataTransfer.files);
    });
    this.els.fileInput.addEventListener('change', () => {
      if (this.els.fileInput.files.length > 0) this.sendFiles(this.els.fileInput.files);
      this.els.fileInput.value = '';
    });

    this.els.btnAccept.addEventListener('click', () => this.respondTransfer(true));
    this.els.btnReject.addEventListener('click', () => this.respondTransfer(false));

    // Save settings
    this.els.autoSaveToggle.addEventListener('change', () => {
      this.autoSave = this.els.autoSaveToggle.checked;
      localStorage.setItem('sparkx_autosave', this.autoSave);
      this.updateSaveUI();
    });
    this.els.changeDirBtn.addEventListener('click', () => this.pickSaveDirectory());

    // Clear history
    this.els.clearSendBtn.addEventListener('click', () => this.clearSendHistory());
    this.els.clearRecvBtn.addEventListener('click', () => this.clearReceiveHistory());
  }

  // ─── Mobile tabs ──────────────────────────────────────────────────

  initMobileTabs() {
    if (!this.els.mobileTabs) return;
    const btns = this.els.mobileTabs.querySelectorAll('.tab-btn');
    btns.forEach(btn => {
      btn.addEventListener('click', () => {
        btns.forEach(b => b.classList.remove('active'));
        btn.classList.add('active');
        this.showMobileTab(btn.dataset.tab);
      });
    });
  }

  showMobileTab(tab) {
    const sidebar = this.els.sidebarPanel;
    const send = this.els.sendPanel;
    const recv = this.els.recvPanel;
    if (!sidebar || !send || !recv) return;

    sidebar.classList.remove('mobile-visible');
    send.classList.remove('mobile-visible');
    recv.classList.remove('mobile-visible');

    if (tab === 'peers') sidebar.classList.add('mobile-visible');
    else if (tab === 'send') send.classList.add('mobile-visible');
    else if (tab === 'receive') recv.classList.add('mobile-visible');
  }

  // ─── Clear history ────────────────────────────────────────────────

  clearSendHistory() {
    for (const [id, t] of this.transfers) {
      if (t.direction === 'out') {
        this.pendingFiles.delete(id);
        this.transfers.delete(id);
      }
    }
    this.renderTransfers();
    this.toast('Send history cleared', 'info');
  }

  clearReceiveHistory() {
    for (const [id, t] of this.transfers) {
      if (t.direction === 'in') this.transfers.delete(id);
    }
    this.receivedFiles = [];
    this.renderTransfers();
    this.renderReceived();
    this.toast('Receive history cleared', 'info');
  }

  // ─── Save settings helpers ─────────────────────────────────────────

  updateSaveUI() {
    this.els.autoSaveToggle.checked = this.autoSave;
    const hasAPI = typeof window.showDirectoryPicker === 'function';
    if (this.saveDirHandle) {
      this.els.saveDirLabel.textContent = this.saveDirName || this.saveDirHandle.name;
      this.els.saveDirLabel.title = this.saveDirName || this.saveDirHandle.name;
    } else {
      this.els.saveDirLabel.textContent = hasAPI ? 'Downloads (browser default)' : 'Downloads/';
      this.els.saveDirLabel.title = 'Files will be saved to your browser\'s download folder';
    }
    this.els.changeDirBtn.style.display = hasAPI ? '' : 'none';
  }

  async pickSaveDirectory() {
    if (typeof window.showDirectoryPicker !== 'function') {
      this.toast('Your browser doesn\'t support choosing a folder. Files go to Downloads/.', 'warning');
      return;
    }
    try {
      this.saveDirHandle = await window.showDirectoryPicker({ mode: 'readwrite' });
      this.saveDirName = this.saveDirHandle.name;
      localStorage.setItem('sparkx_savedir_name', this.saveDirName);
      this.updateSaveUI();
      this.toast(`Save location: ${this.saveDirName}`, 'success');
    } catch (err) {
      if (err.name !== 'AbortError') this.toast('Could not select folder', 'error');
    }
  }

  async autoSaveFile(file) {
    if (this.saveDirHandle) {
      try {
        const perm = await this.saveDirHandle.queryPermission({ mode: 'readwrite' });
        if (perm !== 'granted') {
          const req = await this.saveDirHandle.requestPermission({ mode: 'readwrite' });
          if (req !== 'granted') throw new Error('Permission denied');
        }
        const resp = await fetch(file.url);
        if (!resp.ok) throw new Error('Download failed');
        const blob = await resp.blob();
        const fileHandle = await this.saveDirHandle.getFile
          ? await this.saveDirHandle.getFileHandle(file.name, { create: true })
          : null;
        if (fileHandle) {
          const writable = await fileHandle.createWritable();
          await writable.write(blob);
          await writable.close();
          return true;
        }
      } catch (err) {
        console.warn('File System Access save failed, falling back to download', err);
      }
    }
    // Fallback: trigger a regular browser download
    const a = document.createElement('a');
    a.href = file.url;
    a.download = file.name;
    a.style.display = 'none';
    document.body.appendChild(a);
    a.click();
    setTimeout(() => a.remove(), 1000);
    return false;
  }

  // ─── WebSocket ──────────────────────────────────────────────────────

  connect() {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    this.ws = new WebSocket(`${proto}//${location.host}/ws`);
    this.ws.onopen = () => {
      this.setConnected(true);
      this.reconnectDelay = 1000;
      if (this.els.deviceName.value) this.sendWS('set_name', { name: this.els.deviceName.value });
    };
    this.ws.onclose = () => {
      this.setConnected(false);
      setTimeout(() => this.connect(), this.reconnectDelay);
      this.reconnectDelay = Math.min(this.reconnectDelay * 1.5, 10000);
    };
    this.ws.onerror = () => {};
    this.ws.onmessage = (e) => {
      try { this.handleWSMessage(JSON.parse(e.data)); } catch (_) {}
    };
  }

  sendWS(type, data) {
    if (this.ws && this.ws.readyState === WebSocket.OPEN)
      this.ws.send(JSON.stringify({ type, data }));
  }

  handleWSMessage(msg) {
    switch (msg.type) {
      case 'welcome':
        this.sessionID = msg.data.session_id;
        this.serverName = msg.data.server_name;
        this.tunnelURL = msg.data.tunnel_url;
        this.els.tunnelLink.textContent = this.tunnelURL;
        break;
      case 'peers':
        this.peers = msg.data || [];
        this.renderPeers();
        break;
      case 'transfer_request':
        this.showTransferRequest(msg.data);
        break;
      case 'upload_ready':
        this.startUpload(msg.data.id);
        break;
      case 'transfer_accepted':
        this.updateTransfer(msg.data.id, { status: 'uploading', message: 'Uploading...' });
        break;
      case 'transfer_rejected':
        this.updateTransfer(msg.data.id, { status: 'rejected', message: 'Rejected by peer' });
        this.toast('Transfer was rejected', 'error');
        break;
      case 'transfer_progress':
        this.handleProgress(msg.data);
        break;
      case 'transfer_complete':
        this.handleTransferComplete(msg.data);
        break;
      case 'transfer_delivered':
        this.updateTransfer(msg.data.id, { status: 'complete', message: 'Delivered', percent: 100 });
        this.toast('File delivered!', 'success');
        break;
      case 'error':
        this.toast(msg.data.message || 'Error', 'error');
        break;
    }
  }

  setConnected(ok) {
    const dot = this.els.connStatus.querySelector('.status-dot');
    const txt = this.els.connStatus.querySelector('.status-text');
    dot.className = `status-dot ${ok ? 'connected' : 'disconnected'}`;
    txt.textContent = ok ? 'Connected' : 'Disconnected';
  }

  // ─── Peers ──────────────────────────────────────────────────────────

  renderPeers() {
    const sparkx = this.peers.filter(p => p.kind === 'sparkx');
    const web = this.peers.filter(p => p.kind === 'web' && p.id !== this.sessionID);
    this.els.peerCount.textContent = sparkx.length;
    this.els.webCount.textContent = web.length;
    this.els.peerList.innerHTML = sparkx.length === 0
      ? '<div class="empty-state">No SparkX devices found</div>'
      : sparkx.map(p => this.peerHTML(p)).join('');
    this.els.webClientList.innerHTML = web.length === 0
      ? '<div class="empty-state">No browsers connected</div>'
      : web.map(p => this.peerHTML(p)).join('');
    document.querySelectorAll('.peer-card:not(.self)').forEach(c =>
      c.addEventListener('click', () => this.selectPeer(c.dataset.peerId))
    );
  }

  peerHTML(p) {
    const self = p.id === this.sessionID;
    const sel = this.selectedPeer && this.selectedPeer.id === p.id;
    const web = p.kind === 'web';
    const cls = ['peer-card'];
    if (self) cls.push('self');
    if (sel) cls.push('selected');
    return `<div class="${cls.join(' ')}" data-peer-id="${p.id}">
      <div class="peer-avatar${web ? ' web-avatar' : ''}">${web ? '🌐' : '💻'}</div>
      <div class="peer-info">
        <div class="peer-name">${this.esc(p.name)}${self ? ' (You)' : ''}</div>
        <div class="peer-meta">${this.esc(web ? p.ip : p.ip + ':' + p.port)}</div>
      </div><div class="peer-status-dot"></div></div>`;
  }

  selectPeer(id) {
    const p = this.peers.find(x => x.id === id);
    if (!p || p.id === this.sessionID) return;
    this.selectedPeer = p;
    document.querySelectorAll('.peer-card').forEach(c => c.classList.remove('selected'));
    document.querySelector(`.peer-card[data-peer-id="${id}"]`)?.classList.add('selected');
    this.els.dropZone.classList.remove('no-target');
    this.els.dropHint.textContent = `Sending to: ${p.name}`;
    this.els.dropHint.style.color = 'var(--green)';
    this.toast(`Selected: ${p.name}`, 'info');
  }

  // ─── Phase 1: Send metadata, hold files ─────────────────────────────

  async sendFiles(fileList) {
    if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }

    // IMPORTANT: Copy files into a stable Array immediately.
    // FileList is a live reference that becomes empty when the input is cleared.
    const filesArray = Array.from(fileList);

    const fileInfos = [];
    for (const f of filesArray) fileInfos.push({ name: f.name, size: f.size, type: f.type || 'application/octet-stream' });

    const totalSize = fileInfos.reduce((s, f) => s + f.size, 0);

    // Send metadata only.
    let result;
    try {
      const resp = await fetch(`/api/request-transfer/${this.selectedPeer.id}`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Session-ID': this.sessionID || '',
          'X-Sender-Name': this.els.deviceName.value || 'Browser User',
        },
        body: JSON.stringify({ files: fileInfos }),
      });
      if (!resp.ok) throw new Error((await resp.json().catch(() => ({}))).error || 'Request failed');
      result = await resp.json();
    } catch (err) {
      this.toast(`Send failed: ${err.message}`, 'error');
      return;
    }

    const serverID = result.id;

    // Hold files in memory until accepted.
    this.pendingFiles.set(serverID, filesArray);

    // Add to UI.
    this.transfers.set(serverID, {
      id: serverID,
      direction: 'out',
      files: fileInfos,
      to: this.selectedPeer.name,
      totalSize,
      status: 'pending',
      message: 'Waiting for acceptance...',
      percent: 0,
      speed: 0,
      bytesSent: 0,
      speedTracker: new SpeedTracker(),
    });
    this.renderTransfers();
    this.toast(`Request sent to ${this.selectedPeer.name}`, 'info');
  }

  // ─── Phase 2: Upload on acceptance ──────────────────────────────────

  startUpload(transferID) {
    const t = this.transfers.get(transferID);
    const files = this.pendingFiles.get(transferID);
    if (!t || !files) return;
    this.pendingFiles.delete(transferID);

    t.status = 'uploading';
    t.message = 'Uploading...';
    this.renderTransfers();

    const formData = new FormData();
    for (const f of files) formData.append('files', f, f.name);

    const xhr = new XMLHttpRequest();
    xhr.open('POST', `/api/upload/${transferID}`);

    xhr.upload.onprogress = (e) => {
      if (!e.lengthComputable) return;
      const pct = (e.loaded / e.total) * 100;
      t.percent = pct;
      t.bytesSent = e.loaded;
      t.speedTracker.record(e.loaded);
      t.speed = t.speedTracker.bytesPerSecond();
      t.message = 'Uploading...';
      this.renderTransferItem(transferID);
    };

    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        t.percent = 100;
        t.bytesSent = t.totalSize;
        t.status = 'complete';
        t.message = 'Delivered';
        t.speed = 0;
      } else {
        t.status = 'rejected';
        t.message = 'Upload failed';
      }
      this.renderTransferItem(transferID);
    };

    xhr.onerror = () => {
      t.status = 'rejected';
      t.message = 'Network error';
      this.renderTransferItem(transferID);
    };

    xhr.send(formData);
  }

  // ─── Incoming progress (via WebSocket, for receiver) ────────────────

  handleProgress(data) {
    let t = this.transfers.get(data.id);
    if (!t) {
      // Receiver may not have added this transfer yet with correct id.
      for (const [, v] of this.transfers) {
        if (v.serverID === data.id) { t = v; break; }
      }
    }
    if (!t) return;
    t.percent = data.percent;
    t.bytesSent = data.bytes_sent;
    t.totalSize = data.bytes_total;
    t.speedTracker = t.speedTracker || new SpeedTracker();
    t.speedTracker.record(data.bytes_sent);
    t.speed = t.speedTracker.bytesPerSecond();
    if (t.status !== 'complete') t.status = 'uploading';
    t.message = t.direction === 'in' ? 'Receiving...' : 'Uploading...';
    this.renderTransferItem(data.id);
  }

  // ─── Transfer complete (receiver gets download links) ───────────────

  handleTransferComplete(data) {
    const files = data.files || [];
    files.forEach(f => this.receivedFiles.unshift(f));
    this.renderReceived();

    let t = this.transfers.get(data.id);
    if (!t) {
      for (const [, v] of this.transfers) {
        if (v.serverID === data.id) { t = v; break; }
      }
    }
    if (t) {
      t.status = 'complete';
      t.percent = 100;
      t.speed = 0;
    }

    // Auto-save files if enabled
    if (this.autoSave && files.length > 0) {
      const dirLabel = this.saveDirHandle ? this.saveDirName : 'Downloads';
      if (t) { t.message = `Saving to ${dirLabel}...`; this.renderTransferItem(t.id); }

      let saved = 0;
      const saveNext = (i) => {
        if (i >= files.length) {
          if (t) { t.message = `Saved ${saved} file(s) to ${dirLabel}`; this.renderTransferItem(t.id); }
          this.toast(`${saved} file(s) saved to ${dirLabel}`, 'success');
          return;
        }
        this.autoSaveFile(files[i]).then(() => {
          saved++;
          saveNext(i + 1);
        }).catch(() => saveNext(i + 1));
      };
      saveNext(0);
    } else {
      if (t) { t.message = 'Complete — click Download below'; this.renderTransferItem(t.id); }
      this.toast(`${files.length} file(s) ready to download!`, 'success');
    }
  }

  // ─── Incoming request modal ─────────────────────────────────────────

  showTransferRequest(data) {
    this.pendingRequest = data;
    const files = data.files || [];
    const total = files.reduce((s, f) => s + f.size, 0);

    let html = '<div class="modal-file-info">';
    html += `<div class="modal-row"><span class="modal-label">From</span><span class="modal-value">${this.esc(data.from_name)}</span></div>`;
    files.forEach(f => {
      html += `<div class="modal-row"><span class="modal-label">File</span><span class="modal-value">${this.esc(f.name)}</span></div>`;
      html += `<div class="modal-row"><span class="modal-label">Size</span><span class="modal-value">${this.fmtSize(f.size)}</span></div>`;
      if (f.type) html += `<div class="modal-row"><span class="modal-label">Type</span><span class="modal-value">${this.esc(f.type)}</span></div>`;
    });
    if (files.length > 1)
      html += `<div class="modal-row"><span class="modal-label">Total</span><span class="modal-value">${files.length} files · ${this.fmtSize(total)}</span></div>`;
    html += '</div>';

    this.els.modalBody.innerHTML = html;
    this.els.modalOverlay.style.display = 'flex';

    // Add to transfer list as incoming.
    this.transfers.set(data.id, {
      id: data.id,
      serverID: data.id,
      direction: 'in',
      files: data.files,
      from: data.from_name,
      totalSize: total,
      status: 'pending',
      message: 'Waiting for your response...',
      percent: 0,
      speed: 0,
      bytesSent: 0,
      speedTracker: new SpeedTracker(),
    });
    this.renderTransfers();
    this.playNotification();
  }

  respondTransfer(accept) {
    if (!this.pendingRequest) return;
    const id = this.pendingRequest.id;
    this.sendWS(accept ? 'accept_transfer' : 'reject_transfer', { id });

    if (accept) {
      this.updateTransfer(id, { status: 'uploading', message: 'Receiving...' });
    } else {
      this.updateTransfer(id, { status: 'rejected', message: 'Rejected' });
      this.toast('Transfer rejected', 'info');
    }

    this.els.modalOverlay.style.display = 'none';
    this.pendingRequest = null;
  }

  // ─── Transfer list rendering ────────────────────────────────────────

  updateTransfer(id, fields) {
    const t = this.transfers.get(id);
    if (t) {
      Object.assign(t, fields);
      this.renderTransferItem(id);
    }
  }

  renderTransfers() {
    const outgoing = [];
    const incoming = [];
    for (const [id, t] of this.transfers) {
      if (t.direction === 'out') outgoing.push(id);
      else incoming.push(id);
    }

    if (outgoing.length === 0) {
      this.els.sendList.innerHTML = '<div class="empty-state small">No outgoing transfers</div>';
    } else {
      this.els.sendList.innerHTML = '';
      for (const id of outgoing) {
        const el = document.createElement('div');
        el.id = `tf-${id}`;
        this.els.sendList.appendChild(el);
        this.renderTransferItem(id);
      }
    }

    if (incoming.length === 0) {
      this.els.recvList.innerHTML = '<div class="empty-state small">No incoming transfers</div>';
    } else {
      this.els.recvList.innerHTML = '';
      for (const id of incoming) {
        const el = document.createElement('div');
        el.id = `tf-${id}`;
        this.els.recvList.appendChild(el);
        this.renderTransferItem(id);
      }
    }
  }

  renderTransferItem(id) {
    const t = this.transfers.get(id);
    if (!t) return;
    const isOut = t.direction === 'out';
    const listEl = isOut ? this.els.sendList : this.els.recvList;

    let el = document.getElementById(`tf-${id}`);
    if (!el) {
      el = document.createElement('div');
      el.id = `tf-${id}`;
      listEl.querySelector('.empty-state')?.remove();
      listEl.appendChild(el);
    }

    const names = (t.files || []).map(f => f.name).join(', ');
    const icon = isOut ? '📤' : '📥';
    const peerLabel = isOut ? `To: ${this.esc(t.to || '?')}` : `From: ${this.esc(t.from || '?')}`;
    const pct = Math.min(t.percent || 0, 100).toFixed(1);
    const isActive = t.status === 'uploading';
    const speedStr = isActive && t.speed > 0 ? this.fmtSpeed(t.speed) : '';
    const sizeStr = `${this.fmtSize(t.bytesSent || 0)} / ${this.fmtSize(t.totalSize || 0)}`;
    const fillCls = isOut ? '' : ' recv-fill';
    const pctCls = isOut ? '' : ' recv';

    el.className = `transfer-item direction-${t.direction}`;
    el.innerHTML = `
      <div class="transfer-icon">${icon}</div>
      <div class="transfer-info">
        <div class="transfer-name">${this.esc(names || 'Transfer')}</div>
        <div class="transfer-meta">${peerLabel}</div>
        <div class="progress-wrap${isActive || t.status === 'complete' ? '' : ' hidden'}">
          <div class="progress-bar"><div class="progress-fill${fillCls}${isActive ? ' animated' : ''}" style="width:${pct}%"></div></div>
          <div class="progress-details">
            <span class="progress-pct${pctCls}">${pct}%</span>
            <span class="progress-size">${sizeStr}</span>
            ${speedStr ? `<span class="progress-speed">${speedStr}</span>` : ''}
          </div>
        </div>
        ${t.message ? `<div class="transfer-message">${this.esc(t.message)}</div>` : ''}
      </div>
      <span class="transfer-status ${t.status}">${t.status}</span>`;
  }

  // ─── Received files ─────────────────────────────────────────────────

  renderReceived() {
    if (this.receivedFiles.length === 0) {
      this.els.receivedList.innerHTML = '<div class="empty-state">No files received yet</div>';
      return;
    }
    this.els.receivedList.innerHTML = this.receivedFiles.map(f => `
      <div class="received-item">
        <div class="file-icon">${this.fileIcon(f.name)}</div>
        <div class="file-info">
          <div class="file-name">${this.esc(f.name)}</div>
          <div class="file-size">${this.fmtSize(f.size)}</div>
        </div>
        ${this.autoSave
          ? `<span class="saved-badge">Saved</span><a href="${f.url}" download class="download-btn secondary" title="Download again">↓</a>`
          : `<a href="${f.url}" download class="download-btn">Download</a>`}
      </div>`).join('');
  }

  // ─── Helpers ────────────────────────────────────────────────────────

  fmtSize(b) {
    if (!b || b === 0) return '0 B';
    const u = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.floor(Math.log(b) / Math.log(1024));
    return (b / Math.pow(1024, i)).toFixed(i > 0 ? 1 : 0) + ' ' + u[i];
  }

  fmtSpeed(bps) {
    if (bps < 1024) return bps.toFixed(0) + ' B/s';
    if (bps < 1048576) return (bps / 1024).toFixed(1) + ' KB/s';
    return (bps / 1048576).toFixed(1) + ' MB/s';
  }

  fileIcon(name) {
    const ext = (name || '').split('.').pop().toLowerCase();
    const m = {
      pdf:'📕',doc:'📘',docx:'📘',txt:'📄',md:'📝',
      jpg:'🖼️',jpeg:'🖼️',png:'🖼️',gif:'🖼️',svg:'🖼️',webp:'🖼️',
      mp4:'🎬',mkv:'🎬',avi:'🎬',mov:'🎬',webm:'🎬',
      mp3:'🎵',wav:'🎵',flac:'🎵',aac:'🎵',ogg:'🎵',
      zip:'📦',tar:'📦',gz:'📦',rar:'📦','7z':'📦',
      js:'⚙️',ts:'⚙️',go:'⚙️',py:'⚙️',rs:'⚙️',java:'⚙️',
      html:'🌐',css:'🎨',json:'📋',xml:'📋',yaml:'📋',
    };
    return m[ext] || '📄';
  }

  esc(s) { const d = document.createElement('div'); d.textContent = s || ''; return d.innerHTML; }

  toast(message, type = 'info') {
    const t = document.createElement('div');
    t.className = `toast ${type}`;
    t.textContent = message;
    this.els.toasts.appendChild(t);
    setTimeout(() => {
      t.style.opacity = '0';
      t.style.transform = 'translateX(40px)';
      t.style.transition = '0.3s ease';
      setTimeout(() => t.remove(), 300);
    }, 4000);
  }

  playNotification() {
    try {
      const ctx = new (window.AudioContext || window.webkitAudioContext)();
      const o = ctx.createOscillator(), g = ctx.createGain();
      o.connect(g); g.connect(ctx.destination);
      o.frequency.setValueAtTime(800, ctx.currentTime);
      o.frequency.setValueAtTime(1000, ctx.currentTime + 0.1);
      g.gain.setValueAtTime(0.1, ctx.currentTime);
      g.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.3);
      o.start(ctx.currentTime); o.stop(ctx.currentTime + 0.3);
    } catch (_) {}
  }
}

document.addEventListener('DOMContentLoaded', () => { window.sparkx = new SparkXApp(); });
