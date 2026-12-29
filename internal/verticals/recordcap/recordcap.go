// Package recordcap bounds the in-memory record lists that the showcase
// verticals keep in process-global state, so a stream of orders, bookings,
// transfers or swipes cannot grow memory without limit.
package recordcap

// MaxRecords is the number of most recent records each vertical keeps.
const MaxRecords = 1000

// Append adds rec to records and drops the oldest entries beyond MaxRecords.
func Append[T any](records []T, rec T) []T {
	return AppendEvict(records, rec, nil)
}

// AppendEvict is Append that first passes each dropped record to evict (when
// evict is non-nil), so callers can remove it from an index such as a map.
//
// Past the cap it shifts the kept records down in place instead of copying
// them to a new array, so a full list costs no allocation per write. The
// vacated tail is zeroed, so dropped records hold no references and can be
// collected.
func AppendEvict[T any](records []T, rec T, evict func(T)) []T {
	records = append(records, rec)
	over := len(records) - MaxRecords
	if over <= 0 {
		return records
	}
	if evict != nil {
		for _, old := range records[:over] {
			evict(old)
		}
	}
	copy(records, records[over:])
	clear(records[MaxRecords:])
	return records[:MaxRecords]
}
