'use strict';

const esbuild = require('esbuild');
const fs = require('fs');

const requiredHashKeys = ['linux-amd64', 'darwin-amd64', 'darwin-arm64', 'windows-amd64'];
let binaryHashes = {};
const hashesFile = process.env.OPC_BINARY_HASHES_FILE || 'obsidian-plugin/binary-hashes.json';
if (process.env.OPC_BINARY_HASHES_FILE || fs.existsSync(hashesFile)) {
  const parsed = JSON.parse(fs.readFileSync(hashesFile, 'utf8'));
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed) ||
      Object.keys(parsed).length !== requiredHashKeys.length ||
      requiredHashKeys.some(key => typeof parsed[key] !== 'string' || !/^[a-fA-F0-9]{64}$/.test(parsed[key]))) {
    throw new Error(`${hashesFile} must contain a SHA-256 map for all supported publisher platforms`);
  }
  binaryHashes = Object.fromEntries(requiredHashKeys.map(key => [key, parsed[key].toLowerCase()]));
}

fs.mkdirSync('dist/plugin', { recursive: true });
fs.copyFileSync('obsidian-plugin/styles.css', 'dist/plugin/styles.css');
fs.copyFileSync('manifest.json', 'dist/plugin/manifest.json');

esbuild.buildSync({
  entryPoints: ['obsidian-plugin/main.js'],
  bundle: true,
  platform: 'node',
  format: 'cjs',
  external: ['obsidian'],
  outfile: 'dist/plugin/main.js',
  target: 'node16',
  legalComments: 'none',
  define: { __OPC_BINARY_HASHES__: JSON.stringify(binaryHashes) },
});
