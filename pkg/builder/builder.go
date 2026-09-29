package builder

import (
	"context"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/model"
)

// Builder fetches a provider's channel/playlist/user metadata and episode list, normalizing them
// into a model.Feed. Each supported model.Provider has its own implementation; see New.
type Builder interface {
	Build(ctx context.Context, cfg *feed.Config) (*model.Feed, error)
}

// Options carries provider settings that are not API keys.
type Options struct {
	// RumbleCookiesFile is a Netscape cookie file holding a Rumble session; see NewRumbleBuilder.
	RumbleCookiesFile string
}

// New constructs the Builder for provider. key is the provider API token/key where the provider
// requires one (SoundCloud and Rumble ignore it); downloader is used only by the YouTube builder,
// to fetch playlist cover art via yt-dlp since the Data API's playlist snippet doesn't always
// return a usable thumbnail.
func New(ctx context.Context, provider model.Provider, key string, downloader Downloader, opts Options) (Builder, error) {
	switch provider {
	case model.ProviderYoutube:
		return NewYouTubeBuilder(key, downloader)
	case model.ProviderVimeo:
		return NewVimeoBuilder(ctx, key)
	case model.ProviderSoundcloud:
		return NewSoundcloudBuilder()
	case model.ProviderTwitch:
		return NewTwitchBuilder(key)
	case model.ProviderRumble:
		return NewRumbleBuilder(opts.RumbleCookiesFile)
	default:
		return nil, errors.Errorf("unsupported provider %q", provider)
	}
}
