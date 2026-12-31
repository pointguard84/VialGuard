package main

import (
	"math"
	"math/rand"
)

// SampleTruncatedGaussian returns a human-like randomized delay in [minMs, maxMs]
// using a Box-Muller normal distribution centered in the interval.
func SampleTruncatedGaussian(minMs, maxMs float64, rng *rand.Rand) float64 {
	low := math.Min(minMs, maxMs)
	high := math.Max(minMs, maxMs)
	if high-low <= 0.1 {
		return math.Round(low)
	}
	mean := (low + high) / 2.0
	stdDev := (high - low) / 4.2

	for i := 0; i < 10; i++ {
		u1 := math.Max(1e-7, rng.Float64())
		u2 := rng.Float64()
		z := math.Sqrt(-2.0*math.Log(u1)) * math.Cos(2.0*math.Pi*u2)
		sample := mean + z*stdDev
		if sample >= low && sample <= high {
			return math.Round(sample)
		}
	}
	return math.Round(math.Max(low, math.Min(high, mean)))
}

// SampleMinPlusRandom100Ms takes the user's entered minimum ms value and automatically
// adds a human-like randomized delay between 0 and 100 ms.
func SampleMinPlusRandom100Ms(minMs int, rng *rand.Rand) float64 {
	low := float64(maxInt(0, minMs))
	return SampleTruncatedGaussian(low, low+float64(AutoRandomDelayMs), rng)
}

func EvaluateThreshold(reading *VitalReading, rule PotionRule) bool {
	if reading == nil || !rule.Enabled {
		return false
	}
	if rule.ThresholdMode == "absolute" {
		return reading.Current <= rule.ThresholdValue
	}
	if !reading.HasPercent {
		return false
	}
	return reading.Percent <= rule.ThresholdValue
}
