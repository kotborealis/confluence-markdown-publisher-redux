'use strict';

const { spawn } = require('child_process');
const path = require('path');
const { getInstalledBinaryPath } = require('./updater');

function setting(plugin, ...keys) {
  const settings = (plugin && plugin.settings) || {};
  for (const key of keys) {
    if (typeof settings[key] === 'string' && settings[key].trim()) return settings[key].trim();
  }
  return '';
}

function publishNote(plugin, absoluteNotePath, credentials = {}, version, hashes) {
  return new Promise((resolve, reject) => {
    if (typeof absoluteNotePath !== 'string' || !path.isAbsolute(absoluteNotePath)) {
      reject(new Error('Note path must be absolute'));
      return;
    }
    let executable;
    try { executable = getInstalledBinaryPath(plugin, version, hashes); } catch (error) {
      reject(error);
      return;
    }
    if (!executable) {
      reject(new Error('The matching publisher binary is not installed or failed integrity verification; install it from plugin settings first'));
      return;
    }

    const args = [];
    const baseUrl = setting(plugin, 'baseUrl', 'baseURL', 'base_url');
    const space = setting(plugin, 'space', 'spaceKey', 'space_key');
    const parentId = setting(plugin, 'parentId', 'parentID', 'parent_id');
    const authMode = setting(plugin, 'authMode', 'auth_mode');
    if (baseUrl) args.push('--base-url', baseUrl);
    if (space) args.push('--space', space);
    if (parentId) args.push('--parent-id', parentId);
    if (authMode) args.push('--auth-mode', authMode);
    args.push(absoluteNotePath);

    const env = { ...process.env };
    delete env.OBSIDIAN_PUBLISH_CONFLUENCE_USERNAME;
    delete env.OBSIDIAN_PUBLISH_CONFLUENCE_PASSWORD;
    delete env.OBSIDIAN_PUBLISH_CONFLUENCE_API_TOKEN;
    if (authMode === 'basic') {
      if (typeof credentials.username === 'string') {
        env.OBSIDIAN_PUBLISH_CONFLUENCE_USERNAME = credentials.username;
      }
      if (typeof credentials.password === 'string') {
        env.OBSIDIAN_PUBLISH_CONFLUENCE_PASSWORD = credentials.password;
      }
    } else if (authMode === 'pat' && typeof credentials.apiToken === 'string') {
      env.OBSIDIAN_PUBLISH_CONFLUENCE_API_TOKEN = credentials.apiToken;
    }

    const secrets = [
      credentials.username,
      credentials.password,
      credentials.apiToken,
    ].filter(secret => typeof secret === 'string' && secret.length > 0);
    const redactSecrets = value => secrets.reduce(
      (redacted, secret) => redacted.split(secret).join('[REDACTED]'),
      value
    );

    let child;
    try {
      child = spawn(executable, args, { shell: false, windowsHide: true, env });
    } catch (error) {
      reject(error);
      return;
    }
    let stdout = '';
    let stderr = '';
    child.stdout.setEncoding('utf8');
    child.stderr.setEncoding('utf8');
    child.stdout.on('data', chunk => { stdout += chunk; });
    child.stderr.on('data', chunk => { stderr += chunk; });
    child.once('error', reject);
    child.once('close', (code, signal) => {
      if (code === 0) resolve({ stdout, stderr });
      else {
        const detail = signal ? `signal ${signal}` : `exit code ${code}`;
        const safeStdout = redactSecrets(stdout);
        const safeStderr = redactSecrets(stderr);
        const error = new Error(`Publisher failed (${detail})${safeStderr ? `: ${safeStderr.trim()}` : ''}`);
        error.stdout = safeStdout;
        error.stderr = safeStderr;
        error.code = code;
        reject(error);
      }
    });
  });
}

module.exports = { publishNote };
