package workers

import (
	"context"
	"os"
	"path/filepath"
	"regexp"

	"code.superseriousbusiness.org/gopkg/log"
	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
)

// The local consumer re-fetches the public representation. Never export text,
// tokens, attachments or an arbitrary path supplied by a client.
func notifyBlog(ctx context.Context, status *gtsmodel.Status, event string) {
	account := os.Getenv("PUREBLOG_ACCOUNT_ID")
	if account == "" || account != status.AccountID || status.Visibility != gtsmodel.VisibilityPublic {
		return
	}
	if err := writeBlogEvent(os.Getenv("PUREBLOG_EVENT_DIR"), status.ID, event); err != nil {
		log.Errorf(ctx, "cannot queue blog event: %v", err)
	}
}

var blogStatusID = regexp.MustCompile("^[0-9A-HJKMNP-TV-Z]{26}$")

func writeBlogEvent(dir, id, event string) error {
	if !filepath.IsAbs(dir) || !blogStatusID.MatchString(id) {
		return os.ErrInvalid
	}
	switch event {
	case "update", "status.update", "delete":
	default:
		return os.ErrInvalid
	}
	// Unique zero-byte files survive a consumer restart and concurrent edits.
	f, err := os.CreateTemp(dir, id+"."+event+".*")
	if err != nil {
		return err
	}
	return f.Close()
}

// RegisterBlogProducer lets the local consumer distinguish the current
// systemd invocation from stale files after a restart or rollback.
func RegisterBlogProducer() (func(), error) {
	noOp := func() {}
	account := os.Getenv("PUREBLOG_ACCOUNT_ID")
	invocation := os.Getenv("INVOCATION_ID")
	if account == "" || invocation == "" {
		return noOp, nil
	}
	dir := os.Getenv("PUREBLOG_EVENT_DIR")
	if !filepath.IsAbs(dir) || !blogStatusID.MatchString(account) ||
		!regexp.MustCompile("^[0-9a-f]{32}$").MatchString(invocation) {
		return noOp, os.ErrInvalid
	}
	name := filepath.Join(dir, ".producer-"+account+"-"+invocation)
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return noOp, err
	}
	cleanup := func() { _ = os.Remove(name) }
	if err := f.Close(); err != nil {
		cleanup()
		return noOp, err
	}
	return cleanup, nil
}
