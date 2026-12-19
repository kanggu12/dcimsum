package example

import (
	"math"
	"time"
)

// Numbers that look like chance and are not: each comes from a seed, what it is of, and a time.

// seedOf is the seed of a name (FNV-1a).
func seedOf(name string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(name); i++ {
		h = (h ^ uint64(name[i])) * 1099511628211
	}
	return h
}

// mix stirs a seed and two numbers into one (splitmix64's last steps).
func mix(seed uint64, what, i int64) uint64 {
	z := seed + uint64(what)*0x9e3779b97f4a7c15 + uint64(i)*0xbf58476d1ce4e5b9
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// unit is a number from 0 up to 1.
func unit(seed uint64, what, i int64) float64 { return float64(mix(seed, what, i)>>11) / (1 << 53) }

// wander is a number from 0 to 1 that moves smoothly and turns about once in a period.
func wander(seed uint64, what int64, at time.Time, period time.Duration) float64 {
	x := float64(at.Unix()) / period.Seconds()
	i := math.Floor(x)
	f := x - i
	f = f * f * (3 - 2*f)
	a, b := unit(seed, what, int64(i)), unit(seed, what, int64(i)+1)
	return a + (b-a)*f
}

// day is the time of day as a wave: 1 in the middle of the afternoon, -1 in the small hours.
func day(at time.Time) float64 {
	h := float64(at.Unix()%86400) / 3600
	return math.Cos((h - 15) / 24 * 2 * math.Pi)
}

// The things a number can be of, so that two numbers of one machine do not move together.
const (
	ofJobs = iota
	ofBusy
	ofWait
	ofMemory
	ofInlet
	ofFan
	ofNet
	ofDisk
	ofGPU
	ofGPUTemp
	ofClock
	ofSerial
)

// jobLength is how long one job runs on a machine before the next takes its place.
const jobLength = 5 * time.Hour

// work is how busy a machine is kept, from 0 to 1: one job after another, with rests between
// them. What a job asks for comes on over ten minutes, as it does on a cluster.
func (m machine) work(at time.Time) float64 {
	if m.off() {
		return 0
	}
	// Machines do not change jobs all at once: each has its own hour for it.
	shift := int64(unit(m.seed, ofJobs, -1) * jobLength.Seconds())
	s := at.Unix() + shift
	n := s / int64(jobLength.Seconds())
	level := func(n int64) float64 {
		r := unit(m.seed, ofJobs, n)
		// How often there is a job: compute nodes are kept fuller than the rest.
		// The machine with the hot GPU never rests, or the GPU would be hot for no reason.
		if r > 0.78 && m.name != hotGPU {
			return 0.02
		}
		return 0.55 + 0.45*unit(m.seed, ofJobs, n+1<<20)
	}
	now := level(n)
	if in := float64(s%int64(jobLength.Seconds())) / 600; in < 1 {
		was := level(n - 1)
		return was + (now-was)*in
	}
	return now
}

func round(v float64, digits int) float64 {
	p := math.Pow10(digits)
	return math.Round(v*p) / p
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
