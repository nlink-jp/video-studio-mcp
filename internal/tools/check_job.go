package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/job"

	"github.com/nlink-jp/video-studio-mcp/internal/toolerr"
)

// Progress is a coarse view of how far a render has advanced.
type Progress struct {
	Phase string `json:"phase"` // "starting" | "rendering" | "finalizing" | "done"
	Done  int    `json:"done"`  // pages completed
	Total int    `json:"total"` // pages in the deck
}

// Status is check_job's answer: the shape it had before mcptool/job, with
// the state spelled as mcptool spells it (ADR-0012).
type Status struct {
	JobID      string         `json:"job_id"`
	State      string         `json:"state"` // running | done | failed | cancelled
	Progress   Progress       `json:"progress"`
	Result     any            `json:"result,omitempty"` // set when done (the master result)
	Error      *mcptool.Error `json:"error,omitempty"`  // set when failed or cancelled
	StartedAt  string         `json:"started_at"`
	FinishedAt string         `json:"finished_at,omitempty"`
}

type checkJobArgs struct {
	JobID string `json:"job_id"`
}

func registerCheckJob(ms *mcptool.Server, d *Deps) error {
	return mcptool.Add(ms, mcptool.Tool{
		Name: "check_job",
		Description: "Check the progress of an async master render: state (running/done/failed/cancelled), page progress, " +
			"and — when done — the same result master returns synchronously. Jobs do not survive a server restart; " +
			"if the job_id is unknown, re-run master (it re-renders from the same workspace).",
		InputSchema: json.RawMessage(`{
  "type": "object",
  "required": ["job_id"],
  "properties": {
    "job_id": {"type": "string"}
  },
  "additionalProperties": false
}`),
	}, d.checkJob)
}

func (d *Deps) checkJob(_ context.Context, in checkJobArgs) (any, error) {
	if strings.TrimSpace(in.JobID) == "" {
		return nil, mcptool.NewError(toolerr.CodeInvalidArguments, "job_id is required").With("argument", "job_id")
	}
	snap, ok := d.Jobs.Get(in.JobID)
	if !ok {
		return nil, mcptool.Errorf(toolerr.CodeJobNotFound,
			"job %q not found — jobs do not survive a server restart; re-run master (it re-renders from the same workspace)", in.JobID)
	}
	return statusOf(snap), nil
}

// statusOf turns a job's snapshot into check_job's answer.
func statusOf(s job.Snapshot[Progress]) Status {
	st := Status{
		JobID:     s.ID,
		State:     string(s.State),
		Progress:  s.Progress,
		Result:    s.Result,
		StartedAt: s.QueuedAt.Format(time.RFC3339),
	}
	if !s.StartedAt.IsZero() {
		st.StartedAt = s.StartedAt.Format(time.RFC3339)
	}
	if !s.FinishedAt.IsZero() {
		st.FinishedAt = s.FinishedAt.Format(time.RFC3339)
	}
	// A render starts at once (Unbounded); the instant between Submit and its
	// goroutine starting reads as running, as it always did.
	if s.State == job.Queued {
		st.State = string(job.Running)
	}
	switch s.State {
	case job.Done:
		st.Progress.Done = st.Progress.Total
		st.Progress.Phase = "done"
	case job.Failed:
		var te *mcptool.Error
		if errors.As(s.Err, &te) {
			st.Error = te
		} else {
			st.Error = mcptool.NewError(toolerr.CodeRenderFailed, s.Err.Error())
		}
	case job.Cancelled:
		// Said as what it is: the server stopped the render on its way out,
		// which is not a render that failed on its own (it was "failed").
		msg := "the render was cancelled: the server shut down while it ran"
		if s.CancelledBeforeStart {
			msg = "the render was cancelled: the server shut down before it started"
		}
		st.Error = mcptool.NewError(toolerr.CodeRenderFailed, msg)
	}
	return st
}

// submitError says why the job manager refused a render.
func submitError(err error) error {
	switch {
	case errors.Is(err, job.ErrTooMany):
		return mcptool.NewError(toolerr.CodeTooManyJobs,
			"too many renders are running (128); wait for some to finish (check_job) and submit again")
	case errors.Is(err, job.ErrStopped):
		return mcptool.NewError(toolerr.CodeShuttingDown, "the server is shutting down and takes no new render")
	}
	return err
}
