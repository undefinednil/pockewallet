import { useCallback, useEffect, useRef, useState } from "react";
import { Dialog } from "../components/Dialog";
import { LeftDrawer } from "../components/LeftDrawer";
import { PageLayout } from "../components/PageLayout";
import { oAuthSdk } from "../endpoints/oauth";
import { useDisclosure } from "../hooks/useDisclosure";
import { Backup } from "../localStorage/backup";
import { BigExpenses } from "../localStorage/bigExpenses";
import { Categories } from "../localStorage/categories";
import { Exchanges } from "../localStorage/exchanges";
import { Expenses } from "../localStorage/expenses";
import { Memo } from "../localStorage/memo";
import { RecentDescriptions } from "../localStorage/recentDescriptions";
import { Recurrences } from "../localStorage/recurrences";
import { Settings } from "../localStorage/settings";
import { openDb } from "../localStorage/shared";
import { Synonyms } from "../localStorage/synonyms";
import { Wallets } from "../localStorage/wallets";
import { fetchJson, postJson } from "../utils/api";
import {
  STORE_OAUTH_ERROR,
  STORE_OAUTH_STATE,
  STORE_VERIFIER,
} from "../utils/consts";

type YearInfo = {
  liveCount: number;
  backupCount: number;
  latestLive: number | null;
  latestBackup: number | null;
};
type SyncInfo = {
  expenseYears: Record<string, YearInfo>;
  hasOtherData: boolean;
  hasOtherBackup: boolean;
  otherLiveTimestamp: number | null;
  otherBackupTimestamp: number | null;
};

type Message = { text: string; ok: boolean } | null;
type AuthMe = {
  sub: string;
  username: string;
};

function fmtTs(ts: number | null | undefined): string {
  if (!ts) return "-";
  const d = new Date(ts);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function getLocalExpensesByYear(year: number): Expenses.Expense[] {
  const start = new Date(year, 0, 1).getTime();
  const end = new Date(year + 1, 0, 1).getTime();
  return Expenses.readAll().filter(
    (e) => e.timestamp >= start && e.timestamp < end,
  );
}

function getLocalLatestTimestamp(year: number): number | null {
  const items = getLocalExpensesByYear(year);
  if (items.length === 0) return null;
  return Math.max(...items.map((e) => e.timestamp));
}

function removeLocalExpensesByYear(year: number) {
  const start = new Date(year, 0, 1).getTime();
  const end = new Date(year + 1, 0, 1).getTime();
  const all = Expenses.readAll();
  Expenses.writeAll(
    all.filter((e) => e.timestamp < start || e.timestamp >= end),
  );
}

function getLocalExpenseYears(): number[] {
  const expenses = Expenses.readAll();
  const years = new Set<number>();
  for (const e of expenses) years.add(new Date(e.timestamp).getFullYear());
  return Array.from(years).sort((a, b) => b - a);
}

function buildYearList(localYears: number[], serverYears: number[]): number[] {
  const all = new Set([...localYears, ...serverYears]);
  return Array.from(all).sort((a, b) => b - a);
}

// ── Main component ──

export function SyncView() {
  const [loginChecked, setLoginChecked] = useState(false);
  const [login, setLogin] = useState(false);
  const [authUser, setAuthUser] = useState<AuthMe | null>(null);
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);
  const [message, setMessage] = useState<Message>(null);
  const [loginBusy, setLoginBusy] = useState(false);

  const [serverInfo, setServerInfo] = useState<SyncInfo | null>(null);
  const [localYears, setLocalYears] = useState<number[]>([]);

  const { isOpen, onOpen, onClose } = useDisclosure();
  const [pendingAction, setPendingAction] = useState<{
    title: string;
    message: string;
    action: () => Promise<void>;
  } | null>(null);
  const importInputRef = useRef<HTMLInputElement>(null);

  const refreshLocalYears = useCallback(() => {
    setLocalYears(getLocalExpenseYears());
  }, []);

  useEffect(() => {
    openDb();
    refreshLocalYears();
  }, [refreshLocalYears]);

  useEffect(() => {
    const error = sessionStorage.getItem(STORE_OAUTH_ERROR);
    if (error) {
      sessionStorage.removeItem(STORE_OAUTH_ERROR);
      setMessage({ text: error, ok: false });
    }
  }, []);

  useEffect(() => {
    async function loadAuth() {
      try {
        await fetchJson("/api/check");
      } catch {
        await postJson("/api/refresh", {});
      }
      const me = await fetchJson<AuthMe>("/api/me");
      setAuthUser(me);
      setLogin(true);
      setLoginChecked(true);
    }

    loadAuth()
      .catch(() => {
        setLogin(false);
        setAuthUser(null);
        setLoginChecked(true);
      })
      .finally(() => setLoading(false));
  }, []);

  const tz = new Date().getTimezoneOffset();

  const fetchServerInfo = useCallback(() => {
    if (!authUser?.sub) return;
    fetchJson<SyncInfo>(`/api/wallet/info?tz=${tz}`)
      .then(setServerInfo)
      .catch(() => {});
  }, [authUser?.sub, tz]);

  useEffect(() => {
    if (login) fetchServerInfo();
  }, [login, fetchServerInfo]);

  const allYears = buildYearList(
    localYears,
    Object.keys(serverInfo?.expenseYears ?? {}).map(Number),
  );

  // ── Expense actions ──

  async function pushExpenses(year: number) {
    if (!authUser?.sub) return;
    setSyncing(true);
    setMessage(null);
    try {
      const expenses = getLocalExpensesByYear(year);
      await postJson("/api/wallet/expenses/push", {
        year,
        tz,
        expenses,
      });
      setMessage({
        text: `Pushed ${year} expenses (${expenses.length})`,
        ok: true,
      });
      fetchServerInfo();
    } catch {
      setMessage({ text: `Push ${year} failed`, ok: false });
    } finally {
      setSyncing(false);
    }
  }

  async function pullExpenses(year: number) {
    if (!authUser?.sub) return;
    setSyncing(true);
    setMessage(null);
    try {
      const data = await fetchJson<{ expenses: Expenses.Expense[] }>(
        `/api/wallet/expenses/pull?year=${year}&tz=${tz}`,
      );
      removeLocalExpensesByYear(year);
      const all = Expenses.readAll();
      all.push(...(data.expenses ?? []));
      Expenses.writeAll(all);
      refreshLocalYears();
      setMessage({
        text: `Pulled ${year} expenses (${data.expenses?.length ?? 0})`,
        ok: true,
      });
    } catch {
      setMessage({ text: `Pull ${year} failed`, ok: false });
    } finally {
      setSyncing(false);
    }
  }

  function offloadExpenses(year: number) {
    removeLocalExpensesByYear(year);
    refreshLocalYears();
    setMessage({ text: `Offloaded ${year} expenses from local`, ok: true });
  }

  async function backupExpenses(year: number) {
    if (!authUser?.sub) return;
    setSyncing(true);
    setMessage(null);
    try {
      await postJson("/api/wallet/expenses/backup", {
        year,
        tz,
      });
      setMessage({ text: `Backed up ${year} expenses`, ok: true });
      fetchServerInfo();
    } catch {
      setMessage({ text: `Backup ${year} failed`, ok: false });
    } finally {
      setSyncing(false);
    }
  }

  // ── Other data actions ──

  async function pushOtherData() {
    if (!authUser?.sub) return;
    setSyncing(true);
    setMessage(null);
    try {
      await postJson("/api/wallet/other/push", {
        categories: Categories.readAll(),
        wallets: Wallets.readAll(),
        recurrences: Recurrences.readAll(),
        synonyms: Synonyms.readAll(),
        exchanges: Exchanges.readAll(),
        bigExpenses: BigExpenses.readAll(),
        recentDescriptions: RecentDescriptions.readAll(),
        settings: JSON.stringify(Settings.read()),
        timestamp: Date.now(),
        memo: Memo.read(),
      });
      setMessage({ text: "Pushed categories / wallets / others", ok: true });
      fetchServerInfo();
    } catch {
      setMessage({ text: "Push other data failed", ok: false });
    } finally {
      setSyncing(false);
    }
  }

  async function pullOtherData() {
    if (!authUser?.sub) return;
    setSyncing(true);
    setMessage(null);
    try {
      const data = await fetchJson<{
        categories: Categories.Category[];
        wallets: Wallets.Wallet[];
        recurrences: Recurrences.Recurrence[];
        synonyms: Synonyms.SynonymGroup[];
        exchanges: Exchanges.Exchange[];
        // Absent on servers that predate big expenses; keep the local list
        // in that case instead of wiping it.
        bigExpenses?: BigExpenses.Expense[];
        recentDescriptions: RecentDescriptions.Store;
        settings: string;
        memo: string;
      }>("/api/wallet/other/pull");
      Categories.writeAll(data.categories ?? []);
      Wallets.writeAll(data.wallets ?? []);
      Recurrences.writeAll(data.recurrences ?? []);
      Synonyms.writeAll(data.synonyms ?? []);
      Exchanges.writeAll(data.exchanges ?? []);
      if (Array.isArray(data.bigExpenses)) {
        BigExpenses.writeAll(data.bigExpenses);
      }
      RecentDescriptions.writeAll(data.recentDescriptions ?? {});
      if (data.settings) {
        Settings.write(JSON.parse(data.settings) as Settings.Settings);
      }
      Memo.write(data.memo ?? "");
      setMessage({ text: "Pulled categories / wallets / others", ok: true });
      fetchServerInfo();
    } catch {
      setMessage({ text: "Pull other data failed", ok: false });
    } finally {
      setSyncing(false);
    }
  }

  async function backupOtherData() {
    if (!authUser?.sub) return;
    setSyncing(true);
    setMessage(null);
    try {
      await postJson("/api/wallet/other/backup", {});
      setMessage({ text: "Backed up categories / wallets / others", ok: true });
      fetchServerInfo();
    } catch {
      setMessage({ text: "Backup other data failed", ok: false });
    } finally {
      setSyncing(false);
    }
  }

  // ── Local JSON backup ──

  function exportData() {
    try {
      const backup = Backup.exportAll();
      const now = new Date();
      const pad = (n: number) => String(n).padStart(2, "0");
      const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(
        now.getDate(),
      )}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
      const blob = new Blob([JSON.stringify(backup, null, 2)], {
        type: "application/json",
      });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = `pockewallet-${stamp}.json`;
      document.body.appendChild(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 0);
      setMessage({
        text: `Exported ${backup.data.expenses.length} expenses, ${backup.data.bigExpenses.length} big expenses, and all other local data`,
        ok: true,
      });
    } catch (err) {
      setMessage({
        text: `Export failed: ${(err as Error).message || "unknown error"}`,
        ok: false,
      });
    }
  }

  async function handleImportFile(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    // Allow selecting the same file again later.
    event.target.value = "";
    if (!file) return;
    try {
      const backup = Backup.parse(await file.text());
      setPendingAction({
        title: "Import backup?",
        message: `Import "${file.name}" (${backup.data.expenses.length} expenses, ${backup.data.bigExpenses.length} big expenses)? This will replace all local data in this browser.`,
        action: async () => {
          try {
            Backup.importAll(backup);
            refreshLocalYears();
            setMessage({ text: `Imported "${file.name}"`, ok: true });
          } catch (err) {
            setMessage({
              text: `Import failed: ${(err as Error).message || "unknown error"}`,
              ok: false,
            });
          }
        },
      });
      onOpen();
    } catch (err) {
      setMessage({
        text: `Invalid backup file: ${(err as Error).message || "unknown error"}`,
        ok: false,
      });
    }
  }

  // ── Auth ──

  async function goToLogin() {
    const issuer = import.meta.env.VITE_OAUTH_ISSUER as string | undefined;
    const clientId = import.meta.env.VITE_CLIENT_ID as string | undefined;
    if (!issuer || !clientId) {
      setMessage({
        text: "OAuth is not configured in this build (VITE_OAUTH_ISSUER / VITE_CLIENT_ID).",
        ok: false,
      });
      return;
    }
    if (!window.isSecureContext || !crypto.subtle) {
      setMessage({ text: "Login requires HTTPS.", ok: false });
      return;
    }
    setLoginBusy(true);
    setMessage(null);
    try {
      const cv = await oAuthSdk.genChallengeVerifier(64);
      const state = crypto.randomUUID();
      const nonce = crypto.randomUUID();
      const redirectUri =
        (import.meta.env.VITE_REDIRECT as string) || window.location.origin;
      localStorage.setItem(STORE_VERIFIER, cv.codeVerifier);
      localStorage.setItem(STORE_OAUTH_STATE, state);
      await oAuthSdk.redirectLogin({
        clientId: clientId,
        redirectUri: redirectUri,
        codeChallenge: cv.codeChallenge,
        state: state,
        nonce: nonce,
        scope: "openid profile",
      });
    } catch (err) {
      setMessage({
        text:
          err instanceof TypeError
            ? `Could not reach the OAuth server at ${issuer}. Check that it is reachable from this browser and that MYOAUTH_ALLOWED_ORIGINS on it includes ${window.location.origin}.`
            : `Failed to start login: ${(err as Error).message || err}`,
        ok: false,
      });
    } finally {
      setLoginBusy(false);
    }
  }

  function logout() {
    fetchJson("/api/logout")
      .then(() => {
        setLogin(false);
        setAuthUser(null);
        setServerInfo(null);
        setMessage(null);
      })
      .catch(() => {});
  }

  const username = authUser?.username;

  // ── Styles ──

  const sectionStyle: React.CSSProperties = {
    padding: "0.75rem 1rem",
    background: "#f7fafc",
    borderRadius: "0.375rem",
    border: "1px solid #e2e8f0",
  };

  const sectionTitle: React.CSSProperties = {
    fontWeight: 700,
    fontSize: "1.05rem",
    marginBottom: "0.75rem",
  };

  const btnSmall: React.CSSProperties = {
    padding: "0.3rem 0.6rem",
    fontSize: "0.85rem",
  };

  const tsStyle: React.CSSProperties = {
    fontSize: "0.75rem",
    color: "#a0aec0",
    lineHeight: 1.4,
  };

  // ── Render ──

  return (
    <PageLayout>
      {isOpen && pendingAction && (
        <Dialog
          title={pendingAction.title}
          isOpen={isOpen}
          onOpen={onOpen}
          onClose={onClose}
          submit={async () => {
            await pendingAction.action();
            return true;
          }}
        >
          {pendingAction.message}
        </Dialog>
      )}

      <div id="first-lane" className="flex-row-space no-space mb-sm">
        <LeftDrawer />
        <h2 className="page-title">Sync</h2>
        <div />
      </div>
      <hr />
      <div className="scroll-area" style={{ padding: "1rem 0.5rem" }}>
        {loading && (
          <div
            style={{
              display: "flex",
              justifyContent: "center",
              padding: "2rem",
            }}
          >
            <span className="spinner" />
          </div>
        )}

        {message && (
          <div
            style={{
              padding: "0.75rem 1rem",
              borderRadius: "0.375rem",
              background: message.ok ? "#c6f6d5" : "#fed7d7",
              color: message.ok ? "#22543d" : "#822727",
              fontWeight: 500,
              marginBottom: "1rem",
            }}
          >
            {message.text}
          </div>
        )}

        {!loading && (
          <div style={{ ...sectionStyle, marginBottom: "1rem" }}>
            <div style={sectionTitle}>Export / Import (JSON)</div>
            <div style={{ ...tsStyle, marginBottom: "0.5rem" }}>
              Export all locally stored data to a single JSON file, or restore a
              previously exported file. Importing replaces all local data in
              this browser.
            </div>
            <div style={{ display: "flex", gap: "0.5rem", flexWrap: "wrap" }}>
              <button
                type="button"
                className="btn btn-green"
                style={btnSmall}
                onClick={exportData}
              >
                Export JSON
              </button>
              <button
                type="button"
                className="btn"
                style={btnSmall}
                onClick={() => importInputRef.current?.click()}
              >
                Import JSON
              </button>
              <input
                ref={importInputRef}
                type="file"
                accept="application/json,.json"
                style={{ display: "none" }}
                onChange={handleImportFile}
              />
            </div>
          </div>
        )}

        {loginChecked && !login && (
          <div
            style={{
              display: "flex",
              flexDirection: "column",
              alignItems: "center",
              gap: "1rem",
              padding: "2rem",
            }}
          >
            <span style={{ color: "#718096" }}>
              Sign in to sync your data across devices.
            </span>
            <button
              type="button"
              className="btn btn-blue"
              onClick={goToLogin}
              disabled={loginBusy}
            >
              Login
            </button>
          </div>
        )}

        {loginChecked && login && !loading && (
          <div
            style={{ display: "flex", flexDirection: "column", gap: "1rem" }}
          >
            <div
              style={{
                display: "flex",
                justifyContent: "space-between",
                alignItems: "center",
              }}
            >
              <span style={{ fontWeight: 600 }}>{username ?? "Logged in"}</span>
              <button type="button" className="btn" onClick={logout}>
                Logout
              </button>
            </div>

            {syncing && (
              <div
                style={{
                  display: "flex",
                  justifyContent: "center",
                  padding: "0.5rem",
                }}
              >
                <span className="spinner" />
              </div>
            )}

            {/* ── Expenses by year ── */}
            <div style={sectionStyle}>
              <div style={sectionTitle}>Expenses (by year)</div>
              <div
                style={{
                  display: "flex",
                  flexDirection: "column",
                  gap: "0.5rem",
                }}
              >
                {allYears.map((year) => {
                  const localCount = getLocalExpensesByYear(year).length;
                  const localLatest = getLocalLatestTimestamp(year);
                  const srv = serverInfo?.expenseYears?.[year];
                  return (
                    <div
                      key={year}
                      style={{
                        padding: "0.5rem 0.75rem",
                        background: "#fff",
                        borderRadius: "0.25rem",
                        border: "1px solid #e2e8f0",
                        display: "flex",
                        flexDirection: "column",
                        gap: "0.35rem",
                      }}
                    >
                      <div
                        style={{
                          display: "flex",
                          alignItems: "center",
                          justifyContent: "space-between",
                          flexWrap: "wrap",
                          gap: "0.5rem",
                        }}
                      >
                        <span style={{ fontWeight: 600 }}>{year}</span>
                        <div
                          style={{
                            display: "flex",
                            gap: "0.375rem",
                            flexWrap: "wrap",
                          }}
                        >
                          <button
                            type="button"
                            className="btn btn-blue"
                            style={btnSmall}
                            disabled={syncing || localCount === 0}
                            onClick={() => pushExpenses(year)}
                          >
                            Push
                          </button>
                          <button
                            type="button"
                            className="btn"
                            style={btnSmall}
                            disabled={syncing || !srv?.liveCount}
                            onClick={() => {
                              setPendingAction({
                                title: `Pull ${year}?`,
                                message: `This will overwrite your local ${year} expenses with server data.`,
                                action: () => pullExpenses(year),
                              });
                              onOpen();
                            }}
                          >
                            Pull
                          </button>
                          <button
                            type="button"
                            className="btn"
                            style={btnSmall}
                            disabled={syncing || localCount === 0}
                            onClick={() => offloadExpenses(year)}
                          >
                            Offload
                          </button>
                          <button
                            type="button"
                            className="btn btn-green"
                            style={btnSmall}
                            disabled={syncing || !srv?.liveCount}
                            onClick={() => backupExpenses(year)}
                          >
                            Backup
                          </button>
                        </div>
                      </div>
                      <div style={tsStyle}>
                        Local: {localCount} ({fmtTs(localLatest)})
                        &nbsp;&middot;&nbsp; Server: {srv?.liveCount ?? 0} (
                        {fmtTs(srv?.latestLive)}) &nbsp;&middot;&nbsp; Backup:{" "}
                        {srv?.backupCount ?? 0} ({fmtTs(srv?.latestBackup)})
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            {/* ── Other data ── */}
            <div style={sectionStyle}>
              <div style={sectionTitle}>
                Categories / Wallets / Recurrences / Synonyms / Big Expenses /
                Memo / Settings
              </div>
              <div style={{ ...tsStyle, marginBottom: "0.5rem" }}>
                Server: {serverInfo?.hasOtherData ? "exists" : "none"} (
                {fmtTs(serverInfo?.otherLiveTimestamp)}) &nbsp;&middot;&nbsp;
                Backup: {serverInfo?.hasOtherBackup ? "exists" : "none"} (
                {fmtTs(serverInfo?.otherBackupTimestamp)})
              </div>
              <div style={{ display: "flex", gap: "0.5rem", flexWrap: "wrap" }}>
                <button
                  type="button"
                  className="btn btn-blue"
                  style={btnSmall}
                  disabled={syncing}
                  onClick={pushOtherData}
                >
                  Push
                </button>
                <button
                  type="button"
                  className="btn"
                  style={btnSmall}
                  disabled={syncing || !serverInfo?.hasOtherData}
                  onClick={() => {
                    setPendingAction({
                      title: "Pull other data?",
                      message:
                        "This will overwrite your local categories, wallets, recurrences, synonyms, and settings with server data.",
                      action: pullOtherData,
                    });
                    onOpen();
                  }}
                >
                  Pull
                </button>
                <button
                  type="button"
                  className="btn btn-green"
                  style={btnSmall}
                  disabled={syncing || !serverInfo?.hasOtherData}
                  onClick={backupOtherData}
                >
                  Backup
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </PageLayout>
  );
}
