import { type Dispatch, type SetStateAction, useMemo, useState } from "react";
import { BiChevronDown, BiChevronUp, BiMenu } from "react-icons/bi";
import { Link } from "react-router-dom";
import { useDisclosure } from "../hooks/useDisclosure";
import { Categories } from "../localStorage/categories";
import { Expenses } from "../localStorage/expenses";
import { Settings } from "../localStorage/settings";
import type { Wallets } from "../localStorage/wallets";
import { SortMode, ViewMode } from "../utils/consts";
import { localTimeToString, unixToLocalTime } from "../utils/time";
import { AddRecordForm } from "./AddRecordForm";
import { Dropdown, DropdownItem } from "./Dropdown";

type DisplayData = {
  id: string;
  date: string;
  category: Categories.Category;
  description: string;
  amount: number;
  currency: string;
  recurrenceId?: string;
};

export function DataTable({
  displayData: expenses,
  categories,
  wallet,
  wallets,
  setExpenses,
  viewMode,
}: {
  displayData: Expenses.Expense[];
  categories: Categories.Category[];
  wallet: Wallets.Wallet | null;
  wallets: Wallets.Wallet[];
  setExpenses: Dispatch<SetStateAction<Expenses.Expense[]>>;
  viewMode: ViewMode;
}) {
  const [settings] = useState<Settings.Settings>(Settings.read());
  const { isOpen, onOpen, onClose } = useDisclosure();
  const [currentExpenseId, setCurrentExpenseId] = useState<string>(
    expenses[0]?.id ?? "",
  );
  const [sortMode, setSortMode] = useState<SortMode>(SortMode.DateDesc);

  const editWallet = useMemo(() => {
    if (wallet) return wallet;
    const expense = expenses.find((e) => e.id === currentExpenseId);
    if (!expense) return null;
    return wallets.find((w) => w.id === expense.walletId) ?? null;
  }, [wallet, currentExpenseId, expenses, wallets]);
  // Render-local set: in a date-sorted list, rows sharing a date show the
  // date only on the first row.
  const shownDates = new Set<string>();

  const transformed = useMemo(() => {
    function transformData(expenses: Expenses.Expense[]): DisplayData[] {
      return expenses.map((expense, i) => {
        return {
          id: expense.id ?? i.toString(),
          date: localTimeToString(
            unixToLocalTime(expense.timestamp),
            viewMode,
            settings.displayConciseDate,
          ),
          category:
            categories.find((category) => category.id === expense.categoryId) ??
            Categories.defaultCategory,
          description: expense.description ?? "",
          amount: expense.amount,
          currency:
            wallets.find((w) => w.id === expense.walletId)?.currency ?? "",
          recurrenceId: expense.recurrenceId,
        };
      });
    }

    // Work on copies: sorting must never mutate the displayData prop.
    return {
      dateDesc: transformData(
        [...expenses].sort((a, b) => b.timestamp - a.timestamp),
      ),
      dateAsc: transformData(
        [...expenses].sort((a, b) => a.timestamp - b.timestamp),
      ),
      amountDesc: transformData(
        [...expenses].sort((a, b) => b.amount - a.amount),
      ),
      amountAsc: transformData(
        [...expenses].sort((a, b) => a.amount - b.amount),
      ),
    };
  }, [expenses, viewMode, categories, settings, wallets]);

  const data = useMemo(() => {
    switch (sortMode) {
      case SortMode.DateDesc:
        return transformed.dateDesc;
      case SortMode.DateAsc:
        return transformed.dateAsc;
      case SortMode.AmountDesc:
        return transformed.amountDesc;
      case SortMode.AmountAsc:
        return transformed.amountAsc;
      default:
        return [];
    }
  }, [transformed, sortMode]);

  return (
    <>
      {isOpen && (
        <AddRecordForm
          categories={categories}
          wallet={editWallet}
          setExpenses={setExpenses}
          year={0}
          month={0}
          day={0}
          isOpen={isOpen}
          onOpen={onOpen}
          onClose={onClose}
          idValue={currentExpenseId}
        />
      )}
      <div className="scroll-area">
        <table>
          <thead>
            <tr>
              {settings.displayDate && (
                <th
                  onClick={() => {
                    setSortMode(
                      sortMode === SortMode.DateDesc
                        ? SortMode.DateAsc
                        : SortMode.DateDesc,
                    );
                  }}
                  style={{ cursor: "pointer" }}
                >
                  <span
                    style={{ display: "inline-flex", alignItems: "center" }}
                  >
                    {viewMode === ViewMode.Monthly ? "Month" : "Date"}
                    {sortMode === SortMode.DateDesc && <BiChevronDown />}
                    {sortMode === SortMode.DateAsc && <BiChevronUp />}
                  </span>
                </th>
              )}
              <th>Description</th>
              <th
                onClick={() => {
                  setSortMode(
                    sortMode === SortMode.AmountDesc
                      ? SortMode.AmountAsc
                      : SortMode.AmountDesc,
                  );
                }}
                style={{ cursor: "pointer" }}
              >
                <span style={{ display: "inline-flex", alignItems: "center" }}>
                  Amount
                  {sortMode === SortMode.AmountDesc && <BiChevronDown />}
                  {sortMode === SortMode.AmountAsc && <BiChevronUp />}
                </span>
              </th>
              <th>Category</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {data.map((d) => {
              const hasTheDate = shownDates.has(d.date);
              if (
                settings.combineDate &&
                (sortMode === SortMode.DateAsc ||
                  sortMode === SortMode.DateDesc)
              ) {
                shownDates.add(d.date);
              }
              return (
                <tr key={d.id}>
                  {settings.displayDate && <td>{!hasTheDate ? d.date : ""}</td>}
                  <td style={{ whiteSpace: "normal" }}>
                    {d.recurrenceId ? (
                      <Link
                        to={`/recurrence?id=${d.recurrenceId}`}
                        style={{ color: "#3182ce" }}
                      >
                        {d.description}
                      </Link>
                    ) : (
                      d.description
                    )}
                  </td>
                  <td>
                    {(wallet
                      ? settings.displayCurrency && `${wallet.currency} `
                      : `${d.currency} `) || ""}
                    {Math.round(d.amount * 100) / 100}
                  </td>
                  <td>
                    <span
                      className="badge"
                      style={{ backgroundColor: d.category.color }}
                    >
                      {d.category.name}
                    </span>
                  </td>
                  <td>
                    <Dropdown
                      align="right"
                      trigger={
                        <button
                          type="button"
                          className="btn-icon"
                          aria-label="Options"
                        >
                          <BiMenu />
                        </button>
                      }
                    >
                      <DropdownItem
                        onClick={() => {
                          setCurrentExpenseId(d.id);
                          onOpen();
                        }}
                      >
                        Edit
                      </DropdownItem>
                      <DropdownItem
                        style={{ color: "#ee0000" }}
                        onClick={() => {
                          Expenses.remove(d.id);
                          setExpenses(Expenses.readAll());
                        }}
                      >
                        Delete
                      </DropdownItem>
                    </Dropdown>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </>
  );
}
