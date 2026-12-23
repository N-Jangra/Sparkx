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
    return dt === 0 ? 0 : (last.bytes - first.bytes) / dt;
  }
}

const fmtSize = (b) => {
  if (!b || b === 0) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.floor(Math.log(b) / Math.log(1024));
  return (b / Math.pow(1024, i)).toFixed(i > 0 ? 1 : 0) + ' ' + u[i];
};

const fmtSpeed = (bps) => {
  if (bps < 1024) return bps.toFixed(0) + ' B/s';
  if (bps < 1048576) return (bps / 1024).toFixed(1) + ' KB/s';
  return (bps / 1048576).toFixed(1) + ' MB/s';
};

// Safe in both element content and quoted attributes.
const escapeHTML = (str) => String(str ?? '').replace(/[&<>"']/g,
  c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

const getFileIcon = (name) => {
  const ext = (name || '').split('.').pop().toLowerCase();
  const m = {
    pdf:'doc',doc:'doc',docx:'doc',txt:'file',md:'doc',
    jpg:'image',jpeg:'image',png:'image',gif:'image',svg:'image',webp:'image',
    mp4:'video',mkv:'video',avi:'video',mov:'video',webm:'video',
    mp3:'music',wav:'music',flac:'music',aac:'music',ogg:'music',
    zip:'archive',tar:'archive',gz:'archive',rar:'archive','7z':'archive',
    js:'code',ts:'code',go:'code',py:'code',rs:'code',java:'code',html:'code',css:'code',json:'doc'
  };
  return m[ext] || 'file';
};

class SparkXApp {
  constructor() {
    this.ws = null;
    this.sessionID = null;
    this.tunnelURL = '';
    this.peers = [];
    this.transfers = new Map();
    this.pendingRequests = new Map();
    this.activeRequestID = null;
    this.pendingFiles = new Map();
    this.uploadXHR = new Map();
    this.reconnectDelay = 1000;
    this.currentTransferId = null;
    this.sendStep = 'files';
    this.lang = localStorage.getItem('sparkx_lang') || 'en';
    this.theme = localStorage.getItem('sparkx_theme') || 'default';

    this.stagedFiles = [];
    this.stagedOriginalFiles = [];
    this.stagedFolderName = '';
    this.stagedText = null;

    this.autoSave = localStorage.getItem('sparkx_autosave') !== 'false';
    this.saveDirHandle = null;
    this.saveDirName = localStorage.getItem('sparkx_savedir_name') || '';
    this.autoAccept = localStorage.getItem('sparkx_autoaccept') === 'true';
    this.pinEnabled = localStorage.getItem('sparkx_pin_enabled') === 'true';
    this.pinCode = localStorage.getItem('sparkx_pin_code') || '';
    this.mediaSave = localStorage.getItem('sparkx_media_save') === 'true';
    this.mediaDirHandle = null;
    this.mediaDirName = localStorage.getItem('sparkx_media_dir_name') || '';
    this.discoveryTimeoutSec = parseInt(localStorage.getItem('sparkx_discovery_timeout') || '30', 10);
    this.settings = {
      protocol: localStorage.getItem('sparkx_protocol') || 'https',
      compression: localStorage.getItem('sparkx_compression') === 'true',
    };
    this.isAndroidApp = !!window.Android;

    this.userName = localStorage.getItem('sparkx_username') || this.generateName();
    localStorage.setItem('sparkx_username', this.userName);

    this.initDOM();
    this.configurePlatform();
    this.initEvents();
    this.fetchServerInfo();
    this.connect();
  }

  generateName() {
    const adj = ['Swift','Bright','Silent','Cosmic','Neon','Turbo','Mystic','Solar','Nova','Lunar','Frost','Zen','Echo','Spark'];
    const ani = ['Fox','Hawk','Wolf','Panda','Tiger','Eagle','Otter','Raven','Bear','Dolphin','Owl','Crane'];
    return adj[Math.floor(Math.random() * adj.length)] + ' ' + ani[Math.floor(Math.random() * ani.length)];
  }

  configurePlatform() {
    if (!this.isAndroidApp) return;
    window.Android.setMediaSave(this.mediaSave);
    // Other devices always connect over HTTPS; this is not switchable.
    this.settings.protocol = 'https';
    localStorage.setItem('sparkx_protocol', 'https');
    if (this.els.setProtocolSelect) {
      this.els.setProtocolSelect.value = 'https';
      this.els.setProtocolSelect.disabled = true;
    }
  }

  initDOM() {
    this.els = {
      navItems: document.querySelectorAll('.nav-item'),
      views: document.querySelectorAll('.view'),
      deviceName: document.getElementById('deviceName'),
      tunnelLink: document.getElementById('tunnelLink'),
      tunnelCopyBtn: document.getElementById('tunnelCopyBtn'),
      connStatus: document.getElementById('connStatus'),
      historyBtn: document.getElementById('historyBtn'),
      bottomNav: document.getElementById('bottomNav'),
      tunnelList: document.getElementById('tunnelList'),
      tunnelRefreshBtn: document.getElementById('tunnelRefreshBtn'),

      peerList: document.getElementById('peerList'),
      sendList: document.getElementById('sendList'),
      recvList: document.getElementById('recvList'),
      historyList: document.getElementById('historyList'),
      historyClearAll: document.getElementById('historyClearAll'),

      optFiles: document.getElementById('optFiles'),
      optMedia: document.getElementById('optMedia'),
      optPaste: document.getElementById('optPaste'),
      optFolder: document.getElementById('optFolder'),
      optApps: document.getElementById('optApps'),
      optText: document.getElementById('optText'),
      fileInput: document.getElementById('fileInput'),
      mediaInput: document.getElementById('mediaInput'),
      appsInput: document.getElementById('appsInput'),
      folderInput: document.getElementById('folderInput'),

      stagedArea: document.getElementById('stagedArea'),
      stagedTitle: document.getElementById('stagedTitle'),
      stagedList: document.getElementById('stagedList'),
      clearStagedBtn: document.getElementById('clearStagedBtn'),
      sendNextBtn: document.getElementById('sendNextBtn'),
      sendBackBtn: document.getElementById('sendBackBtn'),
      sendStepFiles: document.getElementById('sendStepFiles'),
      sendStepRadar: document.getElementById('sendStepRadar'),
      radarField: document.getElementById('radarField'),
      textComposeModal: document.getElementById('textComposeModal'),
      textInput: document.getElementById('textInput'),
      textStage: document.getElementById('textStage'),
      textCancel: document.getElementById('textCancel'),
      appsModal: document.getElementById('appsModal'),
      appsList: document.getElementById('appsList'),
      appsCancel: document.getElementById('appsCancel'),
      appsStageBtn: document.getElementById('appsStageBtn'),
      appsPickBtn: document.getElementById('appsPickBtn'),
      firewallHelpBtn: document.getElementById('firewallHelpBtn'),
      firewallOverlay: document.getElementById('firewallOverlay'),
      firewallCloseBtn: document.getElementById('firewallCloseBtn'),
      firewallIntro: document.getElementById('firewallIntro'),
      firewallSteps: document.getElementById('firewallSteps'),

      qsOn: document.getElementById('qsOn'),
      qsOff: document.getElementById('qsOff'),
      saveDirDisplay: document.getElementById('saveDirDisplay'),
      setToggleAutoSave: document.getElementById('setToggleAutoSave'),
      setSaveDirLabel: document.getElementById('setSaveDirLabel'),
      setChangeDirBtn: document.getElementById('setChangeDirBtn'),
      setToggleComp: document.getElementById('setToggleComp'),
      setToggleAutoAccept: document.getElementById('setToggleAutoAccept'),
      setTogglePin: document.getElementById('setTogglePin'),
      setPinInput: document.getElementById('setPinInput'),
      setToggleMediaSave: document.getElementById('setToggleMediaSave'),
      setMediaDirLabel: document.getElementById('setMediaDirLabel'),
      setMediaDirBtn: document.getElementById('setMediaDirBtn'),
      serverPortInput: document.getElementById('serverPortInput'),
      discoveryTimeoutSelect: document.getElementById('discoveryTimeoutSelect'),
      applyServerSettingsBtn: document.getElementById('applyServerSettingsBtn'),
      infoServer: document.getElementById('infoServer'),
      infoProtocol: document.getElementById('infoProtocol'),
      infoFingerprint: document.getElementById('infoFingerprint'),
      infoVersion: document.getElementById('infoVersion'),
      infoNetwork: document.getElementById('infoNetwork'),

      modalOverlay: document.getElementById('modalOverlay'),
      modalSender: document.getElementById('modalSender'),
      modalBody: document.getElementById('modalBody'),
      pinBlock: document.getElementById('pinBlock'),
      pinInput: document.getElementById('pinInput'),
      btnAccept: document.getElementById('btnAccept'),
      btnReject: document.getElementById('btnReject'),
      toasts: document.getElementById('toasts'),
      transferTitle: document.getElementById('transferTitle'),
      transferStatus: document.getElementById('transferStatus'),
      transferMeta: document.getElementById('transferMeta'),
      transferDetail: document.getElementById('transferDetail'),
      transferFiles: document.getElementById('transferFiles'),
      transferProgressBar: document.getElementById('transferProgressBar'),
      transferProgressFill: document.getElementById('transferProgressFill'),
      transferPercent: document.getElementById('transferPercent'),
      transferCancelBtn: document.getElementById('transferCancelBtn'),
      transferPrimaryBtn: document.getElementById('transferPrimaryBtn')
      ,
      setProtocolSelect: document.getElementById('setProtocolSelect'),
      themeSelect: document.getElementById('themeSelect'),
      languageSelect: document.getElementById('languageSelect')
    };

    this.els.deviceName.value = this.userName;
    this.applyTheme(this.theme);
    if (this.els.languageSelect) this.els.languageSelect.value = this.lang;
    this.applyLanguage(this.lang);
    this.updateSaveUI();
    this.syncSettingsUI();
  }

  initEvents() {
    this.els.navItems.forEach(item => {
      item.addEventListener('click', () => this.switchTab(item.dataset.tab));
    });
    if (this.els.bottomNav) {
      this.els.bottomNav.querySelectorAll('.bottom-nav-btn').forEach(btn => {
        btn.addEventListener('click', () => this.switchTab(btn.dataset.tab));
      });
    }
    if (this.els.historyBtn) {
      this.els.historyBtn.addEventListener('click', () => this.switchTab('history'));
    }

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

    this.els.optFiles.addEventListener('click', () => this.els.fileInput.click());
    if (this.els.optMedia) this.els.optMedia.addEventListener('click', () => this.els.mediaInput.click());
    if (this.els.optApps) this.els.optApps.addEventListener('click', () => this.openAppsModal());
    if (this.els.optPaste) this.els.optPaste.addEventListener('click', () => this.handlePaste());
    this.els.optFolder.addEventListener('click', () => {
      window.sparkxFolderPaths = null;
      window.Android?.pickFolderNext();
      window.webkit?.messageHandlers?.sparkxFolder?.postMessage(1);
      this.els.folderInput.click();
    });
    this.els.optText.addEventListener('click', () => {
      this.els.textComposeModal.style.display = 'flex';
      this.els.textInput.focus();
    });

    const bindInput = (el, isFolder) => {
      el.addEventListener('change', () => {
        if (el.files.length > 0) {
          // The native pickers report folder-relative paths separately.
          let paths = isFolder ? window.sparkxFolderPaths : null;
          if (isFolder && this.isAndroidApp) paths = JSON.parse(window.Android.getFolderPaths());
          if (paths && paths.length === el.files.length) {
            Array.from(el.files).forEach((f, i) => { f._relativePath = paths[i]; });
          }
          this.stageFiles(el.files, isFolder);
        }
        el.value = '';
      });
    };
    bindInput(this.els.fileInput, false);
    if (this.els.mediaInput) bindInput(this.els.mediaInput, false);
    if (this.els.appsInput) bindInput(this.els.appsInput, false);
    bindInput(this.els.folderInput, true);

    this.els.textCancel.addEventListener('click', () => {
      this.els.textComposeModal.style.display = 'none';
      this.els.textInput.value = '';
    });
    this.els.textStage.addEventListener('click', () => {
      const text = this.els.textInput.value.trim();
      if (!text) return this.toast('Enter a message', 'warning');
      this.stageText(text);
      this.els.textComposeModal.style.display = 'none';
      this.els.textInput.value = '';
    });

    if (this.els.appsCancel) {
      this.els.appsCancel.addEventListener('click', () => this.closeAppsModal());
    }
    if (this.els.appsPickBtn) {
      this.els.appsPickBtn.addEventListener('click', () => this.els.appsInput.click());
    }
    if (this.els.appsStageBtn) {
      this.els.appsStageBtn.addEventListener('click', () => this.stageSelectedApps());
    }
    if (this.els.firewallHelpBtn) {
      this.els.firewallHelpBtn.addEventListener('click', () => this.openFirewallHelp());
    }
    if (this.els.firewallCloseBtn) {
      this.els.firewallCloseBtn.addEventListener('click', () => this.closeFirewallHelp());
    }

    document.getElementById('transferBackBtn').addEventListener('click', () => this.switchTab(this.prevTab || 'receive'));
    this.els.clearStagedBtn.addEventListener('click', () => this.clearStagedFiles());
    if (this.els.sendNextBtn) this.els.sendNextBtn.addEventListener('click', () => this.setSendStep('radar'));
    if (this.els.sendBackBtn) this.els.sendBackBtn.addEventListener('click', () => this.setSendStep('files'));

    const refreshBtn = document.getElementById('refreshPeersBtn');
    if (refreshBtn) refreshBtn.addEventListener('click', () => this.refreshPeers());
    if (this.els.tunnelRefreshBtn) this.els.tunnelRefreshBtn.addEventListener('click', () => this.refreshPeers());

    this.els.qsOn.addEventListener('click', () => this.setAutoSave(true));
    this.els.qsOff.addEventListener('click', () => this.setAutoSave(false));
    this.els.setToggleAutoSave.addEventListener('change', (e) => this.setAutoSave(e.target.checked));
    this.els.setChangeDirBtn.addEventListener('click', () => this.pickSaveDirectory());
    if (this.els.setToggleAutoAccept) {
      this.els.setToggleAutoAccept.addEventListener('change', (e) => {
        this.autoAccept = e.target.checked;
        localStorage.setItem('sparkx_autoaccept', this.autoAccept);
      });
    }
    if (this.els.setTogglePin) {
      this.els.setTogglePin.addEventListener('change', (e) => {
        this.pinEnabled = e.target.checked;
        localStorage.setItem('sparkx_pin_enabled', this.pinEnabled);
      });
    }
    if (this.els.setPinInput) {
      this.els.setPinInput.addEventListener('input', () => {
        this.pinCode = this.els.setPinInput.value.trim();
        localStorage.setItem('sparkx_pin_code', this.pinCode);
      });
    }
    if (this.els.setToggleMediaSave) {
      this.els.setToggleMediaSave.addEventListener('change', (e) => {
        this.mediaSave = e.target.checked;
        localStorage.setItem('sparkx_media_save', this.mediaSave);
        window.Android?.setMediaSave(this.mediaSave);
        if (!this.isAndroidApp && this.localSaveDir) this.setHostFolders({ media_save: this.mediaSave });
      });
    }
    if (this.els.setMediaDirBtn) {
      this.els.setMediaDirBtn.addEventListener('click', () => this.pickMediaDirectory());
    }
    if (this.els.discoveryTimeoutSelect) {
      this.els.discoveryTimeoutSelect.addEventListener('change', () => {
        this.discoveryTimeoutSec = parseInt(this.els.discoveryTimeoutSelect.value, 10);
        localStorage.setItem('sparkx_discovery_timeout', String(this.discoveryTimeoutSec));
      });
    }
    if (this.els.applyServerSettingsBtn) {
      this.els.applyServerSettingsBtn.addEventListener('click', () => this.applyServerSettings());
    }

    if (this.els.setProtocolSelect) {
      this.els.setProtocolSelect.addEventListener('change', async () => {
        const wantTLS = this.els.setProtocolSelect.value === 'https';
        try {
          const resp = await fetch('/api/tls-toggle', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ tls_enabled: wantTLS })
          });
          if (!resp.ok) throw new Error('restart failed');
          this.settings.protocol = this.els.setProtocolSelect.value;
          localStorage.setItem('sparkx_protocol', this.els.setProtocolSelect.value);
          this.toast(`Switching to ${wantTLS ? 'HTTPS' : 'HTTP'}...`, 'info');
          const target = `${wantTLS ? 'https' : 'http'}://${location.host}`;
          setTimeout(() => { window.location.href = target; }, 600);
        } catch (_) {
          this.toast('Could not switch protocol', 'error');
          const current = this.serverInfo && this.serverInfo.tls_enabled ? 'https' : 'http';
          if (this.els.setProtocolSelect) this.els.setProtocolSelect.value = current;
        }
      });
    }
    if (this.els.themeSelect) {
      this.els.themeSelect.addEventListener('change', () => {
        this.theme = this.els.themeSelect.value;
        localStorage.setItem('sparkx_theme', this.theme);
        this.applyTheme(this.theme);
      });
    }
    if (this.els.languageSelect) {
      this.els.languageSelect.addEventListener('change', () => {
        this.lang = this.els.languageSelect.value;
        localStorage.setItem('sparkx_lang', this.lang);
        this.applyLanguage(this.lang);
      });
    }
    this.els.setToggleComp.addEventListener('change', (e) => {
      this.settings.compression = e.target.checked;
      localStorage.setItem('sparkx_compression', this.settings.compression);
    });

    document.getElementById('clearSendBtn').addEventListener('click', () => this.clearHistory('out'));
    document.getElementById('clearRecvBtn').addEventListener('click', () => this.clearHistory('in'));
    if (this.els.historyClearAll) this.els.historyClearAll.addEventListener('click', () => this.clearHistory('all'));

    this.els.btnAccept.addEventListener('click', () => this.respondTransfer(true));
    document.getElementById('addDeviceForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const input = document.getElementById('addDeviceInput');
      if (input.value.trim() && await this.deviceRequest('POST', { address: input.value.trim() })) {
        input.value = '';
        this.toast('Device added', 'success');
      }
    });
    this.els.btnReject.addEventListener('click', () => this.respondTransfer(false));
    if (this.els.transferCancelBtn) {
      this.els.transferCancelBtn.addEventListener('click', () => this.cancelTransfer(this.currentTransferId));
    }
    if (this.els.transferPrimaryBtn) {
      this.els.transferPrimaryBtn.addEventListener('click', () => {
        const t = this.transfers.get(this.currentTransferId);
        if (!t || !['complete', 'rejected', 'failed'].includes(t.status)) return;
        if (t.direction === 'in') {
          this.switchTab('receive');
        } else {
          this.switchTab('send');
          this.setSendStep('files');
        }
      });
    }

    if (this.els.tunnelCopyBtn) {
      this.els.tunnelCopyBtn.addEventListener('click', () => {
        if (!this.tunnelURL) return;
        this.copyText(this.tunnelURL);
      });
    }
  }

  switchTab(tabId) {
    // A transfer is a full screen of its own; remember where "back" goes.
    const current = document.querySelector('.view.active')?.id.replace('view-', '');
    if (tabId === 'transfer' && current && current !== 'transfer') this.prevTab = current;
    document.body.classList.toggle('in-transfer', tabId === 'transfer');
    if (tabId !== 'settings') document.querySelectorAll('#view-settings details').forEach(d => { d.open = false; });
    this.els.navItems.forEach(i => i.classList.toggle('active', i.dataset.tab === tabId));
    this.els.views.forEach(v => v.classList.toggle('active', v.id === `view-${tabId}`));
    if (this.els.bottomNav) {
      this.els.bottomNav.querySelectorAll('.bottom-nav-btn')
        .forEach(b => b.classList.toggle('active', b.dataset.tab === tabId));
    }
    if (tabId === 'settings') this.fetchServerInfo();
  }

  stageFiles(fileList, isFolder = false) {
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

    this.stagedText = null;
    this.stagedFiles = fileInfos;
    this.stagedOriginalFiles = filesArray;
    this.stagedFolderName = folderName;

    this.renderStagedArea();
  }

  stageText(text) {
    this.stagedOriginalFiles = [];
    this.stagedFiles = [];
    this.stagedFolderName = '';
    this.stagedText = text;
    this.renderStagedArea();
  }

  clearStagedFiles() {
    this.stagedFiles = [];
    this.stagedOriginalFiles = [];
    this.stagedFolderName = '';
    this.stagedText = null;
    this.renderStagedArea();
  }

  renderStagedArea() {
    if (this.stagedFiles.length === 0 && !this.stagedText) {
      this.els.stagedArea.classList.remove('active');
      document.body.classList.remove('files-staged');
      if (this.els.sendNextBtn) this.els.sendNextBtn.disabled = true;
      return;
    }

    document.body.classList.add('files-staged');
    this.els.stagedArea.classList.add('active');

    if (this.stagedText) {
      this.els.stagedTitle.textContent = 'Text Message Ready';
      this.els.stagedList.innerHTML = `
        <div class="staged-item">
          <svg class="icon staged-item-icon" aria-hidden="true"><use href="#icon-chat"></use></svg>
          <span class="staged-item-name">"${escapeHTML(this.stagedText.substring(0, 50))}${this.stagedText.length > 50 ? '...' : ''}"</span>
          <span class="staged-item-size">${fmtSize(this.stagedText.length)}</span>
          <button class="staged-remove" data-staged-remove="text">&times;</button>
        </div>`;
      const btn = this.els.stagedList.querySelector('[data-staged-remove="text"]');
      if (btn) btn.addEventListener('click', () => this.clearStagedFiles());
      if (this.els.sendNextBtn) this.els.sendNextBtn.disabled = false;
      return;
    }

    this.els.stagedTitle.textContent = this.stagedFolderName
      ? `Folder: ${this.stagedFolderName}`
      : 'Selected files';

    const previews = this.stagedFiles.slice(0, 100).map((f, idx) => `
      <div class="staged-item">
        <svg class="icon staged-item-icon" aria-hidden="true"><use href="#icon-${getFileIcon(f.name)}"></use></svg>
        <span class="staged-item-name">${escapeHTML(f.name)}</span>
        <span class="staged-item-size">${fmtSize(f.size)}</span>
        <button class="staged-remove" data-staged-remove="${idx}">&times;</button>
      </div>`).join('');
    const hidden = this.stagedFiles.length - 100;
    this.els.stagedList.innerHTML = previews + (hidden > 0 ? `<div class="empty-state">+ ${hidden} more files</div>` : '');
    this.els.stagedList.querySelectorAll('[data-staged-remove]').forEach(btn => {
      btn.addEventListener('click', () => {
        const idx = btn.getAttribute('data-staged-remove');
        if (idx === 'text') return this.clearStagedFiles();
        const i = parseInt(idx, 10);
        if (!Number.isNaN(i)) this.removeStagedFile(i);
      });
    });
    if (this.els.sendNextBtn) this.els.sendNextBtn.disabled = false;

    document.getElementById('view-send').scrollTo({ top: this.els.stagedArea.offsetTop - 20, behavior: 'smooth' });
    this.toast('Select a device below to send', 'info');
  }

  removeStagedFile(index) {
    if (index < 0 || index >= this.stagedFiles.length) return;
    this.stagedFiles.splice(index, 1);
    if (this.stagedOriginalFiles && this.stagedOriginalFiles.length > index) {
      this.stagedOriginalFiles.splice(index, 1);
    }
    this.renderStagedArea();
  }

  // Android's Back button: close or go up one level. False means we are home.
  goBack() {
    if (this.els.firewallOverlay && !this.els.firewallOverlay.classList.contains('hidden')) {
      this.els.firewallOverlay.classList.add('hidden');
      return true;
    }
    if (this.els.appsModal && !this.els.appsModal.classList.contains('hidden')) {
      this.closeAppsModal();
      return true;
    }
    if (this.els.textComposeModal?.style.display === 'flex') {
      this.els.textComposeModal.style.display = 'none';
      return true;
    }
    const view = document.querySelector('.view.active')?.id.replace('view-', '');
    const page = document.querySelector('#view-settings details[open]');
    if (view === 'settings' && page) {
      page.open = false;
      return true;
    }
    if (view === 'transfer') {
      this.switchTab(this.prevTab || 'receive');
      return true;
    }
    if (view === 'send' && this.sendStep === 'radar') {
      this.setSendStep('files');
      return true;
    }
    if (view !== 'receive') {
      this.switchTab('receive');
      return true;
    }
    return false;
  }

  setSendStep(step) {
    this.sendStep = step;
    if (this.els.sendStepFiles) this.els.sendStepFiles.classList.toggle('hidden', step !== 'files');
    if (this.els.sendStepRadar) this.els.sendStepRadar.classList.toggle('hidden', step !== 'radar');
    if (step === 'radar') this.renderRadarPeers();
  }

  async handlePaste() {
    if (window.Android?.readClipboard) {
      const text = window.Android.readClipboard();
      if (text) return this.stageText(text);
      return this.toast('Clipboard is empty', 'warning');
    }
    if (navigator.clipboard && navigator.clipboard.read) {
      try {
        const items = await navigator.clipboard.read();
        let handled = false;
        for (const item of items) {
          for (const type of item.types) {
            if (type.startsWith('image/')) {
              const blob = await item.getType(type);
              const file = new File([blob], `pasted.${type.split('/')[1] || 'png'}`, { type });
              this.stageFiles([file], false);
              handled = true;
              break;
            }
          }
          if (handled) break;
        }
        if (handled) return;
      } catch (_) {}
    }
    if (navigator.clipboard && navigator.clipboard.readText) {
      try {
        const text = await navigator.clipboard.readText();
        if (text) {
          this.stageText(text);
          return;
        }
      } catch (_) {}
    }
    if (this.els.textComposeModal && this.els.textInput) {
      this.els.textComposeModal.style.display = 'flex';
      this.els.textInput.focus();
      this.toast('Paste your text here', 'info');
      return;
    }
    this.toast('Clipboard access not available', 'warning');
  }

  async openAppsModal() {
    if (!this.els.appsModal || !this.els.appsList) return;
    this.els.appsModal.classList.remove('hidden');
    this.els.appsList.innerHTML = `<div class="empty-state">${this.t('loading', 'Loading…')}</div>`;
    try {
      const resp = await fetch('/api/apps');
      if (!resp.ok) throw new Error();
      const apps = await resp.json();
      this.appsCache = Array.isArray(apps) ? apps : [];
      if (this.appsCache.length === 0) {
        this.els.appsList.innerHTML = `<div class="empty-state">${this.t('no_apps', 'No apps found')}</div>`;
        return;
      }
      this.els.appsList.innerHTML = this.appsCache.map(a => `
        <label class="app-row">
          <input class="app-check" type="checkbox" data-app-id="${escapeHTML(a.id)}">
          <div class="app-info">
            <div class="app-name">${escapeHTML(a.name)}</div>
            <div class="app-meta">${escapeHTML(a.version || '')} ${a.version ? '•' : ''} ${escapeHTML(a.platform || '')} • ${fmtSize(a.size || 0)}</div>
          </div>
        </label>
      `).join('');
    } catch (_) {
      this.els.appsList.innerHTML = `<div class="empty-state">${this.t('apps_failed', 'Failed to load apps')}</div>`;
    }
  }

  closeAppsModal() {
    if (this.els.appsModal) this.els.appsModal.classList.add('hidden');
  }

  getOSLabel() {
    const ua = navigator.userAgent || '';
    if (/Windows/i.test(ua)) return 'windows';
    if (/Macintosh|Mac OS X/i.test(ua)) return 'mac';
    if (/Android/i.test(ua)) return 'android';
    if (/iPhone|iPad|iPod/i.test(ua)) return 'ios';
    if (/Linux/i.test(ua)) return 'linux';
    return 'other';
  }

  renderFirewallHelp() {
    if (!this.els.firewallIntro || !this.els.firewallSteps) return;
    const port = (this.serverInfo && this.serverInfo.port) ? this.serverInfo.port : (location.port || (location.protocol === 'https:' ? 443 : 80));
    const host = this.tunnelURL ? new URL(this.tunnelURL).hostname : (location.hostname || 'this device');
    this.els.firewallIntro.textContent = `To allow other devices on your network to reach ${host}:${port}, allow inbound connections for SparkX or open TCP port ${port} in your OS firewall.`;

    const os = this.getOSLabel();
    let steps = [];
    if (os === 'windows') {
      steps = [
        'Open Windows Security → Firewall & network protection → Allow an app through firewall',
        `Allow SparkX (or open inbound TCP port ${port}) on Private networks`,
        'If prompted, enable for Private (and Public only if needed)'
      ];
    } else if (os === 'mac') {
      steps = [
        'Open System Settings → Network → Firewall → Options',
        `Allow SparkX (or add inbound rule for TCP port ${port})`,
        'Ensure the firewall is not blocking the app'
      ];
    } else if (os === 'linux') {
      steps = [
        `UFW: sudo ufw allow ${port}/tcp`,
        `firewalld: sudo firewall-cmd --add-port=${port}/tcp --permanent && sudo firewall-cmd --reload`,
        'Make sure your distro firewall allows inbound TCP on that port'
      ];
    } else if (os === 'android' || os === 'ios') {
      steps = [
        'If this device is only a client, no firewall changes are needed.',
        `If this device is hosting SparkX, ensure your hotspot/router allows inbound TCP port ${port}.`
      ];
    } else {
      steps = [
        `Open inbound TCP port ${port} or allow SparkX in your OS firewall.`,
        'Ensure the server is reachable from other devices on the same network.'
      ];
    }

    this.els.firewallSteps.innerHTML = steps.map(s => {
      const [, label, cmd] = s.match(/^(UFW|firewalld): (.*)$/) || [];
      return cmd
        ? `<div class="help-step">${label}<code>${escapeHTML(cmd)}</code></div>`
        : `<div class="help-step">${escapeHTML(s)}</div>`;
    }).join('');
  }

  openFirewallHelp() {
    this.renderFirewallHelp();
    if (this.els.firewallOverlay) this.els.firewallOverlay.classList.remove('hidden');
  }

  closeFirewallHelp() {
    if (this.els.firewallOverlay) this.els.firewallOverlay.classList.add('hidden');
  }

  async stageSelectedApps() {
    if (!this.appsCache || !this.els.appsList) return;
    const selected = Array.from(this.els.appsList.querySelectorAll('.app-check:checked'))
      .map(c => c.getAttribute('data-app-id'))
      .filter(Boolean);
    if (selected.length === 0) {
      this.toast(this.t('select_app', 'Select at least one app'), 'warning');
      return;
    }
    this.toast(this.t('preparing_apps', `Preparing ${selected.length} app(s)...`).replace('{n}', String(selected.length)), 'info');
    const files = [];
    for (const id of selected) {
      const app = this.appsCache.find(a => a.id === id);
      if (!app || !app.download_url) continue;
      const resp = await fetch(app.download_url);
      if (!resp.ok) continue;
      const blob = await resp.blob();
      const name = app.file_name || `${app.name}.bin`;
      files.push(new File([blob], name, { type: blob.type || 'application/octet-stream' }));
    }
    if (files.length === 0) {
      this.toast(this.t('apps_stage_failed', 'No apps could be staged'), 'error');
      return;
    }
    this.closeAppsModal();
    this.stageFiles(files, false);
  }

  async sendToPeer(peer) {
    if (this.stagedFiles.length === 0 && !this.stagedText) {
      return this.toast('Select files or write text first', 'warning');
    }
    if (!(await this.confirmDevice(peer))) return;

    const isText = !!this.stagedText;
    const payload = isText
      ? { text: this.stagedText, files: [] }
      : { files: this.stagedFiles, folder_name: this.stagedFolderName };

    const totalSize = isText
      ? this.stagedText.length
      : this.stagedFiles.reduce((s, f) => s + f.size, 0);

    let result;
    try {
      const resp = await fetch(`/api/request-transfer/${peer.id}`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Session-ID': this.sessionID || '',
          'X-Sender-Name': this.els.deviceName.value || 'Browser User',
          'X-Protocol': this.settings.protocol,
          'X-Compression': this.settings.compression ? '1' : '0',
        },
        body: JSON.stringify(payload),
      });
      if (!resp.ok) throw new Error((await resp.json().catch(() => ({}))).error || 'Request failed');
      result = await resp.json();
    } catch (err) {
      return this.toast(`Send failed: ${err.message}`, 'error');
    }

    const serverID = result.id;

    if (!isText) {
      this.pendingFiles.set(serverID, this.stagedOriginalFiles);
    }

    this.transfers.set(serverID, {
      id: serverID,
      direction: 'out',
      files: isText ? [{ name: `Text: "${this.stagedText.substring(0, 20)}..."`, size: totalSize }] : this.stagedFiles,
      text: isText ? this.stagedText : '',
      folderName: this.stagedFolderName,
      to: peer.name,
      totalSize,
      status: 'pending',
      message: 'Waiting for acceptance...',
      percent: 0,
      speed: 0,
      bytesSent: 0,
      speedTracker: new SpeedTracker()
    });

    this.renderTransfers();
    this.openTransferView(serverID);
    this.clearStagedFiles();
    this.toast(`Request sent to ${peer.name}`, 'success');
  }

  isHost() {
    return this.isAndroidApp || !!this.localSaveDir;
  }

  // Ask once to compare codes before sending to an unverified SparkX device.
  async confirmDevice(peer) {
    if (!this.isHost() || !peer.code || peer.trust === 'trusted') return true;
    const warning = peer.trust === 'changed'
      ? `WARNING: you trusted a device called ${peer.name} with a different code. Someone may be impersonating it.\n\n` : '';
    if (!window.confirm(`${warning}${peer.name} shows code\n\n${peer.code}\n\nCheck it matches "Device code" on that device (Settings, This device). Trust it and send?`)) return false;
    peer.trust = 'trusted';
    return this.deviceRequest('POST', { fingerprint: peer.fingerprint, name: peer.name });
  }

  async deviceRequest(method, body) {
    try {
      const resp = await fetch('/api/devices', {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: body ? JSON.stringify(body) : undefined,
      });
      const data = await resp.json();
      if (!resp.ok) throw new Error(data.error || 'Request failed');
      this.renderSavedDevices(data);
      return true;
    } catch (err) {
      this.toast(err.message, 'error');
      return false;
    }
  }

  renderSavedDevices(data) {
    const box = document.getElementById('savedDevices');
    if (!box) return;
    const rows = [
      ...data.trusted.map(d => ({ label: `${d.name} · ${d.code}`, action: 'Forget', body: { fingerprint: d.fingerprint } })),
      ...data.added.map(a => ({ label: `Added: ${a}`, action: 'Remove', body: { address: a } })),
    ];
    box.textContent = '';
    for (const row of rows) {
      const line = document.createElement('div');
      line.className = 'saved-device';
      const label = document.createElement('span');
      label.textContent = row.label;
      const button = document.createElement('button');
      button.className = 'btn-action';
      button.textContent = row.action;
      button.addEventListener('click', () => this.deviceRequest('DELETE', row.body));
      line.append(label, button);
      box.append(line);
    }
  }

  refreshQR() {
    const img = document.getElementById('tunnelQR');
    if (img) img.src = `/api/qr.png?v=${Date.now()}`;
  }

  startUpload(transferID) {
    const t = this.transfers.get(transferID);
    if (!t) return;

    const files = this.pendingFiles.get(transferID);
    if (!files) {
      t.status = 'complete';
      t.message = 'Delivered';
      t.percent = 100;
      this.renderTransfers();
      return;
    }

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

    const xhr = new XMLHttpRequest();
    xhr.open('POST', `/api/upload/${transferID}`);
    xhr.setRequestHeader('X-Compression', this.settings.compression ? '1' : '0');

    // Progress comes from the server's "transfer_progress" messages, which count
    // bytes the receiving side has written. xhr.upload would only count bytes
    // handed to the local network stack.
    xhr.onload = () => {
      this.uploadXHR.delete(transferID);
      if (xhr.status < 200 || xhr.status >= 300) {
        this.updateTransfer(transferID, { status: 'rejected', message: 'Upload failed', speed: 0 });
      }
    };

    xhr.onerror = () => {
      this.uploadXHR.delete(transferID);
      t.status = 'rejected';
      t.message = 'Network error';
      this.renderTransferItem(transferID);
    };
    this.uploadXHR.set(transferID, xhr);
    xhr.send(formData);
  }

  setAutoSave(val) {
    this.autoSave = val;
    localStorage.setItem('sparkx_autosave', val);
    this.updateSaveUI();
  }

  updateSaveUI() {
    if (this.els.qsOn) this.els.qsOn.classList.toggle('active', this.autoSave);
    if (this.els.qsOff) this.els.qsOff.classList.toggle('active', !this.autoSave);
    if (this.els.setToggleAutoSave) this.els.setToggleAutoSave.checked = this.autoSave;
    if (this.els.setToggleAutoAccept) this.els.setToggleAutoAccept.checked = this.autoAccept;
    if (this.els.setTogglePin) this.els.setTogglePin.checked = this.pinEnabled;
    if (this.els.setPinInput) this.els.setPinInput.value = this.pinCode;
    if (this.els.setToggleMediaSave) this.els.setToggleMediaSave.checked = this.mediaSave;

    const hasAPI = typeof window.showDirectoryPicker === 'function';
    const nativeSaveName = this.isAndroidApp ? (window.Android.getDirectoryName('save') || 'App storage') : '';
    const label = this.localSaveDir && !this.isAndroidApp ? this.localSaveDir
      : this.saveDirHandle ? this.saveDirName : (this.isAndroidApp ? nativeSaveName : (hasAPI ? 'Browser Default' : 'Downloads'));

    if (this.els.saveDirDisplay) this.els.saveDirDisplay.textContent = label;
    if (this.els.setSaveDirLabel) this.els.setSaveDirLabel.textContent = label;
    const nativeMediaName = this.isAndroidApp ? (window.Android.getDirectoryName('media') || 'App storage') : '';
    const mediaLabel = (!this.isAndroidApp && this.localSaveDir) ? (this.hostMediaDir || 'Same as save folder') : this.mediaDirHandle ? this.mediaDirName : (this.isAndroidApp ? nativeMediaName : (hasAPI ? 'Browser Default' : 'Downloads'));
    if (this.els.setMediaDirLabel) this.els.setMediaDirLabel.textContent = mediaLabel;
  }

  // Settings that only the computer or phone running SparkX can change.
  applyRole() {
    const onHost = this.isAndroidApp || !!this.localSaveDir;
    const desktopHost = !this.isAndroidApp && !!this.localSaveDir;
    document.body.classList.toggle('not-server-admin', !desktopHost);
    document.body.classList.toggle('desktop-host', desktopHost);
    document.body.classList.toggle('on-host', onHost);
  }

  async loadHostFolders() {
    this.applyRole();
    if (this.isAndroidApp || !this.localSaveDir) return;
    const resp = await fetch('/api/save-dir');
    if (resp.ok) this.useHostFolders(await resp.json());
  }

  useHostFolders(cfg) {
    this.localSaveDir = cfg.dir;
    this.hostMediaDir = cfg.media_dir;
    this.mediaSave = cfg.media_save;
    this.updateSaveUI();
  }

  async setHostFolders(change) {
    const resp = await fetch('/api/save-dir', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(change) });
    const body = await resp.json().catch(() => ({}));
    if (!resp.ok) return this.toast(body.error || 'Could not change folder', 'error');
    this.useHostFolders(body);
    this.toast('Saved', 'success');
  }

  async pickSaveDirectory() {
    if (this.isAndroidApp) {
      window.Android.chooseDirectory('save');
      return;
    }
    if (this.localSaveDir) {
      // This UI is on the host itself, so the server writes the files.
      const dir = window.prompt('Folder to save received files in (full path):', this.localSaveDir);
      if (dir) this.setHostFolders({ dir });
      return;
    }
    if (typeof window.showDirectoryPicker !== 'function') {
      return this.toast('Use Chrome/Edge to choose folders.', 'info');
    }
    try {
      this.saveDirHandle = await window.showDirectoryPicker({ mode: 'readwrite' });
      this.saveDirName = this.saveDirHandle.name;
      localStorage.setItem('sparkx_savedir_name', this.saveDirName);
      this.updateSaveUI();
      this.toast(`Save location: ${this.saveDirName}`, 'success');
    } catch (_) {}
  }

  async pickMediaDirectory() {
    if (this.isAndroidApp) {
      window.Android.chooseDirectory('media');
      return;
    }
    if (this.localSaveDir) {
      const dir = window.prompt('Folder for images, video and audio (full path):', this.hostMediaDir || this.localSaveDir);
      if (dir) this.setHostFolders({ media_dir: dir });
      return;
    }
    if (typeof window.showDirectoryPicker !== 'function') {
      return this.toast('Use Chrome/Edge to choose folders.', 'info');
    }
    try {
      this.mediaDirHandle = await window.showDirectoryPicker({ mode: 'readwrite' });
      this.mediaDirName = this.mediaDirHandle.name;
      localStorage.setItem('sparkx_media_dir_name', this.mediaDirName);
      this.updateSaveUI();
      this.toast(`Media location: ${this.mediaDirName}`, 'success');
    } catch (_) {}
  }

  syncSettingsUI() {
    if (this.els.setProtocolSelect) this.els.setProtocolSelect.value = this.settings.protocol;
    if (this.els.discoveryTimeoutSelect) this.els.discoveryTimeoutSelect.value = String(this.discoveryTimeoutSec || 30);
    if (this.els.setToggleComp) this.els.setToggleComp.checked = this.settings.compression;
  }

  applyTheme(theme) {
    document.body.classList.remove(
      'theme-oled',
      'theme-slate',
      'theme-mint',
      'theme-sunset',
      'theme-midnight',
      'theme-rose',
      'theme-ocean',
      'theme-amber'
    );
    if (theme === 'oled') document.body.classList.add('theme-oled');
    if (theme === 'slate') document.body.classList.add('theme-slate');
    if (theme === 'mint') document.body.classList.add('theme-mint');
    if (theme === 'sunset') document.body.classList.add('theme-sunset');
    if (theme === 'midnight') document.body.classList.add('theme-midnight');
    if (theme === 'rose') document.body.classList.add('theme-rose');
    if (theme === 'ocean') document.body.classList.add('theme-ocean');
    if (theme === 'amber') document.body.classList.add('theme-amber');
    if (this.els.themeSelect) this.els.themeSelect.value = theme;
  }

  applyLanguage(lang) {
    const dict = {
      en: {
        receive: 'Receive', send: 'Send', settings: 'Settings', history: 'History',
        quick_save: 'Quick Save', off: 'Off', on: 'On', ready_tag: '#ready',
        select_files: 'Select files to send', files: 'Files', media: 'Media', paste: 'Paste', text: 'Text', folder: 'Folder', apps: 'Apps',
        ready_send: 'Ready to Send', clear_selection: 'Clear selection',
        select_destination: 'Select destination', refresh: 'Refresh',
        outgoing_history: 'Outgoing History', no_incoming: 'No incoming transfers', no_outgoing: 'No outgoing transfers',
        incoming: 'Incoming', outgoing: 'Outgoing', clear: 'Clear', clear_in: 'Clear In', clear_out: 'Clear Out',
        cancel: 'Cancel', done: 'Done',
        receive_label: 'Receive',
        auto_save: 'Auto-save on receive', auto_save_desc: 'Automatically download incoming files',
        save_dir: 'Save Directory', change: 'Change',
        network_transfer: 'Network & Transfer', protocol: 'Protocol', protocol_desc: 'Encryption layer for file transfer',

        compress: 'Compress transfers', compress_desc: 'For text and code on slow networks only; slower on fast Wi-Fi',
       
        server_info: 'Server Info', name: 'Name', fingerprint: 'Fingerprint', version: 'Version', network: 'Network',
        firewall_help: 'Firewall / Port Access', firewall_desc: 'If other devices can’t connect, open the port in your OS firewall.', open: 'Open',
        appearance: 'Appearance', theme: 'Theme', theme_desc: 'Choose a color style',
        language: 'Language', language_label: 'App Language', language_desc: 'Changes UI labels',
        transfer_controls: 'Transfer Controls', auto_accept: 'Auto-accept transfers',
        auto_accept_desc: 'Automatically accept incoming requests',
        pin_protect: 'PIN protected transfers', pin_protect_desc: 'Require a PIN before accepting',
        pin_code: 'PIN code', pin_code_desc: 'Used to accept transfers',
        media_gallery: 'Media Gallery', save_media: 'Save media to gallery',
        save_media_desc: 'Images and videos use a separate folder',
        gallery_folder: 'Gallery folder',
        server_settings: 'Server Settings', server_port: 'Port', server_port_desc: 'Change the port (requires restart)',
        discovery_timeout: 'Discovery timeout', discovery_timeout_desc: 'How long to keep devices visible',
        apply_restart: 'Apply', apply_restart_desc: 'Applies and restarts server', apply: 'Apply',
        clear_all: 'Clear All', no_history: 'No history yet', tag_send: 'Send', tag_recv: 'Receive',
        next: 'Next', back: 'Back',
        tunnel: 'Tunnel', tunnel_devices: 'Tunnel Devices', no_tunnel: 'No tunnel devices', copy: 'Copy',
        loading: 'Loading…', no_apps: 'No apps found', apps_failed: 'Failed to load apps',
        select_app: 'Select at least one app', preparing_apps: 'Preparing {n} app(s)...',
        apps_stage_failed: 'No apps could be staged', pick_file: 'Pick APK'
      },
      es: {
        receive: 'Recibir', send: 'Enviar', settings: 'Ajustes', history: 'Historial',
        quick_save: 'Guardado rápido', off: 'Apagado', on: 'Encendido', ready_tag: '#listo',
        select_files: 'Selecciona archivos', files: 'Archivos', media: 'Media', paste: 'Pegar', text: 'Texto', folder: 'Carpeta', apps: 'Apps',
        ready_send: 'Listo para enviar', clear_selection: 'Limpiar selección',
        select_destination: 'Selecciona destino', refresh: 'Actualizar',
        outgoing_history: 'Historial de envío', no_incoming: 'Sin transferencias entrantes', no_outgoing: 'Sin transferencias salientes',
        incoming: 'Entrantes', outgoing: 'Salientes', clear: 'Limpiar', clear_in: 'Limpiar entrantes', clear_out: 'Limpiar salientes',
        cancel: 'Cancelar', done: 'Hecho',
        auto_save: 'Guardar automáticamente al recibir', auto_save_desc: 'Descarga automática de archivos entrantes',
        save_dir: 'Directorio de guardado', change: 'Cambiar',
        network_transfer: 'Red y Transferencia', protocol: 'Protocolo', protocol_desc: 'Capa de cifrado de transferencia',

        compress: 'Comprimir transferencias', compress_desc: 'Compresión gzip para texto/código',
       
        server_info: 'Info del servidor', name: 'Nombre', fingerprint: 'Huella', version: 'Versión', network: 'Red',
        appearance: 'Apariencia', theme: 'Tema', theme_desc: 'Elige un estilo de color',
        language: 'Idioma', language_label: 'Idioma de la app', language_desc: 'Cambia etiquetas de la UI',
        transfer_controls: 'Controles de transferencia', auto_accept: 'Aceptar automáticamente',
        auto_accept_desc: 'Aceptar solicitudes entrantes automáticamente',
        pin_protect: 'Transferencias con PIN', pin_protect_desc: 'Requiere PIN para aceptar',
        pin_code: 'Código PIN', pin_code_desc: 'Se usa para aceptar transferencias',
        media_gallery: 'Galería de medios', save_media: 'Guardar medios en galería',
        save_media_desc: 'Imágenes y videos usan carpeta aparte',
        gallery_folder: 'Carpeta de galería',
        server_settings: 'Ajustes del servidor', server_port: 'Puerto', server_port_desc: 'Cambiar puerto (reinicio requerido)',
        discovery_timeout: 'Tiempo de descubrimiento', discovery_timeout_desc: 'Cuánto tiempo mantener dispositivos',
        apply_restart: 'Aplicar', apply_restart_desc: 'Aplica y reinicia servidor', apply: 'Aplicar',
        loading: 'Cargando…', no_apps: 'No se encontraron apps', apps_failed: 'Error al cargar apps',
        select_app: 'Selecciona al menos una app', preparing_apps: 'Preparando {n} app(s)...',
        apps_stage_failed: 'No se pudieron preparar apps', pick_file: 'Elegir APK'
      },
      hi: {
        receive: 'प्राप्त करें', send: 'भेजें', settings: 'सेटिंग्स', history: 'इतिहास',
        quick_save: 'क्विक सेव', off: 'बंद', on: 'चालू', ready_tag: '#तैयार',
        select_files: 'भेजने के लिए फ़ाइलें चुनें', files: 'फ़ाइलें', media: 'मीडिया', paste: 'पेस्ट', text: 'टेक्स्ट', folder: 'फ़ोल्डर', apps: 'ऐप्स',
        ready_send: 'भेजने के लिए तैयार', clear_selection: 'चयन हटाएँ',
        select_destination: 'गंतव्य चुनें', refresh: 'रीफ़्रेश',
        outgoing_history: 'भेजा गया इतिहास', no_incoming: 'कोई इनकमिंग ट्रांसफर नहीं', no_outgoing: 'कोई आउटगोइंग ट्रांसफर नहीं',
        incoming: 'इनकमिंग', outgoing: 'आउटगोइंग', clear: 'साफ़ करें', clear_in: 'इनकमिंग साफ़', clear_out: 'आउटगोइंग साफ़',
        cancel: 'रद्द करें', done: 'हो गया',
        auto_save: 'प्राप्त पर ऑटो-सेव', auto_save_desc: 'इनकमिंग फ़ाइलें स्वतः डाउनलोड करें',
        save_dir: 'सेव डायरेक्टरी', change: 'बदलें',
        network_transfer: 'नेटवर्क और ट्रांसफर', protocol: 'प्रोटोकॉल', protocol_desc: 'ट्रांसफर एन्क्रिप्शन लेयर',

        compress: 'ट्रांसफर कम्प्रेस करें', compress_desc: 'टेक्स्ट/कोड के लिए gzip',
       
        server_info: 'सर्वर जानकारी', name: 'नाम', fingerprint: 'फिंगरप्रिंट', version: 'संस्करण', network: 'नेटवर्क',
        appearance: 'दिखावट', theme: 'थीम', theme_desc: 'रंग शैली चुनें',
        language: 'भाषा', language_label: 'ऐप भाषा', language_desc: 'UI लेबल बदलता है',
        transfer_controls: 'ट्रांसफर नियंत्रण', auto_accept: 'ऑटो-एक्सेप्ट ट्रांसफर',
        auto_accept_desc: 'आने वाले अनुरोध स्वतः स्वीकार करें',
        pin_protect: 'PIN संरक्षित ट्रांसफर', pin_protect_desc: 'स्वीकार करने से पहले PIN',
        pin_code: 'PIN कोड', pin_code_desc: 'ट्रांसफर स्वीकार करने के लिए',
        media_gallery: 'मीडिया गैलरी', save_media: 'मीडिया गैलरी में सेव करें',
        save_media_desc: 'इमेज/वीडियो अलग फ़ोल्डर में',
        gallery_folder: 'गैलरी फ़ोल्डर',
        server_settings: 'सर्वर सेटिंग्स', server_port: 'पोर्ट', server_port_desc: 'पोर्ट बदलें (रीस्टार्ट)',
        discovery_timeout: 'डिस्कवरी टाइमआउट', discovery_timeout_desc: 'डिवाइस कितनी देर दिखें',
        apply_restart: 'लागू करें', apply_restart_desc: 'लागू करके सर्वर रीस्टार्ट', apply: 'लागू करें',
        loading: 'लोड हो रहा है…', no_apps: 'कोई ऐप नहीं मिला', apps_failed: 'ऐप लोड नहीं हुए',
        select_app: 'कम से कम एक ऐप चुनें', preparing_apps: '{n} ऐप तैयार हो रहे हैं…',
        apps_stage_failed: 'ऐप तैयार नहीं हो सके', pick_file: 'APK चुनें'
      },
      fr: {
        receive: 'Recevoir', send: 'Envoyer', settings: 'Paramètres', history: 'Historique',
        quick_save: 'Sauvegarde rapide', off: 'Off', on: 'On', ready_tag: '#prêt',
        select_files: 'Sélectionnez des fichiers', files: 'Fichiers', media: 'Média', paste: 'Coller', text: 'Texte', folder: 'Dossier', apps: 'Apps',
        ready_send: 'Prêt à envoyer', clear_selection: 'Effacer la sélection',
        select_destination: 'Sélectionnez la destination', refresh: 'Rafraîchir',
        outgoing_history: 'Historique sortant', no_incoming: 'Aucun transfert entrant', no_outgoing: 'Aucun transfert sortant',
        incoming: 'Entrant', outgoing: 'Sortant', clear: 'Effacer', clear_in: 'Effacer entrant', clear_out: 'Effacer sortant',
        cancel: 'Annuler', done: 'Terminé',
        auto_save: 'Sauvegarde auto à la réception', auto_save_desc: 'Télécharge automatiquement les fichiers entrants',
        save_dir: 'Dossier de sauvegarde', change: 'Changer',
        network_transfer: 'Réseau & Transfert', protocol: 'Protocole', protocol_desc: 'Couche de chiffrement du transfert',

        compress: 'Compresser les transferts', compress_desc: 'Compression gzip pour texte/code',
       
        server_info: 'Infos serveur', name: 'Nom', fingerprint: 'Empreinte', version: 'Version', network: 'Réseau',
        appearance: 'Apparence', theme: 'Thème', theme_desc: 'Choisissez un style de couleur',
        language: 'Langue', language_label: 'Langue de l’app', language_desc: 'Change les libellés UI'
      },
      de: {
        receive: 'Empfangen', send: 'Senden', settings: 'Einstellungen', history: 'Verlauf',
        quick_save: 'Schnellspeichern', off: 'Aus', on: 'An', ready_tag: '#bereit',
        select_files: 'Dateien auswählen', files: 'Dateien', media: 'Medien', paste: 'Einfügen', text: 'Text', folder: 'Ordner', apps: 'Apps',
        ready_send: 'Bereit zum Senden', clear_selection: 'Auswahl löschen',
        select_destination: 'Ziel auswählen', refresh: 'Aktualisieren',
        outgoing_history: 'Ausgehender Verlauf', no_incoming: 'Keine eingehenden Transfers', no_outgoing: 'Keine ausgehenden Transfers',
        incoming: 'Eingehend', outgoing: 'Ausgehend', clear: 'Leeren', clear_in: 'Eingehend leeren', clear_out: 'Ausgehend leeren',
        cancel: 'Abbrechen', done: 'Fertig',
        auto_save: 'Automatisch speichern', auto_save_desc: 'Lädt eingehende Dateien automatisch herunter',
        save_dir: 'Speicherort', change: 'Ändern',
        network_transfer: 'Netzwerk & Transfer', protocol: 'Protokoll', protocol_desc: 'Verschlüsselungsebene für Transfer',

        compress: 'Transfers komprimieren', compress_desc: 'Gzip-Komprimierung für Text/Code',
       
        server_info: 'Serverinfo', name: 'Name', fingerprint: 'Fingerabdruck', version: 'Version', network: 'Netzwerk',
        appearance: 'Design', theme: 'Thema', theme_desc: 'Farbstil wählen',
        language: 'Sprache', language_label: 'App-Sprache', language_desc: 'Ändert UI-Texte'
      },
      ar: {
        receive: 'استلام', send: 'إرسال', settings: 'الإعدادات', history: 'السجل',
        quick_save: 'حفظ سريع', off: 'إيقاف', on: 'تشغيل', ready_tag: '#جاهز',
        select_files: 'اختر الملفات', files: 'ملفات', media: 'وسائط', paste: 'لصق', text: 'نص', folder: 'مجلد', apps: 'تطبيقات',
        ready_send: 'جاهز للإرسال', clear_selection: 'مسح التحديد',
        select_destination: 'اختر الوجهة', refresh: 'تحديث',
        outgoing_history: 'سجل الإرسال', no_incoming: 'لا توجد تحويلات واردة', no_outgoing: 'لا توجد تحويلات صادرة',
        incoming: 'وارد', outgoing: 'صادر', clear: 'مسح', clear_in: 'مسح الوارد', clear_out: 'مسح الصادر',
        cancel: 'إلغاء', done: 'تم',
        auto_save: 'حفظ تلقائي عند الاستلام', auto_save_desc: 'تنزيل تلقائي للملفات الواردة',
        save_dir: 'مجلد الحفظ', change: 'تغيير',
        network_transfer: 'الشبكة والتحويل', protocol: 'البروتوكول', protocol_desc: 'طبقة تشفير النقل',

        compress: 'ضغط التحويلات', compress_desc: 'ضغط gzip للنصوص/الشفرة',
       
        server_info: 'معلومات الخادم', name: 'الاسم', fingerprint: 'البصمة', version: 'الإصدار', network: 'الشبكة',
        appearance: 'المظهر', theme: 'الثيم', theme_desc: 'اختر نمط الألوان',
        language: 'اللغة', language_label: 'لغة التطبيق', language_desc: 'تغيير تسميات الواجهة'
      },
      it: {
        receive: 'Ricevi', send: 'Invia', settings: 'Impostazioni', history: 'Cronologia',
        quick_save: 'Salvataggio rapido', off: 'Off', on: 'On', ready_tag: '#pronto',
        select_files: 'Seleziona i file', files: 'File', media: 'Media', paste: 'Incolla', text: 'Testo', folder: 'Cartella', apps: 'App',
        ready_send: 'Pronto per inviare', clear_selection: 'Cancella selezione',
        select_destination: 'Seleziona destinazione', refresh: 'Aggiorna',
        outgoing_history: 'Cronologia invii', no_incoming: 'Nessun trasferimento in arrivo', no_outgoing: 'Nessun trasferimento in uscita',
        incoming: 'In arrivo', outgoing: 'In uscita', clear: 'Pulisci', clear_in: 'Pulisci in arrivo', clear_out: 'Pulisci in uscita',
        cancel: 'Annulla', done: 'Fatto',
        auto_save: 'Salvataggio automatico', auto_save_desc: 'Scarica automaticamente i file in arrivo',
        save_dir: 'Cartella di salvataggio', change: 'Cambia',
        network_transfer: 'Rete e Trasferimento', protocol: 'Protocollo', protocol_desc: 'Livello di cifratura del trasferimento',

        compress: 'Comprimi trasferimenti', compress_desc: 'Compressione gzip per testo/codice',
       
        server_info: 'Info server', name: 'Nome', fingerprint: 'Impronta', version: 'Versione', network: 'Rete',
        appearance: 'Aspetto', theme: 'Tema', theme_desc: 'Scegli uno stile di colore',
        language: 'Lingua', language_label: 'Lingua app', language_desc: 'Cambia le etichette UI'
      },
      pt: {
        receive: 'Receber', send: 'Enviar', settings: 'Configurações', history: 'Histórico',
        quick_save: 'Salvamento rápido', off: 'Desligado', on: 'Ligado', ready_tag: '#pronto',
        select_files: 'Selecione arquivos', files: 'Arquivos', media: 'Mídia', paste: 'Colar', text: 'Texto', folder: 'Pasta', apps: 'Apps',
        ready_send: 'Pronto para enviar', clear_selection: 'Limpar seleção',
        select_destination: 'Selecione destino', refresh: 'Atualizar',
        outgoing_history: 'Histórico de envio', no_incoming: 'Sem transferências recebidas', no_outgoing: 'Sem transferências enviadas',
        incoming: 'Entrada', outgoing: 'Saída', clear: 'Limpar', clear_in: 'Limpar entrada', clear_out: 'Limpar saída',
        cancel: 'Cancelar', done: 'Concluído',
        auto_save: 'Salvar automaticamente', auto_save_desc: 'Baixa arquivos recebidos automaticamente',
        save_dir: 'Diretório de salvamento', change: 'Alterar',
        network_transfer: 'Rede e Transferência', protocol: 'Protocolo', protocol_desc: 'Camada de criptografia de transferência',

        compress: 'Comprimir transferências', compress_desc: 'Compressão gzip para texto/código',
       
        server_info: 'Info do servidor', name: 'Nome', fingerprint: 'Impressão digital', version: 'Versão', network: 'Rede',
        appearance: 'Aparência', theme: 'Tema', theme_desc: 'Escolha um estilo de cores',
        language: 'Idioma', language_label: 'Idioma do app', language_desc: 'Altera rótulos da UI'
      },
      ja: {
        receive: '受信', send: '送信', settings: '設定', history: '履歴',
        quick_save: 'クイック保存', off: 'オフ', on: 'オン', ready_tag: '#準備完了',
        select_files: '送信するファイルを選択', files: 'ファイル', media: 'メディア', paste: '貼り付け', text: 'テキスト', folder: 'フォルダー', apps: 'アプリ',
        ready_send: '送信準備完了', clear_selection: '選択をクリア',
        select_destination: '宛先を選択', refresh: '更新',
        outgoing_history: '送信履歴', no_incoming: '受信なし', no_outgoing: '送信なし',
        incoming: '受信', outgoing: '送信', clear: 'クリア', clear_in: '受信をクリア', clear_out: '送信をクリア',
        cancel: 'キャンセル', done: '完了',
        auto_save: '自動保存', auto_save_desc: '受信ファイルを自動ダウンロード',
        save_dir: '保存先', change: '変更',
        network_transfer: 'ネットワークと転送', protocol: 'プロトコル', protocol_desc: '転送の暗号化レイヤー',

        compress: '転送を圧縮', compress_desc: 'テキスト/コードのgzip圧縮',
       
        server_info: 'サーバー情報', name: '名前', fingerprint: 'フィンガープリント', version: 'バージョン', network: 'ネットワーク',
        appearance: '外観', theme: 'テーマ', theme_desc: 'カラースタイルを選択',
        language: '言語', language_label: 'アプリ言語', language_desc: 'UIラベルを変更'
      },
      zh: {
        receive: '接收', send: '发送', settings: '设置', history: '历史',
        quick_save: '快速保存', off: '关闭', on: '开启', ready_tag: '#就绪',
        select_files: '选择要发送的文件', files: '文件', media: '媒体', paste: '粘贴', text: '文本', folder: '文件夹', apps: '应用',
        ready_send: '准备发送', clear_selection: '清除选择',
        select_destination: '选择目标', refresh: '刷新',
        outgoing_history: '发送历史', no_incoming: '无接收传输', no_outgoing: '无发送传输',
        incoming: '接收', outgoing: '发送', clear: '清除', clear_in: '清除接收', clear_out: '清除发送',
        cancel: '取消', done: '完成',
        auto_save: '接收自动保存', auto_save_desc: '自动下载接收的文件',
        save_dir: '保存目录', change: '更改',
        network_transfer: '网络与传输', protocol: '协议', protocol_desc: '传输加密层',

        compress: '压缩传输', compress_desc: '文本/代码使用 gzip',
       
        server_info: '服务器信息', name: '名称', fingerprint: '指纹', version: '版本', network: '网络',
        appearance: '外观', theme: '主题', theme_desc: '选择配色风格',
        language: '语言', language_label: '应用语言', language_desc: '更改界面文本'
      },
      ru: {
        receive: 'Получать', send: 'Отправить', settings: 'Настройки', history: 'История',
        quick_save: 'Быстрое сохранение', off: 'Выкл', on: 'Вкл', ready_tag: '#готово',
        select_files: 'Выберите файлы', files: 'Файлы', media: 'Медиа', paste: 'Вставить', text: 'Текст', folder: 'Папка', apps: 'Приложения',
        ready_send: 'Готово к отправке', clear_selection: 'Очистить выбор',
        select_destination: 'Выберите получателя', refresh: 'Обновить',
        outgoing_history: 'История отправок', no_incoming: 'Нет входящих передач', no_outgoing: 'Нет исходящих передач',
        incoming: 'Входящие', outgoing: 'Исходящие', clear: 'Очистить', clear_in: 'Очистить входящие', clear_out: 'Очистить исходящие',
        cancel: 'Отмена', done: 'Готово',
        auto_save: 'Автосохранение при получении', auto_save_desc: 'Автоматически загружать входящие файлы',
        save_dir: 'Папка сохранения', change: 'Изменить',
        network_transfer: 'Сеть и передача', protocol: 'Протокол', protocol_desc: 'Слой шифрования передачи',

        compress: 'Сжимать передачи', compress_desc: 'Gzip для текста/кода',
       
        server_info: 'Инфо сервера', name: 'Имя', fingerprint: 'Отпечаток', version: 'Версия', network: 'Сеть',
        appearance: 'Внешний вид', theme: 'Тема', theme_desc: 'Выберите цветовую схему',
        language: 'Язык', language_label: 'Язык приложения', language_desc: 'Меняет подписи интерфейса'
      },
      id: {
        receive: 'Terima', send: 'Kirim', settings: 'Pengaturan', history: 'Riwayat',
        quick_save: 'Simpan Cepat', off: 'Mati', on: 'Nyala', ready_tag: '#siap',
        select_files: 'Pilih file untuk dikirim', files: 'File', media: 'Media', paste: 'Tempel', text: 'Teks', folder: 'Folder', apps: 'Aplikasi',
        ready_send: 'Siap kirim', clear_selection: 'Hapus pilihan',
        select_destination: 'Pilih tujuan', refresh: 'Segarkan',
        outgoing_history: 'Riwayat pengiriman', no_incoming: 'Tidak ada transfer masuk', no_outgoing: 'Tidak ada transfer keluar',
        incoming: 'Masuk', outgoing: 'Keluar', clear: 'Hapus', clear_in: 'Hapus masuk', clear_out: 'Hapus keluar',
        cancel: 'Batal', done: 'Selesai',
        auto_save: 'Simpan otomatis saat menerima', auto_save_desc: 'Unduh otomatis file masuk',
        save_dir: 'Folder simpan', change: 'Ubah',
        network_transfer: 'Jaringan & Transfer', protocol: 'Protokol', protocol_desc: 'Lapisan enkripsi transfer',

        compress: 'Kompres transfer', compress_desc: 'Kompresi gzip untuk teks/kode',
       
        server_info: 'Info server', name: 'Nama', fingerprint: 'Sidik jari', version: 'Versi', network: 'Jaringan',
        appearance: 'Tampilan', theme: 'Tema', theme_desc: 'Pilih gaya warna',
        language: 'Bahasa', language_label: 'Bahasa aplikasi', language_desc: 'Mengubah label UI'
      }
    };
    const sections = {
      en: {"receiving": "Receiving", "receiving_hint": "Where files go", "security": "Security", "security_hint": "Who can send to you", "appearance_hint": "Theme and language", "about": "This device", "about_hint": "Address and connection help", "advanced": "Advanced", "advanced_hint": "Usually no need to change"},
      es: {"receiving": "Recepción", "receiving_hint": "Dónde van los archivos", "security": "Seguridad", "security_hint": "Quién puede enviarte", "appearance_hint": "Tema e idioma", "about": "Este dispositivo", "about_hint": "Dirección y ayuda de conexión", "advanced": "Avanzado", "advanced_hint": "Normalmente no hace falta"},
      hi: {"receiving": "प्राप्त करना", "receiving_hint": "फ़ाइलें कहाँ जाती हैं", "security": "सुरक्षा", "security_hint": "आपको कौन भेज सकता है", "appearance_hint": "थीम और भाषा", "about": "यह डिवाइस", "about_hint": "पता और कनेक्शन सहायता", "advanced": "उन्नत", "advanced_hint": "आमतौर पर बदलने की ज़रूरत नहीं"},
      fr: {"receiving": "Réception", "receiving_hint": "Où vont les fichiers", "security": "Sécurité", "security_hint": "Qui peut vous envoyer", "appearance_hint": "Thème et langue", "about": "Cet appareil", "about_hint": "Adresse et aide à la connexion", "advanced": "Avancé", "advanced_hint": "Rarement nécessaire"},
      de: {"receiving": "Empfangen", "receiving_hint": "Wohin Dateien gehen", "security": "Sicherheit", "security_hint": "Wer dir senden darf", "appearance_hint": "Design und Sprache", "about": "Dieses Gerät", "about_hint": "Adresse und Verbindungshilfe", "advanced": "Erweitert", "advanced_hint": "Meist nicht nötig"},
      ar: {"receiving": "الاستلام", "receiving_hint": "أين تذهب الملفات", "security": "الأمان", "security_hint": "من يمكنه الإرسال إليك", "appearance_hint": "المظهر واللغة", "about": "هذا الجهاز", "about_hint": "العنوان ومساعدة الاتصال", "advanced": "متقدم", "advanced_hint": "لا حاجة لتغييرها عادة"},
      it: {"receiving": "Ricezione", "receiving_hint": "Dove vanno i file", "security": "Sicurezza", "security_hint": "Chi può inviarti", "appearance_hint": "Tema e lingua", "about": "Questo dispositivo", "about_hint": "Indirizzo e aiuto connessione", "advanced": "Avanzate", "advanced_hint": "Di solito non serve"},
      pt: {"receiving": "Recebimento", "receiving_hint": "Para onde vão os arquivos", "security": "Segurança", "security_hint": "Quem pode enviar", "appearance_hint": "Tema e idioma", "about": "Este dispositivo", "about_hint": "Endereço e ajuda de conexão", "advanced": "Avançado", "advanced_hint": "Geralmente não é preciso"},
      ja: {"receiving": "受信", "receiving_hint": "ファイルの保存先", "security": "セキュリティ", "security_hint": "送信できる相手", "appearance_hint": "テーマと言語", "about": "このデバイス", "about_hint": "アドレスと接続ヘルプ", "advanced": "詳細設定", "advanced_hint": "通常は変更不要"},
      zh: {"receiving": "接收", "receiving_hint": "文件保存位置", "security": "安全", "security_hint": "谁可以发给你", "appearance_hint": "主题和语言", "about": "本设备", "about_hint": "地址与连接帮助", "advanced": "高级", "advanced_hint": "通常无需更改"},
      ru: {"receiving": "Получение", "receiving_hint": "Куда сохраняются файлы", "security": "Безопасность", "security_hint": "Кто может отправлять", "appearance_hint": "Тема и язык", "about": "Это устройство", "about_hint": "Адрес и помощь с подключением", "advanced": "Дополнительно", "advanced_hint": "Обычно не требуется"},
      id: {"receiving": "Penerimaan", "receiving_hint": "Tempat file disimpan", "security": "Keamanan", "security_hint": "Siapa bisa mengirim", "appearance_hint": "Tema dan bahasa", "about": "Perangkat ini", "about_hint": "Alamat dan bantuan koneksi", "advanced": "Lanjutan", "advanced_hint": "Biasanya tak perlu diubah"}
    };
    const map = { ...(dict[lang] || dict.en), ...(sections[lang] || sections.en) };
    this.i18n = map;
    document.querySelectorAll('[data-i18n]').forEach(el => {
      const key = el.getAttribute('data-i18n');
      if (map[key]) el.textContent = map[key];
    });
    this.updateTransferView();
  }

  t(key, fallback) {
    return (this.i18n && this.i18n[key]) ? this.i18n[key] : fallback;
  }

  async applyServerSettings() {
    const portVal = this.els.serverPortInput ? parseInt(this.els.serverPortInput.value, 10) : 0;
    const discoveryVal = this.els.discoveryTimeoutSelect ? parseInt(this.els.discoveryTimeoutSelect.value, 10) : 0;
    const tlsEnabled = this.els.setProtocolSelect ? (this.els.setProtocolSelect.value === 'https') : (location.protocol === 'https:');

    const payload = {
      tls_enabled: tlsEnabled,
      port: portVal || undefined,
      discovery_timeout_sec: discoveryVal || undefined
    };
    try {
      const resp = await fetch('/api/server-settings', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (!resp.ok) throw new Error('restart failed');
      this.toast(this.t('apply_restart_desc', 'Applies and restarts server'), 'info');
      const newPort = portVal || location.port || (tlsEnabled ? 443 : 80);
      const target = `${tlsEnabled ? 'https' : 'http'}://${location.hostname}:${newPort}`;
      setTimeout(() => { window.location.href = target; }, 800);
    } catch (_) {
      this.toast('Could not apply server settings', 'error');
    }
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
      this.syncSettingsUI();
      if (this.els.infoServer) this.els.infoServer.textContent = this.serverInfo.device_name || '—';
      if (this.els.infoProtocol) this.els.infoProtocol.textContent = this.serverInfo.tls_enabled ? 'HTTPS' : 'HTTP';
      if (this.els.infoFingerprint) this.els.infoFingerprint.textContent = this.serverInfo.fingerprint || 'N/A';
      if (this.els.infoVersion) this.els.infoVersion.textContent = this.serverInfo.version || '—';
      const codeEl = document.getElementById('infoCode');
      if (codeEl) codeEl.textContent = this.serverInfo.device_code || '—';
      if (this.els.infoNetwork) this.els.infoNetwork.textContent = this.tunnelURL ? new URL(this.tunnelURL).host : location.host;
      if (this.els.serverPortInput) this.els.serverPortInput.value = String(this.serverInfo.port || '');
      if (this.els.discoveryTimeoutSelect && this.serverInfo.discovery_timeout_sec) {
        this.els.discoveryTimeoutSelect.value = String(this.serverInfo.discovery_timeout_sec);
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

  connect() {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    this.ws = new WebSocket(`${proto}//${location.host}/ws`);
    this.ws.onopen = () => {
      this.setConnected(true);
      this.reconnectDelay = 1000;
      if (this.userName) this.sendWS('set_name', { name: this.userName });
    };
    this.ws.onclose = () => {
      this.setConnected(false);
      setTimeout(() => this.connect(), this.reconnectDelay);
      this.reconnectDelay = Math.min(this.reconnectDelay * 1.5, 10000);
    };
    this.ws.onmessage = (e) => {
      try { this.handleWSMessage(JSON.parse(e.data)); } catch (_) {}
    };
  }

  sendWS(type, data) {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify({ type, data }));
  }

  handleWSMessage(msg) {
    switch (msg.type) {
      case 'welcome':
        this.sessionID = msg.data.session_id;
        this.tunnelURL = msg.data.tunnel_url;
        this.localSaveDir = msg.data.save_dir || '';
        this.loadHostFolders();
        this.updateSaveUI();
        this.els.tunnelLink.textContent = this.tunnelURL;
        this.setTunnelVisibility();
        this.refreshQR();
        if (this.isHost()) this.deviceRequest('GET');
        if (msg.data.server_name && this.els.infoServer && this.els.infoServer.textContent === '—') {
          this.els.infoServer.textContent = msg.data.server_name;
        }
        break;
      case 'address':
        this.tunnelURL = msg.data;
        this.els.tunnelLink.textContent = this.tunnelURL;
        if (this.els.infoNetwork) this.els.infoNetwork.textContent = new URL(this.tunnelURL).host;
        this.refreshQR();
        break;
      case 'peers':
        this.peers = msg.data || [];
        this.renderPeers();
        this.renderTunnelPeers();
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
        this.toast('Transfer rejected', 'error');
        break;
      case 'transfer_progress':
        this.handleProgress(msg.data);
        break;
      case 'transfer_complete':
        this.handleTransferComplete(msg.data);
        break;
      case 'transfer_text':
        this.handleTransferText(msg.data);
        break;
      case 'transfer_delivered': {
        const t = this.transfers.get(msg.data.id);
        if (!t || t.direction !== 'out') break;
        this.updateTransfer(msg.data.id, { status: 'complete', message: 'Delivered', percent: 100, bytesSent: t.totalSize, speed: 0 });
        this.toast('File delivered!', 'success');
        break;
      }
      case 'transfer_staged':
        this.updateTransfer(msg.data.id, { status: 'staged', message: 'Waiting for the receiver to download...', percent: 0, bytesSent: 0, speed: 0 });
        break;
      case 'transfer_saved':
        this.updateTransfer(msg.data.id, { status: 'complete', message: "Sent to your browser's downloads", percent: 100, speed: 0 });
        break;
      case 'transfer_failed':
        if (this.transfers.get(msg.data.id)?.status === 'rejected') break;
        this.updateTransfer(msg.data.id, { status: 'rejected', message: 'Transfer failed', speed: 0 });
        this.toast('Transfer failed', 'error');
        break;
    }
  }

  setConnected(ok) {
    this.els.connStatus.querySelector('.status-dot').className = `status-dot ${ok ? 'connected' : 'disconnected'}`;
    this.els.connStatus.querySelector('.status-text').textContent = ok ? 'Connected' : 'Disconnected';
  }

  async refreshPeers() {
    try {
      const resp = await fetch('/api/peers');
      if (!resp.ok) throw new Error();
      this.peers = await resp.json();
      this.renderPeers();
      this.renderTunnelPeers();
    } catch (_) {}
  }

  renderPeers() {
    const filtered = this.peers.filter(p => p.id !== this.sessionID);

    if (this.els.peerList) {
      if (filtered.length === 0) {
        this.els.peerList.innerHTML = '<div style="grid-column:1/-1" class="empty-state">No other devices found on network.</div>';
      } else {
        this.els.peerList.innerHTML = filtered.map(p => {
          const isWeb = p.kind === 'web';
          const icon = isWeb ? 'globe' : 'desktop';
          return `
            <div class="peer-card" data-peer-id="${escapeHTML(p.id)}">
              <div class="peer-avatar"><svg class="icon" aria-hidden="true"><use href="#icon-${icon}"></use></svg></div>
              <div class="peer-info">
                <div class="peer-name">${escapeHTML(p.name)}</div>
                <div class="peer-meta">${escapeHTML(isWeb ? p.ip : p.ip + ':' + p.port)}</div>
                ${p.code ? `<div class="peer-code trust-${escapeHTML(p.trust)}">${p.trust === 'trusted' ? '✓ ' : p.trust === 'changed' ? '⚠ ' : ''}${escapeHTML(p.code)}</div>` : ''}
              </div>
            </div>`;
        }).join('');
        this.els.peerList.querySelectorAll('.peer-card').forEach(c => {
          c.addEventListener('click', () => {
            const id = c.dataset.peerId;
            const peer = this.peers.find(x => x.id === id);
            if (peer) this.sendToPeer(peer);
          });
        });
      }
    }
    if (this.sendStep === 'radar') this.renderRadarPeers();
  }

  renderTunnelPeers() {
    if (!this.els.tunnelList) return;
    const tunnelPeers = this.peers.filter(p => p.kind === 'web' && p.tunnel);
    if (tunnelPeers.length === 0) {
      this.els.tunnelList.innerHTML = `<div class="empty-state">${this.t('no_tunnel', 'No tunnel devices')}</div>`;
      return;
    }
    this.els.tunnelList.innerHTML = tunnelPeers.map(p => `
      <div class="transfer-item">
        <div class="transfer-icon"><svg class="icon" aria-hidden="true"><use href="#icon-globe"></use></svg></div>
        <div class="transfer-info">
          <div class="transfer-name">${escapeHTML(p.name || 'Tunnel device')}</div>
          <div class="transfer-meta">${escapeHTML(p.ip || '')}</div>
        </div>
        <div style="display:flex; gap:6px;">
          <button class="btn-action" data-tunnel-action="block" data-id="${escapeHTML(p.id)}">Block</button>
          <button class="btn-action" data-tunnel-action="close" data-id="${escapeHTML(p.id)}">End</button>
        </div>
      </div>
    `).join('');
    this.els.tunnelList.querySelectorAll('[data-tunnel-action]').forEach(btn => {
      btn.addEventListener('click', async () => {
        const id = btn.getAttribute('data-id');
        const action = btn.getAttribute('data-tunnel-action');
        const url = action === 'block' ? `/api/tunnel/block/${id}` : `/api/tunnel/close/${id}`;
        try {
          const resp = await fetch(url, { method: 'POST' });
          if (!resp.ok) throw new Error();
          this.toast(action === 'block' ? 'Blocked' : 'Disconnected', 'success');
          this.refreshPeers();
        } catch (_) {
          this.toast('Action failed', 'error');
        }
      });
    });
  }

  setTunnelVisibility() {
    if (!this.tunnelURL) return;
    let isTunnelClient = false;
    try {
      // Anyone who came over the network, by any of the host's addresses.
      isTunnelClient = !this.isAndroidApp && !['localhost', '127.0.0.1', '[::1]'].includes(location.hostname);
    } catch (_) {}
    const tunnelTab = document.querySelector('.nav-item[data-tab="tunnel"]');
    if (tunnelTab) tunnelTab.style.display = isTunnelClient ? 'none' : '';
    if (this.els.bottomNav) {
      const btn = this.els.bottomNav.querySelector('.bottom-nav-btn[data-tab="tunnel"]');
      if (btn) btn.style.display = isTunnelClient ? 'none' : '';
    }
    if (isTunnelClient && this.els.views) {
      const tunnelView = document.getElementById('view-tunnel');
      if (tunnelView) tunnelView.classList.remove('active');
    }
  }

  renderRadarPeers() {
    this.seenPeers = this.seenPeers || new Set();
    if (!this.els.radarField) return;
    const peers = this.peers.filter(p => p.id !== this.sessionID);
    this.els.radarField.querySelectorAll('.radar-node').forEach(n => n.remove());
    // Spread devices evenly round one ring so they never sit on top of each other.
    peers.forEach((p, i) => {
      const angle = -Math.PI / 2 + (i / peers.length) * Math.PI * 2;
      const node = document.createElement('button');
      node.className = this.seenPeers.has(p.id) ? 'radar-node' : 'radar-node enter';
      this.seenPeers.add(p.id);
      node.style.left = `${50 + Math.cos(angle) * 31}%`;
      node.style.top = `${50 + Math.sin(angle) * 31}%`;
      node.innerHTML = `
        <span class="radar-node-icon"><svg class="icon" aria-hidden="true"><use href="#icon-${p.kind === 'web' ? 'globe' : 'desktop'}"></use></svg></span>
        <span class="radar-node-name">${escapeHTML(p.name)}</span>`;
      node.addEventListener('click', () => this.sendToPeer(p));
      this.els.radarField.appendChild(node);
    });
  }

  // Lets the Android app stay awake while bytes are moving.
  reportActivity() {
    window.Android?.setTransferActive?.([...this.transfers.values()].some(t => t.status === 'uploading'));
  }

  updateTransfer(id, fields) {
    const t = this.transfers.get(id);
    if (t) {
      Object.assign(t, fields);
      this.reportActivity();
      this.renderTransferItem(id);
      if (this.currentTransferId === id) this.updateTransferView();
    }
  }

  handleProgress(data) {
    let t = this.transfers.get(data.id) || Array.from(this.transfers.values()).find(v => v.serverID === data.id);
    if (!t) return;
    t.percent = data.percent;
    t.bytesSent = data.bytes_sent;
    t.totalSize = data.bytes_total;
    t.speedTracker = t.speedTracker || new SpeedTracker();
    t.speedTracker.record(data.bytes_sent);
    t.speed = t.speedTracker.bytesPerSecond();
    if (t.status === 'staged') {
      t.message = t.direction === 'in' ? 'Downloading to this browser...' : 'Receiver is downloading...';
    } else if (t.status !== 'complete') {
      t.status = 'uploading';
      t.message = t.direction === 'in' ? 'Receiving...' : 'Sending...';
    }
    this.renderTransferItem(t.id);
    if (this.currentTransferId === t.id) this.updateTransferView();
  }

  async handleTransferComplete(data) {
    const t = this.transfers.get(data.id);
    const files = data.files || [];
    if (data.saved_to) {
      // Already written to its final location on this device.
      const where = files.length > 1 ? (this.localSaveDir || 'your save folder') : data.saved_to;
      this.updateTransfer(data.id, { status: 'complete', message: `Saved to ${where}`, percent: 100, speed: 0, bytesSent: t?.totalSize || 0 });
      this.toast(`Saved ${files.length} file(s) to ${where}`, 'success');
      return;
    }

    // The files are on the host; this browser still has to download them.
    this.updateTransfer(data.id, { status: 'staged', completedFiles: files, message: 'Ready to download', percent: 0, bytesSent: 0, speed: 0 });
    if (!this.autoSave) {
      this.toast('Files ready to download.', 'success');
      return;
    }
    for (const f of files) {
      try {
        await this.autoSaveFile(f);
      } catch (_) {
        this.toast(`Could not save ${f.name}`, 'error');
      }
    }
  }

  handleTransferText(data) {
    let t = this.transfers.get(data.id) || Array.from(this.transfers.values()).find(v => v.serverID === data.id);
    if (!t) return;
    t.status = 'complete';
    t.percent = 100;
    t.speed = 0;
    t.text = data.text || '';
    t.totalSize = t.text.length;
    t.bytesSent = t.totalSize;
    t.message = 'Text ready to copy';
    this.renderTransferItem(t.id);
    if (this.currentTransferId === t.id) this.updateTransferView();
    this.toast('Text received', 'success');
  }

  showTransferRequest(data) {
    data.files = data.files || []; // a text message has no file list
    this.pendingRequests.set(data.id, data);

    if (this.activeRequestID) return;
    this.activeRequestID = data.id;
    this.renderPendingRequest(data);
  }

  renderPendingRequest(data) {
    const total = data.text ? data.text.length : (data.files || []).reduce((s, f) => s + f.size, 0);
    this.els.modalSender.textContent = data.device && data.device !== data.from_name
      ? `from ${data.from_name} (via ${data.device})` : `from ${data.from_name}`;
    this.els.modalBody.innerHTML = `
      ${data.text ? `<div class="modal-row"><span>Text</span><span>${fmtSize(data.text.length)}</span></div>` : ''}
      <div class="modal-row"><span>Files</span><span>${data.files.length}</span></div>
      <div class="modal-row"><span>Total Size</span><span>${fmtSize(total)}</span></div>
      ${data.folder_name ? `<div class="modal-row"><span>Folder</span><span>${escapeHTML(data.folder_name)}</span></div>` : ''}
      ${data.code ? `<div class="modal-row"><span>Sender's code</span><span class="peer-code trust-${escapeHTML(data.trust)}">${escapeHTML(data.code)}</span></div>` : ''}
      <div class="modal-row"><span>Identity</span><span class="trust-${escapeHTML(data.trust || 'new')}">${data.trust === 'trusted' ? '✓ Trusted' : data.trust === 'changed' ? '⚠ Name matches a trusted device, code does not' : data.code ? 'Not checked yet' : 'Cannot be verified'}</span></div>
    `;
    document.getElementById('trustCheck').checked = false;
    document.getElementById('trustRow').style.display = this.isHost() && data.code && data.trust !== 'trusted' ? '' : 'none';

    if (this.els.pinBlock) {
      this.els.pinBlock.style.display = this.pinEnabled ? 'block' : 'none';
      if (this.els.pinInput) this.els.pinInput.value = '';
    }
    this.els.modalOverlay.classList.remove('hidden');
    this.playNotification();
    window.Android?.notifyRequest?.(data.from_name);

    this.transfers.set(data.id, {
      id: data.id,
      serverID: data.id,
      direction: 'in',
      files: data.files,
      folderName: data.folder_name,
      from: data.from_name,
      totalSize: total,
      status: 'pending',
      message: 'Waiting for response...',
      percent: 0,
      speed: 0,
      bytesSent: 0,
      speedTracker: new SpeedTracker()
    });
    this.renderTransfers();

    // Only devices whose code was checked are accepted without asking.
    if (this.autoAccept && data.trust === 'trusted' && (!this.pinEnabled || !this.pinCode)) {
      this.sendWS('accept_transfer', { id: data.id });
      this.els.modalOverlay.classList.add('hidden');
      this.pendingRequests.delete(data.id);
      this.activeRequestID = null;
      this.updateTransfer(data.id, { status: 'uploading', message: 'Receiving...' });
      this.showNextPendingRequest();
    }
  }

  showNextPendingRequest() {
    if (this.activeRequestID || this.pendingRequests.size === 0) return;
    const next = this.pendingRequests.values().next().value;
    if (next) {
      this.activeRequestID = next.id;
      this.renderPendingRequest(next);
    }
  }

  respondTransfer(accept) {
    if (!this.activeRequestID) return;
    const id = this.activeRequestID;
    const request = this.pendingRequests.get(id);
    if (!request) return;
    if (accept && this.pinEnabled && this.pinCode) {
      const val = this.els.pinInput ? this.els.pinInput.value.trim() : '';
      if (val !== this.pinCode) {
        this.toast('Invalid PIN', 'error');
        return;
      }
    }
    this.sendWS(accept ? 'accept_transfer' : 'reject_transfer', { id });
    if (accept && request.fingerprint && document.getElementById('trustCheck').checked) {
      this.deviceRequest('POST', { fingerprint: request.fingerprint, name: request.device });
    }

    if (accept) this.updateTransfer(id, { status: 'uploading', message: 'Receiving...' });
    else this.updateTransfer(id, { status: 'rejected', message: 'Rejected' });

    this.els.modalOverlay.classList.add('hidden');
    this.pendingRequests.delete(id);
    this.activeRequestID = null;
    if (accept) this.openTransferView(id);
    this.showNextPendingRequest();
  }

  clearHistory(direction) {
    for (const [id, t] of this.transfers) {
      if (direction === 'all' || t.direction === direction) {
        this.pendingFiles.delete(id);
        this.uploadXHR.get(id)?.abort();
        this.uploadXHR.delete(id);
        this.transfers.delete(id);
      }
    }
    this.renderTransfers();
  }

  renderTransfers() {
    this.reportActivity();
    const outItems = [];
    const inItems = [];
    const allItems = [];
    for (const [id, t] of this.transfers) {
      allItems.push(id);
      if (t.direction === 'out') outItems.push(id);
      else inItems.push(id);
    }

    this.renderTransferList(this.els.sendList, outItems, 'send');
    this.renderTransferList(this.els.recvList, inItems, 'recv');
    if (this.els.historyList) {
      this.els.historyList.innerHTML = allItems.length === 0
        ? `<div class="empty-state">${this.t('no_history', 'No history yet')}</div>`
        : '';
      allItems.forEach(id => {
        let el = this.els.historyList.querySelector(`[data-transfer-id="${id}"]`);
        if (!el) { el = document.createElement('div'); el.dataset.transferId = id; this.els.historyList.appendChild(el); }
        this.renderTransferItem(id, el);
      });
    }
  }

  renderTransferList(listEl, ids, prefix) {
    if (!listEl) return;
    listEl.innerHTML = ids.length === 0
      ? `<div class="empty-state">No ${prefix.includes('send') ? 'outgoing' : 'incoming'} transfers</div>`
      : '';
    ids.forEach(id => {
      let el = listEl.querySelector(`[data-transfer-id="${id}"]`);
      if (!el) {
        el = document.createElement('div');
        el.dataset.transferId = id;
        listEl.appendChild(el);
      }
      this.renderTransferItem(id, el);
    });
  }

  renderTransferItem(id, el) {
    const t = this.transfers.get(id);
    if (!t) return;
    const targets = el ? [el] : Array.from(document.querySelectorAll(`[data-transfer-id="${id}"]`));
    if (targets.length === 0) return;

    t.time = t.time || Date.now();
    const isOut = t.direction === 'out';
    const fileCount = (t.files || []).length;
    const name = t.text ? 'Text message' : (t.folderName ? t.folderName : (fileCount <= 1 && t.files[0] ? t.files[0].name : `${fileCount} files`));
    const who = isOut ? `To ${escapeHTML(t.to)}` : `From ${escapeHTML(t.from)}`;
    const when = new Date(t.time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    const pct = Math.min(t.percent || 0, 100).toFixed(0);
    const active = t.status === 'uploading' || t.status === 'staged';

    const completedFiles = (!isOut && (t.status === 'complete' || t.status === 'staged') && Array.isArray(t.completedFiles)) ? t.completedFiles : [];
    const filesHtml = completedFiles.length > 0 ? `
      <div class="transfer-files">
        ${completedFiles.map(f => `
          <div class="transfer-file">
            <span class="transfer-file-name">${escapeHTML(f.name)}</span>
            <span class="transfer-file-size">${fmtSize(f.size)}</span>
            <a class="btn-action" href="${escapeHTML(f.url)}" download="${escapeHTML(f.name)}">Download</a>
          </div>`).join('')}
      </div>` : '';

    const shape = `${t.status}|${t.message}|${!!t.text}|${completedFiles.length}`;
    targets.forEach(target => {
      const fill = target.querySelector('.progress-fill');
      if (active && fill && target.dataset.shape === shape) {
        fill.style.width = `${pct}%`;
        fill.parentElement.nextElementSibling.textContent = `${pct}%${t.speed > 0 ? ` • ${fmtSpeed(t.speed)}` : ''}`;
        return;
      }
      target.dataset.shape = shape;
      target.className = 'transfer-item';
      target.innerHTML = `
      <div class="transfer-head">
        <div class="transfer-icon"><svg class="icon" aria-hidden="true"><use href="#icon-${isOut ? 'send' : 'receive'}"></use></svg></div>
        <div class="transfer-info">
          <div class="transfer-name">${escapeHTML(name)}</div>
          <div class="transfer-meta">${who} • ${fmtSize(t.totalSize)} • ${when}</div>
        </div>
        <div class="transfer-status ${t.status}">${t.status}</div>
      </div>
      ${active ? `
        <div class="progress-bar"><div class="progress-fill" style="width:${pct}%"></div></div>
        <div class="transfer-meta">${pct}%${t.speed > 0 ? ` • ${fmtSpeed(t.speed)}` : ''}</div>` : ''}
      ${t.text ? `
        <div class="transfer-text">${escapeHTML(t.text.length > 140 ? `${t.text.slice(0, 140)}...` : t.text)}</div>
        <button class="btn-action transfer-copy-btn">Copy text</button>` : (t.message ? `<div class="transfer-message">${escapeHTML(t.message)}</div>` : '')}
      ${filesHtml}
    `;
      target.onclick = () => this.openTransferView(id);
      const copyBtn = target.querySelector('.transfer-copy-btn');
      if (copyBtn) {
        copyBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          this.copyText(t.text);
        });
      }
    });
  }

  async autoSaveFile(file) {
    const decode = (s) => { try { return decodeURIComponent(s); } catch (_) { return s; } };
    const fullName = decode(file.name);
    const baseName = fullName.includes('/') ? fullName.split('/').pop() : fullName;
    const pathParts = fullName.includes('/') ? fullName.split('/') : [];
    const dirParts = pathParts.slice(0, -1);

    const isMedia = (file.type && (file.type.startsWith('image/') || file.type.startsWith('video/'))) ||
      /\.(png|jpe?g|gif|webp|bmp|tiff|mp4|mkv|mov|avi|webm|mp3|wav|flac|aac|ogg)$/i.test(baseName);
    const targetHandle = (this.mediaSave && isMedia && this.mediaDirHandle) ? this.mediaDirHandle : this.saveDirHandle;
    const targetLabel = (this.mediaSave && isMedia && this.mediaDirHandle) ? this.mediaDirName : this.saveDirName;

    if (targetHandle) {
      try {
        const perm = await targetHandle.queryPermission({ mode: 'readwrite' });
        if (perm !== 'granted') {
          const req = await targetHandle.requestPermission({ mode: 'readwrite' });
          if (req !== 'granted') throw new Error('Permission denied');
        }
        const resp = await fetch(file.url);
        if (!resp.ok) throw new Error('Download failed');
        const blob = await resp.blob();

        let dir = targetHandle;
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

  async copyText(text) {
    if (!text) return;
    let ok = true;
    if (window.Android?.copyText) {
      window.Android.copyText(text);
    } else {
      try {
        await navigator.clipboard.writeText(text);
      } catch (_) {
        const box = document.createElement('textarea');
        box.value = text;
        document.body.appendChild(box);
        box.select();
        ok = document.execCommand('copy');
        box.remove();
      }
    }
    this.toast(ok ? 'Copied' : 'Copy failed', ok ? 'success' : 'error');
  }

  toast(msg, type = 'info') {
    const t = document.createElement('div');
    t.className = `toast ${type}`;
    t.textContent = msg;
    this.els.toasts.appendChild(t);
    setTimeout(() => {
      t.style.opacity = '0';
      t.style.transform = 'translateX(100%)';
      setTimeout(() => t.remove(), 300);
    }, 3000);
  }

  openTransferView(id) {
    if (!id || !this.transfers.has(id)) return;
    this.currentTransferId = id;
    this.switchTab('transfer');
    this.updateTransferView();
  }

  updateTransferView() {
    const t = this.transfers.get(this.currentTransferId);
    if (!t) return;
    const isOut = t.direction === 'out';
    const files = t.text ? [] : (t.files || []);
    const finished = ['complete', 'rejected', 'failed'].includes(t.status);
    const total = t.totalSize || 0;
    const sent = t.status === 'complete' ? total : (t.bytesSent || 0);
    const pct = t.status === 'complete' ? 100 : Math.min(t.percent || 0, 100);

    // Files travel in order, so the running total tells how far each one is.
    let before = 0;
    const parts = files.map(f => {
      const size = f.size || 0;
      const part = t.status === 'complete' ? 1 : size ? Math.min(Math.max((sent - before) / size, 0), 1) : (sent > before ? 1 : 0);
      before += size;
      return part;
    });
    const done = parts.filter(x => x >= 1).length;

    this.els.transferTitle.textContent = isOut ? `Sending to ${t.to || 'Device'}` : `Receiving from ${t.from || 'Device'}`;
    this.els.transferStatus.textContent = (!isOut && t.status === 'uploading') ? 'receiving' : t.status;
    this.els.transferStatus.className = `transfer-status ${t.status}`;
    this.els.transferPercent.textContent = `${pct.toFixed(0)}%`;
    this.els.transferMeta.textContent = t.text ? `Text message • ${fmtSize(total)}`
      : `${files.length > 1 ? `${done} of ${files.length} files • ` : ''}${fmtSize(sent)} / ${fmtSize(total)}`;
    this.els.transferProgressFill.style.width = `${pct}%`;
    const speed = t.speed > 0 && !finished ? ` • ${fmtSpeed(t.speed)}` : '';
    this.els.transferDetail.textContent = `${t.message || ''}${speed}`.trim();

    // Build the rows once; later updates only move the bars, so scrolling stays put.
    const key = `${this.currentTransferId}|${t.text ? 'text' : files.length}`;
    const box = this.els.transferFiles;
    if (box.dataset.key !== key) {
      box.dataset.key = key;
      box.innerHTML = t.text ? `
        <div class="transfer-text">${escapeHTML(t.text)}</div>
        <button class="btn-action primary" id="transferCopyBtn">Copy text</button>
      ` : files.map(f => `
        <div class="transfer-file">
          <span class="transfer-file-name">${escapeHTML(f.name)}</span>
          <span class="transfer-file-size">${fmtSize(f.size || 0)}</span>
          <span class="transfer-file-state"></span>
          <div class="progress-bar"><div class="progress-fill"></div></div>
        </div>`).join('');
      const btn = box.querySelector('#transferCopyBtn');
      if (btn) btn.onclick = () => this.copyText(t.text);
    }
    box.querySelectorAll('.transfer-file').forEach((row, i) => {
      if (row.dataset.part === String(parts[i])) return;
      row.dataset.part = parts[i];
      row.classList.toggle('done', parts[i] >= 1);
      row.querySelector('.progress-fill').style.width = `${parts[i] * 100}%`;
      row.querySelector('.transfer-file-state').textContent = parts[i] >= 1 ? '✓' : parts[i] > 0 ? `${Math.floor(parts[i] * 100)}%` : '';
    });

    this.els.transferPrimaryBtn.textContent = (this.i18n && this.i18n.done) ? this.i18n.done : 'Done';
    this.els.transferPrimaryBtn.disabled = !finished;
    this.els.transferCancelBtn.textContent = (this.i18n && this.i18n.cancel) ? this.i18n.cancel : 'Cancel';
    this.els.transferCancelBtn.classList.toggle('hidden', finished);
  }

  cancelTransfer(id) {
    if (!id) return;
    const t = this.transfers.get(id);
    if (!t) return;
    const xhr = this.uploadXHR.get(id);
    if (xhr) xhr.abort();
    this.uploadXHR.delete(id);
    this.pendingFiles.delete(id);
    if (t.direction === 'in' && ['pending', 'accepted', 'uploading'].includes(t.status)) {
      this.sendWS('reject_transfer', { id });
    }
    t.status = 'rejected';
    t.message = 'Cancelled by you';
    this.renderTransferItem(id);
    this.updateTransferView();
  }

  playNotification() {
    try {
      const ctx = new (window.AudioContext || window.webkitAudioContext)();
      const o = ctx.createOscillator(), g = ctx.createGain();
      o.connect(g); g.connect(ctx.destination);
      o.frequency.setValueAtTime(600, ctx.currentTime);
      o.frequency.setValueAtTime(800, ctx.currentTime + 0.1);
      g.gain.setValueAtTime(0.1, ctx.currentTime);
      g.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.3);
      o.start(ctx.currentTime); o.stop(ctx.currentTime + 0.3);
    } catch (_) {}
  }
}

window.onAndroidDirectorySelected = (kind, name) => {
  if (!window.sparkx) return;
  if (kind === 'media') {
    window.sparkx.mediaDirName = name || 'App storage';
    localStorage.setItem('sparkx_media_dir_name', window.sparkx.mediaDirName);
  } else {
    window.sparkx.saveDirName = name || 'App storage';
    localStorage.setItem('sparkx_savedir_name', window.sparkx.saveDirName);
  }
  window.sparkx.updateSaveUI();
  window.sparkx.toast(`${kind === 'media' ? 'Media' : 'Save'} location: ${name}`, 'success');
};

document.addEventListener('DOMContentLoaded', () => { window.sparkx = new SparkXApp(); });
