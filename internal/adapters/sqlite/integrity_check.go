package sqlite

import (
	"context"
	"database/sql"
	"fmt"
)

// maxReportedForeignKeyViolations bounds the violations listed in one report;
// the count is always complete.
const maxReportedForeignKeyViolations = 100

// IntegrityReport is the application engine's own verdict on a database file
// (#762). Another SQLite build can evaluate an expression index such as
// unixepoch(created_at,'subsec') differently and report rows missing from the
// index that this engine wrote and reads consistently, so checks that decide a
// release use this report rather than a system sqlite3.
type IntegrityReport struct {
	Database                 string                `json:"database"`
	ReadOnly                 bool                  `json:"read_only"`
	OK                       bool                  `json:"ok"`
	IntegrityCheck           []string              `json:"integrity_check"`
	ForeignKeyViolationCount int                   `json:"foreign_key_violation_count"`
	ForeignKeyCheck          []ForeignKeyViolation `json:"foreign_key_check"`
}

// ForeignKeyViolation is one row of PRAGMA foreign_key_check. RowID is nil for
// a WITHOUT ROWID table.
type ForeignKeyViolation struct {
	Table           string `json:"table"`
	RowID           *int64 `json:"rowid"`
	Parent          string `json:"parent"`
	ForeignKeyIndex int64  `json:"foreign_key_index"`
}

// CheckIntegrity runs PRAGMA integrity_check and PRAGMA foreign_key_check on
// an existing database through the same read-only connection the diagnostics
// export uses: nothing is created, migrated, checkpointed or written. It
// returns an error only when the checks could not run; a damaged database is a
// report with OK false.
func CheckIntegrity(ctx context.Context, databasePath string) (IntegrityReport, error) {
	report := IntegrityReport{Database: databasePath, ReadOnly: true, IntegrityCheck: []string{}, ForeignKeyCheck: []ForeignKeyViolation{}}
	db, err := openDiagnosticDatabase(databasePath)
	if err != nil {
		return report, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return report, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return report, fmt.Errorf("integrity_check: %w", err)
	}
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			rows.Close()
			return report, fmt.Errorf("integrity_check: %w", err)
		}
		report.IntegrityCheck = append(report.IntegrityCheck, line)
	}
	if err := finishIntegrityRows(rows); err != nil {
		return report, fmt.Errorf("integrity_check: %w", err)
	}
	rows, err = tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return report, fmt.Errorf("foreign_key_check: %w", err)
	}
	for rows.Next() {
		var violation ForeignKeyViolation
		var rowID sql.NullInt64
		if err := rows.Scan(&violation.Table, &rowID, &violation.Parent, &violation.ForeignKeyIndex); err != nil {
			rows.Close()
			return report, fmt.Errorf("foreign_key_check: %w", err)
		}
		if rowID.Valid {
			violation.RowID = &rowID.Int64
		}
		report.ForeignKeyViolationCount++
		if len(report.ForeignKeyCheck) < maxReportedForeignKeyViolations {
			report.ForeignKeyCheck = append(report.ForeignKeyCheck, violation)
		}
	}
	if err := finishIntegrityRows(rows); err != nil {
		return report, fmt.Errorf("foreign_key_check: %w", err)
	}
	report.OK = len(report.IntegrityCheck) == 1 && report.IntegrityCheck[0] == "ok" && report.ForeignKeyViolationCount == 0
	return report, nil
}

func finishIntegrityRows(rows *sql.Rows) error {
	iterationErr := rows.Err()
	closeErr := rows.Close()
	if iterationErr != nil {
		return iterationErr
	}
	return closeErr
}
