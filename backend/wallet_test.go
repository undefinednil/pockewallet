package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func ts(year int, month time.Month, day, hour int) int64 {
	return time.Date(year, month, day, hour, 0, 0, 0, time.UTC).UnixMilli()
}

func jsonReader(t *testing.T, v any) io.Reader {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(data)
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	left, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	right, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(left, right)
}

func expense(id string, amount float64, category, wallet string, timestamp int64, extra map[string]any) map[string]any {
	out := map[string]any{
		"id":         id,
		"amount":     amount,
		"categoryId": category,
		"walletId":   wallet,
		"timestamp":  timestamp,
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func authCookie(t *testing.T, app *testApp, sub string) *http.Cookie {
	t.Helper()
	return &http.Cookie{Name: cookieAccessToken, Value: app.oauth.accessToken(t, sub)}
}

func TestYearRange(t *testing.T) {
	cases := []struct {
		name    string
		year    int
		tz      int
		wantBeg int64
		wantEnd int64
	}{
		{"utc 2024", 2024, 0, ts(2024, time.January, 1, 0), ts(2025, time.January, 1, 0)},
		{"jst 2024", 2024, -540, ts(2024, time.January, 1, 0) - 9*3600*1000, ts(2025, time.January, 1, 0) - 9*3600*1000},
		{"west 2024", 2024, 480, ts(2024, time.January, 1, 0) + 8*3600*1000, ts(2025, time.January, 1, 0) + 8*3600*1000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end := yearRange(tc.year, tc.tz)
			if start != tc.wantBeg || end != tc.wantEnd {
				t.Fatalf("yearRange = (%d, %d), want (%d, %d)", start, end, tc.wantBeg, tc.wantEnd)
			}
		})
	}
}

func TestInvalidQueryParams(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	cookie := authCookie(t, app, "user-1")

	for _, path := range []string{
		"/wallet/info?tz=abc",
		"/wallet/expenses/pull?year=2024&tz=abc",
		"/wallet/expenses/pull?year=abc&tz=0",
	} {
		resp := app.request(t, http.MethodGet, path, nil, cookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", path, resp.StatusCode)
		}
	}

	resp := app.request(t, http.MethodGet, "/wallet/info?tz=-480", nil, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid tz status = %d, want 200", resp.StatusCode)
	}
}

func TestInfoGroupingByLocalYear(t *testing.T) {
	store, err := OpenStore(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	dec31utc := ts(2024, time.December, 31, 16)
	if err := store.PushExpenses(ctx, "u1", 2024, -540, []Expense{
		{ID: "a", Amount: 1, CategoryID: "c", WalletID: "w", Timestamp: ts(2024, time.June, 1, 0)},
		{ID: "b", Amount: 2, CategoryID: "c", WalletID: "w", Timestamp: dec31utc},
	}); err != nil {
		t.Fatal(err)
	}

	info, err := store.Info(ctx, "u1", -540)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.ExpenseYears) != 2 {
		t.Fatalf("jst years = %v, want 2024 and 2025", info.ExpenseYears)
	}
	if yi := info.ExpenseYears["2024"]; yi.LiveCount != 1 || yi.LatestLive == nil || *yi.LatestLive != ts(2024, time.June, 1, 0) {
		t.Fatalf("2024 entry = %+v", yi)
	}
	if yi := info.ExpenseYears["2025"]; yi.LiveCount != 1 || yi.LatestLive == nil || *yi.LatestLive != dec31utc {
		t.Fatalf("2025 entry = %+v", yi)
	}

	utc, err := store.Info(ctx, "u1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if keys := mapKeys(utc.ExpenseYears); !reflect.DeepEqual(keys, []string{"2024"}) {
		t.Fatalf("utc years = %v, want only 2024", keys)
	}
	if yi := utc.ExpenseYears["2024"]; yi.LiveCount != 2 {
		t.Fatalf("utc 2024 = %+v", yi)
	}
}

func mapKeys(m map[string]YearInfo) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestExpenseFlow(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	cookie := authCookie(t, app, "user-1")
	tz := -540

	push := func(year int, expenses []map[string]any) *http.Response {
		return app.request(t, http.MethodPost, "/api/wallet/expenses/push",
			jsonReader(t, map[string]any{"year": year, "tz": tz, "expenses": expenses}), cookie)
	}
	pull := func(year int, path string) ([]Expense, string) {
		t.Helper()
		resp := app.request(t, http.MethodGet, path+"?year="+strconv.Itoa(year)+"&tz="+strconv.Itoa(tz), nil, cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("pull status = %d", resp.StatusCode)
		}
		raw, _ := io.ReadAll(resp.Body)
		var decoded struct {
			Expenses []Expense `json:"expenses"`
		}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded.Expenses, string(raw)
	}
	info := func() WalletInfo {
		t.Helper()
		resp := app.request(t, http.MethodGet, "/api/wallet/info?tz="+strconv.Itoa(tz), nil, cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("info status = %d", resp.StatusCode)
		}
		var decoded WalletInfo
		if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}

	first := ts(2024, time.March, 10, 0)
	second := ts(2024, time.July, 1, 0)

	t.Run("push then pull", func(t *testing.T) {
		resp := push(2024, []map[string]any{
			expense("e1", 12.5, "c1", "w1", first, map[string]any{"description": "lunch"}),
			expense("e2", 3, "c2", "w1", second, map[string]any{"recurrenceId": "r1"}),
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("push status = %d", resp.StatusCode)
		}
		if body := decodeBody(t, resp); body["msg"] != "ok" {
			t.Fatalf("body = %v", body)
		}
		expenses, raw := pull(2024, "/api/wallet/expenses/pull")
		if len(expenses) != 2 {
			t.Fatalf("pulled %d expenses, want 2", len(expenses))
		}
		if expenses[0].ID != "e1" || expenses[0].Amount != 12.5 || expenses[0].Description != "lunch" {
			t.Fatalf("expense[0] = %+v", expenses[0])
		}
		if expenses[1].ID != "e2" || expenses[1].RecurrenceID != "r1" || expenses[1].Description != "" {
			t.Fatalf("expense[1] = %+v", expenses[1])
		}
		if strings.Count(raw, "recurrenceId") != 1 {
			t.Fatalf("recurrenceId must be omitted when empty: %s", raw)
		}
	})

	t.Run("info and backup", func(t *testing.T) {
		got := info()
		yi := got.ExpenseYears["2024"]
		if yi.LiveCount != 2 || yi.LatestLive == nil || *yi.LatestLive != second || yi.BackupCount != 0 || yi.LatestBackup != nil {
			t.Fatalf("info before backup = %+v", got)
		}
		resp := app.request(t, http.MethodPost, "/api/wallet/expenses/backup",
			jsonReader(t, map[string]any{"year": 2024, "tz": tz}), cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("backup status = %d", resp.StatusCode)
		}
		got = info()
		yi = got.ExpenseYears["2024"]
		if yi.BackupCount != 2 || yi.LatestBackup == nil || *yi.LatestBackup != second {
			t.Fatalf("info after backup = %+v", got)
		}
	})

	t.Run("push replaces only target year live rows", func(t *testing.T) {
		if resp := push(2025, []map[string]any{
			expense("e3", 7, "c1", "w1", ts(2025, time.February, 1, 0), nil),
		}); resp.StatusCode != http.StatusOK {
			t.Fatalf("push 2025 status = %d", resp.StatusCode)
		}
		replacement := ts(2024, time.August, 1, 0)
		if resp := push(2024, []map[string]any{
			expense("e9", 1, "c1", "w1", replacement, nil),
		}); resp.StatusCode != http.StatusOK {
			t.Fatalf("push replacement status = %d", resp.StatusCode)
		}
		expenses, _ := pull(2024, "/api/wallet/expenses/pull")
		if len(expenses) != 1 || expenses[0].ID != "e9" {
			t.Fatalf("2024 expenses = %+v", expenses)
		}
		expenses2025, _ := pull(2025, "/wallet/expenses/pull")
		if len(expenses2025) != 1 || expenses2025[0].ID != "e3" {
			t.Fatalf("2025 expenses = %+v", expenses2025)
		}
		got := info()
		if got.ExpenseYears["2024"].LiveCount != 1 {
			t.Fatalf("2024 live count = %+v", got.ExpenseYears["2024"])
		}
		if got.ExpenseYears["2024"].BackupCount != 2 {
			t.Fatalf("backup must be untouched by push: %+v", got.ExpenseYears["2024"])
		}
		if got.ExpenseYears["2025"].LiveCount != 1 {
			t.Fatalf("2025 live count = %+v", got.ExpenseYears["2025"])
		}
	})

	t.Run("inserts are not range filtered", func(t *testing.T) {
		outside := ts(2026, time.May, 1, 0)
		if resp := push(2024, []map[string]any{
			expense("e-out", 2, "c1", "w1", outside, nil),
		}); resp.StatusCode != http.StatusOK {
			t.Fatalf("push status = %d", resp.StatusCode)
		}
		expenses, _ := pull(2024, "/api/wallet/expenses/pull")
		for _, e := range expenses {
			if e.ID == "e-out" {
				t.Fatal("out-of-range expense must not be returned by pull")
			}
		}
		got := info()
		if got.ExpenseYears["2026"].LiveCount != 1 {
			t.Fatalf("out-of-range insert not visible in info: %+v", got.ExpenseYears)
		}
	})

	t.Run("missing expenses is 400", func(t *testing.T) {
		resp := app.request(t, http.MethodPost, "/api/wallet/expenses/push",
			jsonReader(t, map[string]any{"year": 2024, "tz": tz}), cookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", resp.StatusCode)
		}
		if body := decodeBody(t, resp); body["ok"] != false {
			t.Fatalf("body = %v", body)
		}
	})
}

func TestOtherDataFlow(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	cookie := authCookie(t, app, "user-1")

	t.Run("defaults when empty", func(t *testing.T) {
		resp := app.request(t, http.MethodGet, "/api/wallet/other/pull", nil, cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		var got map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"categories", "wallets", "recurrences", "synonyms", "exchanges"} {
			if arr, ok := got[key].([]any); !ok || len(arr) != 0 {
				t.Fatalf("%s = %v, want []", key, got[key])
			}
		}
		if desc, ok := got["recentDescriptions"].(map[string]any); !ok || len(desc) != 0 {
			t.Fatalf("recentDescriptions = %v, want {}", got["recentDescriptions"])
		}
		if got["settings"] != "" || got["memo"] != "" {
			t.Fatalf("settings/memo = %v/%v, want empty strings", got["settings"], got["memo"])
		}

		resp = app.request(t, http.MethodGet, "/api/wallet/info?tz=0", nil, cookie)
		body := decodeBody(t, resp)
		if body["hasOtherData"] != false || body["hasOtherBackup"] != false {
			t.Fatalf("info = %v", body)
		}
		if body["otherLiveTimestamp"] != nil || body["otherBackupTimestamp"] != nil {
			t.Fatalf("info = %v", body)
		}
	})

	t.Run("push pull backup roundtrip", func(t *testing.T) {
		payload := map[string]any{
			"categories":         []map[string]any{{"id": "c1", "name": "food"}},
			"wallets":            []map[string]any{{"id": "w1", "name": "cash"}},
			"recurrences":        []any{},
			"synonyms":           []any{},
			"exchanges":          []any{},
			"bigExpenses":        []map[string]any{{"id": "b1", "amount": 1200}},
			"recentDescriptions": map[string]any{"lunch": 3},
			"settings":           `{"currency":"JPY"}`,
			"timestamp":          int64(1750000000000),
			"memo":               "hello",
			"unknownClientField": []any{1, 2},
		}
		resp := app.request(t, http.MethodPost, "/api/wallet/other/push", jsonReader(t, payload), cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("push status = %d", resp.StatusCode)
		}
		if body := decodeBody(t, resp); body["msg"] != "ok" {
			t.Fatalf("body = %v", body)
		}

		resp = app.request(t, http.MethodGet, "/api/wallet/other/pull", nil, cookie)
		var got map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got["settings"] != `{"currency":"JPY"}` {
			t.Fatalf("settings = %v, want verbatim JSON string", got["settings"])
		}
		if got["memo"] != "hello" {
			t.Fatalf("memo = %v", got["memo"])
		}
		if !jsonEqual(t, got["categories"], payload["categories"]) {
			t.Fatalf("categories = %v", got["categories"])
		}
		if !jsonEqual(t, got["bigExpenses"], payload["bigExpenses"]) {
			t.Fatalf("bigExpenses = %v", got["bigExpenses"])
		}
		if !jsonEqual(t, got["recentDescriptions"], payload["recentDescriptions"]) {
			t.Fatalf("recentDescriptions = %v", got["recentDescriptions"])
		}
		if !jsonEqual(t, got["unknownClientField"], payload["unknownClientField"]) {
			t.Fatalf("unknownClientField = %v", got["unknownClientField"])
		}

		resp = app.request(t, http.MethodGet, "/api/wallet/info?tz=0", nil, cookie)
		body := decodeBody(t, resp)
		if body["hasOtherData"] != true || body["otherLiveTimestamp"] != float64(1750000000000) {
			t.Fatalf("info = %v", body)
		}
		if body["hasOtherBackup"] != false {
			t.Fatalf("backup should not exist yet: %v", body)
		}

		resp = app.request(t, http.MethodPost, "/api/wallet/other/backup", strings.NewReader(`{}`), cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("backup status = %d", resp.StatusCode)
		}
		resp = app.request(t, http.MethodGet, "/api/wallet/info?tz=0", nil, cookie)
		body = decodeBody(t, resp)
		if body["hasOtherBackup"] != true || body["otherBackupTimestamp"] != float64(1750000000000) {
			t.Fatalf("info after backup = %v", body)
		}
	})

	t.Run("validation", func(t *testing.T) {
		cases := []struct {
			name string
			body map[string]any
		}{
			{"missing timestamp", map[string]any{"settings": "{}"}},
			{"string timestamp", map[string]any{"settings": "{}", "timestamp": "123"}},
			{"null timestamp", map[string]any{"settings": "{}", "timestamp": nil}},
			{"missing settings", map[string]any{"timestamp": 1}},
			{"object settings", map[string]any{"settings": map[string]any{}, "timestamp": 1}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				resp := app.request(t, http.MethodPost, "/api/wallet/other/push", jsonReader(t, tc.body), cookie)
				if resp.StatusCode != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400", resp.StatusCode)
				}
				if body := decodeBody(t, resp); body["ok"] != false {
					t.Fatalf("body = %v", body)
				}
			})
		}
	})
}

func TestPrefixParity(t *testing.T) {
	app := newTestApp(t, t.TempDir())
	cookie := authCookie(t, app, "user-1")

	resp := app.request(t, http.MethodGet, "/check", nil, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bare /check status = %d, want 200", resp.StatusCode)
	}
	resp = app.request(t, http.MethodGet, "/wallet/info?tz=0", nil, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bare /wallet/info status = %d, want 200", resp.StatusCode)
	}
	resp = app.request(t, http.MethodGet, "/me", nil, cookie, &http.Cookie{Name: cookieUsername, Value: "bob"})
	body := decodeBody(t, resp)
	if body["sub"] != "user-1" || body["username"] != "bob" {
		t.Fatalf("bare /me = %v", body)
	}
	resp = app.request(t, http.MethodPost, "/wallet/other/backup", strings.NewReader(`{}`), cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bare /wallet/other/backup status = %d, want 200", resp.StatusCode)
	}
	resp = app.request(t, http.MethodGet, "/logout", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bare /logout status = %d, want 200", resp.StatusCode)
	}
}
