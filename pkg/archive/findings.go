package archive

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/mxpv/podsync/pkg/fs"
)

// FindingKind classifies a storage observation without changing any episode lifecycle status.
type FindingKind string

const (
	FindingMissing   FindingKind = "missing"
	FindingShared    FindingKind = "shared"
	FindingProtected FindingKind = "protected"
	FindingStaged    FindingKind = "staged"
	FindingUnknown   FindingKind = "unknown"
)

// FindingKinds is the fixed order used when grouping findings.
var FindingKinds = []FindingKind{FindingMissing, FindingShared, FindingProtected, FindingStaged, FindingUnknown}

// Finding is one storage finding, separate from persisted episode lifecycle states.
type Finding struct {
	Kind      FindingKind `json:"kind"`
	Name      string      `json:"name"`
	FeedID    string      `json:"feed_id,omitempty"`
	EpisodeID string      `json:"episode_id,omitempty"`
	Title     string      `json:"title,omitempty"`
	Size      int64       `json:"size,omitempty"`
	Reason    string      `json:"reason"`
}

// BlocksDeletion reports whether a finding must stop permanent feed deletion.
func (f Finding) BlocksDeletion() bool {
	switch f.Kind {
	case FindingShared, FindingProtected, FindingStaged, FindingUnknown:
		return true
	default:
		return false
	}
}

// ReferenceKind names the domain record that refers to a storage object.
type ReferenceKind string

const (
	ReferenceMedia       ReferenceKind = "media"
	ReferencePublication ReferenceKind = "publication"
	ReferenceSignatures  ReferenceKind = "signatures"
	ReferenceOPML        ReferenceKind = "opml"
)

// Reference is one expected or known storage object drawn from feed or episode records.
type Reference struct {
	Name        string
	Kind        ReferenceKind
	FeedID      string
	EpisodeID   string
	Title       string
	Protected   bool
	Unpublished bool
	// Expected marks media whose episode lifecycle expects an object in storage.
	Expected bool
}

// Index maps storage object names to their references and feed namespaces. One model serves
// archive findings, cleanup planning and permanent-deletion checks.
type Index struct {
	refs    map[string][]Reference
	allRefs []Reference
	feeds   []string
}

// NewIndex builds an index from references and the configured feed IDs.
func NewIndex(references []Reference, feedIDs []string) *Index {
	idx := &Index{refs: make(map[string][]Reference), feeds: make([]string, 0, len(feedIDs))}
	seen := make(map[string]bool, len(feedIDs))
	for _, id := range feedIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		idx.feeds = append(idx.feeds, id)
	}
	sort.Strings(idx.feeds)
	for _, ref := range references {
		idx.refs[ref.Name] = append(idx.refs[ref.Name], ref)
		idx.allRefs = append(idx.allRefs, ref)
	}
	sort.SliceStable(idx.allRefs, func(i, j int) bool {
		if idx.allRefs[i].Name != idx.allRefs[j].Name {
			return idx.allRefs[i].Name < idx.allRefs[j].Name
		}
		if idx.allRefs[i].FeedID != idx.allRefs[j].FeedID {
			return idx.allRefs[i].FeedID < idx.allRefs[j].FeedID
		}
		return idx.allRefs[i].EpisodeID < idx.allRefs[j].EpisodeID
	})
	for name := range idx.refs {
		sort.SliceStable(idx.refs[name], func(i, j int) bool {
			a, b := idx.refs[name][i], idx.refs[name][j]
			if a.FeedID != b.FeedID {
				return a.FeedID < b.FeedID
			}
			return a.EpisodeID < b.EpisodeID
		})
	}
	return idx
}

// FeedObject reports whether name lies in feed id's storage namespace: <id>.xml or under <id>/.
func FeedObject(feedID, name string) bool {
	return feedID != "" && (name == feedID+".xml" || strings.HasPrefix(name, feedID+"/"))
}

// SignatureObject reports whether name is a signature file in feed id's namespace.
func SignatureObject(feedID, name string) bool {
	return feedID != "" && strings.HasPrefix(name, feedID+"/signatures/")
}

var stagedTmpPattern = regexp.MustCompile(`(?i)\.tmp-[A-Za-z0-9._-]+$`)

// IsStaged reports whether name is a temporary object left by an unfinished staged publish.
// Local storage creates <basename>.tmp-*, and S3 uploads through <key>.tmp-<nanoseconds> before
// atomically copying onto the final key.
func IsStaged(name string) bool {
	base := path.Base(name)
	if strings.HasSuffix(strings.ToLower(base), ".part") {
		return true
	}
	return stagedTmpPattern.MatchString(base)
}

// Claims returns the feed IDs whose storage namespace contains name.
func (idx *Index) Claims(name string) []string {
	var owners []string
	for _, id := range idx.feeds {
		if FeedObject(id, name) {
			owners = append(owners, id)
		}
	}
	return owners
}

// References returns the references recorded for name.
func (idx *Index) References(name string) []Reference {
	return idx.refs[name]
}

// Shared reports whether name has ambiguous ownership or more than one reference.
func (idx *Index) Shared(name string) bool {
	_, shared := idx.sharedReason(name)
	return shared
}

func (idx *Index) sharedReason(name string) (string, bool) {
	refs := idx.refs[name]
	owners := idx.Claims(name)
	if len(refs) > 1 {
		parts := make([]string, 0, len(refs))
		for _, ref := range refs {
			label := ref.FeedID
			if ref.EpisodeID != "" {
				label += "/" + ref.EpisodeID
			}
			if label == "" {
				label = string(ref.Kind)
			}
			parts = append(parts, label)
		}
		return "Referenced by more than one episode or feed (" + strings.Join(parts, ", ") + ").", true
	}
	if len(owners) > 1 {
		return "Ambiguous ownership: lies under the storage namespaces of feeds " + strings.Join(owners, ", ") + ".", true
	}
	if len(refs) == 1 && refs[0].FeedID != "" && len(owners) > 0 && !contains(owners, refs[0].FeedID) {
		return "Referenced by feed " + refs[0].FeedID + " but stored under feed " + strings.Join(owners, ", ") + "'s namespace.", true
	}
	return "", false
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (idx *Index) known(name string, refs []Reference, owners []string) bool {
	if len(refs) > 0 {
		return true
	}
	for _, owner := range owners {
		if SignatureObject(owner, name) {
			return true
		}
	}
	return false
}

func (idx *Index) relevantToFeed(feedID, name string) bool {
	if FeedObject(feedID, name) {
		return true
	}
	for _, ref := range idx.refs[name] {
		if ref.FeedID == feedID {
			return true
		}
	}
	return false
}

// Classify returns findings for the storage objects and expected media references. An empty
// feedID classifies the whole archive; a non-empty one limits findings to that feed's namespace,
// references, and findings about objects shared with it.
func (idx *Index) Classify(objects []fs.Object, feedID string) []Finding {
	findings := []Finding{}
	byName := make(map[string]fs.Object, len(objects))
	for _, object := range objects {
		byName[object.Name] = object
	}

	for _, ref := range idx.allRefs {
		if feedID != "" && ref.FeedID != feedID {
			continue
		}
		if ref.Kind == ReferenceMedia && ref.Expected {
			if _, ok := byName[ref.Name]; !ok {
				findings = append(findings, Finding{
					Kind: FindingMissing, Name: ref.Name, FeedID: ref.FeedID, EpisodeID: ref.EpisodeID, Title: ref.Title,
					Reason: "Expected media for this episode is missing from storage.",
				})
			}
		}
		if ref.Kind == ReferenceMedia && (ref.Protected || ref.Unpublished) {
			size := int64(0)
			if object, ok := byName[ref.Name]; ok {
				size = object.Size
			}
			reason := "Media of a protected episode is retained."
			if ref.Protected && ref.Unpublished {
				reason = "Media of a protected and unpublished episode is retained."
			} else if ref.Unpublished {
				reason = "Media of an unpublished episode is retained."
			}
			findings = append(findings, Finding{
				Kind: FindingProtected, Name: ref.Name, FeedID: ref.FeedID, EpisodeID: ref.EpisodeID, Title: ref.Title, Size: size, Reason: reason,
			})
		}
	}

	sorted := append([]fs.Object(nil), objects...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, object := range sorted {
		if feedID != "" && !idx.relevantToFeed(feedID, object.Name) {
			continue
		}
		refs := idx.refs[object.Name]
		owners := idx.Claims(object.Name)
		staged := IsStaged(object.Name)
		sharedReason, shared := idx.sharedReason(object.Name)
		owner := ""
		if len(owners) > 0 {
			owner = owners[0]
		} else if len(refs) > 0 {
			owner = refs[0].FeedID
		}
		if staged {
			findings = append(findings, Finding{
				Kind: FindingStaged, Name: object.Name, FeedID: owner, Size: object.Size,
				Reason: "Temporary staged object from an unfinished publish; cleanup does not delete it.",
			})
		}
		if shared {
			findings = append(findings, Finding{
				Kind: FindingShared, Name: object.Name, FeedID: owner, Size: object.Size, Reason: sharedReason,
			})
		}
		if !staged && !shared && !idx.known(object.Name, refs, owners) {
			findings = append(findings, Finding{
				Kind: FindingUnknown, Name: object.Name, FeedID: owner, Size: object.Size,
				Reason: "Object is not referenced by any episode or feed and is unclassified.",
			})
		}
	}

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Name != findings[j].Name {
			return findings[i].Name < findings[j].Name
		}
		return kindRank(findings[i].Kind) < kindRank(findings[j].Kind)
	})
	return findings
}

func kindRank(kind FindingKind) int {
	for i, item := range FindingKinds {
		if item == kind {
			return i
		}
	}
	return len(FindingKinds)
}

// CountFindings counts findings by kind for API summaries.
func CountFindings(findings []Finding) map[string]int {
	counts := map[string]int{}
	for _, finding := range findings {
		counts[string(finding.Kind)]++
	}
	return counts
}

// BlockingFindings returns the findings that stop permanent deletion.
func BlockingFindings(findings []Finding) []Finding {
	blocking := []Finding{}
	for _, finding := range findings {
		if finding.BlocksDeletion() {
			blocking = append(blocking, finding)
		}
	}
	return blocking
}
