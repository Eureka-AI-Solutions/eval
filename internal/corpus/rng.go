package corpus

type Rand struct{ state uint64 }

func NewRand(seed uint64) *Rand { return &Rand{state: seed} }

func (r *Rand) Uint64() uint64 {
	r.state += 0x9E3779B97F4A7C15
	z := r.state
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// IntN returns 0..n-1; modulo bias is below 1e-16 for the small n used here
func (r *Rand) IntN(n int) int { return int(r.Uint64() % uint64(n)) }

// Between returns lo..hi inclusive
func (r *Rand) Between(lo, hi int) int { return lo + r.IntN(hi-lo+1) }

func (r *Rand) Chance(p float64) bool { return float64(r.Uint64()>>11)/(1<<53) < p }

func Pick[T any](r *Rand, xs []T) T { return xs[r.IntN(len(xs))] }

// Sample returns k distinct items, leaving xs untouched
func Sample[T any](r *Rand, xs []T, k int) []T {
	c := append([]T(nil), xs...)
	for i := 0; i < k; i++ {
		j := i + r.IntN(len(c)-i)
		c[i], c[j] = c[j], c[i]
	}
	return c[:k]
}

func Shuffle[T any](r *Rand, xs []T) {
	for i := len(xs) - 1; i > 0; i-- {
		j := r.IntN(i + 1)
		xs[i], xs[j] = xs[j], xs[i]
	}
}

// DocSeed derives the seed of filler document i, attempt a, from the corpus seed,
// so every document depends only on (seed, i) and never on the ones before it
func DocSeed(seed uint64, i, attempt int) uint64 {
	r := NewRand(seed ^ uint64(i)*0xD1B54A32D192ED03 ^ uint64(attempt)*0x8CB92BA72F3D8DD7)
	return r.Uint64()
}
