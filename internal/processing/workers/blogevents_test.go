package workers

import (
	"context"
	"os"
	"testing"

	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
)

func TestBlogEvents(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PUREBLOG_EVENT_DIR", dir)
	t.Setenv("PUREBLOG_ACCOUNT_ID", "owner")
	s := &gtsmodel.Status{ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", AccountID: "owner"}
	ctx := context.Background()
	notifyBlog(ctx, s, "update")
	s.Visibility = gtsmodel.VisibilityPublic
	for _, event := range []string{"update", "status.update", "status.update", "delete"} {
		notifyBlog(ctx, s, event)
	}
	s.AccountID = "other"
	notifyBlog(ctx, s, "update")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 4 {
		t.Fatalf("unexpected events: %v %v", files, err)
	}
	if writeBlogEvent(dir, "../escape", "update") == nil || writeBlogEvent(dir, s.ID, "bad") == nil {
		t.Fatal("invalid event accepted")
	}
}

func TestBlogProducer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PUREBLOG_EVENT_DIR", dir)
	t.Setenv("PUREBLOG_ACCOUNT_ID", "01ARZ3NDEKTSV4RRFFQ69G5FAV")
	t.Setenv("INVOCATION_ID", "1234567890abcdef1234567890abcdef")
	cleanup, err := RegisterBlogProducer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RegisterBlogProducer(); err == nil {
		t.Fatal("duplicate registration succeeded")
	}
	cleanup()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("stale registration: %v %v", files, err)
	}
	t.Setenv("PUREBLOG_ACCOUNT_ID", "../invalid")
	if _, err := RegisterBlogProducer(); err == nil {
		t.Fatal("invalid configuration accepted")
	}
}
