// Package web is Podsync's public HTTP server: serving generated podcast feeds and downloaded
// episode media from storage, plus a /health endpoint (and, optionally, /debug/vars). It is
// intentionally unauthenticated, since podcast clients need direct access to feed and episode URLs;
// see services/admin for the separate, authenticated interface used to manage Podsync itself.
package web
