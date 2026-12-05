package platform

import "math"

func Finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func Clamp(value, low, high float64) float64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func SaturatingSub(value, sub uint32) uint32 {
	if value < sub {
		return 0
	}
	return value - sub
}
