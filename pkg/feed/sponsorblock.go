package feed

var sponsorBlockCategories = []string{
	"sponsor",
	"intro",
	"outro",
	"interaction",
	"selfpromo",
	"music_offtopic",
	"preview",
	"filler",
}

// ValidSponsorBlockCategories returns the SponsorBlock segment categories Podsync accepts in
// SponsorBlock.Categories, matching the category names defined by the SponsorBlock API. It returns
// a copy on each call so callers can't mutate the package-level list.
func ValidSponsorBlockCategories() []string {
	result := make([]string, len(sponsorBlockCategories))
	copy(result, sponsorBlockCategories)
	return result
}
