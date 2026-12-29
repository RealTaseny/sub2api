// Command reconcile-batch-image verifies the frozen-balance reconciliation
// against DATABASE_URL before migration 255. It never runs startup migrations
// or changes balances. To release holds, use scripts/reconcile_batch_image_frozen_balance.sql.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"

	_ "github.com/lib/pq"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("set DATABASE_URL to the pre-255 PostgreSQL database")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := verify(ctx, dsn); err != nil {
		log.Fatal(err)
	}
}

// Match the pre-255 BatchImageBalanceHoldCommand with an actual charge of zero.
func releaseFingerprint(userID, keyID int64, batchID string, amount float64, requestHash string) string {
	raw := fmt.Sprintf("%d|%d|%s|%0.10f|0.0000000000", userID, keyID, strings.TrimSpace(batchID), amount)
	if hash := strings.TrimSpace(requestHash); hash != "" {
		raw += "|" + hash
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}

func verify(ctx context.Context, dsn string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var frozen int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE frozen_balance <> 0").Scan(&frozen); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `
		WITH ledger AS NOT MATERIALIZED (
			SELECT request_id, api_key_id, request_fingerprint FROM usage_billing_dedup
			UNION ALL
			SELECT request_id, api_key_id, request_fingerprint FROM usage_billing_dedup_archive
		), holds AS (
			SELECT DISTINCT substring(request_id FROM 18) AS batch_id, api_key_id
			FROM ledger WHERE starts_with(request_id, 'batch_image_hold:')
		)
		SELECT h.batch_id, h.api_key_id, j.user_id, coalesce(j.hold_amount, j.estimated_cost, 0),
		       coalesce(j.request_hash, ''), r.request_fingerprint
		FROM holds h
		LEFT JOIN batch_image_jobs j USING (batch_id, api_key_id)
		LEFT JOIN ledger r ON r.request_id = 'batch_image_release:' || h.batch_id AND r.api_key_id = h.api_key_id
		WHERE NOT EXISTS (SELECT FROM ledger c WHERE c.request_id = 'batch_image_capture:' || h.batch_id AND c.api_key_id = h.api_key_id)`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	var opened, verified, mismatches int
	for rows.Next() {
		var batchID, requestHash string
		var keyID int64
		var userID sql.NullInt64
		var amount float64
		var fingerprint sql.NullString
		if err := rows.Scan(&batchID, &keyID, &userID, &amount, &requestHash, &fingerprint); err != nil {
			return err
		}
		switch {
		case !fingerprint.Valid:
			log.Printf("unsettled hold batch=%q key=%d", batchID, keyID)
			opened++
		case !userID.Valid || fingerprint.String != releaseFingerprint(userID.Int64, keyID, batchID, amount, requestHash):
			log.Printf("release missing job or invalid fingerprint batch=%q key=%d", batchID, keyID)
			mismatches++
		default:
			verified++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	fmt.Printf("frozen_users=%d open_holds=%d verified_releases=%d mismatches=%d\n", frozen, opened, verified, mismatches)
	if frozen+opened+mismatches > 0 {
		return fmt.Errorf("reconciliation incomplete, inspect scripts/preflight_openai_siwc.sql")
	}
	return nil
}
