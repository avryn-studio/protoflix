package brandart

import (
	"math"
	"math/rand/v2"
)

// Scene is a coast before sunrise. Light goes from 0, the night, to 1, the day:
// it rises while an installation goes on.
type Scene struct {
	w, h    int
	back    []float64 // height of each range, by column
	far     []float64
	near    []float64
	grain   []float32
	stars   [][3]float64
	horizon float64
	road    []float32 // on the water, how much of the sun each pixel holds
	veil    []float32 // where the text is, by column
}

// NewScene draws nothing yet: the shapes only, always the same.
func NewScene(w, h int) *Scene {
	s := &Scene{w: w, h: h, horizon: float64(h) * 0.63}
	r := rand.New(rand.NewPCG(7, 1895))
	fw, fh := float64(w), float64(h)
	// ridge joins given points (x, height above the base, in parts of the picture)
	// by broken lines, halved again and again: crests, not waves.
	ridge := func(base, rough float64, points ...[2]float64) []float64 {
		line := points
		for range 9 {
			next := make([][2]float64, 0, 2*len(line))
			for i := 1; i < len(line); i++ {
				p, q := line[i-1], line[i]
				gap := q[0] - p[0]
				next = append(next, p, [2]float64{p[0] + gap*(0.42+r.Float64()*0.16), (p[1]+q[1])/2 + (r.Float64()-0.5)*gap*rough})
			}
			line = append(next, line[len(line)-1])
		}
		out, i := make([]float64, w), 1
		for x := range out {
			t := float64(x) / fw
			for i < len(line)-1 && line[i][0] < t {
				i++
			}
			p, q := line[i-1], line[i]
			out[x] = fh * (base - p[1] - (q[1]-p[1])*clamp((t-p[0])/(q[0]-p[0])))
		}
		return out
	}
	// The range opens where the sun comes up.
	s.back = ridge(0.63, 0.34, [2]float64{0, .13}, [2]float64{.2, .20}, [2]float64{.36, .12}, [2]float64{.47, .235}, [2]float64{.6, .10},
		[2]float64{.735, .035}, [2]float64{.83, .10}, [2]float64{.93, .215}, [2]float64{1, .16})
	s.far = ridge(0.632, 0.24, [2]float64{0, .05}, [2]float64{.3, .10}, [2]float64{.52, .07}, [2]float64{.66, .012}, [2]float64{.80, .008},
		[2]float64{.9, .075}, [2]float64{1, .10})
	s.near = ridge(1, 0.10, [2]float64{0, .16}, [2]float64{.3, .06}, [2]float64{.55, .05}, [2]float64{.78, .115}, [2]float64{1, .215})
	for range 110 {
		s.stars = append(s.stars, [3]float64{r.Float64() * fw, math.Pow(r.Float64(), 1.4) * s.horizon * 0.85, 0.35 + r.Float64()*0.65})
	}
	s.grain = make([]float32, 4096)
	for i := range s.grain {
		s.grain[i] = float32(r.Float64()+r.Float64()-1) * 1.1
	}
	// What does not follow the light is worked out once: the day rises while the PC
	// is at work.
	unit := fh / 580
	first := int(math.Ceil(s.horizon))
	s.road = make([]float32, w*(h-first))
	for y := first; y < h; y++ {
		depth := (float64(y) - s.horizon) / (fh - s.horizon)
		for x := range w {
			// The sun's road: short waves, wider as they come near.
			fx := float64(x)
			wave := math.Sin(math.Pow(depth, 0.62)*74 + math.Sin(fx/unit*0.021+depth*9)*1.3)
			width := (15 + 95*depth) * unit
			s.road[(y-first)*w+x] = float32(math.Exp(-math.Pow((fx-fw*0.735)/width, 2)) * smooth(wave*0.9+0.1) * (1 - depth*0.75))
		}
	}
	s.veil = make([]float32, w)
	for x := range s.veil {
		s.veil[x] = float32((1 - smooth((float64(x)/fw-0.22)/0.62)) * 0.90)
	}
	return s
}

type rgb [3]float64

func mix(a, b rgb, t float64) rgb {
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func clamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func smooth(v float64) float64 { v = clamp(v); return v * v * (3 - 2*v) }

// Draw paints the scene over the whole canvas, which has its size. shade
// darkens it under a page of controls: 0 for none.
func (s *Scene) Draw(c *Canvas, light, shade float64) {
	light = clamp(light)
	top := mix(rgb{8, 12, 24}, rgb{44, 62, 104}, light)
	low := mix(rgb{38, 58, 98}, rgb{232, 150, 98}, math.Pow(light, 1.2))
	sunColor := mix(rgb{196, 208, 236}, rgb{255, 226, 178}, light)
	waterTop := mix(rgb{26, 41, 70}, rgb{168, 110, 88}, math.Pow(light, 1.3))
	waterLow := mix(rgb{6, 8, 13}, rgb{22, 27, 46}, light)
	farColor := mix(rgb{15, 23, 41}, rgb{66, 58, 82}, light)
	backColor := mix(rgb{23, 35, 61}, rgb{118, 88, 104}, light)
	nearColor := mix(rgb{5, 6, 9}, rgb{15, 15, 23}, light)
	bg := rgb{10, 10, 11}

	w, h, hz := float64(s.w), float64(s.h), s.horizon
	unit := h / 580
	sunX, sunR := w*0.735, 27*unit
	sunY := hz + sunR*1.6 - light*h*0.20
	// The glow by distance, two steps a pixel.
	glow := make([]float32, 2*int(w+h)+2)
	for i := range glow {
		glow[i] = float32(math.Exp(-float64(i)/2/(h*0.62*0.21)) * (0.20 + 0.42*light))
	}
	road := float32(0.16 + 0.62*light)
	sun, back, far, near, dark := sunColor.pixel(), backColor.pixel(), farColor.pixel(), nearColor.pixel(), bg.pixel()
	first := int(math.Ceil(hz))

	for y := range s.h {
		fy := float64(y)
		var base pixel
		if y < first {
			base = mix(top, low, math.Pow(fy/hz, 2.1)).pixel()
		} else {
			base = mix(waterTop, waterLow, math.Pow((fy-hz)/(h-hz), 0.55)).pixel()
		}
		// The room stays dark at the bottom too.
		foot := float32(math.Max(smooth((fy/h-0.70)/0.30)*0.72, shade))
		row := c.Pix[y*s.w*4 : (y+1)*s.w*4]
		for x := range s.w {
			k := base
			if n := float32(clamp(fy - s.near[x] + 0.5)); n >= 1 {
				k = near
			} else {
				if y >= first {
					k = k.to(sun, s.road[(y-first)*s.w+x]*road)
				} else if f := float32(clamp(fy - s.far[x] + 0.5)); f >= 1 {
					k = far
				} else {
					if b := float32(clamp(fy - s.back[x] + 0.5)); b >= 1 {
						k = back
					} else {
						dx, dy := float64(x)-sunX, fy-sunY
						d := math.Sqrt(dx*dx + dy*dy)
						k = k.to(sun, glow[int(d*2)])
						if d < sunR+0.5 {
							k = k.to(sun, float32(math.Min(sunR+0.5-d, 1)*0.97))
						}
						k = k.to(back, b)
					}
					k = k.to(far, f)
				}
				k = k.to(near, n)
			}
			k = k.to(dark, max(s.veil[x], foot))
			n := s.grain[(x*31+y*1973+(x*y)%61)&4095] + 0.5
			row[x*4], row[x*4+1], row[x*4+2] = uint8(max(k.b+n, 0)), uint8(max(k.g+n, 0)), uint8(max(k.r+n, 0))
		}
	}
	if a := (1 - light*1.35) * (1 - shade); a > 0 {
		for _, st := range s.stars {
			x := int(st[0])
			if st[1] < min(s.back[x], s.far[x])-2*unit {
				c.Fill(Circle(st[0], st[1], (0.45+st[2]*0.55)*unit), Hex(0xffffff).Alpha(a*st[2]*0.75*(1-float64(s.veil[x]))))
			}
		}
	}
}

// pixel is a colour as the inner loop mixes it. None comes near 255: no upper
// bound is needed there.
type pixel struct{ r, g, b float32 }

func (c rgb) pixel() pixel { return pixel{float32(c[0]), float32(c[1]), float32(c[2])} }

func (p pixel) to(q pixel, t float32) pixel {
	return pixel{p.r + (q.r-p.r)*t, p.g + (q.g-p.g)*t, p.b + (q.b-p.b)*t}
}
