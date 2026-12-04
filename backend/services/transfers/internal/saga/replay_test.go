package saga

import (
	"path/filepath"
	"testing"

	"go.temporal.io/sdk/worker"
)

// TestReplay_EveryRecordedHistoryStillReplays is the deploy guard: it
// replays every recorded transfer history (testdata/histories, made by
// replay_record_test.go) against the workflow code as it is now. A change
// that would make Temporal see a running transfer's history as
// non-deterministic fails here, in CI, instead of wedging live transfers
// after a deploy.
//
// When it fails, guard the change with workflow.GetVersion (see the
// service README, "Changing the workflow") so old histories take the old
// path; never delete or edit a recorded history to make it pass.
func TestReplay_EveryRecordedHistoryStillReplays(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "histories", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no recorded histories: run replay_record_test.go (see its header)")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			r := worker.NewWorkflowReplayer()
			r.RegisterWorkflow(TransferWorkflow)
			if err := r.ReplayWorkflowHistoryFromJSONFile(nil, f); err != nil {
				t.Fatalf("%s no longer replays: %v", f, err)
			}
		})
	}
}
