// Does:  Merges held signals into a stored hit, for a re-sighting and for a signal held outside a sighting, and derives severity in SQL.
// Holds: A signal name is held at most once per hit, so a merge repeated after a crash never adds its points twice.

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ul0gic/ctsnare/internal/domain"
)

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Does:  Returns the thresholds and names of domain.SeverityFor as the bound arguments a statement's severity CASE reads.
func severityArgs() []any {
	return []any{
		domain.HighFrom, string(domain.SeverityHigh),
		domain.MedFrom, string(domain.SeverityMed),
		domain.LowFrom, string(domain.SeverityLow),
	}
}

// Does:  Keeps the entries of at least 1 point, the first of each signal name, in order.
func normalizeHeld(held []domain.SignalPoint) []domain.SignalPoint {
	out := make([]domain.SignalPoint, 0, len(held))
	for _, p := range held {
		if p.Points < 1 || heldIndex(out, p.Signal) >= 0 {
			continue
		}
		out = append(out, p)
	}
	return out
}

func heldIndex(held []domain.SignalPoint, signal string) int {
	for i, p := range held {
		if p.Signal == signal {
			return i
		}
	}
	return -1
}

func heldSum(held []domain.SignalPoint) int {
	sum := 0
	for _, p := range held {
		sum += p.Points
	}
	return sum
}

func marshalHeld(held []domain.SignalPoint) (string, error) {
	if held == nil {
		held = []domain.SignalPoint{}
	}
	b, err := json.Marshal(held)
	if err != nil {
		return "", fmt.Errorf("marshaling held signals: %w", err)
	}
	return string(b), nil
}

const mergeHeldSQL = `UPDATE hits SET held_signals = ?1, held_points = held_points + ?2, score = score + ?2,
	severity = CASE WHEN score + ?2 >= ?4 THEN ?5 WHEN score + ?2 >= ?6 THEN ?7 WHEN score + ?2 >= ?8 THEN ?9 ELSE '' END
	WHERE domain = ?3`

// Does:  Appends to the stored hit each entry whose signal name it does not hold yet, adding the points to held_points and score.
// Holds: Runs only inside a transaction that already holds the write lock, so the read and the write see one row state.
func mergeHeld(ctx context.Context, q querier, domainName string, held []domain.SignalPoint) (added bool, err error) {
	held = normalizeHeld(held)
	if len(held) == 0 {
		return false, nil
	}
	var storedJSON string
	err = q.QueryRowContext(ctx, `SELECT held_signals FROM hits WHERE domain = ?`, domainName).Scan(&storedJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("reading held signals of %s: %w", domainName, err)
	}
	var stored []domain.SignalPoint
	if err = json.Unmarshal([]byte(storedJSON), &stored); err != nil {
		return false, fmt.Errorf("unmarshaling held signals of %s: %w", domainName, err)
	}
	points := 0
	for _, p := range held {
		if heldIndex(stored, p.Signal) >= 0 {
			continue
		}
		stored = append(stored, p)
		points += p.Points
	}
	if points == 0 {
		return false, nil
	}
	merged, err := marshalHeld(stored)
	if err != nil {
		return false, err
	}
	args := append([]any{merged, points, domainName}, severityArgs()...)
	if _, err = q.ExecContext(ctx, mergeHeldSQL, args...); err != nil {
		return false, fmt.Errorf("holding signals on %s: %w", domainName, err)
	}
	return true, nil
}

func (d *DB) HoldSignal(ctx context.Context, domainName string, held domain.SignalPoint) (added bool, err error) {
	if held.Points < 1 {
		return false, nil
	}
	err = immediate(ctx, d.db, func(conn *sql.Conn) error {
		added, err = mergeHeld(ctx, conn, domainName, []domain.SignalPoint{held})
		return err
	})
	if err != nil {
		return false, err
	}
	return added, nil
}
