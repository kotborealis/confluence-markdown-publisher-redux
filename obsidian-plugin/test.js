'use strict';

const assert = require('assert');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');
let userData;
const envKeys = ['LOCALAPPDATA', 'XDG_DATA_HOME', 'HOME', 'USERPROFILE'];
const originalEnv = Object.fromEntries(envKeys.map(key => [key, process.env[key]]));

const updater = require('./updater');

async function run() {
  assert.equal(updater.platformInfo('linux', 'x64').asset, 'linux-amd64');
  assert.equal(updater.platformInfo('darwin', 'arm64').asset, 'darwin-arm64');
  assert.equal(updater.platformInfo('win32', 'x64').asset, 'windows-amd64');
  const linux = updater.platformInfo('linux', 'x64');
  assert.equal(updater.versionFromTag('v0.1.16'), '0.1.16');
  assert.equal(updater.versionFromTag('0.1.17'), '0.1.17');
  assert.equal(updater.binaryAssetName('v0.1.16', linux), 'obsidian-publish-confluence-v0.1.16-linux-amd64');
  assert.equal(updater.binaryAssetName('0.1.17', linux), 'obsidian-publish-confluence-v0.1.17-linux-amd64');
  assert.throws(() => updater.versionFromTag('v0.1.17-rc.1'), /Invalid release version/);
  assert.throws(() => updater.platformInfo('linux', 'arm64'), /Unsupported platform/);
  assert.throws(() => updater.platformInfo('win32', 'arm64'), /Unsupported platform/);
  assert.equal(updater.storageRoot({}, 'win32', { LOCALAPPDATA: 'C:\\Users\\u\\AppData\\Local' }, 'C:\\Users\\u'),
    'C:\\Users\\u\\AppData\\Local\\obsidian-publish-confluence\\binaries');
  assert.equal(updater.storageRoot({}, 'darwin', {}, '/Users/u'),
    '/Users/u/Library/Application Support/obsidian-publish-confluence/binaries');
  assert.equal(updater.storageRoot({}, 'linux', { XDG_DATA_HOME: '/home/u/.local/share' }, '/home/u'),
    '/home/u/.local/share/obsidian-publish-confluence/binaries');
  assert.throws(() => updater.storageRoot({}, 'linux', { XDG_DATA_HOME: 'relative/path' }, '/home/u'),
    /absolute user data directory/);

  const hash = 'a'.repeat(64);
  assert.equal(updater.parseChecksums(`${hash}  executable\n`, 'executable'), hash);
  assert.throws(() => updater.parseChecksums(`${hash} *executable\n`, 'executable'));
  assert.throws(() => updater.parseChecksums(`${hash}  executable\n${hash}  executable\n`, 'executable'), /exactly one/);
  assert.throws(() => updater.parseChecksums(`${hash}  other\n`, 'executable'), /exactly one/);

  userData = fs.mkdtempSync(path.join(os.tmpdir(), 'opc-plugin-test-'));
  process.env.LOCALAPPDATA = userData;
  process.env.XDG_DATA_HOME = userData;
  process.env.HOME = userData;
  process.env.USERPROFILE = userData;
  const payload = Buffer.from('verified executable bytes');
  const digest = crypto.createHash('sha256').update(payload).digest('hex');
  const tag = 'v1.2.3';
  const info = updater.platformInfo(process.platform, process.arch);
  if (!['linux-x64', 'darwin-x64', 'darwin-arm64', 'win32-x64'].includes(info.key)) {
    throw new Error(`Test environment unsupported: ${info.key}`);
  }
  const assetName = `obsidian-publish-confluence-${tag}-${info.asset}${info.executable.endsWith('.exe') ? '.exe' : ''}`;
  const urls = {
    [`https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag}/${assetName}`]: payload,
    [`https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag}/SHA256SUMS`]:
      Buffer.from(`${digest}  ${assetName}\n`),
  };
  const plugin = {
    requestUrl: async ({ url }) => {
      if (!urls[url]) throw new Error(`Unexpected URL: ${url}`);
      return { status: 200, arrayBuffer: urls[url] };
    },
  };
  const metadata = {
    tag,
    version: '1.2.3',
    platform: info.key,
    assetName,
    assetUrl: Object.keys(urls)[0],
    checksumUrl: Object.keys(urls)[1],
  };
  const installed = await updater.installRelease(plugin, metadata);
  assert.equal(fs.readFileSync(installed).toString(), payload.toString());
  assert.equal(updater.getInstalledBinaryPath(plugin), installed);

  // A later install is additive; the previous immutable version remains.
  const oldBinary = installed;
  const tag2 = '1.2.4';
  const name2 = updater.binaryAssetName(tag2, info);
  const payload2 = Buffer.from('new verified executable');
  const digest2 = crypto.createHash('sha256').update(payload2).digest('hex');
  urls[`https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag2}/${name2}`] = payload2;
  urls[`https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag2}/SHA256SUMS`] =
    Buffer.from(`${digest2}  ${name2}\n`);
  const installed2 = await updater.installRelease(plugin, {
    tag: tag2, version: '1.2.4', platform: info.key, assetName: name2,
    assetUrl: `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag2}/${name2}`,
    checksumUrl: `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag2}/SHA256SUMS`,
  });
  assert.notEqual(installed2, oldBinary);
  assert.equal(fs.existsSync(oldBinary), true);
  assert.equal(updater.getInstalledBinaryPath(plugin), installed2);
  fs.unlinkSync(oldBinary);
  fs.writeFileSync(installed2, Buffer.from('tampered executable'));
  assert.equal(updater.getInstalledBinaryPath(plugin), null);
  fs.unlinkSync(installed2);
  const symlinkTarget = path.join(path.dirname(installed2), 'symlink-target');
  fs.writeFileSync(symlinkTarget, payload2);
  fs.symlinkSync(symlinkTarget, installed2);
  assert.equal(updater.getInstalledBinaryPath(plugin), null);

  const badPlugin = { requestUrl: async ({ url }) => ({
    status: 200, arrayBuffer: url.endsWith('SHA256SUMS') ? Buffer.from(`${'0'.repeat(64)}  ${name2}\n`) : payload2,
  }) };
  await assert.rejects(() => updater.installRelease(badPlugin, {
    tag: tag2, version: '1.2.4', platform: info.key, assetName: name2,
    assetUrl: `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag2}/${name2}`,
    checksumUrl: `https://github.com/kotborealis/confluence-markdown-publisher-redux/releases/download/${tag2}/SHA256SUMS`,
  }), /SHA256 verification failed/);
  console.log('plugin mechanics tests passed');
}

run().finally(() => {
  for (const key of envKeys) {
    if (originalEnv[key] === undefined) delete process.env[key];
    else process.env[key] = originalEnv[key];
  }
  if (userData) fs.rmSync(userData, { recursive: true, force: true });
}).catch(error => {
  console.error(error);
  process.exitCode = 1;
});
