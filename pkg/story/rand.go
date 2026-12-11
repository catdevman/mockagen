package story

import "math/rand/v2"

// splitmix mixes a seed and a stream id into a PCG seed. The story
// stream and the filler stream have to be distinct: reseeding the
// filler is supposed to change streets and leave the plot's ids alone,
// which it cannot do if they share one RNG.
func splitmix(seed, stream uint64) uint64 {
	x := seed + stream*0x9E3779B97F4A7C15
	x = (x ^ (x >> 30)) * 0xBF58476D1CE4E5B9
	x = (x ^ (x >> 27)) * 0x94D049BB133111EB
	return x ^ (x >> 31)
}

// newRNG is the story-seed stream for cast index. Index 0 is the first
// program the session runs, which is the catalog when there is one, so
// two sessions that both build the catalog and then one plot draw the
// same ids.
func newRNG(seed int64, index int) *rand.Rand {
	a := splitmix(uint64(seed), uint64(index)+1)
	b := splitmix(a, 0xA5A5)
	return rand.New(rand.NewPCG(a, b))
}

// deriveFiller is the filler seed stored beside the story seed. A
// caller that passes an override wants streets to move and the plot
// to stay, so the derived value is not used.
func deriveFiller(story int64, override *int64) int64 {
	if override != nil {
		return *override
	}
	return int64(splitmix(uint64(story), 0xF111E2))
}
