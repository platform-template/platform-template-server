package temporal

import (
	"context"
	"errors"
	"time"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/domain"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

type Engine struct {
	client client.Client
}

func NewEngine(c client.Client) *Engine {
	return &Engine{client: c}
}

func workflowID(key domain.Key) string {
	return "subscription/" + key.UserID.String() + "/" + key.ID.String()
}

func (e *Engine) Start(ctx context.Context, input app.WorkflowInput) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := e.client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID: workflowID(input.Key), TaskQueue: TaskQueue,
		WorkflowIDReusePolicy:                    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowExecutionErrorWhenAlreadyStarted: true,
	}, WorkflowName, input)
	var started *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &started) {
		return nil
	}
	return err
}

func (e *Engine) Decide(ctx context.Context, key domain.Key, decision app.PaymentDecision) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := e.client.SignalWorkflow(ctx, workflowID(key), "", PaymentSignal, decision)
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return domain.ErrInvalidTransition
	}
	return err
}

func (e *Engine) Cancel(ctx context.Context, key domain.Key, cancellation app.Cancellation) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := e.client.SignalWorkflow(ctx, workflowID(key), "", CancelSignal, cancellation)
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return domain.ErrInvalidTransition
	}
	return err
}
