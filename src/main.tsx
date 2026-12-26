import React, { lazy, Suspense, useEffect } from "react";
import ReactDOM from "react-dom/client";
import { createBrowserRouter, RouterProvider } from "react-router-dom";
import "./global.css";
import { RouteErrorBoundary } from "./components/RouteErrorBoundary";
import { ExpensesView } from "./pages/ExpensesView";
import {
  STORE_OAUTH_ERROR,
  STORE_OAUTH_STATE,
  STORE_VERIFIER,
} from "./utils/consts";

performance.mark("entry-modules-loaded");

// Storage access can throw (blocked storage, quota); the recovery paths must
// never break the app because of it.
function safeGet(storage: Storage, key: string): string | null {
  try {
    return storage.getItem(key);
  } catch {
    return null;
  }
}

function safeSet(storage: Storage, key: string, value: string): boolean {
  try {
    storage.setItem(key, value);
    return true;
  } catch {
    return false;
  }
}

function safeRemove(storage: Storage, key: string) {
  try {
    storage.removeItem(key);
  } catch {
    // ignore
  }
}

// Mirrors the key in index.html's boot watchdog: both store the timestamp of
// the last automatic recovery, so reloads are throttled to one per window and
// a persistent failure can never reload-loop.
const BOOT_RECOVERY_KEY = "pw:boot-recovery";
const RECOVERY_WINDOW_MS = 60_000;

// A new deploy replaces the hashed route chunks. A page still running the
// previous build fails to import them ("Failed to fetch dynamically imported
// module"); reload once to pick up the fresh build instead of showing the
// router error screen. Vite dispatches this event for failed preloads; when a
// reload is not attempted, the original error reaches the route boundary.
window.addEventListener("vite:preloadError", () => {
  const last = Number(safeGet(sessionStorage, BOOT_RECOVERY_KEY) ?? 0);
  if (Date.now() - last < RECOVERY_WINDOW_MS) return;
  // Without a stored mark a persistent failure would loop, so never reload
  // when the timestamp cannot be written.
  if (!safeSet(sessionStorage, BOOT_RECOVERY_KEY, String(Date.now()))) return;
  window.location.reload();
});

const BigExpensesView = lazy(() =>
  import("./pages/BigExpensesView").then((m) => ({
    default: m.BigExpensesView,
  })),
);
const CategoriesView = lazy(() =>
  import("./pages/CategoriesView").then((m) => ({
    default: m.CategoriesView,
  })),
);
const ExchangeView = lazy(() =>
  import("./pages/ExchangeView").then((m) => ({
    default: m.ExchangeView,
  })),
);
const RecurrenceView = lazy(() =>
  import("./pages/RecurrenceView").then((m) => ({
    default: m.RecurrenceView,
  })),
);
const SettingsView = lazy(() =>
  import("./pages/SettingsView").then((m) => ({
    default: m.SettingsView,
  })),
);
const SynonymsView = lazy(() =>
  import("./pages/SynonymsView").then((m) => ({
    default: m.SynonymsView,
  })),
);
const WalletsView = lazy(() =>
  import("./pages/WalletsView").then((m) => ({
    default: m.WalletsView,
  })),
);
const ChartsView = lazy(() =>
  import("./pages/ChartsView").then((m) => ({
    default: m.ChartsView,
  })),
);
const MemoView = lazy(() =>
  import("./pages/MemoView").then((m) => ({
    default: m.MemoView,
  })),
);
const SyncView = lazy(() =>
  import("./pages/SyncView").then((m) => ({
    default: m.SyncView,
  })),
);

function withRouteFallback(element: React.ReactElement) {
  return (
    <Suspense
      fallback={
        <div
          style={{
            height: "100%",
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          <span className="spinner" />
        </div>
      }
    >
      {element}
    </Suspense>
  );
}

const router = createBrowserRouter([
  {
    // Route-level boundary for render errors, failed lazy chunks and 404s.
    errorElement: <RouteErrorBoundary />,
    children: [
      {
        path: "/",
        element: <ExpensesView />,
      },
      {
        path: "/big-expenses",
        element: withRouteFallback(<BigExpensesView />),
      },
      {
        path: "/categories",
        element: withRouteFallback(<CategoriesView />),
      },
      {
        path: "/wallets",
        element: withRouteFallback(<WalletsView />),
      },
      {
        path: "/recurrence",
        element: withRouteFallback(<RecurrenceView />),
      },
      {
        path: "/charts",
        element: withRouteFallback(<ChartsView />),
      },
      {
        path: "/exchange",
        element: withRouteFallback(<ExchangeView />),
      },
      {
        path: "/synonyms",
        element: withRouteFallback(<SynonymsView />),
      },
      {
        path: "/memo",
        element: withRouteFallback(<MemoView />),
      },
      {
        path: "/sync",
        element: withRouteFallback(<SyncView />),
      },
      {
        path: "/settings",
        element: withRouteFallback(<SettingsView />),
      },
    ],
  },
]);

function AppRoot() {
  useEffect(() => {
    // Signals a committed render to the boot watchdog in index.html. Set from
    // an effect so a crash during the first render still counts as a failed
    // boot that the watchdog can recover.
    window.__pwRendered = true;
  }, []);
  return <RouterProvider router={router} />;
}

function renderApp() {
  performance.mark("render-called");
  const container = document.getElementById("root");
  if (!container) return;
  ReactDOM.createRoot(container).render(
    <React.StrictMode>
      <AppRoot />
    </React.StrictMode>,
  );
}

const urlParams = new URLSearchParams(window.location.search);
const callbackCode = urlParams.get("code");
const callbackError = urlParams.get("error");

function failCallback(message: string) {
  safeRemove(localStorage, STORE_VERIFIER);
  safeRemove(localStorage, STORE_OAUTH_STATE);
  safeSet(sessionStorage, STORE_OAUTH_ERROR, message);
  window.history.replaceState({}, "", "/");
  renderApp();
}

if (callbackCode) {
  const verifier = safeGet(localStorage, STORE_VERIFIER) ?? "";
  const expectedState = safeGet(localStorage, STORE_OAUTH_STATE) ?? "";
  const state = urlParams.get("state") ?? "";
  const redirectUri =
    (import.meta.env.VITE_REDIRECT as string) || window.location.origin;

  if (!verifier || !state || state !== expectedState) {
    failCallback(
      "Login session expired or the state did not match. Please try again.",
    );
  } else {
    import("./endpoints/oauth")
      .then(({ oAuthSdk }) =>
        oAuthSdk.authorize({
          codeVerifier: verifier,
          code: callbackCode,
          state: state,
          redirectUri: redirectUri,
        }),
      )
      .then(() => {
        safeRemove(localStorage, STORE_VERIFIER);
        safeRemove(localStorage, STORE_OAUTH_STATE);
        safeRemove(sessionStorage, STORE_OAUTH_ERROR);
        window.location.replace("/");
      })
      .catch((err) => {
        failCallback(
          `Login failed: ${(err as Error).message || "unknown error"}`,
        );
      });
  }
} else if (callbackError) {
  // The identity provider redirected back with an error instead of a code.
  failCallback(
    `Login failed: ${urlParams.get("error_description") || callbackError}`,
  );
} else {
  renderApp();
}
