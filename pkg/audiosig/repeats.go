package audiosig

import (
	"math"
	"sort"
	"time"
)

// RepeatOptions tunes FindRepeats. Zero values use the defaults noted on each field.
type RepeatOptions struct {
	// FPS is the envelope frame rate of the inputs (default 25).
	FPS int
	// Chunk is the length of the pieces of the reference that are searched for in the others
	// (default 4s); Stride is the step between pieces (default 1s).
	Chunk  time.Duration
	Stride time.Duration
	// MinScore is the normalized correlation a piece must reach to count as found (default 0.75).
	MinScore float64
	// MinSupport is how many of the other inputs must contain a piece (default 2).
	MinSupport int
	// MinLength and MaxLength bound the reported repeat (defaults 4s and 45s).
	MinLength time.Duration
	MaxLength time.Duration
	// MaxOffsetDrift is how far, in frames, a piece's position in another input may deviate from the
	// position implied by the first piece of the repeat (default 3).
	MaxOffsetDrift int
}

func (o RepeatOptions) withDefaults() RepeatOptions {
	if o.FPS <= 0 {
		o.FPS = 25
	}
	if o.Chunk <= 0 {
		o.Chunk = 4 * time.Second
	}
	if o.Stride <= 0 {
		o.Stride = time.Second
	}
	if o.MinScore <= 0 {
		o.MinScore = 0.75
	}
	if o.MinSupport <= 0 {
		o.MinSupport = 2
	}
	if o.MinLength <= 0 {
		o.MinLength = 4 * time.Second
	}
	if o.MaxLength <= 0 {
		o.MaxLength = 45 * time.Second
	}
	if o.MaxOffsetDrift <= 0 {
		o.MaxOffsetDrift = 3
	}
	return o
}

// RepeatMatch is where a repeat was found in one of the other inputs.
type RepeatMatch struct {
	// Input is the index of the input in the slice given to FindRepeats.
	Input int
	// Start is the repeat's start within that input's window.
	Start time.Duration
	// Score is the mean correlation of the repeat's pieces in that input.
	Score float64
}

// Repeat is audio that appears, with the same loudness shape, in the reference and in several of the
// other inputs.
type Repeat struct {
	// Reference is the index of the input the repeat is described in; Start and End are within its window.
	Reference int
	Start     time.Duration
	End       time.Duration
	Matches   []RepeatMatch
	// Score is the mean correlation across all matches.
	Score float64
}

// Support is the number of other inputs the repeat was found in.
func (r Repeat) Support() int { return len(r.Matches) }

// FindRepeats looks for audio shared by several inputs, such as a show's intro jingle. Each input is
// a loudness envelope (as EnvelopeStream returns) of the part of an episode to search, for example
// its first two minutes. Every input in turn is used as the reference: it is cut into short pieces,
// each piece is searched for in the other inputs, and consecutive pieces found at a consistent
// offset in enough inputs are joined into one repeat. The best repeat (most support, then longest)
// is returned; ok is false when nothing repeats.
func FindRepeats(envelopes [][]float64, opts RepeatOptions) (Repeat, bool) {
	opts = opts.withDefaults()
	var best Repeat
	found := false
	for ref := range envelopes {
		if repeat, ok := findRepeatIn(envelopes, ref, opts); ok && (!found || betterRepeat(repeat, best)) {
			best, found = repeat, true
		}
	}
	if found {
		best = refineRepeat(envelopes, best, opts)
	}
	return best, found
}

// refineRepeat trims the ends of a repeat to where the inputs really agree. Pieces are matched in
// whole chunks, so a piece that only partly overlaps the repeat can still pass and pull the ends
// outward by up to a chunk; here the agreement is measured frame by frame over a one second window
// and the repeat is cut back to the first and last frames where it holds.
func refineRepeat(envelopes [][]float64, repeat Repeat, opts RepeatOptions) Repeat {
	fps := float64(opts.FPS)
	startFrame := int(repeat.Start.Seconds()*fps + 0.5)
	endFrame := int(repeat.End.Seconds()*fps + 0.5)
	window := opts.FPS
	half := window / 2
	ref := envelopes[repeat.Reference]

	agreement := func(frame int) float64 {
		var sum float64
		for _, match := range repeat.Matches {
			offset := int(match.Start.Seconds()*fps+0.5) + (frame - startFrame)
			sum += cosine(ref, frame-half, envelopes[match.Input], offset-half, window)
		}
		return sum / float64(len(repeat.Matches))
	}
	const threshold = 0.5
	first, last := -1, -1
	for frame := startFrame; frame < endFrame; frame++ {
		if agreement(frame) >= threshold {
			if first < 0 {
				first = frame
			}
			last = frame
		}
	}
	minFrames := int(opts.MinLength.Seconds() * fps)
	if first < 0 || last-first < minFrames {
		return repeat
	}
	shift := first - startFrame
	toDuration := func(frames int) time.Duration { return time.Duration(float64(frames) / fps * float64(time.Second)) }
	refined := repeat
	refined.Start, refined.End = toDuration(first), toDuration(last+1)
	refined.Matches = append([]RepeatMatch(nil), repeat.Matches...)
	for i := range refined.Matches {
		refined.Matches[i].Start = repeat.Matches[i].Start + toDuration(shift)
	}
	return refined
}

// cosine is the cosine similarity of a[ai:ai+n] and b[bi:bi+n]; out-of-range samples count as zero.
func cosine(a []float64, ai int, b []float64, bi, n int) float64 {
	var dot, na, nb float64
	for i := 0; i < n; i++ {
		var x, y float64
		if j := ai + i; j >= 0 && j < len(a) {
			x = a[j]
		}
		if j := bi + i; j >= 0 && j < len(b) {
			y = b[j]
		}
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func betterRepeat(a, b Repeat) bool {
	if a.Support() != b.Support() {
		return a.Support() > b.Support()
	}
	if la, lb := a.End-a.Start, b.End-b.Start; la != lb {
		return la > lb
	}
	return a.Score > b.Score
}

// pieceHit is one piece of the reference found in another input.
type pieceHit struct {
	offset int
	score  float64
}

func findRepeatIn(envelopes [][]float64, ref int, opts RepeatOptions) (Repeat, bool) {
	chunkFrames := int(opts.Chunk.Seconds() * float64(opts.FPS))
	strideFrames := int(opts.Stride.Seconds() * float64(opts.FPS))
	if strideFrames < 1 {
		strideFrames = 1
	}
	refEnv := envelopes[ref]
	if chunkFrames < 2 || len(refEnv) < chunkFrames {
		return Repeat{}, false
	}

	var starts []int
	var hits []map[int]pieceHit
	for start := 0; start+chunkFrames <= len(refEnv); start += strideFrames {
		piece := refEnv[start : start+chunkFrames]
		found := map[int]pieceHit{}
		for other, env := range envelopes {
			if other == ref || len(env) < chunkFrames {
				continue
			}
			scores := CorrelateNormalized(env, piece)
			bestOffset, bestScore := -1, 0.0
			for offset, score := range scores {
				if score > bestScore {
					bestOffset, bestScore = offset, score
				}
			}
			if bestOffset >= 0 && bestScore >= opts.MinScore {
				found[other] = pieceHit{offset: bestOffset, score: bestScore}
			}
		}
		starts = append(starts, start)
		hits = append(hits, found)
	}

	// Join runs of consecutive pieces whose hits sit at consistent offsets in enough inputs.
	var best Repeat
	foundAny := false
	for i := 0; i < len(starts); {
		if len(hits[i]) < opts.MinSupport {
			i++
			continue
		}
		supporters := map[int]bool{}
		for other := range hits[i] {
			supporters[other] = true
		}
		end := i
		for next := i + 1; next < len(starts); next++ {
			kept := map[int]bool{}
			for other := range supporters {
				hit, ok := hits[next][other]
				first := hits[i][other]
				if ok && abs(hit.offset-first.offset-(starts[next]-starts[i])) <= opts.MaxOffsetDrift {
					kept[other] = true
				}
			}
			if len(kept) < opts.MinSupport {
				break
			}
			supporters, end = kept, next
		}
		repeat, ok := buildRepeat(ref, starts[i], starts[end]+chunkFrames, i, end, supporters, hits, opts)
		if ok && (!foundAny || betterRepeat(repeat, best)) {
			best, foundAny = repeat, true
		}
		i = end + 1
	}
	return best, foundAny
}

func buildRepeat(ref, startFrame, endFrame, firstPiece, lastPiece int, supporters map[int]bool, hits []map[int]pieceHit, opts RepeatOptions) (Repeat, bool) {
	toDuration := func(frames int) time.Duration {
		return time.Duration(float64(frames) / float64(opts.FPS) * float64(time.Second))
	}
	length := toDuration(endFrame - startFrame)
	if length < opts.MinLength {
		return Repeat{}, false
	}
	if length > opts.MaxLength {
		endFrame = startFrame + int(opts.MaxLength.Seconds()*float64(opts.FPS))
	}
	repeat := Repeat{Reference: ref, Start: toDuration(startFrame), End: toDuration(endFrame)}
	var total float64
	others := make([]int, 0, len(supporters))
	for other := range supporters {
		others = append(others, other)
	}
	sort.Ints(others)
	for _, other := range others {
		var sum float64
		for piece := firstPiece; piece <= lastPiece; piece++ {
			sum += hits[piece][other].score
		}
		score := sum / float64(lastPiece-firstPiece+1)
		repeat.Matches = append(repeat.Matches, RepeatMatch{Input: other, Start: toDuration(hits[firstPiece][other].offset), Score: score})
		total += score
	}
	repeat.Score = total / float64(len(others))
	return repeat, true
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
