// Package db defines Podsync's persistence interface (Storage) for feeds and episodes, along with
// a BadgerDB-backed implementation. Storage is the only dependency the update and web services take
// on persistence, so an alternative backend can be substituted without changing callers.
package db
