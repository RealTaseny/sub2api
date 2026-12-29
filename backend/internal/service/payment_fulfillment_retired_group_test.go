package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

type retiredProviderConfig struct {
	payment.LoadBalancer
	url string
}

func (c retiredProviderConfig) GetInstanceConfig(context.Context, int64) (map[string]string, error) {
	return map[string]string{"pid": "42", "pkey": "test", "apiBase": c.url, "notifyUrl": "https://site.invalid/notify", "returnUrl": "https://site.invalid/return"}, nil
}

func retiredOrderFixture(t *testing.T, client *dbent.Client, status string, refund, compensate bool) (*PaymentService, *dbent.PaymentOrder, *payment.PaymentNotification) {
	t.Helper()
	ctx := t.Context()
	u, err := client.User.Create().SetEmail("deposit@example.invalid").SetUsername("retired").SetPasswordHash("hash").SetBalance(2).Save(ctx)
	require.NoError(t, err)
	inst, err := client.PaymentProviderInstance.Create().SetProviderKey(payment.TypeEasyPay).
		SetName("test").SetConfig("{}").SetEnabled(true).SetRefundEnabled(refund).SetSupportedTypes("wxpay").Save(ctx)
	require.NoError(t, err)
	o, err := client.PaymentOrder.Create().
		SetUserID(u.ID).SetUserEmail(u.Email).SetUserName(u.Username).
		SetAmount(9.99).SetPayAmount(73.22).SetFeeRate(1.25).
		SetRechargeCode("late").SetOutTradeNo("late-payment").
		SetPaymentType(payment.TypeWxpay).SetPaymentTradeNo("").
		SetOrderType(payment.OrderTypeSubscription).SetSubscriptionDays(30).SetSubscriptionGroupID(7).
		SetStatus(status).SetExpiresAt(time.Now().Add(-time.Hour)).
		SetClientIP("127.0.0.1").SetSrcHost("site.invalid").
		SetProviderInstanceID(strconv.FormatInt(inst.ID, 10)).Save(ctx)
	require.NoError(t, err)
	// The narrow ledger and its archive are SQL migrations, not Ent entities.
	for _, table := range []string{"usage_billing_dedup", "usage_billing_dedup_archive"} {
		_, err = client.ExecContext(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			request_id text, api_key_id bigint, request_fingerprint text, PRIMARY KEY (request_id,api_key_id)
		)`, table))
		require.NoError(t, err)
	}
	group := &Group{ID: 7, Platform: "retired", Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription}
	svc := &PaymentService{entClient: client, groupRepo: &subscriptionGroupRepoStub{group: group},
		configService: NewPaymentConfigService(client, &paymentConfigSettingRepoStub{
			values: map[string]string{SettingRetiredGroupBalanceCompensation: strconv.FormatBool(compensate)},
		}, nil)}
	return svc, o, &payment.PaymentNotification{OrderID: o.OutTradeNo, TradeNo: "late-trade", Amount: 73.22, Status: payment.NotificationStatusSuccess}
}

func verifyRetiredGroupSettlement(t *testing.T, client *dbent.Client, status string, refund, compensate bool) {
	t.Helper()
	ctx := t.Context()
	svc, o, event := retiredOrderFixture(t, client, status, refund, compensate)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.FormValue("out_trade_no") != o.OutTradeNo || r.FormValue("money") != "73.22" {
			t.Errorf("unexpected gateway refund %s %s", r.FormValue("out_trade_no"), r.FormValue("money"))
		}
		_, _ = w.Write([]byte(`{"code":1}`))
	}))
	t.Cleanup(upstream.Close)
	svc.loadBalancer = retiredProviderConfig{url: upstream.URL}
	if status == OrderStatusCancelled {
		svc.groupRepo = &subscriptionGroupRepoStub{group: &Group{ID: 7, Platform: PlatformOpenAI, Status: "inactive"}}
	}

	start := make(chan struct{})
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() {
			<-start
			errs <- svc.HandlePaymentNotification(ctx, event, payment.TypeEasyPay)
		}()
	}
	close(start)
	for range cap(errs) {
		require.NoError(t, <-errs)
	}

	reloaded, err := client.PaymentOrder.Get(ctx, o.ID)
	require.NoError(t, err)
	require.Zero(t, calls.Load())
	action := retiredGroupRefundAudit
	wantBalance := 2.0
	if !refund && compensate {
		action = retiredGroupBalanceAudit
		wantBalance += 9.99
		require.Equal(t, OrderStatusRefunded, reloaded.Status)
		require.Equal(t, 9.99, reloaded.RefundAmount)
		require.NotNil(t, reloaded.RefundAt)
		_, _, err = svc.PrepareRefund(ctx, o.ID, 73.22, "again", true, false)
		require.Error(t, err)
		_, err = svc.ExecuteRefund(ctx, &RefundPlan{OrderID: o.ID, Order: reloaded, GatewayAmount: 73.22, RefundAmount: 73.22})
		require.Error(t, err)
		require.Zero(t, calls.Load())
	} else {
		require.Equal(t, OrderStatusRefundRequested, reloaded.Status)
		require.NotNil(t, reloaded.RefundRequestedAt)
		require.Equal(t, 73.22, reloaded.RefundAmount)
		if refund {
			plan, _, err := svc.PrepareRefund(ctx, o.ID, 73.22, "", false, true)
			require.NoError(t, err)
			require.Equal(t, payment.DeductionTypeNone, plan.DeductionType)
			require.Equal(t, 73.22, plan.GatewayAmount)
			result, err := svc.ExecuteRefund(ctx, plan)
			require.NoError(t, err)
			require.True(t, result.Success)
			_, err = svc.ExecuteRefund(ctx, plan)
			require.Error(t, err)
			require.EqualValues(t, 1, calls.Load())
		}
	}
	require.NoError(t, svc.HandlePaymentNotification(ctx, event, payment.TypeEasyPay))
	u, err := client.User.Get(ctx, o.UserID)
	require.NoError(t, err)
	require.InDelta(t, wantBalance, u.Balance, 1e-8)
	audits, err := client.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(strconv.FormatInt(o.ID, 10)),
		paymentauditlog.ActionIn(retiredGroupRefundAudit, retiredGroupBalanceAudit)).All(ctx)
	require.NoError(t, err)
	require.Len(t, audits, 1)
	require.Equal(t, action, audits[0].Action)
	if action == retiredGroupBalanceAudit {
		require.JSONEq(t, `{"amount":9.99,"currency":"USD"}`, audits[0].Detail)
	} else {
		require.JSONEq(t, `{"amount":73.22,"currency":"CNY"}`, audits[0].Detail)
	}
	rows, err := client.QueryContext(ctx, "SELECT count(*) FROM usage_billing_dedup WHERE request_id=$1", fmt.Sprintf("retired_order_balance_comp:%d", o.ID))
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	require.True(t, rows.Next())
	var claims int
	require.NoError(t, rows.Scan(&claims))
	require.Equal(t, action == retiredGroupBalanceAudit, claims == 1)
	require.LessOrEqual(t, claims, 1)
}

func TestRetiredGroupPayment(t *testing.T) {
	for _, status := range []string{OrderStatusCancelled, OrderStatusExpired} {
		for _, mode := range []struct {
			name               string
			refund, compensate bool
		}{
			{"manual queue", false, false},
			{"original channel preferred", true, true},
			{"USD compensation", false, true},
		} {
			t.Run(status+"/"+mode.name, func(t *testing.T) {
				verifyRetiredGroupSettlement(t, newPaymentConfigServiceTestClient(t), status, mode.refund, mode.compensate)
			})
		}
	}
}

func TestRetiredGroupCompensationCrashRecovery(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	svc, o, event := retiredOrderFixture(t, client, OrderStatusExpired, false, true)
	_, err := client.ExecContext(ctx, `CREATE TRIGGER fail_compensation BEFORE INSERT ON payment_audit_logs
		WHEN new.action='ORDER_RETIRED_GROUP_BALANCE_COMPENSATED'
		BEGIN SELECT RAISE(ABORT, 'simulated audit failure'); END`)
	require.NoError(t, err)
	require.ErrorContains(t, svc.HandlePaymentNotification(ctx, event, payment.TypeEasyPay), "simulated audit failure")
	u, err := client.User.Get(ctx, o.UserID)
	require.NoError(t, err)
	require.Equal(t, 2.0, u.Balance)
	_, err = client.ExecContext(ctx, "DROP TRIGGER fail_compensation")
	require.NoError(t, err)
	require.NoError(t, svc.HandlePaymentNotification(ctx, event, payment.TypeEasyPay))
	u, err = client.User.Get(ctx, o.UserID)
	require.NoError(t, err)
	require.InDelta(t, 11.99, u.Balance, 1e-8)
}

type retiredGroupUsers struct{ UserRepository }

func (retiredGroupUsers) GetByID(context.Context, int64) (*User, error) { return &User{ID: 42}, nil }

type retiredGroupKeys struct{ APIKeyRepository }

func (retiredGroupKeys) GetByID(context.Context, int64) (*APIKey, error) {
	return &APIKey{ID: 1, UserID: 42}, nil
}

type retiredGroupDefaultAssigner struct {
	svc   *SubscriptionService
	err   error
	calls int
}

func (a *retiredGroupDefaultAssigner) AssignOrExtendSubscription(ctx context.Context, input *AssignSubscriptionInput) (*UserSubscription, bool, error) {
	sub, extended, err := a.svc.AssignOrExtendSubscription(ctx, input)
	a.err = err
	a.calls++
	return sub, extended, err
}

func TestRetiredGroupCannotGrantOrBind(t *testing.T) {
	ctx := t.Context()
	for _, group := range []*Group{
		{ID: 7, Platform: "other", Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription},
		{ID: 7, Platform: PlatformOpenAI, Status: "inactive", SubscriptionType: SubscriptionTypeSubscription},
	} {
		repo := &subscriptionGroupRepoStub{group: group}
		sub := &SubscriptionService{groupRepo: repo}
		input := &AssignSubscriptionInput{GroupID: group.ID, UserID: 42, ValidityDays: 7}
		_, _, err := sub.AssignOrExtendSubscription(ctx, input)
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		_, err = sub.AssignSubscription(ctx, input)
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		assigner := &retiredGroupDefaultAssigner{svc: sub}
		auth := &AuthService{defaultSubAssigner: assigner, settingService: &SettingService{}}
		auth.assignSubscriptions(ctx, 42, []DefaultSubscriptionSetting{{GroupID: group.ID, ValidityDays: 7}}, "signup default")
		require.Equal(t, 1, assigner.calls)
		require.ErrorIs(t, assigner.err, ErrGroupNotAllowed)

		keys := &APIKeyService{groupRepo: repo, userRepo: retiredGroupUsers{}, apiKeyRepo: retiredGroupKeys{}}
		_, err = keys.Create(ctx, 42, CreateAPIKeyRequest{GroupID: &group.ID, Name: "test"})
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		_, err = keys.Update(ctx, 1, 42, UpdateAPIKeyRequest{GroupID: &group.ID})
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		require.False(t, keys.canUserBindGroupInternal(&User{ID: 42}, group, map[int64]bool{group.ID: true}))
		admin := &adminServiceImpl{groupRepo: repo, apiKeyRepo: retiredGroupKeys{}}
		_, err = admin.AdminUpdateAPIKeyGroupID(ctx, 1, &group.ID)
		require.Error(t, err)
		_, err = admin.ReplaceUserGroup(ctx, 42, 6, group.ID)
		require.Error(t, err)
	}
}

func TestListPlansForSaleActiveOpenAIOnly(t *testing.T) {
	ctx := t.Context()
	client := newPaymentConfigServiceTestClient(t)
	svc := NewPaymentConfigService(client, nil, nil)
	for _, g := range []struct{ name, platform, status, kind string }{
		{"valid", PlatformOpenAI, StatusActive, SubscriptionTypeSubscription},
		{"old", "other", StatusActive, SubscriptionTypeSubscription},
		{"paused", PlatformOpenAI, "inactive", SubscriptionTypeSubscription},
		{"standard", PlatformOpenAI, StatusActive, SubscriptionTypeStandard},
	} {
		group, err := client.Group.Create().SetName(g.name).SetPlatform(g.platform).SetStatus(g.status).SetSubscriptionType(g.kind).Save(ctx)
		require.NoError(t, err)
		req := CreatePlanRequest{Name: g.name, Price: 9.99, GroupID: group.ID, ForSale: true, ValidityDays: 30, ValidityUnit: "day", Currency: "usd"}
		plan, err := svc.CreatePlan(ctx, req)
		if g.name == "valid" {
			require.NoError(t, err)
			require.Equal(t, "USD", plan.Currency)
			continue
		}
		require.ErrorIs(t, err, ErrGroupNotAllowed)
		// A stale listing can already exist when an operator changes its group.
		old, err := client.SubscriptionPlan.Create().SetName(g.name).SetPrice(9.99).SetGroupID(group.ID).SetForSale(true).Save(ctx)
		require.NoError(t, err)
		sale := true
		_, err = svc.UpdatePlan(ctx, old.ID, UpdatePlanRequest{ForSale: &sale})
		require.ErrorIs(t, err, ErrGroupNotAllowed)
	}
	plans, err := svc.ListPlansForSale(ctx)
	require.NoError(t, err)
	require.Len(t, plans, 1)
	require.Equal(t, "valid", plans[0].Name)
}
