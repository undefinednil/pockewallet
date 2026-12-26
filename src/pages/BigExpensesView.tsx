import { BigExpenses } from "../localStorage/bigExpenses";
import { ExpensesPage } from "./ExpensesPage";

export function BigExpensesView() {
  return <ExpensesPage title="Big Expenses" store={BigExpenses} />;
}
