export function dashboardBasename(): string {
  return window.env?.DASHBOARD_BASENAME || '/dashboard';
}

// Where the sign-in page lives. The Go server (and the Vite dev server, see
// vite.config.ts) also serves it at the root, /login next to /dashboard, so
// the address people type is the short one.
export function loginPath(): string {
  return `${rootPrefix()}/login`;
}

// The server's public mount without /dashboard: "" on a server at the root.
function rootPrefix(): string {
  return dashboardBasename().replace(/\/dashboard\/?$/, '');
}

// The product's landing page, at the root of the server (see vite.config.ts
// for the dev server's copy of it).
export function landingPath(): string {
  return `${rootPrefix()}/`;
}

export function isLandingPage(): boolean {
  const path = window.location.pathname;
  return path === landingPath() || (rootPrefix() !== '' && path === rootPrefix());
}

// True when this page was loaded from the root sign-in page rather than from
// inside the dashboard. The router then runs at the root, and anything past
// signing in is a full navigation into /dashboard.
export function isRootLogin(): boolean {
  return loginPath() !== `${dashboardBasename()}/login` && window.location.pathname === loginPath();
}

export function routerBasename(): string {
  return isRootLogin() ? loginPath().slice(0, -'/login'.length) || '/' : dashboardBasename();
}
