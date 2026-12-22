import { readFileSync } from 'node:fs';
import type { IncomingMessage } from 'node:http';
import { homedir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';

// The Go API requires a token on /api/* (see docs/api.md). In production the
// GUI gets it as a cookie when Go serves the page; in dev Vite serves the
// page, so the proxy below adds `Authorization: Bearer <token>` itself.
// The token is re-read on every request, so it works even if the Go server
// creates it after Vite starts. It is only added to same-origin requests (see
// sameOrigin), so a page on another origin can't use Vite as a token-adding
// relay. Set PEELING_MACHINE_CA_DIR if you run Go
// with a non-default --ca-dir.
const caDir = process.env.PEELING_MACHINE_CA_DIR || join(homedir(), '.peeling-machine');
const tokenPath = join(caDir, 'api-token');
// Where the Go API listens; override with PEELING_MACHINE_API_URL if you run
// it with a non-default --api-addr.
const apiTarget = process.env.PEELING_MACHINE_API_URL || 'http://127.0.0.1:9090';
// The repository root: the GUI imports the translation catalogs from
// internal/i18n/locales (B6), outside web/, so the dev server may serve it.
const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..');

// Same rule as the Go API's cookie check: refuse anything the browser marks
// as cross-origin (Sec-Fetch-Site), or whose Origin isn't this dev server.
// A page on another localhost port is "same-site", which is not enough.
// Only this machine gets the token: with `vite --host` the dev server is on
// the LAN, and a LAN client's request would otherwise look same-origin.
function fromLoopback(req: IncomingMessage): boolean {
  const a = req.socket.remoteAddress ?? '';
  return a === '::1' || a.startsWith('127.') || a.startsWith('::ffff:127.');
}

function sameOrigin(req: IncomingMessage): boolean {
  const site = req.headers['sec-fetch-site'];
  if (site && site !== 'same-origin' && site !== 'none') return false;
  const origin = req.headers.origin;
  if (!origin) return true;
  try {
    return new URL(origin).host === req.headers.host;
  } catch {
    return false;
  }
}

function readToken(): string | undefined {
  try {
    return readFileSync(tokenPath, 'utf8').trim() || undefined;
  } catch {
    return undefined;
  }
}

// The GUI reads only meta and gui from the translation catalogs; pages (the
// Go pages' text) and source (hashes for the checks) stay out of the bundle.
const catalogFile = /[\\/]internal[\\/]i18n[\\/]locales[\\/][^\\/]+\.json$/;
function guiCatalogs(): Plugin {
  return {
    name: 'pm-gui-catalogs',
    enforce: 'pre',
    transform(code, id) {
      if (!catalogFile.test(id.split('?')[0])) return null;
      const c = JSON.parse(code);
      return { code: JSON.stringify({ meta: c.meta, gui: c.gui }), map: null };
    },
  };
}

// In dev, the Go API runs on 127.0.0.1:9090 and Vite on :5173. Proxy /api
// through so the browser talks to one origin and SSE/CORS is a non-issue.
// The default target is 127.0.0.1, not localhost: Go binds IPv4 loopback by
// default and Node may resolve localhost to ::1 first.
export default defineConfig({
  plugins: [guiCatalogs(), react()],
  server: {
    port: 5173,
    fs: { allow: [repoRoot] },
    proxy: {
      // The pairing pages (B5) are served by Go. /pair follows the GUI rule
      // (free from this machine only): Go sees Vite's loopback address, so
      // other machines (`vite --host`) get a 404 here instead.
      '^/pair(?:$|\\?)': {
        target: apiTarget,
        changeOrigin: false,
        bypass: (req) => (fromLoopback(req) ? undefined : false),
      },
      '^/setup(?:$|\\?)': { target: apiTarget, changeOrigin: false },
      '/api': {
        target: apiTarget,
        changeOrigin: false,
        configure: (proxy) => {
          proxy.on('proxyReq', (proxyReq, req) => {
            // Otherwise forwarded without a token: the API answers 401.
            if (!fromLoopback(req) || !sameOrigin(req)) return;
            const token = readToken();
            if (token) proxyReq.setHeader('Authorization', `Bearer ${token}`);
          });
        },
      },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rolldownOptions: {
      output: {
        // React in its own chunk keeps the app chunk under Vite's 500 kB
        // warning, and it changes far less often than the app.
        codeSplitting: {
          groups: [
            { name: 'react', test: /[\\/]node_modules[\\/](react|react-dom|scheduler)[\\/]/ },
            // The translation catalogs (B6), one chunk per language.
            ...['en', 'zh-CN', 'ja', 'ko', 'es'].map((code) => ({
              name: `locale-${code}`,
              test: new RegExp(`[\\\\/]internal[\\\\/]i18n[\\\\/]locales[\\\\/]${code}\\.json`),
            })),
          ],
        },
      },
    },
  },
});
