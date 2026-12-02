// Package overlay enriches a builder-produced model.Feed with metadata from additional sources,
// without owning media extraction itself (that remains pkg/builder's responsibility). The only
// current Provider, RSSProvider, matches episodes against a show's official RSS feed by title/date
// similarity to backfill or correct titles, descriptions, and episode ordering.
package overlay
