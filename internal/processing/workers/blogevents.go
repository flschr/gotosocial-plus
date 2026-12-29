package workers

import (
	"context"
	"os"
	"path/filepath"
	"regexp"

	"code.superseriousbusiness.org/gotosocial/internal/gtsmodel"
	"code.superseriousbusiness.org/gopkg/log"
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
