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
