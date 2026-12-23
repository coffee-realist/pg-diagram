//go:build !race

package layout

// raceEnabled reports whether the race detector is on: timing tests skip.
const raceEnabled = false
