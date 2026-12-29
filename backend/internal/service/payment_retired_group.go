package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	retiredGroupRefund       = "retired_group"
	retiredGroupBalance      = "balance_comp"
	retiredGroupRefundAudit  = "ORDER_RETIRED_GROUP_REFUND_REQUESTED"
	retiredGroupBalanceAudit = "ORDER_RETIRED_GROUP_BALANCE_COMPENSATED"
)

// Only the original provider instance can establish that API refunds are
// unavailable. An ambiguous legacy binding or lookup failure is never proof.
func (s *PaymentService) compensateRetiredGroup(ctx context.Context, order *dbent.PaymentOrder) bool {
	if s.configService == nil || s.configService.settingRepo == nil {
		return false
	}
	enabled, err := s.configService.settingRepo.GetValue(ctx, SettingRetiredGroupBalanceCompensation)
	if err != nil || enabled != "true" {
		return false
	}
	instance, err := s.getRefundOrderProviderInstance(ctx, order)
	return err == nil && instance != nil && !instance.RefundEnabled
}

// Recovered orders may predate subscription_group_id. Resolve them the same
// way as migration 255, treating a missing or deleted target as retired.
func (s *PaymentService) subscriptionTarget(ctx context.Context, order *dbent.PaymentOrder) (*Group, error) {
	var gid int64
	switch {
	case order.SubscriptionGroupID != nil:
		gid = *order.SubscriptionGroupID
	case order.PlanID != nil:
		plan, err := s.entClient.SubscriptionPlan.Get(ctx, *order.PlanID)
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		gid = plan.GroupID
	default:
		return nil, nil
	}
	g, err := s.groupRepo.GetByID(ctx, gid)
	if errors.Is(err, ErrGroupNotFound) || dbent.IsNotFound(err) {
		return nil, nil
	}
	return g, err
}

func isRetiredGroupRefund(o *dbent.PaymentOrder) bool {
	return o != nil && o.OrderType == payment.OrderTypeSubscription && psStringValue(o.RefundRequestedBy) == retiredGroupRefund
}

// A single transaction chooses either the original channel refund queue or
// USD compensation. The latter locks ledger -> user -> order, in migration
// order. If the lease has changed, the entire ledger and balance update roll back.
func (s *PaymentService) settleRetiredGroup(ctx context.Context, o *dbent.PaymentOrder, lease *paymentFulfillmentLease) error {
	if lease == nil || !isValidProviderAmount(o.PayAmount) {
		return errors.New("invalid paid subscription order or missing fulfillment lease")
	}
	compensate := s.compensateRetiredGroup(ctx, o)
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return fmt.Errorf("start retired group settlement: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now()
	action := retiredGroupRefundAudit
	detail := fmt.Sprintf(`{"amount":%v,"currency":%q}`, o.PayAmount, PaymentOrderCurrency(o))
	// The conditional UPDATE takes the order row lock. No other fulfillment,
	// refund, or compensation may win this lease once it succeeds.
	update := tx.PaymentOrder.Update().Where(
		paymentorder.IDEQ(o.ID), paymentorder.StatusEQ(OrderStatusRecharging),
		paymentorder.UpdatedAtEQ(lease.version), paymentorder.OrderTypeEQ(payment.OrderTypeSubscription),
		paymentorder.RefundRequestedAtIsNil(), paymentorder.RefundAtIsNil(),
	)
	if compensate {
		if err := creditRetiredGroupBalance(ctx, tx.Client(), o); err != nil {
			return err
		}
		action = retiredGroupBalanceAudit
		detail = fmt.Sprintf(`{"amount":%v,"currency":"USD"}`, o.Amount)
		update.SetStatus(OrderStatusRefunded).SetRefundRequestedBy(retiredGroupBalance).
			SetRefundReason("Retired subscription group: credited user balance in USD").
			SetRefundAmount(o.Amount).SetRefundAt(now)
	} else {
		update.SetStatus(OrderStatusRefundRequested).SetRefundRequestedBy(retiredGroupRefund).
			SetRefundRequestReason("Retired subscription group: refund full amount via original payment channel").
			SetRefundAmount(o.PayAmount).SetRefundRequestedAt(now)
	}
	changed, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("record retired order settlement: %w", err)
	}
	if changed != 1 {
		return infraerrors.Conflict("CONFLICT", "order was already settled or fulfillment lease was lost")
	}

	// A failed fulfillment may already have committed the subscription before
	// cache invalidation failed. Do not both grant the entitlement and refund it.
	assigned, err := hasPaymentSubscriptionAssignmentAudit(ctx, tx.Client(), o.ID)
	if err != nil {
		return err
	}
	if assigned {
		return errors.New("subscription already assigned before group retirement")
	}

	if _, err := tx.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(o.ID, 10)).
		SetAction(action).SetDetail(detail).SetOperator("system").Save(ctx); err != nil {
		return fmt.Errorf("audit retired order settlement: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit retired order settlement: %w", err)
	}
	if compensate {
		s.invalidateRefundBalanceCache(context.WithoutCancel(ctx), o.UserID)
	} else {
		slog.Warn("retired subscription group payment requires original-channel refund",
			"order_id", o.ID, "amount", o.PayAmount, "currency", PaymentOrderCurrency(o))
	}
	return nil
}

func creditRetiredGroupBalance(ctx context.Context, client *dbent.Client, o *dbent.PaymentOrder) error {
	if !isValidProviderAmount(o.Amount) {
		return errors.New("invalid USD subscription face value")
	}
	// This is an order-level operation; it has no associated API key.
	key := fmt.Sprintf("retired_order_balance_comp:%d", o.ID)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%d|USD|%.2f", key, o.UserID, o.Amount))))
	result, err := client.ExecContext(ctx, `
        INSERT INTO usage_billing_dedup (request_id, api_key_id, request_fingerprint)
        SELECT $1, 0, $2
        WHERE NOT EXISTS (
            SELECT 1 FROM usage_billing_dedup_archive WHERE request_id = $1 AND api_key_id = 0
        )
        ON CONFLICT (request_id, api_key_id) DO NOTHING`, key, fingerprint)
	if err != nil {
		return fmt.Errorf("claim retired order compensation: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("retired order compensation already recorded")
	}

	// PayAmount includes FX and fees in the payment currency. Only Amount is USD.
	count, err := client.User.Update().Where(user.IDEQ(o.UserID), user.DeletedAtIsNil()).AddBalance(o.Amount).Save(ctx)
	if err != nil {
		return fmt.Errorf("credit retired order compensation: %w", err)
	}
	if count != 1 {
		return errors.New("retired order compensation user not found")
	}
	return nil
}
