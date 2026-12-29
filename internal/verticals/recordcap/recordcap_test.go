package recordcap_test

import (
	"testing"

	"github.com/abeta-dev/sdui-bff/internal/verticals/recordcap"
)

func TestAppendKeepsMostRecent(t *testing.T) {
	t.Parallel()
	var recs []int
	for i := 0; i < recordcap.MaxRecords+250; i++ {
		recs = recordcap.Append(recs, i)
	}
	if len(recs) != recordcap.MaxRecords {
		t.Fatalf("len = %d, want %d", len(recs), recordcap.MaxRecords)
	}
	if recs[0] != 250 || recs[len(recs)-1] != recordcap.MaxRecords+249 {
		t.Fatalf("kept [%d..%d], want [250..%d]", recs[0], recs[len(recs)-1], recordcap.MaxRecords+249)
	}
}

func TestAppendUnderCapKeepsAll(t *testing.T) {
	t.Parallel()
	recs := recordcap.Append([]string{"a"}, "b")
	if len(recs) != 2 || recs[0] != "a" || recs[1] != "b" {
		t.Fatalf("got %v", recs)
	}
}

func TestAppendEvictReportsDroppedRecords(t *testing.T) {
	t.Parallel()
	index := map[int]bool{}
	var recs []int
	for i := 0; i < recordcap.MaxRecords+3; i++ {
		index[i] = true
		recs = recordcap.AppendEvict(recs, i, func(old int) { delete(index, old) })
	}
	if len(index) != recordcap.MaxRecords || index[0] || index[2] || !index[3] {
		t.Fatalf("index has %d entries (0:%v 2:%v 3:%v), want the 3 oldest evicted", len(index), index[0], index[2], index[3])
	}
}

func TestAppendPastCapDoesNotAllocate(t *testing.T) {
	recs := make([]*int, 0, recordcap.MaxRecords+1)
	for i := 0; i < recordcap.MaxRecords; i++ {
		recs = recordcap.Append(recs, new(int))
	}
	v := new(int)
	allocs := testing.AllocsPerRun(100, func() {
		recs = recordcap.Append(recs, v)
	})
	if allocs != 0 {
		t.Fatalf("Append at the cap allocated %.1f times per call, want 0", allocs)
	}
	// The slot past the kept records is zeroed, so the dropped pointer can be collected.
	if tail := recs[:cap(recs)][recordcap.MaxRecords]; tail != nil {
		t.Fatalf("stale pointer left past the cap: %p", tail)
	}
}
