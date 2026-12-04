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
