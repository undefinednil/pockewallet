package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleWalletInfo(w http.ResponseWriter, r *http.Request) {
	tz, ok := queryInt(r, "tz", 0)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid tz")
		return
	}
	info, err := s.store.Info(r.Context(), userIDFrom(r.Context()), tz)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleExpensesPull(w http.ResponseWriter, r *http.Request) {
	year, ok := queryInt(r, "year", 0)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid year")
		return
	}
	tz, ok := queryInt(r, "tz", 0)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid tz")
		return
	}
	expenses, err := s.store.PullExpenses(r.Context(), userIDFrom(r.Context()), year, tz)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Expenses []Expense `json:"expenses"`
	}{Expenses: expenses})
}

func (s *Server) handleExpensesPush(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Year     int        `json:"year"`
		Tz       int        `json:"tz"`
		Expenses *[]Expense `json:"expenses"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	if body.Expenses == nil {
		writeError(w, http.StatusBadRequest, "missing expenses")
		return
	}
	if err := s.store.PushExpenses(r.Context(), userIDFrom(r.Context()), body.Year, body.Tz, *body.Expenses); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeMsg(w, http.StatusOK, "ok")
}

func (s *Server) handleExpensesBackup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Year int `json:"year"`
		Tz   int `json:"tz"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := s.store.BackupExpenses(r.Context(), userIDFrom(r.Context()), body.Year, body.Tz); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeMsg(w, http.StatusOK, "ok")
}

func (s *Server) handleOtherPull(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.PullOther(r.Context(), userIDFrom(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRaw(w, http.StatusOK, data)
}

func (s *Server) handleOtherPush(w http.ResponseWriter, r *http.Request) {
	var fields map[string]json.RawMessage
	if err := decodeJSON(r, &fields); err != nil {
		writeDecodeError(w, err)
		return
	}
	timestampRaw, ok := fields["timestamp"]
	if !ok || !isJSONNumber(timestampRaw) {
		writeError(w, http.StatusBadRequest, "invalid timestamp")
		return
	}
	var timestamp float64
	if err := json.Unmarshal(timestampRaw, &timestamp); err != nil {
		writeError(w, http.StatusBadRequest, "invalid timestamp")
		return
	}
	settingsRaw, ok := fields["settings"]
	if !ok || !isJSONString(settingsRaw) {
		writeError(w, http.StatusBadRequest, "invalid settings")
		return
	}
	delete(fields, "timestamp")
	data, err := json.Marshal(fields)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.PushOther(r.Context(), userIDFrom(r.Context()), data, int64(timestamp)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeMsg(w, http.StatusOK, "ok")
}

func (s *Server) handleOtherBackup(w http.ResponseWriter, r *http.Request) {
	if err := s.store.BackupOther(r.Context(), userIDFrom(r.Context())); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeMsg(w, http.StatusOK, "ok")
}

// queryInt parses an integer query parameter. It returns the fallback when
// the parameter is absent, and ok=false when a present value is not a number:
// silently defaulting could bucket data into the wrong year or timezone.
func queryInt(r *http.Request, key string, fallback int) (value int, ok bool) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, true
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return fallback, false
	}
	return parsed, true
}

func isJSONNumber(raw json.RawMessage) bool {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return false
	}
	return text[0] == '-' || (text[0] >= '0' && text[0] <= '9')
}

func isJSONString(raw json.RawMessage) bool {
	text := strings.TrimSpace(string(raw))
	return len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"'
}
