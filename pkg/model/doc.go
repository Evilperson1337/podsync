// Package model defines the domain types shared across Podsync: parsed source links, feeds and
// their episodes, the episode lifecycle, and the persisted health/publication summaries. It has no
// dependencies on other Podsync packages, so it can be imported by builders, storage, the updater,
// and the web/admin servers alike without import cycles.
package model
