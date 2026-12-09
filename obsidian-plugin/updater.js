'use strict';

const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');

const OWNER = 'kotborealis';
const REPO = 'confluence-markdown-publisher-redux';
const MAX_BINARY_BYTES = 100 * 1024 * 1024;
const PLATFORMS = Object.freeze({
  'linux-x64': { asset: 'linux-amd64', executable: 'obsidian-publish-confluence' },
  'darwin-x64': { asset: 'darwin-amd64', executable: 'obsidian-publish-confluence' },
  'darwin-arm64': { asset: 'darwin-arm64', executable: 'obsidian-publish-confluence' },
  'win32-x64': { asset: 'windows-amd64', executable: 'obsidian-publish-confluence.exe' },
});

function platformInfo(platform = process.platform, arch = process.arch) {
  const key = `${platform}-${arch}`;
  if (!Object.prototype.hasOwnProperty.call(PLATFORMS, key)) throw new Error(`Unsupported platform: ${key}`);
  return { key, ...PLATFORMS[key] };
}

function versionFromTag(tag) {
  if (typeof tag !== 'string' || !/^(?:v)?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(tag)) {
    throw new Error('Invalid publisher version');
  }
  return tag.replace(/^v/, '');
}

function binaryAssetName(version, info) {
  return `obsidian-publish-confluence-v${versionFromTag(version)}-${info.asset}${info.executable.endsWith('.exe') ? '.exe' : ''}`;
}

function expectedDigest(hashes, info) {
  const digest = hashes && hashes[info.asset];
  if (typeof digest !== 'string' || !/^[a-f0-9]{64}$/i.test(digest)) {
    throw new Error(`No valid bundled SHA-256 hash for ${info.asset}`);
  }
  return digest.toLowerCase();
}

function request(plugin, url) {
  let parsed;
  try { parsed = new URL(url); } catch (_) {}
  const allowed = parsed && parsed.protocol === 'https:' && parsed.hostname === 'github.com' &&
    parsed.pathname.startsWith(`/${OWNER}/${REPO}/releases/download/`);
  let requestUrl = plugin && (plugin.requestUrl || (plugin.app && plugin.app.requestUrl));
  if (!requestUrl) {
    try { requestUrl = require('obsidian').requestUrl; } catch (_) {}
  }
  if (!allowed || typeof requestUrl !== 'function') throw new Error('Publisher download request is not permitted');
  return requestUrl({ url, method: 'GET', headers: { Accept: 'application/octet-stream', 'User-Agent': 'obsidian-publish-confluence' } });
}

async function responseBytes(plugin, url) {
  const response = await request(plugin, url);
  if (response.status < 200 || response.status >= 300) throw new Error(`Publisher download failed (${response.status})`);
  const bytes = Buffer.from(response.arrayBuffer);
  if (bytes.length > MAX_BINARY_BYTES) throw new Error('Publisher download exceeds size limit');
  return bytes;
}

function storageRoot(plugin, platform = process.platform, env = process.env, homeDir = os.homedir()) {
  const platformPath = platform === 'win32' ? path.win32 : path;
  let userData;
  if (platform === 'win32') userData = env.LOCALAPPDATA;
  else if (platform === 'darwin') userData = platformPath.join(homeDir, 'Library', 'Application Support');
  else if (platform === 'linux') userData = env.XDG_DATA_HOME || platformPath.join(homeDir, '.local', 'share');
  else throw new Error(`Unsupported platform: ${platform}`);
  if (!userData || !platformPath.isAbsolute(userData)) throw new Error('Cannot locate an absolute user data directory');
  return platformPath.join(userData, 'obsidian-publish-confluence', 'binaries');
}

function getInstalledBinaryPath(plugin, version, hashes) {
  try {
    const info = platformInfo();
    const normalizedVersion = versionFromTag(version);
    const digest = expectedDigest(hashes, info);
    const file = path.join(storageRoot(plugin), info.key, normalizedVersion, digest, info.executable);
    if (fs.lstatSync(file).isSymbolicLink()) return null;
    const descriptor = fs.openSync(file, fs.constants.O_RDONLY | (fs.constants.O_NOFOLLOW || 0));
    try {
      if (!fs.fstatSync(descriptor).isFile()) return null;
      return crypto.createHash('sha256').update(fs.readFileSync(descriptor)).digest('hex') === digest ? file : null;
    } finally { fs.closeSync(descriptor); }
  } catch (_) { return null; }
}

async function installRelease(plugin, version, hashes) {
  const info = platformInfo();
  const normalizedVersion = versionFromTag(version);
  const digest = expectedDigest(hashes, info);
  const assetName = binaryAssetName(normalizedVersion, info);
  const url = `https://github.com/${OWNER}/${REPO}/releases/download/${normalizedVersion}/${assetName}`;
  const binary = await responseBytes(plugin, url);
  if (crypto.createHash('sha256').update(binary).digest('hex') !== digest) {
    throw new Error(`Publisher SHA-256 verification failed for ${info.asset}`);
  }

  const destination = path.join(storageRoot(plugin), info.key, normalizedVersion, digest, info.executable);
  const directory = path.dirname(destination);
  fs.mkdirSync(directory, { recursive: true, mode: 0o700 });
  try {
    const existing = fs.readFileSync(destination);
    if (crypto.createHash('sha256').update(existing).digest('hex') !== digest) throw new Error('Existing installed publisher failed integrity verification');
    return destination;
  } catch (error) { if (error.code !== 'ENOENT') throw error; }

  const temporary = path.join(directory, `.download-${process.pid}-${crypto.randomBytes(12).toString('hex')}`);
  try {
    fs.writeFileSync(temporary, binary, { flag: 'wx', mode: 0o600 });
    const onDisk = fs.readFileSync(temporary);
    if (crypto.createHash('sha256').update(onDisk).digest('hex') !== digest) throw new Error('Downloaded publisher changed during installation');
    if (process.platform !== 'win32') fs.chmodSync(temporary, 0o700);
    try { fs.linkSync(temporary, destination); }
    catch (error) {
      if (error.code !== 'EEXIST') throw error;
      const existing = fs.readFileSync(destination);
      if (crypto.createHash('sha256').update(existing).digest('hex') !== digest) throw error;
    }
    return destination;
  } finally { try { fs.unlinkSync(temporary); } catch (_) {} }
}

module.exports = { installRelease, getInstalledBinaryPath, platformInfo, storageRoot, versionFromTag, binaryAssetName };
