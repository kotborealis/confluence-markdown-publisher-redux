'use strict';

const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
const envKeys = ['LOCALAPPDATA', 'XDG_DATA_HOME', 'HOME', 'USERPROFILE'];
const originalEnv = Object.fromEntries(envKeys.map(key => [key, process.env[key]]));
const updater = require('./updater');
const { resolveNoteOptions } = require('./note-options');

async function run() {
  assert.deepEqual(resolveNoteOptions({ space: ' TEAM ', 'parent-id': '42', confluence_url: ' https://c.test/p/1 ', notify_watchers: false }, { space: '', parentId: '' }), {
    space: 'TEAM', parentId: '42', spaceSource: 'note', parentSource: 'note',
    pageUrl: 'https://c.test/p/1', notifyWatchers: false,
  });
  assert.deepEqual(resolveNoteOptions({}, { space: 'DOCS', parentId: '7' }), {
    space: 'DOCS', parentId: '7', spaceSource: 'default', parentSource: 'default',
    pageUrl: '', notifyWatchers: true,
  });
  const platforms = [
    ['linux', 'x64', 'linux-amd64'],
    ['darwin', 'x64', 'darwin-amd64'],
    ['darwin', 'arm64', 'darwin-arm64'],
    ['win32', 'x64', 'windows-amd64'],
  ];
  for (const [platform, arch, key] of platforms) assert.equal(updater.platformInfo(platform, arch).asset, key);
  assert.equal(updater.versionFromTag('v0.1.16'), '0.1.16');
  assert.equal(updater.binaryAssetName('0.1.17', updater.platformInfo('linux', 'x64')),
    'obsidian-publish-confluence-v0.1.17-linux-amd64');
  assert.throws(() => updater.versionFromTag('v0.1.17-rc.1'), /Invalid publisher version/);
  assert.throws(() => updater.platformInfo('linux', 'arm64'), /Unsupported platform/);
  assert.equal(updater.storageRoot({}, 'win32', { LOCALAPPDATA: 'C:\\Users\\u\\AppData\\Local' }, 'C:\\Users\\u'),
    'C:\\Users\\u\\AppData\\Local\\obsidian-publish-confluence\\binaries');
  assert.equal(updater.storageRoot({}, 'darwin', {}, '/Users/u'),
    '/Users/u/Library/Application Support/obsidian-publish-confluence/binaries');
  assert.equal(updater.storageRoot({}, 'linux', { XDG_DATA_HOME: '/home/u/.local/share' }, '/home/u'),
    '/home/u/.local/share/obsidian-publish-confluence/binaries');
  assert.throws(() => updater.storageRoot({}, 'linux', { XDG_DATA_HOME: 'relative/path' }, '/home/u'), /absolute user data directory/);

  const userData = fs.mkdtempSync(path.join(os.tmpdir(), 'opc-plugin-test-'));
  try {
    process.env.LOCALAPPDATA = userData;
    process.env.XDG_DATA_HOME = userData;
    process.env.HOME = userData;
    process.env.USERPROFILE = userData;
    const info = updater.platformInfo(process.platform, process.arch);
    if (!platforms.some(([platform, arch]) => `${platform}-${arch}` === info.key)) throw new Error(`Test environment unsupported: ${info.key}`);
    const payload = Buffer.from('verified executable bytes');
    const digest = crypto.createHash('sha256').update(payload).digest('hex');
    const hashes = { [info.asset]: digest };
    const version = '1.2.3';
    const assetName = updater.binaryAssetName(version, info);
    let expectedUrl = `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${version}/${assetName}`;
    const requested = [];
    const plugin = {
      requestUrl: async ({ url }) => {
        requested.push(url);
        assert.equal(url, expectedUrl, 'only the exact pinned binary URL may be fetched');
        return { status: 200, arrayBuffer: payload };
      },
    };
    assert.equal(updater.getInstalledBinaryPath(plugin, version, {}), null);
    const installed = await updater.installRelease(plugin, version, hashes);
    assert.deepEqual(requested, [expectedUrl]);
    assert.equal(fs.readFileSync(installed).toString(), payload.toString());
    assert.equal(updater.getInstalledBinaryPath(plugin, version, hashes), installed);
    assert.equal(updater.getInstalledBinaryPath(plugin, '1.2.4', hashes), null, 'other versions are never selected');

    expectedUrl = `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/1.2.4/${updater.binaryAssetName('1.2.4', info)}`;
    await assert.rejects(() => updater.installRelease(plugin, '1.2.4', { [info.asset]: '0'.repeat(64) }), /SHA-256 verification failed/);
    assert.equal(requested[1], `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/1.2.4/${updater.binaryAssetName('1.2.4', info)}`);
    assert(!requested.some(url => /latest|SHA256SUMS/i.test(url)));

    fs.writeFileSync(installed, Buffer.from('tampered executable'));
    assert.equal(updater.getInstalledBinaryPath(plugin, version, hashes), null);
    fs.unlinkSync(installed);
    const symlinkTarget = path.join(path.dirname(installed), 'symlink-target');
    fs.writeFileSync(symlinkTarget, payload);
    fs.symlinkSync(symlinkTarget, installed);
    assert.equal(updater.getInstalledBinaryPath(plugin, version, hashes), null);
    fs.unlinkSync(installed);

    const badPlugin = { requestUrl: async () => ({ status: 200, arrayBuffer: payload }) };
    await assert.rejects(() => updater.installRelease(badPlugin, version, { [info.asset]: '0'.repeat(64) }), /SHA-256 verification failed/);
    await assert.rejects(() => updater.installRelease(badPlugin, version, {}), /No valid bundled SHA-256 hash/);
    console.log('plugin mechanics tests passed');
  } finally {
    for (const key of envKeys) {
      if (originalEnv[key] === undefined) delete process.env[key];
      else process.env[key] = originalEnv[key];
    }
    fs.rmSync(userData, { recursive: true, force: true });
  }
}

run().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
