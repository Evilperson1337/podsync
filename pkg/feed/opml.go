package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/gilliek/go-opml/opml"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/model"
)

// XMLURL is the public address of a feed's RSS document: its ID with .xml, under hostname.
func XMLURL(hostname, feedID string) string {
	return fmt.Sprintf("%s/%s.xml", strings.TrimRight(hostname, "/"), feedID)
}

// BuildOPML renders an OPML document listing every feed in feeds with Config.OPML set, linking each
// to its rendered RSS XML under hostname. A feed not yet present in db (e.g. its first update hasn't
// completed) is skipped rather than failing the whole document, since OPML rebuilds run
// independently of any single feed's update.
func BuildOPML(ctx context.Context, feeds map[string]*Config, db feedProvider, hostname string) (string, error) {
	doc := opml.OPML{Version: "1.0"}
	doc.Head = opml.Head{Title: "Podsync feeds"}
	doc.Body = opml.Body{}

	for _, feed := range feeds {
		if !feed.OPML {
			continue
		}

		f, err := db.GetFeed(ctx, feed.ID)
		if errors.Is(err, model.ErrNotFound) {
			// As we update OPML on per-feed basis, some feeds may not yet be populated in database.
			log.Debugf("can't find configuration for feed %q, ignoring opml", feed.ID)
			continue
		} else if err != nil {
			return "", errors.Wrapf(err, "failed to query feed %q", feed.ID)
		}

		outline := opml.Outline{
			Title:  f.Title,
			Text:   f.Description,
			Type:   "rss",
			XMLURL: XMLURL(hostname, feed.ID),
		}

		doc.Body.Outlines = append(doc.Body.Outlines, outline)
	}

	out, err := doc.XML()
	if err != nil {
		return "", errors.Wrap(err, "failed to marshal OPML")
	}

	return out, nil
}
