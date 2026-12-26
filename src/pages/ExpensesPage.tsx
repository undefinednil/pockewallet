import { useCallback, useEffect, useMemo, useState } from "react";
import { BiCalendar, BiChevronDown, BiPlus, BiWallet } from "react-icons/bi";
import { AddRecordForm } from "../components/AddRecordForm";
import { DataTable } from "../components/DataTable";
import { DateRangeControls } from "../components/DateRangeControls";
import { Dropdown, DropdownItem } from "../components/Dropdown";
import { LeftDrawer } from "../components/LeftDrawer";
import { MonthlyYearlyTable } from "../components/MonthlyYearlyTable";
import { PageLayout } from "../components/PageLayout";
import { PendingRecurrences } from "../components/PendingRecurrences";
import { useDisclosure } from "../hooks/useDisclosure";
import { useViewMode } from "../hooks/useViewMode";
import { BigExpenses } from "../localStorage/bigExpenses";
import type { Categories } from "../localStorage/categories";
import type { ExpenseStore, TaggedExpense } from "../localStorage/expenseStore";
import { Settings } from "../localStorage/settings";
import { openDb } from "../localStorage/shared";
import { Wallets } from "../localStorage/wallets";
import { ViewMode } from "../utils/consts";
import {
  genLocalTime,
  getDate,
  localDateToUtcDate,
  newLocalDate,
  unixToLocalTime,
} from "../utils/time";

const DAY_MS = 1000 * 60 * 60 * 24;

// Bench instrumentation: one mark per document (unbounded marks would grow
// the performance timeline on every render).
let expensesRenderMarked = false;

export function ExpensesPage({
  title,
  store,
  includeBigExpenses = false,
  showPendingRecurrences = false,
}: {
  title: string;
  store: ExpenseStore;
  /** Merge the big expenses list into this page (settings toggle). */
  includeBigExpenses?: boolean;
  showPendingRecurrences?: boolean;
}) {
  if (!expensesRenderMarked) {
    expensesRenderMarked = true;
    performance.mark("expenses-render");
  }
  const vm = useViewMode();
  const [wallet, setWallet] = useState<Wallets.Wallet | null>(null);
  const [wallets, setWallets] = useState<Wallets.Wallet[]>([]);
  const [categories, setCategories] = useState<Categories.Category[]>([]);
  const [settings] = useState<Settings.Settings>(Settings.read());
  // The big expenses page never merges the regular list; only the expenses
  // page does, and only when the settings toggle is on.
  const mergeBig = includeBigExpenses && settings.includeBigExpenses;
  const [expenses, setExpenses] = useState<TaggedExpense[]>(store.readAll());
  const [bigExpenses, setBigExpenses] = useState<TaggedExpense[]>(
    mergeBig ? BigExpenses.readAll() : [],
  );
  const [searchString, setSearchString] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [maxAmount, setMaxAmount] = useState<number | null>(null);
  const [filterStartTime, setFilterStartTime] = useState<Date | null>(null);
  const [filterEndTime, setFilterEndTime] = useState<Date | null>(null);
  const [recurrenceChecked, setRecurrenceChecked] = useState(false);

  const allExpenses = useMemo<TaggedExpense[]>(() => {
    if (!mergeBig) return expenses;
    return [
      ...expenses,
      ...bigExpenses.map((expense) => ({ ...expense, big: true })),
    ];
  }, [expenses, bigExpenses, mergeBig]);

  const reload = useCallback(() => {
    setExpenses(store.readAll());
    if (mergeBig) setBigExpenses(BigExpenses.readAll());
  }, [store, mergeBig]);

  const minYear = useMemo(() => {
    if (!allExpenses.length) return undefined;
    let minTs = allExpenses[0].timestamp;
    for (let i = 1; i < allExpenses.length; i++) {
      if (allExpenses[i].timestamp < minTs) minTs = allExpenses[i].timestamp;
    }
    return new Date(minTs).getFullYear();
  }, [allExpenses]);

  const { isOpen, onOpen, onClose } = useDisclosure();

  const onRecurrenceDone = useCallback(() => {
    setRecurrenceChecked(true);
    reload();
  }, [reload]);

  useEffect(() => {
    performance.mark("opendb-start");
    const { categories, wallets } = openDb();
    performance.mark("opendb-end");
    setWallets(wallets);
    setCategories(categories);
  }, []);

  useEffect(() => {
    if (!wallets.length) return;
    if (settings.defaultViewMode) vm.setViewMode(settings.defaultViewMode);
    if (settings.defaultWallet) {
      const result = Wallets.readById(settings.defaultWallet);
      if (result) {
        setWallet(result);
        return;
      }
    }
    setWallet(wallets[0]);
  }, [wallets, settings, vm.setViewMode]);

  const walletId = wallet?.id;

  const filterEndExclusive = useMemo(
    () =>
      filterEndTime
        ? new Date(
            filterEndTime.getFullYear(),
            filterEndTime.getMonth(),
            filterEndTime.getDate() + 1,
          ).getTime()
        : undefined,
    [filterEndTime],
  );

  const displayData = useMemo<TaggedExpense[] | undefined>(() => {
    if (!allExpenses) {
      return;
    }
    if (vm.viewMode === ViewMode.Custom) {
      return store.filter(allExpenses, {
        startTime: filterStartTime?.getTime(),
        endTime: filterEndExclusive,
        walletId,
        categoryId: categoryId || undefined,
        maxAmount: maxAmount ?? undefined,
        searchString: searchString.trim() || undefined,
      });
    }
    if (!vm.timeRange) return;
    return store.readRange(
      allExpenses,
      vm.timeRange.startTime,
      vm.timeRange.endTime,
      walletId,
    );
  }, [
    vm.viewMode,
    vm.timeRange,
    walletId,
    allExpenses,
    store,
    filterStartTime,
    filterEndExclusive,
    categoryId,
    maxAmount,
    searchString,
  ]);

  const amountPerX = useMemo<{ name: string; amount: number } | null>(() => {
    if (!displayData || displayData.length === 0) {
      return null;
    }
    let total = 0;
    let minDay = 31;
    let maxDay = 1;
    let minMonth = 12;
    let maxMonth = 1;
    let minYear = 9999;
    let minTs = Number.POSITIVE_INFINITY;
    let maxTs = Number.NEGATIVE_INFINITY;
    for (const data of displayData) {
      total += data.amount;
      const localTime = unixToLocalTime(data.timestamp);
      minDay = Math.min(minDay, localTime.day);
      maxDay = Math.max(maxDay, localTime.day);
      minMonth = Math.min(minMonth, localTime.month);
      maxMonth = Math.max(maxMonth, localTime.month);
      minYear = Math.min(minYear, localTime.year);
      minTs = Math.min(minTs, data.timestamp);
      maxTs = Math.max(maxTs, data.timestamp);
    }
    let divide = 0;
    let name = "";
    const currentDate = genLocalTime();
    switch (vm.viewMode) {
      case ViewMode.Today: {
        return null;
      }
      case ViewMode.Daily: {
        name = "day";
        if (currentDate.year === vm.year && currentDate.month === vm.month) {
          divide = currentDate.day;
        } else {
          divide = maxDay - minDay + 1;
        }
        break;
      }
      case ViewMode.Monthly: {
        name = "month";
        if (currentDate.year === vm.year) {
          divide = currentDate.month - minMonth + 1;
        } else {
          divide = maxMonth - minMonth + 1;
        }
        break;
      }
      case ViewMode.Yearly: {
        name = "year";
        divide = currentDate.year - minYear + 1;
        break;
      }
      case ViewMode.Custom: {
        name = "day";
        const startDate = filterStartTime ?? new Date(minTs);
        const startDay = new Date(
          startDate.getFullYear(),
          startDate.getMonth(),
          startDate.getDate(),
        ).getTime();
        const endDate = filterEndTime ?? new Date(maxTs);
        const endDay = new Date(
          endDate.getFullYear(),
          endDate.getMonth(),
          endDate.getDate() + 1,
        ).getTime();
        divide = Math.round((endDay - startDay) / DAY_MS);
        break;
      }
      default: {
        return null;
      }
    }
    if (divide <= 0) {
      return null;
    }
    return { name: name, amount: Math.round((total / divide) * 100) / 100 };
  }, [
    displayData,
    vm.viewMode,
    vm.month,
    vm.year,
    filterStartTime,
    filterEndTime,
  ]);

  return (
    <PageLayout>
      {showPendingRecurrences &&
        !recurrenceChecked &&
        wallets.length > 0 &&
        categories.length > 0 && (
          <PendingRecurrences
            onDone={onRecurrenceDone}
            categories={categories}
            wallets={wallets}
          />
        )}
      {isOpen && wallet && (
        <AddRecordForm
          categories={categories}
          wallet={wallet}
          store={store}
          onSaved={reload}
          year={vm.year}
          month={vm.month}
          day={getDate()}
          isOpen={isOpen}
          onOpen={onOpen}
          onClose={onClose}
        />
      )}
      <div
        id="first-lane"
        className="flex-row-space no-space mb-sm flex-wrap flex-wrap-third"
      >
        <div className="flex-row-space gap-sm no-space">
          <LeftDrawer />
          {wallet && (
            <button type="button" className="btn btn-green" onClick={onOpen}>
              <BiPlus />
              Add
            </button>
          )}
        </div>
        <h2 className="page-title">{title}</h2>
        <div className="flex-row-space gap-sm no-space">
          <Dropdown
            trigger={
              <button type="button" className="btn">
                <BiCalendar />
                {vm.viewMode}
                <BiChevronDown />
              </button>
            }
          >
            <DropdownItem onClick={() => vm.setViewMode(ViewMode.Today)}>
              {ViewMode.Today}
            </DropdownItem>
            <DropdownItem onClick={() => vm.setViewMode(ViewMode.Daily)}>
              {ViewMode.Daily}
            </DropdownItem>
            <DropdownItem onClick={() => vm.setViewMode(ViewMode.Monthly)}>
              {ViewMode.Monthly}
            </DropdownItem>
            <DropdownItem onClick={() => vm.setViewMode(ViewMode.Yearly)}>
              {ViewMode.Yearly}
            </DropdownItem>
            <DropdownItem onClick={() => vm.setViewMode(ViewMode.Custom)}>
              {ViewMode.Custom}
            </DropdownItem>
          </Dropdown>

          <Dropdown
            align="right"
            trigger={
              <button type="button" className="btn">
                <BiWallet />
                {wallet ? wallet.name : "All"}
                <BiChevronDown />
              </button>
            }
          >
            <DropdownItem onClick={() => setWallet(null)}>All</DropdownItem>
            {wallets.map((w) => (
              <DropdownItem
                key={w.id}
                onClick={() => {
                  const result = Wallets.readById(w.id);
                  if (result) setWallet(result);
                }}
              >
                {w.name}
              </DropdownItem>
            ))}
          </Dropdown>
        </div>
      </div>
      <DateRangeControls {...vm} minYear={minYear} hideCustomDates>
        {vm.viewMode === ViewMode.Custom && (
          <>
            <input
              type="date"
              className="input"
              aria-label="From date"
              value={
                filterStartTime
                  ? localDateToUtcDate(filterStartTime)
                      .toISOString()
                      .slice(0, 10)
                  : ""
              }
              onChange={(event) => {
                setFilterStartTime(
                  event.target.value ? newLocalDate(event.target.value) : null,
                );
              }}
            />
            <input
              type="date"
              className="input"
              aria-label="To date"
              value={
                filterEndTime
                  ? localDateToUtcDate(filterEndTime).toISOString().slice(0, 10)
                  : ""
              }
              onChange={(event) => {
                setFilterEndTime(
                  event.target.value ? newLocalDate(event.target.value) : null,
                );
              }}
            />
            <input
              id="searchString"
              type="text"
              className="input"
              placeholder="Search description"
              value={searchString}
              onChange={(event) => {
                setSearchString(event.target.value);
              }}
            />
            <select
              className="input"
              value={categoryId}
              onChange={(event) => {
                setCategoryId(event.target.value);
              }}
            >
              <option value="">All categories</option>
              {categories.map((category) => (
                <option key={category.id} value={category.id}>
                  {category.name}
                </option>
              ))}
            </select>
            <input
              type="number"
              className="input"
              placeholder="Max amount"
              value={maxAmount ?? ""}
              onChange={(event) => {
                const val = event.target.value;
                setMaxAmount(val === "" ? null : Number.parseFloat(val));
              }}
            />
          </>
        )}
      </DateRangeControls>
      {displayData && (wallet || settings.displayCount) && (
        <>
          <div
            style={{
              margin: "0.5rem",
              height: "fit-content",
              display: "flex",
              justifyContent: "space-between",
            }}
          >
            <span style={{ margin: 0 }}>
              {wallet && (
                <>
                  {"Total: "}
                  {wallet.currency && `${wallet.currency} `}
                  {Math.round(
                    displayData.reduce((acc, cur) => acc + cur.amount, 0) * 100,
                  ) / 100}
                </>
              )}
              {settings.displayCount && (
                <>
                  {wallet ? " · " : ""}
                  {`Count: ${displayData.length}`}
                </>
              )}
            </span>
            {wallet && amountPerX && (
              <span style={{ margin: 0 }}>
                {`Per ${amountPerX.name}: `}
                {wallet.currency && `${wallet.currency} `}
                {amountPerX.amount}
              </span>
            )}
          </div>
          <hr />
        </>
      )}
      {(vm.viewMode === ViewMode.Today ||
        vm.viewMode === ViewMode.Daily ||
        vm.viewMode === ViewMode.Custom) &&
        displayData && (
          <DataTable
            displayData={displayData}
            categories={categories}
            wallet={wallet}
            wallets={wallets}
            store={store}
            bigStore={mergeBig ? BigExpenses : undefined}
            reload={reload}
            viewMode={vm.viewMode}
          />
        )}
      {(vm.viewMode === ViewMode.Monthly || vm.viewMode === ViewMode.Yearly) &&
        displayData && (
          <MonthlyYearlyTable
            isMonthly={vm.viewMode === ViewMode.Monthly}
            displayData={displayData}
            wallet={wallet}
          />
        )}
    </PageLayout>
  );
}
