// Package feed holds the per-feed configuration model (Config and its nested settings) and turns a
// built model.Feed into the artifacts Podsync serves: the iTunes-compatible RSS XML for a single
// feed (Build, RenderXML) and the combined OPML feed list (BuildOPML). It also defines the
// KeyProvider abstraction used to rotate provider API keys across requests.
package feed
