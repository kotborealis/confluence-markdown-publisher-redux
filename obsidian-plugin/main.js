const { Plugin, PluginSettingTab, Setting, Notice, Modal, FileSystemAdapter, SecretComponent } = require('obsidian');
const updater = require('./updater');
const publisher = require('./publisher');

const DEFAULT_SETTINGS = {
  authMode: 'auto',
  basicUsername: '',
  basicPasswordSecretId: null,
  patSecretId: null,
  baseUrl: '',
  space: '',
  parentId: '',
  autoCheckUpdates: true,
  installedVersion: '',
};

class ConfluencePublishPlugin extends Plugin {
  async onload() {
    await this.loadSettings();
    this.addSettingTab(new ConfluenceSettingTab(this.app, this));
    this.addCommand({
      id: 'publish-to-confluence',
      name: 'Publish to Confluence',
      checkCallback: (checking) => {
        const file = this.app.workspace.getActiveFile();
        if (!file || file.extension !== 'md') return false;
        if (!checking) void this.publish(file);
        return true;
      },
    });

    if (this.settings.autoCheckUpdates) void this.checkForUpdate(false);
  }

  onunload() {
    // Commands and setting tabs are registered through Plugin APIs, which Obsidian
    // disposes automatically; this plugin owns no persistent event subscriptions.
  }

  async loadSettings() {
    this.settings = Object.assign({}, DEFAULT_SETTINGS, await this.loadData());
  }

  async saveSettings() {
    await this.saveData(this.settings);
  }

  // Keep binary replacement and CLI execution from overlapping.
  withBinaryLock(task) {
    const run = (this.binaryQueue || Promise.resolve()).then(task, task);
    this.binaryQueue = run.catch(() => {});
    return run;
  }

  async publish(file) {
    const { baseUrl, space, parentId, authMode } = this.settings;
    if (!baseUrl.trim() || !space.trim() || !parentId.trim()) {
      new Notice('Set the Confluence base URL, Space key, and parent ID in plugin settings.');
      return;
    }

    const adapter = this.app.vault.adapter;
    if (!(adapter instanceof FileSystemAdapter)) {
      new Notice('Publishing requires a local filesystem vault. This vault adapter is not supported.');
      return;
    }
    // FileSystemAdapter.getFullPath preserves the real local path required by the CLI.
    const absolutePath = adapter.getFullPath(file.path);
    const frontmatter = this.app.metadataCache.getFileCache(file)?.frontmatter || {};
    const pageUrl = typeof frontmatter.confluence_url === 'string' ? frontmatter.confluence_url.trim() : '';
    const modal = new PublishModal(this.app, {
      file, baseUrl, space, parentId, authMode, pageUrl,
      publish: () => this.runPublish(file, absolutePath, modal, authMode),
    });
    modal.open();
    modal.startPublish();
  }

  async runPublish(file, absolutePath, modal, authMode) {
    let credentials;
    try {
      if (authMode === 'basic' || authMode === 'pat') {
        const secretId = authMode === 'basic' ? this.settings.basicPasswordSecretId : this.settings.patSecretId;
        if (!this.app.secretStorage || typeof this.app.secretStorage.getSecret !== 'function') {
          throw new Error('Obsidian Secret Storage is unavailable. Update Obsidian and configure the credential again.');
        }
        if (!secretId) throw new Error(authMode === 'basic' ? 'Select a password in plugin settings before publishing.' : 'Select a personal access token in plugin settings before publishing.');
        const secret = this.app.secretStorage.getSecret(secretId);
        if (typeof secret !== 'string' || !secret) throw new Error('The saved credential could not be found in Obsidian Secret Storage. Select it again in plugin settings.');
        credentials = authMode === 'basic'
          ? { username: this.settings.basicUsername, password: secret }
          : { apiToken: secret };
        if (authMode === 'basic' && !credentials.username.trim()) throw new Error('Enter a username in plugin settings before publishing.');
      }
      const result = await this.withBinaryLock(async () => {
        const binaryPath = updater.getInstalledBinaryPath(this);
        if (!binaryPath) throw new Error('The Confluence publisher is not installed yet. Check for an update and install it first.');
        return publisher.publishNote(this, absolutePath, credentials);
      });
      const redact = (value) => {
        let safe = String(value || '');
        for (const secret of [credentials && credentials.password, credentials && credentials.apiToken]) {
          if (secret) safe = safe.split(secret).join('[redacted]');
        }
        return safe;
      };
      if (result.stderr && result.stderr.trim()) console.warn('Confluence publisher:', redact(result.stderr));
      modal.showResult(true, redact(result.stdout) || 'The publisher finished successfully.');
    } catch (error) {
      const redact = (value) => {
        let safe = String(value || '');
        for (const secret of [credentials && credentials.password, credentials && credentials.apiToken]) {
          if (secret) safe = safe.split(secret).join('[redacted]');
        }
        return safe;
      };
      modal.showResult(false, [redact(error.message || error), error.stdout && `Output:\n${redact(error.stdout)}`, error.stderr && `Error output:\n${redact(error.stderr)}`].filter(Boolean).join('\n\n'));
    }
  }

  async checkForUpdate(showUpToDate = false) {
    if (this.checkPromise) return this.checkPromise;
    this.checkPromise = (async () => {
      try {
        const metadata = await updater.getLatestRelease(this);
        if (!metadata) {
          if (showUpToDate) new Notice('Could not check for Confluence publisher updates.');
          return;
        }
        const version = [metadata.tag, metadata.version].find((candidate) => typeof candidate === 'string' && candidate.trim());
        const binaryPath = updater.getInstalledBinaryPath(this);
        const installedMatch = binaryPath && /(?:^|[\\/])(\d+\.\d+\.\d+)[\\/][a-fA-F0-9]{64}[\\/][^\\/]+$/.exec(binaryPath);
        const installedVersion = installedMatch && installedMatch[1];
        if (!version) throw new Error('Latest release metadata does not include a tag or version.');
        if (installedVersion === version.replace(/^v/, '')) {
          if (showUpToDate) new Notice('The Confluence publisher is up to date.');
          return;
        }
        if (this.updatePromptOpen) return;
        this.updatePromptOpen = true;
        const actionText = installedVersion ? 'Update' : 'Install';
        const notice = new Notice(`Confluence publisher ${version} is available.`, 0);
        const action = notice.noticeEl.createEl('button', { text: actionText });
        action.addEventListener('click', () => {
          notice.hide();
          this.updatePromptOpen = false;
          void this.installUpdate(metadata, version);
        });
        notice.noticeEl.createEl('button', { text: 'Dismiss' }).addEventListener('click', () => {
          notice.hide();
          this.updatePromptOpen = false;
        });
      } catch (error) {
        if (showUpToDate) new Notice(`Update check failed: ${error.message || error}`);
      }
    })().finally(() => { this.checkPromise = null; });
    return this.checkPromise;
  }

  async installUpdate(metadata, version) {
    new Notice(`Installing Confluence publisher ${version}…`);
    try {
      await this.withBinaryLock(() => updater.installRelease(this, metadata));
      this.settings.installedVersion = version;
      await this.saveSettings();
      new Notice(`Confluence publisher ${version} is ready.`);
    } catch (error) {
      new Notice(`Could not install Confluence publisher: ${error.message || error}`);
    }
  }
}

class PublishModal extends Modal {
  constructor(app, details) {
    super(app);
    this.details = details;
    this.busy = false;
    this.finished = false;
  }

  onOpen() {
    const { contentEl } = this;
    contentEl.empty();
    this.modalEl.addClass('opc-publish-modal-window');
    contentEl.addClass('opc-publish-modal');
    const body = contentEl.createDiv({ cls: 'opc-publish-body' });
    const heading = new Setting(body).setName('Publishing to Confluence').setHeading();
    heading.settingEl.addClass('opc-publish-heading');
    const { file, baseUrl, space, parentId, authMode, pageUrl } = this.details;
    const summary = body.createDiv({ cls: 'opc-publish-summary' });
    const row = (label, value) => {
      const line = summary.createDiv({ cls: 'opc-publish-row' });
      line.createEl('strong', { text: label });
      line.createEl('span', { text: value });
    };
    row('Publishing', file.basename);
    row('Path', file.path);
    row('Confluence', baseUrl);
    row('Space key', space);
    row('Parent page ID', parentId);
    row('Authentication', ({ auto: 'Automatic', sspi: 'Windows SSO (SSPI)', ccache: 'Kerberos ticket cache', basic: 'Username and password', pat: 'Personal access token' })[authMode] || authMode);
    row('Action', pageUrl ? `Update existing page (${pageUrl})` : 'Create a new page');
    this.status = body.createDiv({ cls: 'opc-publish-status', attr: { role: 'status', 'aria-live': 'polite', 'aria-atomic': 'true' } });
    this.status.createSpan({ cls: 'opc-publish-spinner', attr: { 'aria-hidden': 'true' } });
    this.statusText = this.status.createSpan({ cls: 'opc-publish-status-text' });
    this.output = body.createEl('pre', { cls: 'opc-publish-output' });
    this.output.hide();
    const actions = body.createDiv({ cls: 'opc-publish-actions' });
    this.cancelButton = actions.createEl('button', { text: 'Close' });
    this.cancelButton.addEventListener('click', () => this.close());
    this.publishButton = actions.createEl('button', { text: 'Publishing…', cls: 'mod-cta' });
    this.publishButton.addEventListener('click', () => {
      if (this.finished) {
        if (this.success) this.close();
        else this.resetPublish();
      }
    });
    this.publishButton.disabled = true;
    this.publishButton.hide();
    this.cancelButton.focus();
  }

  startPublish() {
    if (this.busy || this.finished) return;
    this.busy = true;
    this.status.addClass('is-running');
    this.statusText.setText('Publishing… Closing this window will not stop the publisher.');
    void this.details.publish();
  }

  showResult(success, text) {
    this.busy = false;
    this.finished = true;
    this.success = success;
    this.status.removeClass('is-running');
    this.status.toggleClass('is-error', !success);
    this.statusText.setText(success ? 'Published successfully.' : 'Publishing failed.');
    this.output.empty();
    const pageUrl = success && text.match(/https?:\/\/[^\s"'<>]+/i)?.[0];
    let safeUrl = '';
    if (pageUrl) {
      try {
        const parsed = new URL(pageUrl.replace(/[),.;!?]+$/, ''));
        if ((parsed.protocol === 'http:' || parsed.protocol === 'https:') && parsed.hostname) safeUrl = parsed.href;
      } catch (_) {}
    }
    if (safeUrl) {
      this.output.addClass('opc-publish-result-link');
      this.output.createEl('span', { text: 'Your page is ready' });
      this.output.createEl('a', { text: safeUrl, href: safeUrl, attr: { 'aria-label': `Open published page: ${safeUrl}`, target: '_blank', rel: 'noopener noreferrer' } });
    } else {
      this.output.removeClass('opc-publish-result-link');
      this.output.setText(text);
    }
    this.output.show();
    this.publishButton.disabled = false;
    if (success) {
      this.publishButton.hide();
    } else {
      this.publishButton.setText('Try again');
      this.publishButton.show();
    }
  }

  resetPublish() {
    this.output.hide();
    this.status.removeClass('is-running');
    this.status.removeClass('is-error');
    this.statusText.setText('');
    this.finished = false;
    this.success = false;
    this.publishButton.disabled = false;
    this.publishButton.setText('Publish');
    this.cancelButton.setText('Cancel');
    // Re-open with fresh action handlers to avoid accumulating listeners.
    this.onOpen();
    this.startPublish();
  }

  onClose() { this.contentEl.empty(); }
}

class ConfluenceSettingTab extends PluginSettingTab {
  constructor(app, plugin) {
    super(app, plugin);
    this.plugin = plugin;
  }

  display() {
    const { containerEl } = this;
    containerEl.empty();
    new Setting(containerEl).setName('Confluence Markdown Publisher Redux').setHeading()
      .settingEl.addClass('opc-settings-heading');
    containerEl.createEl('p', { text: 'Choose where notes are published and how the publisher signs in.' });

    new Setting(containerEl).setName('Authentication mode')
      .setDesc('Choose Kerberos, username and password, or a Data Center personal access token.')
      .addDropdown((dropdown) => dropdown.addOption('auto', 'Automatic')
        .addOption('sspi', 'Windows SSO (SSPI)')
        .addOption('ccache', 'Kerberos ticket cache')
        .addOption('basic', 'Username and password')
        .addOption('pat', 'Personal access token (Data Center)')
        .setValue(this.plugin.settings.authMode)
        .onChange(async (value) => { this.plugin.settings.authMode = value; await this.plugin.saveSettings(); this.display(); }));
    if (this.plugin.settings.authMode === 'basic') {
      this.textSetting(containerEl, 'Username', 'Confluence account username', 'basicUsername');
      this.secretSetting(containerEl, 'Password', 'Stored securely by Obsidian; only its secret ID is saved in plugin settings.', 'basicPasswordSecretId');
    } else if (this.plugin.settings.authMode === 'pat') {
      this.secretSetting(containerEl, 'Personal access token', 'Data Center Bearer token, stored securely by Obsidian.', 'patSecretId');
    }
    this.textSetting(containerEl, 'Confluence base URL', 'For example, https://confluence.example.com', 'baseUrl');
    this.textSetting(containerEl, 'Space key', 'The destination Confluence space', 'space');
    this.textSetting(containerEl, 'Parent page ID', 'The page under which new notes are created', 'parentId');

    new Setting(containerEl).setName('Check for updates automatically')
      .setDesc('Check for a newer stable publisher when Obsidian starts. Updates are never installed without your approval.')
      .addToggle((toggle) => toggle.setValue(this.plugin.settings.autoCheckUpdates)
        .onChange(async (value) => {
          this.plugin.settings.autoCheckUpdates = value;
          await this.plugin.saveSettings();
          if (value) void this.plugin.checkForUpdate(false);
        }));
    new Setting(containerEl).setName('Check for updates now')
      .setDesc('Check for the latest stable publisher release.')
      .addButton((button) => button.setButtonText('Check now')
        .onClick(() => void this.plugin.checkForUpdate(true)));
  }

  textSetting(container, name, description, key) {
    new Setting(container).setName(name).setDesc(description).addText((text) => {
      text.setValue(this.plugin.settings[key]).onChange(async (value) => {
        this.plugin.settings[key] = value.trim();
        await this.plugin.saveSettings();
      });
      if (key === 'baseUrl') text.inputEl.type = 'url';
    });
  }

  secretSetting(container, name, description, key) {
    const setting = new Setting(container).setName(name).setDesc(description);
    const secret = new SecretComponent(this.app, setting.controlEl);
    secret.setValue(this.plugin.settings[key] || '');
    secret.onChange(async (secretId) => {
      this.plugin.settings[key] = secretId || null;
      await this.plugin.saveSettings();
    });
  }
}

module.exports = ConfluencePublishPlugin;
