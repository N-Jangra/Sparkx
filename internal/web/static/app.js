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
    this.autoSave = localStorage.getItem('sparkx_autosave') !== 'false';
    this.saveDirHandle = null;
    this.saveDirName = localStorage.getItem('sparkx_savedir_name') || '';

    // Transfer settings
    this.settings = {
      protocol: localStorage.getItem('sparkx_protocol') || 'https',
      compression: localStorage.getItem('sparkx_compression') === 'true',
      chunkSize: parseInt(localStorage.getItem('sparkx_chunksize') || '2', 10),
      e2e: localStorage.getItem('sparkx_e2e') === 'true',
    };
    this.serverInfo = {};

    this.userName = localStorage.getItem('sparkx_username') || this.generateName();
    localStorage.setItem('sparkx_username', this.userName);

    this.initDOM();
    this.initEvents();
    this.fetchServerInfo();
    this.connect();
  }

  generateName() {
    const adj = ['Swift','Bright','Silent','Cosmic','Neon','Turbo','Mystic','Solar','Cyber','Nova',
                 'Lunar','Pixel','Storm','Blaze','Frost','Zen','Echo','Dash','Pulse','Spark',
                 'Shadow','Crystal','Thunder','Velvet','Iron','Golden','Arctic','Amber','Ruby','Jade'];
    const ani = ['Fox','Hawk','Wolf','Panda','Tiger','Eagle','Otter','Lynx','Raven','Falcon',
                 'Bear','Cobra','Dolphin','Jaguar','Phoenix','Owl','Shark','Viper','Crane','Bison',
                 'Koala','Mantis','Panther','Gecko','Heron','Moose','Osprey','Badger','Coyote','Drake'];
    return adj[Math.floor(Math.random() * adj.length)] + ' ' + ani[Math.floor(Math.random() * ani.length)];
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
      imgInput: document.getElementById('imgInput'),
      vidInput: document.getElementById('vidInput'),
      zipInput: document.getElementById('zipInput'),
      folderInput: document.getElementById('folderInput'),
      optFiles: document.getElementById('optFiles'),
      optImages: document.getElementById('optImages'),
      optVideos: document.getElementById('optVideos'),
      optFolder: document.getElementById('optFolder'),
      optZips: document.getElementById('optZips'),
      optText: document.getElementById('optText'),
      textCompose: document.getElementById('textCompose'),
      textInput: document.getElementById('textInput'),
      textSend: document.getElementById('textSend'),
      textCancel: document.getElementById('textCancel'),
      settingsBtn: document.getElementById('settingsBtn'),
      settingsOverlay: document.getElementById('settingsOverlay'),
      settingsClose: document.getElementById('settingsClose'),
      compressionToggle: document.getElementById('compressionToggle'),
      e2eToggle: document.getElementById('e2eToggle'),
      infoServer: document.getElementById('infoServer'),
      infoProtocol: document.getElementById('infoProtocol'),
      infoFingerprint: document.getElementById('infoFingerprint'),
      infoVersion: document.getElementById('infoVersion'),
      infoNetwork: document.getElementById('infoNetwork'),
      infoReceivePath: document.getElementById('infoReceivePath'),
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
      refreshPeersBtn: document.getElementById('refreshPeersBtn'),
      mobileTabs: document.getElementById('mobileTabs'),
      sidebarPanel: document.getElementById('sidebarPanel'),
      sendPanel: document.getElementById('sendPanel'),
      recvPanel: document.getElementById('recvPanel'),
    };
    this.els.deviceName.value = this.userName;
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
      nameTimer = setTimeout(() => {
        const name = this.els.deviceName.value.trim();
        if (name) {
          this.userName = name;
          localStorage.setItem('sparkx_username', name);
          this.sendWS('set_name', { name });
        }
      }, 500);
    });

    // Drop zone (drag-and-drop only, no click)
    const dz = this.els.dropZone;
    dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('drag-over'); });
    dz.addEventListener('dragleave', () => dz.classList.remove('drag-over'));
    dz.addEventListener('drop', (e) => {
      e.preventDefault();
      dz.classList.remove('drag-over');
      if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }
      this.handleDrop(e.dataTransfer);
    });

    // Send option buttons
    const requirePeer = (fn) => {
      if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }
      fn();
    };
    this.els.optFiles.addEventListener('click', () => requirePeer(() => this.els.fileInput.click()));
    this.els.optImages.addEventListener('click', () => requirePeer(() => this.els.imgInput.click()));
    this.els.optVideos.addEventListener('click', () => requirePeer(() => this.els.vidInput.click()));
    this.els.optFolder.addEventListener('click', () => requirePeer(() => this.els.folderInput.click()));
    this.els.optZips.addEventListener('click', () => requirePeer(() => this.els.zipInput.click()));
    this.els.optText.addEventListener('click', () => requirePeer(() => this.toggleTextCompose(true)));

    // File input change handlers
    const bindInput = (el, isFolder) => {
      el.addEventListener('change', () => {
        if (el.files.length > 0) this.sendFiles(el.files, isFolder);
        el.value = '';
      });
    };
    bindInput(this.els.fileInput, false);
    bindInput(this.els.imgInput, false);
    bindInput(this.els.vidInput, false);
    bindInput(this.els.zipInput, false);
    bindInput(this.els.folderInput, true);

    // Text compose
    this.els.textCancel.addEventListener('click', () => this.toggleTextCompose(false));
    this.els.textSend.addEventListener('click', () => this.sendText());

    // Settings modal
    this.els.settingsBtn.addEventListener('click', () => this.openSettings());
    this.els.settingsClose.addEventListener('click', () => this.closeSettings());
    this.els.settingsOverlay.addEventListener('click', (e) => {
      if (e.target === this.els.settingsOverlay) this.closeSettings();
    });

    // Protocol radios
    document.querySelectorAll('input[name="protocol"]').forEach(r => {
      r.addEventListener('change', () => {
        if (r.value === 'http' && this.serverInfo && this.serverInfo.tls_enabled) {
          this.toast('Server is running HTTPS — restart with --no-tls to use HTTP', 'warning');
          const httpsRadio = document.querySelector('input[name="protocol"][value="https"]');
          if (httpsRadio) { httpsRadio.checked = true; }
          return;
        }
        this.settings.protocol = r.value;
        localStorage.setItem('sparkx_protocol', r.value);
        this.toast(`Protocol: ${r.value.toUpperCase()}`, 'info');
      });
    });

    // Chunk size radios
    document.querySelectorAll('input[name="chunkSize"]').forEach(r => {
      r.addEventListener('change', () => {
        this.settings.chunkSize = parseInt(r.value, 10);
        localStorage.setItem('sparkx_chunksize', r.value);
        this.toast(`Chunk size: ${r.value} MB`, 'info');
      });
    });

    // Compression toggle
    this.els.compressionToggle.addEventListener('change', () => {
      this.settings.compression = this.els.compressionToggle.checked;
      localStorage.setItem('sparkx_compression', this.settings.compression);
      this.toast(`Compression: ${this.settings.compression ? 'ON' : 'OFF'}`, 'info');
    });

    // E2E toggle
    this.els.e2eToggle.addEventListener('change', () => {
      this.settings.e2e = this.els.e2eToggle.checked;
      localStorage.setItem('sparkx_e2e', this.settings.e2e);
      this.toast(`E2E Encryption: ${this.settings.e2e ? 'ON' : 'OFF'}`, 'info');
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
    if (this.els.refreshPeersBtn) {
      this.els.refreshPeersBtn.addEventListener('click', () => this.refreshPeers());
    }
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

    if (tab === 'peers') {
      sidebar.classList.add('mobile-visible');
      this.renderPeers();
    } else if (tab === 'send') send.classList.add('mobile-visible');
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

  // ─── Settings modal ────────────────────────────────────────────────

  openSettings() {
    this.syncSettingsUI();
    this.fetchServerInfo();
    this.els.settingsOverlay.style.display = 'flex';
  }

  closeSettings() {
    this.els.settingsOverlay.style.display = 'none';
  }

  syncSettingsUI() {
    const protoRadio = document.querySelector(`input[name="protocol"][value="${this.settings.protocol}"]`);
    if (protoRadio) protoRadio.checked = true;

    const chunkRadio = document.querySelector(`input[name="chunkSize"][value="${this.settings.chunkSize}"]`);
    if (chunkRadio) chunkRadio.checked = true;

    this.els.compressionToggle.checked = this.settings.compression;
    this.els.e2eToggle.checked = this.settings.e2e;
  }

  async fetchServerInfo() {
    try {
      const resp = await fetch('/api/server-info');
      if (!resp.ok) return;
      this.serverInfo = await resp.json();

      if (this.serverInfo.tls_enabled && this.settings.protocol === 'http') {
        this.settings.protocol = 'https';
        localStorage.setItem('sparkx_protocol', 'https');
      }
      if (!this.serverInfo.tls_enabled && this.settings.protocol === 'https') {
        this.settings.protocol = 'http';
        localStorage.setItem('sparkx_protocol', 'http');
      }

      if (this.els.infoServer) {
        this.els.infoServer.textContent = this.serverInfo.device_name || '—';
        this.els.infoProtocol.textContent = this.serverInfo.tls_enabled ? 'HTTPS (TLS 1.3)' : 'HTTP (no TLS)';
        this.els.infoFingerprint.textContent = this.serverInfo.fingerprint || 'N/A';
        this.els.infoVersion.textContent = this.serverInfo.version || '—';
        this.els.infoNetwork.textContent = this.detectNetwork();
        if (this.els.infoReceivePath) {
          this.els.infoReceivePath.textContent = this.serverInfo.receive_path || '—';
          this.els.infoReceivePath.title = this.serverInfo.receive_path ? 'Server saves received files here (set with --receive-dir)' : '';
        }
      }
    } catch (_) {}
  }

  detectNetwork() {
    const conn = navigator.connection || navigator.mozConnection || navigator.webkitConnection;
    if (!conn) return 'Unknown';
    const type = conn.type || conn.effectiveType || '';
    if (type === 'ethernet' || type === 'wired') return 'Wired (Ethernet)';
    if (type === 'wifi') return 'WiFi';
    if (type === 'cellular') return 'Cellular';
    if (conn.effectiveType) return `${conn.effectiveType.toUpperCase()} (${conn.downlink || '?'} Mbps)`;
    return type || 'Unknown';
  }

  // ─── Text compose ─────────────────────────────────────────────────

  toggleTextCompose(show) {
    this.els.textCompose.style.display = show ? 'flex' : 'none';
    if (show) this.els.textInput.focus();
    else this.els.textInput.value = '';
  }

  async sendText() {
    const text = this.els.textInput.value.trim();
    if (!text) { this.toast('Enter a message', 'warning'); return; }
    if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }

    try {
      const resp = await fetch(`/api/request-transfer/${this.selectedPeer.id}`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Session-ID': this.sessionID || '',
          'X-Sender-Name': this.els.deviceName.value || 'Browser User',
        },
        body: JSON.stringify({ text, files: [] }),
      });
      if (!resp.ok) throw new Error((await resp.json().catch(() => ({}))).error || 'Request failed');
      const result = await resp.json();

      this.transfers.set(result.id, {
        id: result.id,
        direction: 'out',
        files: [{ name: `Text: "${text.substring(0, 30)}${text.length > 30 ? '...' : ''}"`, size: text.length }],
        to: this.selectedPeer.name,
        totalSize: text.length,
        status: 'pending',
        message: 'Waiting for acceptance...',
        percent: 0,
        speed: 0,
        bytesSent: 0,
        speedTracker: new SpeedTracker(),
      });
      this.renderTransfers();
      this.toggleTextCompose(false);
      this.toast(`Text sent to ${this.selectedPeer.name}`, 'info');
    } catch (err) {
      this.toast(`Send failed: ${err.message}`, 'error');
    }
  }

  // ─── Save settings helpers ─────────────────────────────────────────

  updateSaveUI() {
    this.els.autoSaveToggle.checked = this.autoSave;
    const hasAPI = typeof window.showDirectoryPicker === 'function';
    if (this.saveDirHandle) {
      this.els.saveDirLabel.textContent = this.saveDirName || this.saveDirHandle.name;
      this.els.saveDirLabel.title = this.saveDirName || this.saveDirHandle.name;
    } else {
      this.els.saveDirLabel.textContent = hasAPI ? 'Browser default (Downloads)' : 'Downloads';
      this.els.saveDirLabel.title = 'Click Change to pick a folder, or files go to Downloads';
    }
    this.els.changeDirBtn.style.display = '';
    this.els.changeDirBtn.textContent = hasAPI ? 'Change' : 'Change';
    this.els.changeDirBtn.title = hasAPI ? 'Choose folder to save received files' : 'Use Chrome or Edge to choose a folder. Here, files save to Downloads.';
    const hint = document.getElementById('saveDirHint');
    if (hint) {
      hint.textContent = hasAPI ? '' : 'Use Chrome or Edge to choose a folder. Here, files save to Downloads.';
      hint.style.display = hasAPI ? 'none' : 'block';
    }
  }

  async pickSaveDirectory() {
    if (typeof window.showDirectoryPicker !== 'function') {
      this.toast('Use Chrome or Edge to choose a folder. Here, files save to Downloads.', 'info');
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
    const decode = (s) => { try { return decodeURIComponent(s); } catch (_) { return s; } };
    const fullName = decode(file.name);
    const baseName = fullName.includes('/') ? fullName.split('/').pop() : fullName;
    const pathParts = fullName.includes('/') ? fullName.split('/') : [];
    const dirParts = pathParts.slice(0, -1);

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

        // Navigate into subdirectories, creating them as needed
        let dir = this.saveDirHandle;
        for (const part of dirParts) {
          if (part && part !== '.' && part !== '..') {
            dir = await dir.getDirectoryHandle(part, { create: true });
          }
        }

        const fileHandle = await dir.getFileHandle(baseName, { create: true });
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
    const a = document.createElement('a');
    a.href = file.url;
    a.download = baseName;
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

  async refreshPeers() {
    try {
      const resp = await fetch('/api/peers');
      if (!resp.ok) throw new Error('Failed to fetch');
      this.peers = await resp.json();
      this.renderPeers();
      this.toast('Peer list refreshed', 'info');
    } catch (err) {
      this.toast('Could not refresh peers', 'error');
    }
  }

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
    const avatarIcon = web ? this.icon('globe') : this.icon('desktop');
    return `<div class="${cls.join(' ')}" data-peer-id="${p.id}">
      <div class="peer-avatar${web ? ' web-avatar' : ''}">${avatarIcon}</div>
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

  // ─── Drag-and-drop with folder support ──────────────────────────────

  async handleDrop(dataTransfer) {
    const items = dataTransfer.items;
    if (!items || items.length === 0) {
      if (dataTransfer.files.length > 0) this.sendFiles(dataTransfer.files);
      return;
    }

    const entries = [];
    for (let i = 0; i < items.length; i++) {
      const entry = items[i].webkitGetAsEntry ? items[i].webkitGetAsEntry() : null;
      if (entry) entries.push(entry);
    }

    if (entries.length === 0) {
      if (dataTransfer.files.length > 0) this.sendFiles(dataTransfer.files);
      return;
    }

    const files = [];
    const readEntry = (entry, path) => {
      return new Promise((resolve) => {
        if (entry.isFile) {
          entry.file(f => {
            f._relativePath = path + f.name;
            files.push(f);
            resolve();
          }, () => resolve());
        } else if (entry.isDirectory) {
          const reader = entry.createReader();
          const readBatch = () => {
            reader.readEntries(async (batch) => {
              if (batch.length === 0) { resolve(); return; }
              for (const child of batch) await readEntry(child, path + entry.name + '/');
              readBatch();
            }, () => resolve());
          };
          readBatch();
        } else {
          resolve();
        }
      });
    };

    this.toast('Reading folder contents...', 'info');
    for (const entry of entries) await readEntry(entry, '');

    if (files.length === 0) {
      this.toast('No files found in folder', 'warning');
      return;
    }
    this.toast(`Found ${files.length} file(s)`, 'info');
    this.sendFiles(files, true);
  }

  // ─── Phase 1: Send metadata, hold files ─────────────────────────────

  async sendFiles(fileList, isFolder = false) {
    if (!this.selectedPeer) { this.toast('Select a device first', 'warning'); return; }

    const filesArray = Array.from(fileList);

    const decodeName = (s) => { try { return decodeURIComponent(s); } catch (_) { return s; } };

    let folderName = '';
    const fileInfos = [];
    for (const f of filesArray) {
      let relPath = f._relativePath || f.webkitRelativePath || '';
      relPath = decodeName(relPath);
      f._cleanPath = relPath;
      const name = isFolder && relPath ? relPath : decodeName(f.name);
      fileInfos.push({ name, size: f.size, type: f.type || 'application/octet-stream' });

      if (isFolder && relPath && !folderName) {
        const firstSlash = relPath.indexOf('/');
        folderName = firstSlash > 0 ? relPath.substring(0, firstSlash) : '';
      }
    }

    const totalSize = fileInfos.reduce((s, f) => s + f.size, 0);

    let result;
    try {
      const resp = await fetch(`/api/request-transfer/${this.selectedPeer.id}`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Session-ID': this.sessionID || '',
          'X-Sender-Name': this.els.deviceName.value || 'Browser User',
          'X-Protocol': this.settings.protocol,
          'X-Compression': this.settings.compression ? '1' : '0',
          'X-Chunk-Size': String(this.settings.chunkSize),
          'X-E2E': this.settings.e2e ? '1' : '0',
        },
        body: JSON.stringify({ files: fileInfos, folder_name: folderName }),
      });
      if (!resp.ok) throw new Error((await resp.json().catch(() => ({}))).error || 'Request failed');
      result = await resp.json();
    } catch (err) {
      this.toast(`Send failed: ${err.message}`, 'error');
      return;
    }

    const serverID = result.id;

    this.pendingFiles.set(serverID, filesArray);

    const sTags = [];
    if (this.settings.compression) sTags.push('Compressed');
    if (this.settings.e2e) sTags.push('E2E');
    sTags.push(`${this.settings.chunkSize}MB`);
    sTags.push(this.settings.protocol.toUpperCase());

    this.transfers.set(serverID, {
      id: serverID,
      direction: 'out',
      files: fileInfos,
      folderName,
      to: this.selectedPeer.name,
      totalSize,
      status: 'pending',
      message: 'Waiting for acceptance...',
      percent: 0,
      speed: 0,
      bytesSent: 0,
      settingsLabel: sTags.join(' · '),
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
    const decodeName = (s) => { try { return decodeURIComponent(s); } catch (_) { return s; } };
    for (const f of files) {
      const name = f._cleanPath || decodeName(f._relativePath || f.webkitRelativePath || f.name);
      formData.append('files', f, name);
    }

    const uploadURL = `/api/upload/${transferID}`;

    const settingsTags = [];
    if (this.settings.compression) settingsTags.push('Compressed');
    if (this.settings.e2e) settingsTags.push('E2E');
    settingsTags.push(`${this.settings.chunkSize}MB chunks`);
    t.settingsLabel = settingsTags.join(' · ');

    const xhr = new XMLHttpRequest();
    xhr.open('POST', uploadURL);
    xhr.setRequestHeader('X-Compression', this.settings.compression ? '1' : '0');
    xhr.setRequestHeader('X-Chunk-Size', String(this.settings.chunkSize));
    xhr.setRequestHeader('X-E2E', this.settings.e2e ? '1' : '0');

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
    const folderName = data.folder_name || '';

    let html = '<div class="modal-file-info">';
    html += `<div class="modal-row"><span class="modal-label">From</span><span class="modal-value">${this.esc(data.from_name)}</span></div>`;

    if (folderName) {
      html += `<div class="modal-row"><span class="modal-label">Folder</span><span class="modal-value">${this.icon('folder')} ${this.esc(folderName)}</span></div>`;
      html += `<div class="modal-row"><span class="modal-label">Contents</span><span class="modal-value">${files.length} files · ${this.fmtSize(total)}</span></div>`;
    } else if (files.length === 1) {
      html += `<div class="modal-row"><span class="modal-label">File</span><span class="modal-value">${this.esc(files[0].name)}</span></div>`;
      html += `<div class="modal-row"><span class="modal-label">Size</span><span class="modal-value">${this.fmtSize(files[0].size)}</span></div>`;
      if (files[0].type) html += `<div class="modal-row"><span class="modal-label">Type</span><span class="modal-value">${this.esc(files[0].type)}</span></div>`;
    } else {
      html += `<div class="modal-row"><span class="modal-label">Files</span><span class="modal-value">${files.length} files</span></div>`;
      html += `<div class="modal-row"><span class="modal-label">Total size</span><span class="modal-value">${this.fmtSize(total)}</span></div>`;
    }
    html += '</div>';

    this.els.modalBody.innerHTML = html;
    this.els.modalOverlay.style.display = 'flex';

    this.transfers.set(data.id, {
      id: data.id,
      serverID: data.id,
      direction: 'in',
      files: data.files,
      folderName: folderName,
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

    const fileCount = (t.files || []).length;
    let displayName;
    let displayNameSafe;
    if (t.folderName) {
      displayName = `${t.folderName} (${fileCount} files)`;
      displayNameSafe = `${this.icon('folder')} ${this.esc(t.folderName)} (${fileCount} files)`;
    } else if (fileCount <= 1) {
      displayName = (t.files && t.files[0]) ? t.files[0].name : 'Transfer';
      displayNameSafe = this.esc(displayName);
    } else {
      displayName = `${fileCount} files · ${this.fmtSize(t.totalSize || 0)}`;
      displayNameSafe = this.esc(displayName);
    }
    const dirIcon = isOut ? this.icon('send') : this.icon('receive');
    const peerLabel = isOut ? `To: ${this.esc(t.to || '?')}` : `From: ${this.esc(t.from || '?')}`;
    const pct = Math.min(t.percent || 0, 100).toFixed(1);
    const isActive = t.status === 'uploading';
    const speedStr = isActive && t.speed > 0 ? this.fmtSpeed(t.speed) : '';
    const sizeStr = `${this.fmtSize(t.bytesSent || 0)} / ${this.fmtSize(t.totalSize || 0)}`;
    const fillCls = isOut ? '' : ' recv-fill';
    const pctCls = isOut ? '' : ' recv';

    const settingsLabel = t.settingsLabel ? `<div class="transfer-settings-label">${this.esc(t.settingsLabel)}</div>` : '';

    el.className = `transfer-item direction-${t.direction}`;
    el.innerHTML = `
      <div class="transfer-icon">${dirIcon}</div>
      <div class="transfer-info">
        <div class="transfer-name">${displayNameSafe}</div>
        <div class="transfer-meta">${peerLabel}${settingsLabel}</div>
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
    const decode = (s) => { try { return decodeURIComponent(s); } catch (_) { return s; } };
    this.els.receivedList.innerHTML = this.receivedFiles.map(f => {
      const displayName = decode(f.name);
      const baseName = displayName.includes('/') ? displayName.split('/').pop() : displayName;
      return `
      <div class="received-item">
        <div class="file-icon">${this.fileIcon(baseName)}</div>
        <div class="file-info">
          <div class="file-name" title="${this.esc(displayName)}">${this.esc(baseName)}</div>
          <div class="file-size">${this.fmtSize(f.size)}</div>
        </div>
        ${this.autoSave
          ? `<span class="saved-badge">Saved</span><a href="${f.url}" download="${this.esc(baseName)}" class="download-btn secondary" title="Download again">${this.icon('download')}</a>`
          : `<a href="${f.url}" download="${this.esc(baseName)}" class="download-btn">${this.icon('download')} Download</a>`}
      </div>`;
    }).join('');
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

  icon(id) {
    return `<svg class="icon" aria-hidden="true"><use href="#icon-${id}"></use></svg>`;
  }

  fileIcon(name) {
    const ext = (name || '').split('.').pop().toLowerCase();
    const m = {
      pdf:'doc',doc:'doc',docx:'doc',txt:'file',md:'doc',
      jpg:'image',jpeg:'image',png:'image',gif:'image',svg:'image',webp:'image',
      mp4:'video',mkv:'video',avi:'video',mov:'video',webm:'video',
      mp3:'music',wav:'music',flac:'music',aac:'music',ogg:'music',
      zip:'archive',tar:'archive',gz:'archive',rar:'archive','7z':'archive',
      js:'code',ts:'code',go:'code',py:'code',rs:'code',java:'code',
      html:'code',css:'code',json:'doc',xml:'doc',yaml:'doc',
    };
    const iconId = m[ext] || 'file';
    return this.icon(iconId);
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
