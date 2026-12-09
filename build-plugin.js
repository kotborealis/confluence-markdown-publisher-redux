'use strict';

const esbuild = require('esbuild');
const fs = require('fs');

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
});
