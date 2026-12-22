package job

import (
	"context"
	"log/slog"
	"time"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/retention"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// The facts of the invocations of the jobs of the way Queue (TPL-0031,
// TPL-0036).
//
// Each invocation leaves the record of its fact in the inbox of its context,
// about 288 a day for a job every five minutes. The record keeps a second
// delivery of the invocation from running the job again, so it stays for as
// long as a delivery can still come, and no longer:
//
//   - Scheduler hands the invocation to the queue for as long as its retry
//     policy lets it, after the time for which it was scheduled: 86400
//     seconds at the most that infra/modules/job-schedules accepts.
//   - The queue of the context keeps the message for its retention, and its
//     dead-letter queue keeps it until the same retention ends, counted from
//     when the message was first sent: 14 days at the most that
//     infra/modules/event-subscription gives them, the longest that SQS
//     allows.
//   - A person may move a message back from a dead-letter queue to the queue
//     of the context, from that of the context or from that of the
//     schedules, which keeps a message for 14 days. SQS counts the
//     retention of a message that was moved back anew, so it waits in the
//     queue for 14 more days at the most.
//
// So a delivery comes at most a day and 28 days after the scheduled time,
// and the record of the fact, which the inbox writes at the first delivery,
// later than that time, may go after that. The numbers are the largest that
// the modules accept, not those that a unit sets, so that a change of a unit
// never makes the records go too early; a test reads them from the modules.
// A second move back from a dead-letter queue, after the first, can bring an
// invocation whose record is gone: the job then runs again, which is safe,
// as every job is safe to run twice.

// InvocationRetention is how long the inbox of a context keeps the fact of
// an invocation of a job: as long as a delivery of the invocation can still
// come.
const InvocationRetention = largestRetryAge + 2*largestQueueRetention

// The largest age of an invocation that Scheduler still hands over, and the
// longest that a queue keeps a message, as the modules accept them.
const (
	largestRetryAge       = 86400 * time.Second
	largestQueueRetention = 14 * 24 * time.Hour
)

// ForgetInvocations deletes from the inbox of a context the facts that it
// handled before the instant and whose type starts with prefix, the facts of
// the invocations of its jobs, and returns their number. The facts of events
// stay. A context implements it with a query of its own, as it implements
// postgres.RecordFact.
type ForgetInvocations func(ctx context.Context, prefix string, before time.Time) (int64, error)

// DeleteInvocationsInput is what the use case DeleteInvocations needs.
type DeleteInvocationsInput struct {
	// Actor is who deletes: the process of the context (TPL-0030).
	Actor usecase.Actor
	// Before is the instant before which the facts were handled.
	Before time.Time
}

// NewInvocationPruner returns the timer of the consumer of a context that
// deletes the facts of the invocations of its jobs once they are older than
// InvocationRetention, at once and then every hour (platform/retention).
// Each deletion writes the line of the use case DeleteInvocations, as actor,
// the process of the context (TPL-0035); a deletion that finds nothing
// writes it too, as Notification's deletion of mails does.
func NewInvocationPruner(contextName string, actor usecase.Actor, forget ForgetInvocations, logger *slog.Logger,
	now func() time.Time,
) *retention.Pruner {
	prefix := Type(contextName, "")
	deleteInvocations := usecase.Change(logger, "DeleteInvocations",
		func(ctx context.Context, in DeleteInvocationsInput) (int64, error) {
			return forget(ctx, prefix, in.Before)
		},
		func(DeleteInvocationsInput, int64) usecase.Changed { return usecase.Changed{} })
	return retention.NewPruner(func(ctx context.Context, before time.Time) (int64, error) {
		return deleteInvocations(ctx, DeleteInvocationsInput{Actor: actor, Before: before})
	}, InvocationRetention, logger, now)
}
