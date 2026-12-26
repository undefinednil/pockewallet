import { Expenses } from "../localStorage/expenses";
import { ExpensesPage } from "./ExpensesPage";

export function ExpensesView() {
  return (
    <ExpensesPage
      title="Expenses"
      store={Expenses}
      includeBigExpenses
      showPendingRecurrences
    />
  );
}
