import { STORE_BIG_EXPENSES } from "../utils/consts";
import {
  createExpenseStore,
  type FilterOptions as ExpenseFilterOptions,
  type Expense as ExpenseRecord,
} from "./expenseStore";

const store = createExpenseStore(STORE_BIG_EXPENSES);

export namespace BigExpenses {
  export type Expense = ExpenseRecord;
  export type FilterOptions = ExpenseFilterOptions;

  export const readAll = store.readAll;
  export const readRange = store.readRange;
  export const filter = store.filter;
  export const readById = store.readById;
  export const write = store.write;
  export const remove = store.remove;
  export const writeAll = store.writeAll;
}
