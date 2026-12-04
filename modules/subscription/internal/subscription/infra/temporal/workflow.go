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
	CancelSignal       = "cancel-subscription"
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
	payment, received, cancellation := awaitPayment(ctx, input.PaymentTimeout)
	if cancellation != nil {
		return change(domain.Cancelled, time.Time{}, cancellation.ActorID, cancellation.RequestID)
	}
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
	cancellation, err = awaitExpiration(ctx, expiresAt)
	if err != nil {
		return err
	}
	if cancellation != nil {
		if err := change(domain.Cancelling, expiresAt, cancellation.ActorID, cancellation.RequestID); err != nil {
			return err
		}
		entitlement.RequestID = cancellation.RequestID
	}
	if err := workflow.ExecuteActivity(reliable, revokeActivity, entitlement).Get(ctx, nil); err != nil {
		return err
	}
	finalStatus, actor, requestID := domain.Expired, input.Key.UserID, payment.RequestID
	if cancellation != nil {
		finalStatus, actor, requestID = domain.Cancelled, cancellation.ActorID, cancellation.RequestID
	}
	if err := change(finalStatus, expiresAt, actor, requestID); err != nil {
		return err
	}
	// Wait for the bounded activity before closing; ignore its terminal error.
	_ = notify.Get(ctx, nil)
	return nil
}

func awaitPayment(ctx workflow.Context, timeout time.Duration) (app.PaymentDecision, bool, *app.Cancellation) {
	signals := workflow.GetSignalChannel(ctx, PaymentSignal)
	timerCtx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	timer := workflow.NewTimer(timerCtx, timeout)
	var payment app.PaymentDecision
	var received bool
	var cancellation *app.Cancellation
	selector := workflow.NewSelector(ctx)
	selector.AddReceive(signals, func(channel workflow.ReceiveChannel, _ bool) {
		channel.Receive(ctx, &payment)
		received = true
	})
	selector.AddReceive(workflow.GetSignalChannel(ctx, CancelSignal), func(channel workflow.ReceiveChannel, _ bool) {
		var value app.Cancellation
		channel.Receive(ctx, &value)
		cancellation = &value
	})
	selector.AddFuture(timer, func(workflow.Future) {})
	selector.Select(ctx)
	return payment, received, cancellation
}

// A cancellation is a durable business signal, not Temporal workflow
// termination. Revoke is always retried before publishing Cancelled.
// Without the new signal the same timer and activities are emitted.
func awaitExpiration(ctx workflow.Context, expiresAt time.Time) (*app.Cancellation, error) {
	remaining := expiresAt.Sub(workflow.Now(ctx))
	if remaining <= 0 {
		return nil, nil
	}
	timerCtx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	timer := workflow.NewTimer(timerCtx, remaining)
	var cancellation *app.Cancellation
	var err error
	selector := workflow.NewSelector(ctx)
	selector.AddReceive(workflow.GetSignalChannel(ctx, CancelSignal), func(channel workflow.ReceiveChannel, _ bool) {
		var value app.Cancellation
		channel.Receive(ctx, &value)
		cancellation = &value
	})
	selector.AddFuture(timer, func(f workflow.Future) { err = f.Get(ctx, nil) })
	selector.Select(ctx)
	return cancellation, err
}
