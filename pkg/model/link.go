package model

// Type identifies what kind of source URL a feed points at (channel, playlist, ...); see the
// builder package for how each provider parses its URLs into a Type.
type Type string

// The supported Type values.
const (
	TypeChannel     = Type("channel")
	TypePlaylist    = Type("playlist")
	TypeUser        = Type("user")
	TypeGroup       = Type("group")
	TypeHandle      = Type("handle")
	TypeLivestreams = Type("livestreams")
)

// Provider identifies which platform a feed's media comes from.
type Provider string

// The supported Provider values.
const (
	ProviderYoutube    = Provider("youtube")
	ProviderVimeo      = Provider("vimeo")
	ProviderSoundcloud = Provider("soundcloud")
	ProviderTwitch     = Provider("twitch")
	ProviderRumble     = Provider("rumble")
)

// Info represents data extracted from URL
type Info struct {
	LinkType Type     // Either group, channel or user
	Provider Provider // Youtube, Vimeo, SoundCloud or Twitch
	ItemID   string
}
