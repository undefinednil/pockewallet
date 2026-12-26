import { normalizeForSearch, parseStored } from "../utils/utils";
import { Synonyms } from "./synonyms";

export type Expense = {
  id: string; // uuid
  amount: number;
  description?: string;
  categoryId: string; // uuid
  walletId: string; // uuid
  timestamp: number;
  recurrenceId?: string;
};

export type FilterOptions = {
  /** Inclusive lower bound. */
  startTime?: number;
  /** Exclusive upper bound. */
  endTime?: number;
  walletId?: string;
  categoryId?: string;
  maxAmount?: number;
  searchString?: string;
};

/** An expense marked as coming from the big expenses store when the expenses
 * page displays both lists together. */
export type TaggedExpense = Expense & { big?: boolean };

/** Builds the CRUD/filter API for one localStorage-backed expense list. */
export function createExpenseStore(storageKey: string) {
  function readAll() {
    return parseStored<Expense[]>(localStorage.getItem(storageKey), []);
  }

  function readRange(
    expenses: Expense[],
    startTime: number,
    endTime: number,
    walletId?: string,
  ) {
    return expenses.filter(
      (expense) =>
        expense.timestamp >= startTime &&
        expense.timestamp < endTime &&
        (!walletId || expense.walletId === walletId),
    );
  }

  /** Filter expenses by any combination of fields; omitted fields don't filter. */
  function filter(expenses: Expense[], options: FilterOptions = {}): Expense[] {
    const {
      startTime,
      endTime,
      walletId,
      categoryId,
      maxAmount,
      searchString,
    } = options;
    const searchTerms = searchString ? Synonyms.expandSearch(searchString) : [];
    const normalizedTerms = searchTerms.map(normalizeForSearch);

    return expenses.filter((expense) => {
      if (startTime !== undefined && expense.timestamp < startTime) {
        return false;
      }
      if (endTime !== undefined && expense.timestamp >= endTime) {
        return false;
      }
      if (walletId && expense.walletId !== walletId) {
        return false;
      }
      if (categoryId && expense.categoryId !== categoryId) {
        return false;
      }
      if (maxAmount !== undefined && expense.amount > maxAmount) {
        return false;
      }
      if (searchString) {
        const desc = expense.description
          ? normalizeForSearch(expense.description)
          : undefined;
        if (!desc || !normalizedTerms.some((term) => desc.includes(term))) {
          return false;
        }
      }
      return true;
    });
  }

  function readById(id: string) {
    const expenses = readAll();
    return expenses.find((expense) => expense.id === id);
  }

  async function write(data: Expense) {
    const expenses = readAll();
    const findIndex = expenses.findIndex((expense) => expense.id === data.id);
    if (findIndex !== -1) {
      expenses[findIndex] = data;
    } else {
      expenses.push(data);
    }
    localStorage.setItem(storageKey, JSON.stringify(expenses));
  }

  function remove(id: string) {
    const expenses = readAll();
    const filtered = expenses.filter((expense) => expense.id !== id);
    localStorage.setItem(storageKey, JSON.stringify(filtered));
  }

  async function writeAll(expenses: Expense[]) {
    localStorage.setItem(storageKey, JSON.stringify(expenses));
  }

  return { readAll, readRange, filter, readById, write, remove, writeAll };
}

export type ExpenseStore = ReturnType<typeof createExpenseStore>;
