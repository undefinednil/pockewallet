import { useMemo, useState } from "react";
import type { Expenses } from "../localStorage/expenses";
import { Settings } from "../localStorage/settings";
import type { Wallets } from "../localStorage/wallets";
import { unixToLocalTime } from "../utils/time";

type MonthlyYearlyData = {
  date: string;
  amount: number;
};

export function MonthlyYearlyTable({
  isMonthly,
  displayData,
  wallet,
}: {
  isMonthly?: boolean;
  displayData: Expenses.Expense[];
  wallet: Wallets.Wallet | null;
}) {
  const [settings] = useState<Settings.Settings>(Settings.read());

  const data = useMemo<MonthlyYearlyData[]>(() => {
    // Plain grouping instead of Object.groupBy (ES2024): the monthly view is
    // the landing view and must render on older mobile browsers.
    const amounts = new Map<number, number>();
    for (const expense of displayData) {
      const time = unixToLocalTime(expense.timestamp);
      const key = isMonthly ? time.month : time.year;
      amounts.set(key, (amounts.get(key) ?? 0) + expense.amount);
    }
    return Array.from(amounts.keys())
      .sort((a, b) => a - b)
      .map((key) => ({ date: String(key), amount: amounts.get(key) ?? 0 }));
  }, [displayData, isMonthly]);

  return (
    <div className="scroll-area" style={{ paddingTop: "0.5rem" }}>
      <table>
        <thead>
          <tr>
            <th>{isMonthly ? "Month" : "Year"}</th>
            <th>Amount</th>
          </tr>
        </thead>
        <tbody>
          {data.map((d) => {
            return (
              <tr key={d.date}>
                <td>{d.date}</td>
                <td>
                  {settings.displayCurrency &&
                    wallet?.currency &&
                    `${wallet.currency} `}
                  {Math.round(d.amount * 100) / 100}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
