import { BigExpenses } from "./bigExpenses";
import { Categories } from "./categories";
import { Exchanges } from "./exchanges";
import { Expenses } from "./expenses";
import { Memo } from "./memo";
import { RecentDescriptions } from "./recentDescriptions";
import { Recurrences } from "./recurrences";
import { Settings } from "./settings";
import { Synonyms } from "./synonyms";
import { Wallets } from "./wallets";

export namespace Backup {
  export const APP = "pockewallet";
  export const VERSION = 1;

  export type Data = {
    expenses: Expenses.Expense[];
    bigExpenses: BigExpenses.Expense[];
    categories: Categories.Category[];
    wallets: Wallets.Wallet[];
    recurrences: Recurrences.Recurrence[];
    synonyms: Synonyms.SynonymGroup[];
    exchanges: Exchanges.Exchange[];
    recentDescriptions: RecentDescriptions.Store;
    settings: Settings.Settings;
    memo: string;
  };

  export type BackupFile = {
    app: string;
    version: number;
    exportedAt: number;
    data: Data;
  };

  /** Snapshot every piece of user data stored in this browser. */
  export function exportAll(): BackupFile {
    return {
      app: APP,
      version: VERSION,
      exportedAt: Date.now(),
      data: {
        expenses: Expenses.readAll(),
        bigExpenses: BigExpenses.readAll(),
        categories: Categories.readAll(),
        wallets: Wallets.readAll(),
        recurrences: Recurrences.readAll(),
        synonyms: Synonyms.readAll(),
        exchanges: Exchanges.readAll(),
        recentDescriptions: RecentDescriptions.readAll(),
        settings: Settings.read(),
        memo: Memo.read(),
      },
    };
  }

  /** Replace all local data with the contents of a backup. */
  export function importAll(backup: BackupFile) {
    const data = backup.data;
    Categories.writeAll(data.categories);
    Wallets.writeAll(data.wallets);
    Expenses.writeAll(data.expenses);
    BigExpenses.writeAll(data.bigExpenses ?? []);
    Recurrences.writeAll(data.recurrences);
    Synonyms.writeAll(data.synonyms);
    Exchanges.writeAll(data.exchanges);
    RecentDescriptions.writeAll(data.recentDescriptions);
    Settings.write(data.settings);
    Memo.write(data.memo);
  }

  function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === "object" && value !== null && !Array.isArray(value);
  }

  function readArray<T>(data: Record<string, unknown>, key: string): T[] {
    const value = data[key];
    if (!Array.isArray(value)) {
      throw new Error(`missing or invalid "${key}"`);
    }
    return value as T[];
  }

  /** Older backups predate some stores, so a missing array means "empty". */
  function readArrayOrEmpty<T>(
    data: Record<string, unknown>,
    key: string,
  ): T[] {
    const value = data[key];
    return Array.isArray(value) ? (value as T[]) : [];
  }

  function readSettings(raw: unknown): Settings.Settings {
    if (typeof raw === "string") {
      const parsed: unknown = JSON.parse(raw);
      if (isRecord(parsed)) return parsed as Settings.Settings;
    } else if (isRecord(raw)) {
      return raw as Settings.Settings;
    }
    // Settings.read() fills in defaults for any missing fields.
    return {} as Settings.Settings;
  }

  /** Parse and validate a backup file. Accepts both the wrapped export format
   * and a bare object with the same data fields. */
  export function parse(text: string): BackupFile {
    const parsed: unknown = JSON.parse(text);
    if (!isRecord(parsed)) {
      throw new Error("not a JSON object");
    }
    const data = isRecord(parsed.data) ? parsed.data : parsed;

    const categories = readArray<Categories.Category>(data, "categories");
    const wallets = readArray<Wallets.Wallet>(data, "wallets");
    // The app cannot work without at least one of each.
    if (categories.length === 0) {
      throw new Error("backup contains no categories");
    }
    if (wallets.length === 0) {
      throw new Error("backup contains no wallets");
    }
    const recentDescriptions = data.recentDescriptions;

    return {
      app: typeof parsed.app === "string" ? parsed.app : APP,
      version: typeof parsed.version === "number" ? parsed.version : VERSION,
      exportedAt:
        typeof parsed.exportedAt === "number" ? parsed.exportedAt : Date.now(),
      data: {
        expenses: readArray<Expenses.Expense>(data, "expenses"),
        bigExpenses: readArrayOrEmpty<BigExpenses.Expense>(data, "bigExpenses"),
        categories,
        wallets,
        recurrences: readArray<Recurrences.Recurrence>(data, "recurrences"),
        synonyms: readArray<Synonyms.SynonymGroup>(data, "synonyms"),
        exchanges: readArray<Exchanges.Exchange>(data, "exchanges"),
        recentDescriptions: isRecord(recentDescriptions)
          ? (recentDescriptions as RecentDescriptions.Store)
          : {},
        settings: readSettings(data.settings),
        memo: typeof data.memo === "string" ? data.memo : "",
      },
    };
  }
}
