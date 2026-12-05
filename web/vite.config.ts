/// <reference types="vitest" />
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'path';
import fs from 'fs';

function readVersion(): string {
  try {
    return fs.readFileSync(path.resolve(__dirname, '../VERSION'), 'utf-8').trim();
  } catch {
    return '2.0.0';
  }
}

function preserveDistGitkeep(outDir: string): Plugin {
  return {
    name: 'preserve-dist-gitkeep',
    apply: 'build',
    closeBundle() {
      fs.mkdirSync(outDir, { recursive: true });
      fs.writeFileSync(path.join(outDir, '.gitkeep'), '');
    },
  };
}

export default defineConfig(({ mode }) => {
  const isProd = mode === 'production';
  const appVersion = readVersion();
  const distOutDir = path.resolve(__dirname, '../internal/web/dist');

  return {
    plugins: [react(), preserveDistGitkeep(distOutDir)],
    optimizeDeps: {
      exclude: ['@rl-replay/viewer-sdk'],
    },
    define: {
      __APP_VERSION__: JSON.stringify(appVersion),
      __APP_BUILD_MODE__: JSON.stringify(isProd ? 'production' : 'development'),
      __ENABLE_PREVIEW__: JSON.stringify(!isProd),
    },
    build: {
      outDir: distOutDir,
      emptyOutDir: true,
      chunkSizeWarningLimit: 3500,
      rollupOptions: {
        output: {
          manualChunks(id) {
            if (id.includes('vite/preload-helper')) {
              return 'vite-preload';
            }
            if (id.includes('node_modules/@babylonjs/') || id.includes('node_modules\\@babylonjs\\')) {
              return 'babylon-vendor';
            }
            if (
              id.includes('node_modules/@dimforge/rapier3d-compat') ||
              id.includes('node_modules\\@dimforge\\rapier3d-compat')
            ) {
              return 'rapier-vendor';
            }
            return undefined;
          },
        },
      },
      // Keep Vite's default content-hashed filenames (assets/[name]-[hash].ext).
      // The Go server serves /assets/* as immutable for a year and index.html as
      // no-cache, so a new build only reaches browsers if the hashes change.
    },
    server: {
      port: 5173,
      proxy: {
        '/api': {
          target: 'http://localhost:49125',
          changeOrigin: true,
        },
        '/current-match': {
          target: 'http://localhost:49125',
          changeOrigin: true,
        },
        '/players': {
          target: 'http://localhost:49125',
          changeOrigin: true,
        },
      },
    },
    test: {
      globals: true,
      environment: 'node',
      poolOptions: process.allowedNodeEnvironmentFlags?.has('--no-experimental-webstorage')
        ? {
            threads: { execArgv: ['--no-experimental-webstorage'] },
            forks: { execArgv: ['--no-experimental-webstorage'] },
          }
        : undefined,
    },
  };
});
