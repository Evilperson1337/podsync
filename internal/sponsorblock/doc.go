// Package sponsorblock is a minimal client for the SponsorBlock API
// (https://sponsor.ajay.app), used to look up community-submitted skip segments (sponsor
// mentions, intros, outros, etc.) for a video so they can be trimmed from a downloaded episode.
// It is internal because it is a narrow implementation detail of the signature-trimming pipeline in
// services/update, not a general-purpose SponsorBlock client.
package sponsorblock
