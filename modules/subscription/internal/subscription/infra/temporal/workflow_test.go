package temporal

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/domain"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func TestSubscriptionWorkflow(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		decision                       *bool
		cancelAfter                    time.Duration
		grantFailures                  int
		notifyFailure                  bool
		existing                       bool
		states                         []domain.Status
		grants, revokes, notifications int
	}{
		{name: "activation, retries and expiry", decision: approved(true), grantFailures: 2,
			states: []domain.Status{domain.Activating, domain.Active, domain.Expired}, grants: 3, revokes: 1, notifications: 1},
		{name: "notification failure does not compensate", decision: approved(true), notifyFailure: true,
			states: []domain.Status{domain.Activating, domain.Active, domain.Expired}, grants: 1, revokes: 1, notifications: 4},
		{name: "failed grant compensates", decision: approved(true), grantFailures: 4,
			states: []domain.Status{domain.Activating, domain.Compensating, domain.Refunded}, grants: 4, revokes: 1},
		{name: "cancel pending", cancelAfter: time.Second, states: []domain.Status{domain.Cancelled}},
		{name: "cancel active", decision: approved(true), cancelAfter: time.Minute,
			states: []domain.Status{domain.Activating, domain.Active, domain.Cancelling, domain.Cancelled}, grants: 1, revokes: 1, notifications: 1},
		{name: "declined", decision: approved(false), states: []domain.Status{domain.Declined}},
		{name: "payment timer", states: []domain.Status{domain.Expired}},
		{name: "historical operation cannot restart", existing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			input := app.WorkflowInput{
				Key: domain.Key{UserID: uuid.New(), ID: uuid.New()}, RequestID: uuid.New().String(),
				Modules: domain.PlanModules(), PaymentTimeout: time.Minute, Term: time.Hour,
			}
			payment := app.PaymentDecision{ActorID: uuid.New(), RequestID: uuid.New().String()}
			var states []domain.Status
			var grantCalls, revokeCalls, notifyCalls int
			var grantInput, revokeInput app.EntitlementInput
			cancellation := app.Cancellation{ActorID: input.Key.UserID, RequestID: uuid.New().String()}
			env.RegisterActivityWithOptions(func(_ context.Context, _ app.CreateInput) (bool, error) {
				return !tc.existing, nil
			}, activity.RegisterOptions{Name: createActivity})
			env.RegisterActivityWithOptions(func(_ context.Context, change app.TransitionInput) error {
				states = append(states, change.Status)
				return nil
			}, activity.RegisterOptions{Name: transitionActivity})
			env.RegisterActivityWithOptions(func(_ context.Context, grant app.EntitlementInput) error {
				grantCalls++
				grantInput = grant
				if grantCalls <= tc.grantFailures {
					return errors.New("authz temporarily unavailable")
				}
				return nil
			}, activity.RegisterOptions{Name: grantActivity})
			env.RegisterActivityWithOptions(func(_ context.Context, revoke app.EntitlementInput) error {
				revokeInput = revoke
				revokeCalls++
				return nil
			}, activity.RegisterOptions{Name: revokeActivity})
			env.RegisterActivityWithOptions(func(_ context.Context, _ app.TransitionInput) error {
				notifyCalls++
				if tc.notifyFailure {
					return errors.New("notification unavailable")
				}
				return nil
			}, activity.RegisterOptions{Name: notifyActivity})
			if tc.decision != nil {
				payment.Approved = *tc.decision
				env.RegisterDelayedCallback(func() {
					env.SignalWorkflow(PaymentSignal, payment)
					// A contradictory duplicate must not reverse the first decision.
					env.SignalWorkflow(
						PaymentSignal,
						app.PaymentDecision{Approved: !payment.Approved, ActorID: payment.ActorID},
					)
				}, time.Second)
			}
			if tc.cancelAfter > 0 {
				env.RegisterDelayedCallback(func() { env.SignalWorkflow(CancelSignal, cancellation) }, tc.cancelAfter)
			}
			env.ExecuteWorkflow(SubscriptionWorkflow, input)

			require.True(t, env.IsWorkflowCompleted())
			require.NoError(t, env.GetWorkflowError())
			require.Equal(t, tc.states, states)
			require.Equal(t, tc.grants, grantCalls)
			require.Equal(t, tc.revokes, revokeCalls)
			require.Equal(t, tc.notifications, notifyCalls)
			if tc.cancelAfter > 0 && tc.revokes > 0 {
				require.Equal(t, input.Key, revokeInput.Key)
				require.Equal(t, cancellation.RequestID, revokeInput.RequestID)
			}
			if grantCalls != 0 {
				require.Equal(t, input.Key, grantInput.Key)
				require.Equal(t, input.Modules, grantInput.Modules)
				require.Equal(t, payment.RequestID, grantInput.RequestID)
				require.False(t, grantInput.ExpiresAt.IsZero())
			}
		})
	}
}

func approved(value bool) *bool { return &value }

func TestCancellationDuringGrantRetry(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	input := app.WorkflowInput{
		Key:            domain.Key{UserID: uuid.New(), ID: uuid.New()},
		PaymentTimeout: time.Minute,
		Term:           time.Hour,
		Modules:        domain.PlanModules(),
	}
	cancellation := app.Cancellation{ActorID: input.Key.UserID, RequestID: uuid.New().String()}
	var sequence []string
	var grants int
	env.RegisterActivityWithOptions(func(context.Context, app.CreateInput) (bool, error) {
		return true, nil
	}, activity.RegisterOptions{Name: createActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, change app.TransitionInput) error {
		sequence = append(sequence, string(change.Status))
		return nil
	}, activity.RegisterOptions{Name: transitionActivity})
	env.RegisterActivityWithOptions(func(context.Context, app.EntitlementInput) error {
		grants++
		sequence = append(sequence, "grant")
		if grants == 1 {
			return errors.New("grant reply lost")
		}
		return nil
	}, activity.RegisterOptions{Name: grantActivity})
	var revoked app.EntitlementInput
	env.RegisterActivityWithOptions(func(_ context.Context, input app.EntitlementInput) error {
		revoked = input
		sequence = append(sequence, "revoke")
		return nil
	}, activity.RegisterOptions{Name: revokeActivity})
	env.RegisterActivityWithOptions(func(context.Context, app.TransitionInput) error {
		return nil
	}, activity.RegisterOptions{Name: notifyActivity})
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(PaymentSignal, app.PaymentDecision{Approved: true, ActorID: input.Key.UserID})
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(CancelSignal, cancellation)
	}, 1500*time.Millisecond)

	env.ExecuteWorkflow(SubscriptionWorkflow, input)

	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []string{
		string(domain.Activating), "grant", "grant", string(domain.Active),
		string(domain.Cancelling), "revoke", string(domain.Cancelled),
	}, sequence)
	require.Equal(t, input.Key, revoked.Key)
	require.Equal(t, cancellation.RequestID, revoked.RequestID)
}

func TestCancellationWaitsForSuccessfulRevoke(t *testing.T) {
	const revokeFailed = "revoke failed"
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	input := app.WorkflowInput{
		Key:            domain.Key{UserID: uuid.New(), ID: uuid.New()},
		PaymentTimeout: time.Minute,
		Term:           time.Hour,
		Modules:        domain.PlanModules(),
	}
	cancellation := app.Cancellation{ActorID: input.Key.UserID, RequestID: uuid.New().String()}
	var sequence []string
	var revokes []app.EntitlementInput
	env.RegisterActivityWithOptions(func(context.Context, app.CreateInput) (bool, error) {
		return true, nil
	}, activity.RegisterOptions{Name: createActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, change app.TransitionInput) error {
		sequence = append(sequence, string(change.Status))
		return nil
	}, activity.RegisterOptions{Name: transitionActivity})
	env.RegisterActivityWithOptions(func(context.Context, app.EntitlementInput) error {
		return nil
	}, activity.RegisterOptions{Name: grantActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, input app.EntitlementInput) error {
		revokes = append(revokes, input)
		if len(revokes) <= 4 {
			sequence = append(sequence, revokeFailed)
			return errors.New("authz unavailable")
		}
		sequence = append(sequence, "revoke confirmed")
		return nil
	}, activity.RegisterOptions{Name: revokeActivity})
	env.RegisterActivityWithOptions(func(context.Context, app.TransitionInput) error {
		return nil
	}, activity.RegisterOptions{Name: notifyActivity})
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(PaymentSignal, app.PaymentDecision{Approved: true, ActorID: input.Key.UserID})
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(CancelSignal, cancellation)
	}, time.Minute)

	env.ExecuteWorkflow(SubscriptionWorkflow, input)

	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []string{
		string(domain.Activating), string(domain.Active), string(domain.Cancelling),
		revokeFailed, revokeFailed, revokeFailed, revokeFailed,
		"revoke confirmed", string(domain.Cancelled),
	}, sequence)
	require.Len(t, revokes, 5)
	for _, revoke := range revokes {
		require.Equal(t, input.Key, revoke.Key)
		require.Equal(t, cancellation.RequestID, revoke.RequestID)
	}
}

func TestNonRetryableGrantFailure(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	input := app.WorkflowInput{
		Key:            domain.Key{UserID: uuid.New(), ID: uuid.New()},
		PaymentTimeout: time.Minute,
		Term:           time.Hour,
	}
	var grants int
	var last domain.Status
	env.RegisterActivityWithOptions(func(context.Context, app.CreateInput) (bool, error) { return true, nil },
		activity.RegisterOptions{Name: createActivity})
	env.RegisterActivityWithOptions(func(_ context.Context, change app.TransitionInput) error {
		last = change.Status
		return nil
	}, activity.RegisterOptions{Name: transitionActivity})
	env.RegisterActivityWithOptions(func(context.Context, app.EntitlementInput) error {
		grants++
		return temporal.NewNonRetryableApplicationError("conflict", "EntitlementRejected", nil)
	}, activity.RegisterOptions{Name: grantActivity})
	env.RegisterActivityWithOptions(func(context.Context, app.EntitlementInput) error { return nil },
		activity.RegisterOptions{Name: revokeActivity})
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(PaymentSignal, app.PaymentDecision{Approved: true, ActorID: input.Key.UserID})
	}, time.Second)
	env.ExecuteWorkflow(SubscriptionWorkflow, input)
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, 1, grants)
	require.Equal(t, domain.Refunded, last)
}
