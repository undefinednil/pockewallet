const CACHE_NAME = "pockewallet-v0.7.1";
const PRECACHE_URLS = [
  "./",
  "./index.html",
  "./manifest.json",
  "./favicon.ico",
  "./android-chrome-192x192.png",
  "./android-chrome-384x384.png",
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) => cache.addAll(PRECACHE_URLS)),
  );
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((key) => key !== CACHE_NAME)
            .map((key) => caches.delete(key)),
        ),
      ),
  );
  self.clients.claim();
});

// The page asks the waiting worker to activate immediately (see index.html).
self.addEventListener("message", (event) => {
  if (event.data && event.data.type === "SKIP_WAITING") {
    self.skipWaiting();
  }
});

function isHashedAsset(url) {
  return /\/assets\/[^/]+-[A-Za-z0-9_-]{8,}\.(js|css)$/.test(url);
}

function isNavigation(request) {
  return request.mode === "navigate" || request.destination === "document";
}

self.addEventListener("fetch", (event) => {
  if (event.request.method !== "GET") return;
  // Let the browser handle cross-origin requests (OAuth discovery, fonts):
  // re-fetching them here can fail and break the page.
  if (new URL(event.request.url).origin !== self.location.origin) return;
  if (event.request.url.includes("/api/")) return;

  if (isHashedAsset(event.request.url)) {
    // Content-hashed bundles never change, so serve them from the cache.
    event.respondWith(
      caches.match(event.request).then(
        (cached) =>
          cached ||
          fetch(event.request).then((response) => {
            const clone = response.clone();
            caches.open(CACHE_NAME).then((c) => c.put(event.request, clone));
            return response;
          }),
      ),
    );
    return;
  }

  if (isNavigation(event.request)) {
    // Network-first so a new deploy is picked up on the first load.
    event.respondWith(
      fetch(event.request)
        .then((response) => {
          if (response.ok && !event.request.url.includes("?")) {
            const clone = response.clone();
            caches.open(CACHE_NAME).then((c) => c.put(event.request, clone));
          }
          return response;
        })
        .catch(async () => {
          const cached =
            (await caches.match(event.request)) ||
            (await caches.match("/index.html"));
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
            const clone = response.clone();
            caches.open(CACHE_NAME).then((c) => c.put(event.request, clone));
          }
          return response;
        })
        .catch((error) => cached || Promise.reject(error));
      return cached || fetchPromise;
    }),
  );
});
