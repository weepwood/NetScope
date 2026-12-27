package journal

import (
	"errors"
	"testing"
	"time"
)

func TestEditAndDeleteRequireOriginalPreset(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	p := TargetPreset{Name: "first", Origin: "https://one.test", Family: 1, Deadline: 0}
	id, err := s.AddPreset(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ID = id
	another := TargetPreset{Name: "other", Origin: "http://two.test", Family: 2, Deadline: 2}
	if _, err = s.AddPreset(ctx, another); err != nil {
		t.Fatal(err)
	}
	another.ID = id
	if err = s.UpdatePreset(ctx, p, another); !errors.Is(err, ErrPresetExists) {
		t.Fatal(err)
	}
	updated := TargetPreset{ID: id, Name: "  新名称  ", Origin: "https://NEW.test:443/", Family: 2, Deadline: 1}
	bad := updated
	bad.Origin += "path"
	if err = s.UpdatePreset(ctx, p, bad); err == nil {
		t.Fatal("accepted path")
	}
	if err = s.UpdatePreset(ctx, p, updated); err != nil {
		t.Fatal(err)
	}
	updated.Name, updated.Origin = "新名称", "https://new.test"
	for _, op := range []func() error{
		func() error { return s.UpdatePreset(ctx, p, p) },
		func() error { return s.DeletePreset(ctx, p) },
	} {
		if err = op(); !errors.Is(err, ErrDefinitionChanged) {
			t.Fatal(err)
		}
	}
	saved, err := s.Presets(ctx)
	if err != nil || len(saved) != 2 || saved[1] != updated {
		t.Fatal(saved, err)
	}
	if err = s.DeletePreset(ctx, updated); err != nil {
		t.Fatal(err)
	}
	if err = s.DeletePreset(ctx, updated); !errors.Is(err, ErrDefinitionChanged) {
		t.Fatal(err)
	}
}

func TestTaskEditsKeepSeriesAndStoredAnomalies(t *testing.T) {
	s := openTest(t)
	ctx := t.Context()
	p := Task{Name: "start", Kind: "TCP", Target: "localhost:443", IntervalSec: 60, SlowMS: 200}
	id, err := s.AddTask(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	p.ID = id
	r := sample("Monitor TCP", p.Target, "OK")
	r.LatencyMS = MS(250 * time.Millisecond)
	r.TaskID, r.Success = id, 1
	if _, err = s.Insert(ctx, []Record{r}); err != nil {
		t.Fatal(err)
	}
	next := p
	next.Name, next.IntervalSec, next.SlowMS = "updated", 120, 300
	for i := range 4 {
		bad := next
		switch i {
		case 0:
			bad.IntervalSec = 2
		case 1:
			bad.Target = "another.test:443"
		case 2:
			bad.ID++
		case 3:
			bad.Kind = "HTTP"
		}
		if err = s.UpdateTask(ctx, p, bad); err == nil {
			t.Fatal("invalid edit", bad)
		}
	}
	if err = s.UpdateTask(ctx, p, next); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteTask(ctx, p); !errors.Is(err, ErrDefinitionChanged) {
		t.Fatal(err)
	}
	if err = s.UpdateTask(ctx, p, p); !errors.Is(err, ErrDefinitionChanged) {
		t.Fatal(err)
	}
	if _, err = s.Insert(ctx, []Record{r}); err != nil {
		t.Fatal(err)
	}
	b, err := s.snapshot(ctx)
	if err != nil || len(b.Tasks) != 1 || b.Tasks[0] != next || len(b.Records) != 2 || b.Records[0].Anomaly != "Slow response" || b.Records[1].Anomaly != "" {
		t.Fatal(b, err)
	}
	if err = s.DeleteTask(ctx, next); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.Series(ctx, id, 120); err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
}
