package temporal

import (
	"subscription/internal/subscription/app"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

func NewWorker(c client.Client, activities *app.Activities) worker.Worker {
	w := worker.New(c, TaskQueue, worker.Options{
		MaxConcurrentActivityExecutionSize:     4,
		MaxConcurrentWorkflowTaskExecutionSize: 4,
	})
	w.RegisterWorkflowWithOptions(SubscriptionWorkflow, workflow.RegisterOptions{Name: WorkflowName})
	w.RegisterActivityWithOptions(activities.Create, activity.RegisterOptions{Name: createActivity})
	w.RegisterActivityWithOptions(activities.Transition, activity.RegisterOptions{Name: transitionActivity})
	w.RegisterActivityWithOptions(activities.Grant, activity.RegisterOptions{Name: grantActivity})
	w.RegisterActivityWithOptions(activities.Revoke, activity.RegisterOptions{Name: revokeActivity})
	w.RegisterActivityWithOptions(activities.Notify, activity.RegisterOptions{Name: notifyActivity})
	return w
}
