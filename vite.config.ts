import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig, loadEnv, type Plugin } from "vite";

/**
 * Post-build plugin: injects the critical JS/CSS asset URLs into sw.js's
 * precache list so the service worker caches them on install, not just on
 * first fetch. Auto-generates the cache name from the asset hash.
 */
function swPrecache(): Plugin {
  return {
    name: "sw-precache",
    apply: "build",
    closeBundle() {
      const distDir = "dist";
      const html = readFileSync(join(distDir, "index.html"), "utf-8");

      const precacheUrls = [
        "./",
        "./index.html",
        "./manifest.json",
        "./favicon.ico",
        "./android-chrome-192x192.png",
        "./android-chrome-384x384.png",
      ];
      const matches = html.match(/(?:src|href)="(\/assets\/[^"]+)"/g) ?? [];
      for (const raw of matches) {
        const path = raw.replace(/^(?:src|href)="/, "").replace(/"$/, "");
        precacheUrls.push(`.${path}`);
      }

      const swPath = join(distDir, "sw.js");
      const sw = readFileSync(swPath, "utf-8");
      // Hash the precache list plus the non-hashed shell files, so a deploy
      // that only changes index.html or the manifest still produces a new SW
      // version and a fresh cache.
      precacheUrls.sort();
      const hash = createHash("md5")
        .update(precacheUrls.join(","))
        .update(html)
        .update(readFileSync(join(distDir, "manifest.json")))
        .digest("hex")
        .slice(0, 8);
      const withCacheName = sw.replace(
        /const CACHE_NAME = "[^"]+";/,
        `const CACHE_NAME = "pockewallet-${hash}";`,
      );
      const withPrecache = withCacheName.replace(
        /const PRECACHE_URLS = \[[\s\S]*?\];/,
        `const PRECACHE_URLS = ${JSON.stringify(precacheUrls, null, 2)};`,
      );
      // Fail the build when the template no longer matches, instead of
      // silently shipping the dev placeholder (old cache name, no precache).
      if (withCacheName === sw) {
        throw new Error(
          "swPrecache: CACHE_NAME marker not found in dist/sw.js",
        );
      }
      if (withPrecache === withCacheName) {
        throw new Error(
          "swPrecache: PRECACHE_URLS marker not found in dist/sw.js",
        );
      }
      writeFileSync(swPath, withPrecache);
    },
  };
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd());
  return {
    plugins: [react(), swPrecache()],
    build: {
      target: "esnext",
      modulePreload: { polyfill: false },
      rollupOptions: {
        output: {
          manualChunks(id) {
            if (id.includes("node_modules")) {
              if (
                id.includes("/react/") ||
                id.includes("/react-dom/") ||
                id.includes("/react-router") ||
                id.includes("/scheduler/") ||
                id.includes("/@remix-run/")
              )
                return "vendor";
            }
          },
        },
      },
    },
    server: {
      proxy: {
        "/api/": {
          target: env.VITE_BACKEND_ENDPOINT as string,
          changeOrigin: true,
          secure: false,
          rewrite: (path) => path.replace(/^\/api/, ""),
        },
      },
    },
  };
});
