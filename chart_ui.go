package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"math"
)

func selectedIndex(i, n int) int {
	if n <= 0 {
		return 0
	}
	return max(0, min(i, n-1))
}
func nearestIndex(xs []float64, x float64) int {
	if len(xs) == 0 {
		return 0
	}
	best := 0
	distance := math.Abs(xs[0] - x)
	for i := 1; i < len(xs); i++ {
		if d := math.Abs(xs[i] - x); d < distance {
			best = i
			distance = d
		}
	}
	return best
}

// Native buttons also provide a keyboard-accessible alternative to chart hover.
func (a *workspace) chartStepper(c *ui.Context, key string, index *int, n int) {
	if n < 1 {
		return
	}
	*index = selectedIndex(*index, n)
	ui.Row(c.Key(key)).Gap(8).Children(func() {
		ui.Text(c, a.tr("Sample inspector")).FontSize(11).Bold()
		ui.Spacer(c)
		if ui.Button(c, a.tr("Previous sample")).Disabled(*index == 0).Clicked() {
			*index--
		}
		ui.Text(c, fmt.Sprintf("%d / %d", *index+1, n)).FontSize(11).FontFeatures("tnum")
		if ui.Button(c, a.tr("Next sample")).Disabled(*index == n-1).Clicked() {
			*index++
		}
	})
}
func chartPointer(e ui.Element, left, right float32, xs []float64) (int, bool) {
	x, _, over := e.PointerPosition()
	w := e.Bounds().W - left - right
	if !over || w <= 0 || x < left || x > left+w || len(xs) == 0 {
		return 0, false
	}
	return nearestIndex(xs, float64((x-left)/w)), true
}

// A rounded scale keeps low-rate observations readable instead of forcing
// them into the bottom of a 1 Mbps graph.
func niceTop(value, minValue float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return minValue
	}
	value = math.Max(value, minValue)
	base := math.Pow(10, math.Floor(math.Log10(value)))
	for _, m := range []float64{1, 2, 5, 10} {
		if m*base >= value {
			return m * base
		}
	}
	return value
}
func axisValue(value, top float64) string {
	digits := 1
	if top < 1 {
		digits = min(6, max(2, int(math.Ceil(-math.Log10(top)))+1))
	}
	return fmt.Sprintf("%.*f", digits, value)
}

// A viewport changes only what is shown, never the original measurements.
// Pan is the normalized offset through the available travel range.
type chartWindow struct {
	zoom int
	pan  float64
}

func (v *chartWindow) reset() { *v = chartWindow{} }
func (v chartWindow) bounds() (float64, float64) {
	z := []float64{1, .5, .25}[selectedIndex(v.zoom, 3)]
	pan := v.pan
	if math.IsNaN(pan) || math.IsInf(pan, 0) {
		pan = 0
	}
	lo := max(0, min(1, pan)) * (1 - z)
	return lo, lo + z
}
func (v chartWindow) project(x float64) (float64, bool) {
	lo, hi := v.bounds()
	if x < lo-1e-10 || x > hi+1e-10 || math.IsNaN(x) {
		return 0, false
	}
	return max(0, min(1, (x-lo)/(hi-lo))), true
}
func (a *workspace) chartWindowControls(c *ui.Context, key string, v *chartWindow) {
	t := c.Theme()
	ui.Row(c.Key(key)).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.tr("View range")).FontSize(11).TextColor(t.TextMuted)
		if ui.Segmented(c.Key("zoom"), &v.zoom, a.tr("Full"), "2×", "4×").Label(a.tr("View range")).Changed() {
			if v.zoom == 0 {
				v.pan = 0
			}
		}
		ui.Spacer(c)
		if ui.Button(c, a.tr("Reset view")).Disabled(v.zoom == 0).Clicked() {
			v.reset()
		}
	})
	if v.zoom > 0 {
		ui.Row(c.Key(key + "-pan")).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.tr("Pan")).FontSize(11).TextColor(t.TextMuted)
			ui.Slider(c.Key("pan-slider"), &v.pan, 0, 1).Label(a.tr("Pan chart")).Step(.01).Grow(1)
			lo, hi := v.bounds()
			ui.Textf(c, "%.0f–%.0f%%", lo*100, hi*100).Width(75).FontSize(10).FontFeatures("tnum")
		})
	}
}
