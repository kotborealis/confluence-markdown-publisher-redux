'use strict';

const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');

const OWNER = 'kotborealis';
const REPO = 'confluence-markdown-publisher-redux';
const API_ROOT = `https://api.github.com/repos/${OWNER}/${REPO}`;
const MAX_MANIFEST_BYTES = 1024 * 1024;
const MAX_BINARY_BYTES = 100 * 1024 * 1024;
const PLATFORMS = Object.freeze({
  'linux-x64': { asset: 'linux-amd64', executable: 'obsidian-publish-confluence' },
  'darwin-x64': { asset: 'darwin-amd64', executable: 'obsidian-publish-confluence' },
  'darwin-arm64': { asset: 'darwin-arm64', executable: 'obsidian-publish-confluence' },
  'win32-x64': { asset: 'windows-amd64', executable: 'obsidian-publish-confluence.exe' },
});

function platformInfo(platform = process.platform, arch = process.arch) {
  const key = `${platform}-${arch}`;
  if (!Object.prototype.hasOwnProperty.call(PLATFORMS, key)) {
    throw new Error(`Unsupported platform: ${key}`);
  }
  return { key, ...PLATFORMS[key] };
}

function versionFromTag(tag) {
  if (typeof tag !== 'string' || !/^(?:v)?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(tag)) {
    throw new Error('Invalid release version');
  }
  return tag.replace(/^v/, '');
}

function binaryAssetName(tag, info) {
  const version = versionFromTag(tag);
  return `obsidian-publish-confluence-v${version}-${info.asset}${info.executable.endsWith('.exe') ? '.exe' : ''}`;
}

function parseChecksums(contents, expectedName) {
  const text = Buffer.isBuffer(contents) ? contents.toString('utf8') : contents;
  if (typeof text !== 'string' || Buffer.byteLength(text, 'utf8') > MAX_MANIFEST_BYTES) {
    throw new Error('Checksum manifest is too large');
  }
  const lines = text.split(/\r?\n/).filter(Boolean);
  const matches = [];
  for (const line of lines) {
    const match = /^([a-fA-F0-9]{64})  ([A-Za-z0-9._+-]+)$/.exec(line);
    if (!match) throw new Error('Malformed checksum manifest');
    if (match[2] === expectedName) matches.push(match[1].toLowerCase());
  }
  if (matches.length !== 1) throw new Error(`Expected exactly one checksum for ${expectedName}`);
  return matches[0];
}

function request(plugin, url, options = {}) {
  let parsed;
  try { parsed = new URL(url); } catch (_) {}
  const allowed = parsed && parsed.protocol === 'https:' && (
    (parsed.hostname === 'api.github.com' && parsed.pathname.startsWith(`/repos/${OWNER}/${REPO}/`)) ||
    (parsed.hostname === 'github.com' && parsed.pathname.startsWith(`/${OWNER}/${REPO}/releases/download/`))
  );
  let requestUrl = plugin && (plugin.requestUrl || (plugin.app && plugin.app.requestUrl));
  if (!requestUrl) {
    try { requestUrl = require('obsidian').requestUrl; } catch (_) {}
  }
  if (!allowed || typeof requestUrl !== 'function') {
    throw new Error('GitHub request is not permitted');
  }
  return requestUrl({
    url,
    method: 'GET',
    headers: { Accept: 'application/vnd.github+json', 'User-Agent': 'obsidian-publish-confluence' },
    ...options,
  });
}

async function responseBytes(plugin, url, limit) {
  const response = await request(plugin, url);
  if (response.status < 200 || response.status >= 300) throw new Error(`GitHub request failed (${response.status})`);
  const bytes = Buffer.from(response.arrayBuffer);
  if (bytes.length > limit) throw new Error('GitHub download exceeds size limit');
  return bytes;
}

async function getLatestRelease(plugin) {
  try {
    const response = await request(plugin, `${API_ROOT}/releases/latest`, {
      headers: { Accept: 'application/vnd.github+json', 'User-Agent': 'obsidian-publish-confluence' },
    });
    if (response.status < 200 || response.status >= 300) return null;
    const data = response.json || JSON.parse(Buffer.from(response.arrayBuffer).toString('utf8'));
    const version = versionFromTag(data.tag_name);
    if (data.draft || data.prerelease || !Array.isArray(data.assets)) return null;
    const info = platformInfo();
    const assetName = binaryAssetName(data.tag_name, info);
    const binary = data.assets.find(asset => asset.name === assetName);
    const checksums = data.assets.find(asset => asset.name === 'SHA256SUMS');
    if (!binary || !checksums || binary.size > MAX_BINARY_BYTES || checksums.size > MAX_MANIFEST_BYTES) return null;
    const safeAsset = asset => asset.browser_download_url ===
      `https://github.com/${OWNER}/${REPO}/releases/download/${data.tag_name}/${asset.name}`;
    if (!safeAsset(binary) || !safeAsset(checksums)) return null;
    return {
      tag: data.tag_name,
      version,
      platform: info.key,
      assetName,
      assetUrl: binary.browser_download_url,
      checksumUrl: checksums.browser_download_url,
    };
  } catch (_) {
    return null;
  }
}

function storageRoot(plugin, platform = process.platform, env = process.env, homeDir = os.homedir()) {
  const platformPath = platform === 'win32' ? path.win32 : path;
  let userData;
  if (platform === 'win32') {
    userData = env.LOCALAPPDATA;
  } else if (platform === 'darwin') {
    userData = platformPath.join(homeDir, 'Library', 'Application Support');
  } else if (platform === 'linux') {
    userData = env.XDG_DATA_HOME || platformPath.join(homeDir, '.local', 'share');
  } else {
    throw new Error(`Unsupported platform: ${platform}`);
  }
  if (!userData || !platformPath.isAbsolute(userData)) throw new Error('Cannot locate an absolute user data directory');
  return platformPath.join(userData, 'obsidian-publish-confluence', 'binaries');
}

function installedCandidates(plugin) {
  const info = platformInfo();
  const root = path.join(storageRoot(plugin), info.key);
  let versions;
  try { versions = fs.readdirSync(root); } catch (_) { return []; }
  return versions.filter(version => /^\d+\.\d+\.\d+$/.test(version))
    .sort((a, b) => compareVersions(b, a))
    .flatMap(version => {
      const versionDir = path.join(root, version);
      let digests;
      try { digests = fs.readdirSync(versionDir); } catch (_) { return []; }
      return digests.filter(digest => /^[a-f0-9]{64}$/.test(digest))
        .map(digest => path.join(versionDir, digest, info.executable));
    });
}

function compareVersions(a, b) {
  const aa = a.split('.').map(Number);
  const bb = b.split('.').map(Number);
  for (let i = 0; i < 3; i++) if (aa[i] !== bb[i]) return aa[i] - bb[i];
  return 0;
}

function getInstalledBinaryPath(plugin) {
  try {
    return installedCandidates(plugin).find(file => {
      try {
        const digest = path.basename(path.dirname(file));
        if (fs.lstatSync(file).isSymbolicLink()) return false;
        const noFollow = fs.constants.O_NOFOLLOW || 0;
        const descriptor = fs.openSync(file, fs.constants.O_RDONLY | noFollow);
        try {
          const stats = fs.fstatSync(descriptor);
          if (!stats.isFile()) return false;
          const actualDigest = crypto.createHash('sha256').update(fs.readFileSync(descriptor)).digest('hex');
          return actualDigest === digest;
        } finally {
          fs.closeSync(descriptor);
        }
      } catch (_) { return false; }
    }) || null;
  } catch (_) {
    return null;
  }
}

async function installRelease(plugin, metadata) {
  const info = platformInfo();
  const version = versionFromTag(metadata && metadata.tag);
  const expectedName = binaryAssetName(metadata.tag, info);
  if (!metadata || metadata.platform !== info.key || metadata.version !== version ||
      metadata.assetName !== expectedName ||
      metadata.assetUrl !== `https://github.com/${OWNER}/${REPO}/releases/download/${metadata.tag}/${expectedName}` ||
      metadata.checksumUrl !== `https://github.com/${OWNER}/${REPO}/releases/download/${metadata.tag}/SHA256SUMS`) {
    throw new Error('Release metadata is not valid for this platform');
  }
  const [manifest, binary] = await Promise.all([
    responseBytes(plugin, metadata.checksumUrl, MAX_MANIFEST_BYTES),
    responseBytes(plugin, metadata.assetUrl, MAX_BINARY_BYTES),
  ]);
  const digest = crypto.createHash('sha256').update(binary).digest('hex');
  if (parseChecksums(manifest, expectedName) !== digest) throw new Error('Binary SHA256 verification failed');

  const destination = path.join(storageRoot(plugin), info.key, version, digest, info.executable);
  const directory = path.dirname(destination);
  fs.mkdirSync(directory, { recursive: true, mode: 0o700 });
  try {
    const existing = fs.readFileSync(destination);
    if (crypto.createHash('sha256').update(existing).digest('hex') !== digest) {
      throw new Error('Existing installed binary failed integrity verification');
    }
    return destination;
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }

  const temporary = path.join(directory, `.download-${process.pid}-${crypto.randomBytes(12).toString('hex')}`);
  try {
    fs.writeFileSync(temporary, binary, { flag: 'wx', mode: 0o600 });
    // Re-read the on-disk bytes before changing permissions or making the binary executable.
    const onDisk = fs.readFileSync(temporary);
    if (crypto.createHash('sha256').update(onDisk).digest('hex') !== digest) {
      throw new Error('Downloaded binary changed during installation');
    }
    if (process.platform !== 'win32') fs.chmodSync(temporary, 0o700);
    try {
      fs.linkSync(temporary, destination); // exclusive, so concurrent installs never overwrite
    } catch (error) {
      if (error.code !== 'EEXIST') throw error;
      const existing = fs.readFileSync(destination);
      if (crypto.createHash('sha256').update(existing).digest('hex') !== digest) throw error;
    }
    return destination;
  } finally {
    try { fs.unlinkSync(temporary); } catch (_) {}
  }
}

module.exports = { getLatestRelease, installRelease, getInstalledBinaryPath, platformInfo, parseChecksums, storageRoot, versionFromTag, binaryAssetName };
