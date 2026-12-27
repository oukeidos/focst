package recovery

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oukeidos/focst/internal/srt"
)

func TestOutputOwnership(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.srt")
	logPath := filepath.Join(dir, "session.json")
	log := &SessionLog{OutputPath: "result.srt", OutputHash: NoOutput, TotalChunks: 2, FailedChunks: []int{0, 1}}
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("new translation")
	plan, err := PlanOutput(logPath, log, false)
	if err != nil || plan.Destination == path || plan.Source == path {
		t.Fatal(plan, err)
	}
	cues := []srt.Segment{{ID: 1, StartTime: "00:00:01,000", EndTime: "00:00:02,000", Lines: []string{"old translation"}}}
	if err := plan.Save(cues); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new translation" {
		t.Fatal(string(b))
	}
	if err := plan.Save(cues); err == nil {
		t.Fatal("overwrote new destination")
	}
	log.FailedChunks = []int{1}
	log.OutputHash, _ = HashFileHex(path)
	plan, err = PlanOutput(logPath, log, false)
	if err != nil || plan.Destination != path {
		t.Fatal(plan, err)
	}
	write("edited while resuming")
	if plan.Save(cues) == nil {
		t.Fatal("overwrote edits")
	}
	for _, hash := range []string{log.OutputHash, ""} {
		log.OutputHash = hash
		plan, err = PlanOutput(logPath, log, false)
		if err != nil || plan.Destination == path || plan.ReuseHash == "" || plan.Source != path {
			t.Fatal(plan, err)
		}
	}
}
