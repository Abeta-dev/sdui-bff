// Package recordcap bounds the in-memory record lists that the showcase
// verticals keep in process-global state, so a stream of orders, bookings or
// transfers cannot grow memory without limit.
package recordcap

// MaxRecords is the number of most recent records each vertical keeps.
const MaxRecords = 1000

// Append adds rec to records and drops the oldest entries beyond MaxRecords.
func Append[T any](records []T, rec T) []T {
	records = append(records, rec)
	if over := len(records) - MaxRecords; over > 0 {
		// Copy into a fresh slice so the dropped records can be collected.
		kept := make([]T, MaxRecords, MaxRecords+1)
		copy(kept, records[over:])
		return kept
	}
	return records
}
