/// <reference types="vite/client" />

interface Window {
  /** Set by src/main.tsx from a root-level effect after the first committed
   * render; read by the boot watchdog in index.html. */
  __pwRendered?: boolean;
}
