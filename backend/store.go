package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "github.com/glebarez/go-sqlite"
)

const (
	tagLive   = "live"
	tagBackup = "backup"
)

type Expense struct {
	ID           string  `json:"id"`
	Amount       float64 `json:"amount"`
	Description  string  `json:"description"`
	CategoryID   string  `json:"categoryId"`
	WalletID     string  `json:"walletId"`
	Timestamp    int64   `json:"timestamp"`
	RecurrenceID string  `json:"recurrenceId,omitempty"`
}

type YearInfo struct {
	LiveCount    int64  `json:"liveCount"`
	BackupCount  int64  `json:"backupCount"`
	LatestLive   *int64 `json:"latestLive"`
	LatestBackup *int64 `json:"latestBackup"`
}

type WalletInfo struct {
	ExpenseYears         map[string]YearInfo `json:"expenseYears"`
	HasOtherData         bool                `json:"hasOtherData"`
	HasOtherBackup       bool                `json:"hasOtherBackup"`
	OtherLiveTimestamp   *int64              `json:"otherLiveTimestamp"`
	OtherBackupTimestamp *int64              `json:"otherBackupTimestamp"`
}

type Store struct {
	db *sql.DB
}

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS expenses (
		user_id TEXT NOT NULL,
		id TEXT NOT NULL,
		amount REAL NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		category_id TEXT NOT NULL,
		wallet_id TEXT NOT NULL,
		timestamp INTEGER NOT NULL,
		recurrence_id TEXT NOT NULL DEFAULT '',
		tag TEXT NOT NULL,
		PRIMARY KEY (user_id, id, tag)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_expenses_lookup ON expenses(user_id, tag, timestamp)`,
	`CREATE TABLE IF NOT EXISTS other_data (
		user_id TEXT NOT NULL,
		tag TEXT NOT NULL,
		data TEXT NOT NULL,
		timestamp INTEGER NOT NULL,
		PRIMARY KEY (user_id, tag)
	)`,
}

func OpenStore(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create sqlite directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	for _, pragma := range []string{"PRAGMA journal_mode=WAL;", "PRAGMA busy_timeout=5000;"} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	for _, stmt := range schemaStatements {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("apply schema: %w", err)
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func yearRange(year, tz int) (int64, int64) {
	offset := int64(tz) * 60000
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli() + offset
	end := time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli() + offset
	return start, end
}

func (s *Store) Info(ctx context.Context, userID string, tz int) (*WalletInfo, error) {
	info := &WalletInfo{ExpenseYears: map[string]YearInfo{}}
	rows, err := s.db.QueryContext(ctx, `
		SELECT CAST(strftime('%Y', (timestamp / 1000 - ? * 60), 'unixepoch') AS INTEGER) AS year,
		       tag, COUNT(*), MAX(timestamp)
		FROM expenses
		WHERE user_id = ?
		GROUP BY year, tag`, tz, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var year int
		var tag string
		var count, latest int64
		if err := rows.Scan(&year, &tag, &count, &latest); err != nil {
			return nil, err
		}
		key := strconv.Itoa(year)
		yi := info.ExpenseYears[key]
		switch tag {
		case tagLive:
			yi.LiveCount = count
			yi.LatestLive = &latest
		case tagBackup:
			yi.BackupCount = count
			yi.LatestBackup = &latest
		}
		info.ExpenseYears[key] = yi
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	otherRows, err := s.db.QueryContext(ctx, `SELECT tag, timestamp FROM other_data WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer otherRows.Close()
	for otherRows.Next() {
		var tag string
		var timestamp int64
		if err := otherRows.Scan(&tag, &timestamp); err != nil {
			return nil, err
		}
		switch tag {
		case tagLive:
			info.HasOtherData = true
			info.OtherLiveTimestamp = &timestamp
		case tagBackup:
			info.HasOtherBackup = true
			info.OtherBackupTimestamp = &timestamp
		}
	}
	return info, otherRows.Err()
}

func (s *Store) PullExpenses(ctx context.Context, userID string, year, tz int) ([]Expense, error) {
	start, end := yearRange(year, tz)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, amount, description, category_id, wallet_id, timestamp, recurrence_id
		FROM expenses
		WHERE user_id = ? AND tag = ? AND timestamp >= ? AND timestamp < ?
		ORDER BY timestamp ASC, id ASC`, userID, tagLive, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	expenses := make([]Expense, 0)
	for rows.Next() {
		var e Expense
		if err := rows.Scan(&e.ID, &e.Amount, &e.Description, &e.CategoryID, &e.WalletID, &e.Timestamp, &e.RecurrenceID); err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	return expenses, rows.Err()
}

func (s *Store) PushExpenses(ctx context.Context, userID string, year, tz int, expenses []Expense) error {
	start, end := yearRange(year, tz)
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM expenses
			WHERE user_id = ? AND tag = ? AND timestamp >= ? AND timestamp < ?`,
			userID, tagLive, start, end); err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx, `
			INSERT OR REPLACE INTO expenses
				(user_id, id, amount, description, category_id, wallet_id, timestamp, recurrence_id, tag)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, e := range expenses {
			if _, err := stmt.ExecContext(ctx, userID, e.ID, e.Amount, e.Description, e.CategoryID, e.WalletID, e.Timestamp, e.RecurrenceID, tagLive); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) BackupExpenses(ctx context.Context, userID string, year, tz int) error {
	start, end := yearRange(year, tz)
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM expenses
			WHERE user_id = ? AND tag = ? AND timestamp >= ? AND timestamp < ?`,
			userID, tagBackup, start, end); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT OR REPLACE INTO expenses
				(user_id, id, amount, description, category_id, wallet_id, timestamp, recurrence_id, tag)
			SELECT user_id, id, amount, description, category_id, wallet_id, timestamp, recurrence_id, ?
			FROM expenses
			WHERE user_id = ? AND tag = ? AND timestamp >= ? AND timestamp < ?`,
			tagBackup, userID, tagLive, start, end)
		return err
	})
}

func (s *Store) PullOther(ctx context.Context, userID string) (json.RawMessage, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM other_data WHERE user_id = ? AND tag = ?`, userID, tagLive).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultOtherData(), nil
	}
	if err != nil {
		return nil, err
	}
	return normalizeOtherData(json.RawMessage(data))
}

func (s *Store) PushOther(ctx context.Context, userID string, data json.RawMessage, timestamp int64) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO other_data (user_id, tag, data, timestamp) VALUES (?, ?, ?, ?)`,
		userID, tagLive, string(data), timestamp)
	return err
}

func (s *Store) BackupOther(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO other_data (user_id, tag, data, timestamp)
		SELECT user_id, ?, data, timestamp FROM other_data WHERE user_id = ? AND tag = ?`,
		tagBackup, userID, tagLive)
	return err
}

func defaultOtherData() json.RawMessage {
	return json.RawMessage(`{"categories":[],"wallets":[],"recurrences":[],"synonyms":[],"exchanges":[],"recentDescriptions":{},"settings":"","memo":""}`)
}

func normalizeOtherData(raw json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("stored other data is invalid: %w", err)
	}
	for _, key := range []string{"categories", "wallets", "recurrences", "synonyms", "exchanges"} {
		if _, ok := fields[key]; !ok {
			fields[key] = json.RawMessage(`[]`)
		}
	}
	if _, ok := fields["recentDescriptions"]; !ok {
		fields["recentDescriptions"] = json.RawMessage(`{}`)
	}
	for _, key := range []string{"settings", "memo"} {
		if _, ok := fields[key]; !ok {
			fields[key] = json.RawMessage(`""`)
		}
	}
	return json.Marshal(fields)
}

func (s *Store) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
