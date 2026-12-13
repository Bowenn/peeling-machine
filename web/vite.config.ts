import { readFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// The Go API requires a token on /api/* (see docs/api.md). In production the
// GUI gets it as a cookie when Go serves the page; in dev Vite serves the
// page, so the proxy below adds `Authorization: Bearer <token>` itself.
// The token is re-read on every request, so it works even if the Go server
// creates it after Vite starts. Set PEELING_MACHINE_CA_DIR if you run Go
// with a non-default --ca-dir.
const caDir = process.env.PEELING_MACHINE_CA_DIR || join(homedir(), '.peeling-machine');
const tokenPath = join(caDir, 'api-token');
// Where the Go API listens; override with PEELING_MACHINE_API_URL if you run
// it with a non-default --api-addr.
const apiTarget = process.env.PEELING_MACHINE_API_URL || 'http://127.0.0.1:9090';

function readToken(): string | undefined {
  try {
    return readFileSync(tokenPath, 'utf8').trim() || undefined;
  } catch {
    return undefined;
  }
}

// In dev, the Go API runs on 127.0.0.1:9090 and Vite on :5173. Proxy /api
// through so the browser talks to one origin and SSE/CORS is a non-issue.
// The default target is 127.0.0.1, not localhost: Go binds IPv4 loopback by
// default and Node may resolve localhost to ::1 first.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: apiTarget,
        changeOrigin: false,
        configure: (proxy) => {
          proxy.on('proxyReq', (proxyReq) => {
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
  },
});
