import { STORE_EXPENSES } from "../utils/consts";
import { normalizeForSearch, parseStored } from "../utils/utils";
import { Synonyms } from "./synonyms";

export namespace Expenses {
  export type Expense = {
    id: string; // uuid
    amount: number;
    description?: string;
    categoryId: string; // uuid
    walletId: string; // uuid
    timestamp: number;
    recurrenceId?: string;
  };

  export function readAll() {
    return parseStored<Expense[]>(localStorage.getItem(STORE_EXPENSES), []);
  }

  export function readRange(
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

  /** Filter expenses by any combination of fields; omitted fields don't filter. */
  export function filter(
    expenses: Expense[],
    options: FilterOptions = {},
  ): Expense[] {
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

  export function readById(id: string) {
    const expenses = readAll();
    return expenses.find((expense) => expense.id === id);
  }

  export async function write(data: Expense) {
    const expenses = readAll();
    const findIndex = expenses.findIndex((expense) => expense.id === data.id);
    if (findIndex !== -1) {
      expenses[findIndex] = data;
    } else {
      expenses.push(data);
    }
    localStorage.setItem(STORE_EXPENSES, JSON.stringify(expenses));
  }

  export function remove(id: string) {
    const expenses = readAll();
    const filtered = expenses.filter((wallet) => wallet.id !== id);
    localStorage.setItem(STORE_EXPENSES, JSON.stringify(filtered));
  }

  export async function writeAll(expenses: Expense[]) {
    localStorage.setItem(STORE_EXPENSES, JSON.stringify(expenses));
  }
}
