package temporal

import (
	"time"
	"uuid"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/domain"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	WorkflowName       = "subscription.v1"
	PaymentSignal      = "payment-decision"
	TaskQueue          = "subscription"
	createActivity     = "subscription.create"
	transitionActivity = "subscription.transition"
	grantActivity      = "subscription.grant"
	revokeActivity     = "subscription.revoke"
	notifyActivity     = "subscription.notify"
)

func SubscriptionWorkflow(ctx workflow.Context, input app.WorkflowInput) error {
	runID := workflow.GetInfo(ctx).WorkflowExecution.RunID
	reliable := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Second,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: time.Second, MaximumInterval: 10 * time.Second},
	})
	bounded := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    5 * time.Second,
		ScheduleToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second, MaximumInterval: 4 * time.Second, MaximumAttempts: 4,
		},
	})
	var ownsRun bool
	err := workflow.ExecuteActivity(reliable, createActivity, app.CreateInput{WorkflowInput: input, RunID: runID}).
		Get(ctx, &ownsRun)
	if err != nil || !ownsRun {
		return err
	}

	change := func(status domain.Status, expiration time.Time, actor uuid.UUID, requestID string) error {
		return workflow.ExecuteActivity(reliable, transitionActivity, app.TransitionInput{
			Key: input.Key, RunID: runID, Status: status, ExpiresAt: expiration, ActorID: actor, RequestID: requestID,
		}).Get(ctx, nil)
	}
	payment, received := awaitPayment(ctx, input.PaymentTimeout)
	if !received {
		return change(domain.Expired, time.Time{}, input.Key.UserID, input.RequestID)
	}
	if !payment.Approved {
		return change(domain.Declined, time.Time{}, payment.ActorID, payment.RequestID)
	}
	expiresAt := workflow.Now(ctx).Add(input.Term).UTC().Truncate(time.Microsecond)
	if err := change(domain.Activating, expiresAt, payment.ActorID, payment.RequestID); err != nil {
		return err
	}
	entitlement := app.EntitlementInput{
		Key: input.Key, Modules: input.Modules, ExpiresAt: expiresAt, RequestID: payment.RequestID,
	}
	err = workflow.ExecuteActivity(bounded, grantActivity, entitlement).Get(ctx, nil)
	if err != nil {
		if err := change(domain.Compensating, expiresAt, payment.ActorID, payment.RequestID); err != nil {
			return err
		}
		// Grant may have committed even if its reply was lost. Revoke the
		// source unconditionally and retry compensation until confirmed.
		if err := workflow.ExecuteActivity(reliable, revokeActivity, entitlement).Get(ctx, nil); err != nil {
			return err
		}
		return change(domain.Refunded, expiresAt, payment.ActorID, payment.RequestID)
	}
	if err := change(domain.Active, expiresAt, payment.ActorID, payment.RequestID); err != nil {
		return err
	}

	// Notification failure must never roll back an active subscription.
	notify := workflow.ExecuteActivity(bounded, notifyActivity, app.TransitionInput{
		Key: input.Key, RunID: runID, RequestID: payment.RequestID,
	})
	// Expiration is enforced by Authz's SQL read model even if the worker
	// is offline or a notification activity is still being retried.
	if err := workflow.Sleep(ctx, expiresAt.Sub(workflow.Now(ctx))); err != nil {
		return err
	}
	if err := workflow.ExecuteActivity(reliable, revokeActivity, entitlement).Get(ctx, nil); err != nil {
		return err
	}
	if err := change(domain.Expired, expiresAt, input.Key.UserID, payment.RequestID); err != nil {
		return err
	}
	// Wait for the bounded activity before closing; ignore its terminal error.
	_ = notify.Get(ctx, nil)
	return nil
}

func awaitPayment(ctx workflow.Context, timeout time.Duration) (app.PaymentDecision, bool) {
	signals := workflow.GetSignalChannel(ctx, PaymentSignal)
	timerCtx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	timer := workflow.NewTimer(timerCtx, timeout)
	var payment app.PaymentDecision
	var received bool
	selector := workflow.NewSelector(ctx)
	selector.AddReceive(signals, func(channel workflow.ReceiveChannel, _ bool) {
		channel.Receive(ctx, &payment)
		received = true
	})
	selector.AddFuture(timer, func(workflow.Future) {})
	selector.Select(ctx)
	return payment, received
}
