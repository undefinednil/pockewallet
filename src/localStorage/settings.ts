import { STORE_SETTINGS, ViewMode } from "../utils/consts";
import { parseStored } from "../utils/utils";

export namespace Settings {
  export type Settings = {
    displayCurrency: boolean;
    displayDate: boolean;
    displayConciseDate: boolean;
    combineDate: boolean;
    displayCount: boolean;
    includeBigExpenses: boolean;
    defaultWallet: string;
    defaultViewMode: ViewMode;
  };

  const defaultSettings: Settings = {
    displayCurrency: true,
    displayDate: true,
    displayConciseDate: true,
    combineDate: true,
    displayCount: true,
    includeBigExpenses: false,
    defaultWallet: "",
    defaultViewMode: ViewMode.Daily,
  };

  export function read(): Settings {
    const raw = localStorage.getItem(STORE_SETTINGS);
    const settings: Settings = {
      ...defaultSettings,
      ...parseStored<Partial<Settings>>(raw, {}),
    };
    // Drop values that no longer exist (e.g. the removed Search view mode).
    if (!Object.values(ViewMode).includes(settings.defaultViewMode)) {
      settings.defaultViewMode = defaultSettings.defaultViewMode;
    }
    return settings;
  }

  export function write(data: Settings) {
    localStorage.setItem(STORE_SETTINGS, JSON.stringify(data));
  }
}
