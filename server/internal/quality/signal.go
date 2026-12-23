package quality

import (
	"math"
	"math/cmplx"
)

// transform is an in-place FFT; len(a) is a power of two.
func transform(a []complex128, inverse bool) {
	n := len(a)
	for i, j := 1, 0; i < n; i++ {
		b := n >> 1
		for ; j&b != 0; b >>= 1 {
			j ^= b
		}
		j ^= b
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
	step := -2 * math.Pi / float64(n)
	if inverse {
		step = -step
	}
	twiddle := make([]complex128, n/2)
	for i := range twiddle {
		twiddle[i] = cmplx.Rect(1, step*float64(i))
	}
	for l := 2; l <= n; l <<= 1 {
		half, stride := l/2, n/l
		for i := 0; i < n; i += l {
			for k := range half {
				t := a[i+k+half] * twiddle[k*stride]
				a[i+k+half] = a[i+k] - t
				a[i+k] += t
			}
		}
	}
}

const (
	block  = 512 // points of a line looked at together
	groups = 32  // of 8 frequencies each
	// leastVariance: a flat line says nothing (10-bit values).
	leastVariance = 100
	// Measured (ADR 0072): above, noise covers everything; below, the picture has
	// no detail to judge by.
	noisyFloor  = 45.0
	leastDetail = 8.0
)

// fineDetail is how far, in dB, the finest details of a picture stand above its
// noise: those between 53 and 69 % of what its width or height can carry, that a
// 1080p picture made larger does not have. ok is false when the picture cannot
// tell (dark, flat, out of focus, or full of noise).
func fineDetail(picture []uint16, width, height int) (contrast float64, ok bool) {
	contrast = math.Inf(-1)
	for _, across := range []bool{true, false} {
		s := spectrum(picture, width, height, across)
		if s == nil {
			continue
		}
		floor := average(s[29:32])
		if floor > noisyFloor || average(s[6:11])-floor < leastDetail {
			continue
		}
		contrast, ok = max(contrast, average(s[17:22])-floor), true
	}
	if !ok {
		return 0, false
	}
	return contrast, true
}

// spectrum is the mean power of the rows (or columns) of a picture, in dB, from
// the coarsest details to the finest.
func spectrum(p []uint16, width, height int, across bool) []float64 {
	length, lines := width, height
	if !across {
		length, lines = height, width
	}
	var window [block]float64
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/block)
	}
	power := make([]float64, groups)
	a := make([]complex128, block)
	seen := 0
	for line := 4; line < lines; line += 8 {
		for start := 0; start+block <= length; start += block / 2 {
			at, stride := line*width+start, 1
			if !across {
				at, stride = start*width+line, width
			}
			mean, square := 0.0, 0.0
			for i := range a {
				v := float64(p[at+i*stride])
				a[i] = complex(v, 0)
				mean += v
				square += v * v
			}
			mean /= block
			if square/block-mean*mean < leastVariance {
				continue
			}
			for i := range a {
				a[i] = complex((real(a[i])-mean)*window[i], 0)
			}
			transform(a, false)
			for k := range block / 2 {
				power[k/8] += real(a[k])*real(a[k]) + imag(a[k])*imag(a[k])
			}
			seen++
		}
	}
	if seen == 0 {
		return nil
	}
	for i := range power {
		power[i] = 10 * math.Log10(power[i]/float64(seen)+1e-9)
	}
	return power
}

func average(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t / float64(len(v))
}

// lag is how much later y is than x, in seconds, within ±most: the peak of their
// phase correlation. clarity is how many times that peak stands above the rest:
// tracks with nothing in common stay under 6.
func lag(x, y []float64, rate int, most float64) (seconds, clarity float64) {
	n := 1
	for n < 2*max(len(x), len(y), 1) {
		n <<= 1
	}
	a, b := make([]complex128, n), make([]complex128, n)
	for i, v := range x {
		a[i] = complex(v, 0)
	}
	for i, v := range y {
		b[i] = complex(v, 0)
	}
	transform(a, false)
	transform(b, false)
	for i := range a {
		c := b[i] * cmplx.Conj(a[i])
		f := float64(min(i, n-i)) * float64(rate) / float64(n)
		m := cmplx.Abs(c)
		if m == 0 || f < 60 || f > 0.45*float64(rate) {
			a[i] = 0
			continue
		}
		a[i] = c / complex(m, 0)
	}
	transform(a, true)
	reach := min(int(most*float64(rate)), n/2-1)
	best, at, sum := 0.0, 0, 0.0
	for d := -reach; d <= reach; d++ {
		v := math.Abs(real(a[(d+n)%n]))
		sum += v * v
		if v > best {
			best, at = v, d
		}
	}
	if sum == 0 {
		return 0, 0
	}
	return float64(at) / float64(rate), best / math.Sqrt(sum/float64(2*reach+1))
}
