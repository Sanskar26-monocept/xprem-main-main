import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react-swc';
import * as path from 'node:path';

// The Go server also serves the sign-in page at /login, outside /dashboard.
// The dev server does the same by answering /login with the page it serves at
// /dashboard/login; the address bar keeps the short one.
const rootLogin = (): Plugin => ({
  name: 'root-login',
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      if (req.url === '/login' || req.url?.startsWith('/login?')) {
        req.url = `/dashboard${req.url}`;
      }
      next();
    });
  },
});

// https://vite.dev/config/
// Relative base in builds: the server injects <base href> with the real mount
// path, unknown at build time. Dev keeps the absolute path the router expects.
export default defineConfig(({ command }) => ({
  plugins: [react(), rootLogin()],
  base: command === 'build' ? './' : '/dashboard',
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
}));
