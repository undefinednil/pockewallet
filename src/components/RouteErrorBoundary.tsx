import { isRouteErrorResponse, Link, useRouteError } from "react-router-dom";

const CHUNK_ERROR_PATTERN =
  /dynamically imported module|Unable to preload CSS|outdated optimize dep/i;

/** Route-level boundary: replaces React Router's developer error screen with a
 * recoverable message. A failed dynamic import usually means a new deploy
 * replaced the chunk files, so reloading is the fix. */
export function RouteErrorBoundary() {
  const error = useRouteError();
  const isMissingRoute = isRouteErrorResponse(error) && error.status === 404;
  const message =
    error instanceof Error
      ? error.message
      : isRouteErrorResponse(error)
        ? `${error.status} ${error.statusText}`
        : String(error ?? "");
  const isChunkError = CHUNK_ERROR_PATTERN.test(message);

  return (
    <div
      style={{
        height: "100%",
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        gap: "1rem",
        padding: "1rem",
        textAlign: "center",
      }}
    >
      <h2 className="page-title">
        {isMissingRoute ? "Page not found" : "Something went wrong"}
      </h2>
      <p style={{ margin: 0, color: "#4a5568" }}>
        {isMissingRoute
          ? "This page does not exist."
          : isChunkError
            ? "A new version of the app was deployed while you were using it. Reload to continue."
            : "An unexpected error occurred while rendering this page."}
      </p>
      {!isMissingRoute && !isChunkError && message && (
        <p
          style={{
            margin: 0,
            color: "#718096",
            fontSize: ".875rem",
            maxWidth: "36rem",
            overflowWrap: "anywhere",
          }}
        >
          {message}
        </p>
      )}
      <div style={{ display: "flex", gap: ".75rem" }}>
        {!isMissingRoute && (
          <button
            type="button"
            className="btn btn-blue"
            onClick={() => window.location.reload()}
          >
            Reload
          </button>
        )}
        <Link className="btn" to="/">
          Back to Expenses
        </Link>
      </div>
    </div>
  );
}
