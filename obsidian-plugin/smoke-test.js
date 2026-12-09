'use strict';

const assert = require('assert');
const Module = require('module');
const fs = require('fs');
const path = require('path');

class Plugin {
  constructor(app) {
    this.app = app;
    this.commands = [];
  }
  async loadData() { return {}; }
  async saveData() {}
  addSettingTab() {}
  addCommand(command) { this.commands.push(command); }
}

class PluginSettingTab {}
class Setting {}
class Notice {
  constructor() {}
}
class Modal {
  constructor() {}
}

const mock = { Plugin, PluginSettingTab, Setting, Notice, Modal };
const originalLoad = Module._load;
Module._load = function load(request, parent, isMain) {
  if (request === 'obsidian') return mock;
  return originalLoad.call(this, request, parent, isMain);
};

try {
  const PluginClass = require(path.resolve(__dirname, '..', 'dist', 'plugin', 'main.js'));
  const plugin = new PluginClass({
    workspace: { getActiveFile: () => null },
    vault: { adapter: { getFullPath: value => value } },
  });
  assert.equal(typeof plugin.onload, 'function');
  assert.equal(typeof plugin.publish, 'function');
  assert.equal(typeof plugin.checkForUpdate, 'function');
  const bundle = fs.readFileSync(path.resolve(__dirname, '..', 'dist', 'plugin', 'main.js'), 'utf8');
  assert.doesNotMatch(bundle, /require\(["']electron["']\)/);
  assert.match(bundle, /href: safeUrl/);
  assert.match(bundle, /target: ['"]_blank['"]/);
  assert.match(bundle, /rel: ['"]noopener noreferrer['"]/);
  assert.doesNotMatch(bundle, /preventDefault|openExternal/);
  const hashesFile = process.env.OPC_BINARY_HASHES_FILE ||
    path.resolve(__dirname, 'binary-hashes.json');
  const hasHashesFile = Boolean(process.env.OPC_BINARY_HASHES_FILE) || fs.existsSync(hashesFile);
  const hashes = hasHashesFile ? JSON.parse(fs.readFileSync(hashesFile, 'utf8')) : {};
  const requiredHashKeys = ['linux-amd64', 'darwin-amd64', 'darwin-arm64', 'windows-amd64'];
  assert.match(bundle, /define_OPC_BINARY_HASHES_default = \{/);
  if (hasHashesFile) {
    assert.deepEqual(Object.keys(hashes).sort(), requiredHashKeys.slice().sort());
    for (const [platform, digest] of Object.entries(hashes)) {
      assert.match(digest, /^[a-fA-F0-9]{64}$/);
      assert(bundle.includes(`"${platform}": "${digest.toLowerCase()}"`),
        `bundle is missing the ${platform} publisher hash`);
    }
  } else {
    assert.match(bundle, /define_OPC_BINARY_HASHES_default = \{\}/,
      'candidate builds without the committed hash map must embed no hashes');
  }
  console.log('plugin bundle smoke test passed');
} finally {
  Module._load = originalLoad;
}
