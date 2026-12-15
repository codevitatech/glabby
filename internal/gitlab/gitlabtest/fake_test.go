package gitlabtest

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/model"
)

func TestFakeMergeRequestDetailAndDiffs(t *testing.T) {
	ctx := context.Background()
	f := &Fake{}
	if d, err := f.MergeRequestDetail(ctx, "acme/payments", 42); err != nil || d.FileCount != 0 {
		t.Fatalf("nil fn detail = (%+v, %v)", d, err)
	}
	if df, err := f.MergeRequestDiffs(ctx, "acme/payments", 42); err != nil || len(df.Files) != 0 {
		t.Fatalf("nil fn diffs = (%+v, %v)", df, err)
	}

	boom := errors.New("boom")
	f.MergeRequestDetailFn = func(_ context.Context, project string, iid int) (model.MergeRequestDetail, error) {
		return model.MergeRequestDetail{TargetProject: project, FileCount: iid}, nil
	}
	f.MergeRequestDiffsFn = func(context.Context, string, int) (model.MergeRequestDiffs, error) {
		return model.MergeRequestDiffs{}, boom
	}
	d, err := f.MergeRequestDetail(ctx, "acme/payments", 7)
	if err != nil || d.TargetProject != "acme/payments" || d.FileCount != 7 {
		t.Fatalf("detail = (%+v, %v)", d, err)
	}
	if _, err := f.MergeRequestDiffs(ctx, "acme/payments", 7); !errors.Is(err, boom) {
		t.Fatalf("diffs err = %v, want boom", err)
	}
	wantCalls := []string{"MergeRequestDetail", "MergeRequestDiffs", "MergeRequestDetail", "MergeRequestDiffs"}
	if got := f.CallNames(); !reflect.DeepEqual(got, wantCalls) {
		t.Fatalf("calls = %v, want %v", got, wantCalls)
	}
}
