// The Go server serves the same embedded bundle at any admin.path and injects
// the chosen mount into index.html as window.__GRIMOIRE_ADMIN_BASE__ (see
// internal/admin). "/admin" is the fallback for the dev server and tests.
declare global {
  interface Window {
    __GRIMOIRE_ADMIN_BASE__?: string;
  }
}

export const adminBase: string = window.__GRIMOIRE_ADMIN_BASE__ ?? "/admin";
