const CACHE_NAME = "pockewallet-v0.7.1";
const PRECACHE_URLS = [
  "./",
  "./index.html",
  "./manifest.json",
  "./favicon.ico",
  "./android-chrome-192x192.png",
  "./android-chrome-384x384.png",
];

function isScriptOrStyle(url) {
  return /\.(?:js|css)(?:\?.*)?$/.test(url);
}

function isHtmlResponse(response) {
  return (response.headers.get("content-type") || "").includes("text/html");
}

// The app shell and its bundles are critical: if one of them cannot be
// precached, the install must fail so the previous worker keeps serving
// instead of replacing a working offline app with a broken one.
function isCriticalPrecache(url) {
  return url === "./index.html" || isScriptOrStyle(url);
}

async function addPrecache(cache, url) {
  try {
    const response = await fetch(url, { cache: "reload" });
    // An older backend could answer a missing file with the SPA index; never
    // store HTML under a script/style URL or the cache-first branch below
    // would serve it forever.
    if (!response.ok || (isScriptOrStyle(url) && isHtmlResponse(response))) {
      throw new Error(`unexpected precache response for ${url}`);
    }
    await cache.put(url, response);
  } catch (error) {
    // Optional entries (icons, manifest) may fail without blocking the update.
    if (isCriticalPrecache(url)) throw error;
  }
}

self.addEventListener("install", (event) => {
  event.waitUntil(
    (async () => {
      const existed = (await caches.keys()).includes(CACHE_NAME);
      try {
        const cache = await caches.open(CACHE_NAME);
        await Promise.all(PRECACHE_URLS.map((url) => addPrecache(cache, url)));
      } catch (error) {
        // A cache this install created is unusable leftover on failure; drop
        // it so failed deploys cannot accumulate garbage. A pre-existing
        // cache also backs the active worker, so leave that one alone.
        if (!existed) await caches.delete(CACHE_NAME);
        throw error;
      }
    })(),
  );
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      const keys = await caches.keys();
      await Promise.all(
        keys
          .filter((key) => key !== CACHE_NAME && key.startsWith("pockewallet-"))
          .map((key) => caches.delete(key)),
      );
      await self.clients.claim();
    })(),
  );
});

function isHashedAsset(url) {
  return /\/assets\/[^/]+-[A-Za-z0-9_-]{8,}\.(js|css)$/.test(url);
}

function isNavigation(request) {
  return request.mode === "navigate" || request.destination === "document";
}

// The API exists both under /api/* and bare (/wallet/*, /authorize, ...);
// none of it may be cached.
function isApiRequest(url) {
  const { pathname } = new URL(url);
  if (pathname === "/api" || pathname.startsWith("/api/")) return true;
  if (pathname === "/wallet" || pathname.startsWith("/wallet/")) return true;
  return (
    pathname === "/authorize" ||
    pathname === "/refresh" ||
    pathname === "/check" ||
    pathname === "/me" ||
    pathname === "/logout" ||
    pathname === "/health"
  );
}

function isViteDevModule(url) {
  // Vite dev-server modules change without changing their URL (HMR), so they
  // must never be cached: a stale copy breaks the next dev boot.
  return /^\/(?:src|@vite|@react-refresh|@fs|node_modules)(?:\/|$)/.test(
    new URL(url).pathname,
  );
}

function cachePut(request, response) {
  return caches.open(CACHE_NAME).then((cache) => cache.put(request, response));
}

self.addEventListener("fetch", (event) => {
  if (event.request.method !== "GET") return;
  // Let the browser handle cross-origin requests (OAuth discovery, fonts):
  // re-fetching them here can fail and break the page.
  if (new URL(event.request.url).origin !== self.location.origin) return;
  if (isApiRequest(event.request.url)) return;
  if (isViteDevModule(event.request.url)) return;

  if (isHashedAsset(event.request.url)) {
    // Content-hashed bundles never change, so serve them from the cache.
    // ignoreVary: only CORS metadata varies for these same-origin URLs, and a
    // stored response must not become un-matchable because of it.
    event.respondWith(
      caches.match(event.request, { ignoreVary: true }).then((cached) => {
        if (cached) return cached;
        return fetch(event.request).then((response) => {
          // Never cache an HTML fallback (or an error) under a bundle URL:
          // the cache-first branch would serve it forever after a deploy.
          if (response.ok && !isHtmlResponse(response)) {
            event.waitUntil(cachePut(event.request, response.clone()));
          }
          return response;
        });
      }),
    );
    return;
  }

  if (isNavigation(event.request)) {
    // Network-first so a new deploy is picked up on the first load.
    event.respondWith(
      fetch(event.request)
        .then((response) => {
          if (response.ok && !event.request.url.includes("?")) {
            event.waitUntil(cachePut(event.request, response.clone()));
          }
          return response;
        })
        .catch(async () => {
          const cached =
            (await caches.match(event.request)) ||
            (await caches.match("/index.html")) ||
            (await caches.match("/"));
          return cached || Response.error();
        }),
    );
    return;
  }

  event.respondWith(
    caches.match(event.request).then((cached) => {
      const fetchPromise = fetch(event.request)
        .then((response) => {
          if (response.ok) {
            event.waitUntil(cachePut(event.request, response.clone()));
          }
          return response;
        })
        .catch((error) => cached || Promise.reject(error));
      return cached || fetchPromise;
    }),
  );
});
