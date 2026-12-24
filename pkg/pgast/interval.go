package pgast

// Interval field bits of the first type modifier of an interval type in a
// TypeName (INTERVAL_MASK of PostgreSQL's datetime.h): INTERVAL DAY TO
// SECOND has IntervalDay|IntervalHour|IntervalMinute|IntervalSecond, and a
// plain INTERVAL with a precision has IntervalFull.
const (
	IntervalMonth  = 1 << 1
	IntervalYear   = 1 << 2
	IntervalDay    = 1 << 3
	IntervalHour   = 1 << 10
	IntervalMinute = 1 << 11
	IntervalSecond = 1 << 12
	IntervalFull   = 0x7FFF
)
