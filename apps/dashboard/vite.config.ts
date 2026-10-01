import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react-swc';
import * as path from 'node:path';

// The Go server also serves the landing page at / and the sign-in page at
// /login, outside /dashboard. The dev server does the same by answering them
// with the dashboard's own page; the address bar keeps the short one.
const rootPages = (): Plugin => ({
  name: 'root-pages',
  configureServer(server) {
    server.middlewares.use((req, _res, next) => {
      const [path, query] = (req.url ?? '').split('?');
      if (path === '/' || path === '/login') {
        req.url = `/dashboard${path}${query === undefined ? '' : `?${query}`}`;
      }
      next();
    });
  },
});

// https://vite.dev/config/
// Relative base in builds: the server injects <base href> with the real mount
// path, unknown at build time. Dev keeps the absolute path the router expects.
export default defineConfig(({ command }) => ({
  plugins: [react(), rootPages()],
  base: command === 'build' ? './' : '/dashboard',
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
}));
