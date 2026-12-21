package bankstatement

import (
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

// TestParseBIFFSharedStringsHugeExtDoesNotAllocate guards against a crafted
// SST record that declares a huge unique count and a 4 GiB ext block. The
// parser must fail fast on truncation instead of pre-allocating.
func TestParseBIFFSharedStringsHugeExtDoesNotAllocate(t *testing.T) {
	sst := make([]byte, 0, 32)
	sst = binary.LittleEndian.AppendUint32(sst, 0xFFFFFFFF) // total
	sst = binary.LittleEndian.AppendUint32(sst, 12_000_000) // unique (< MaxRows*MaxColumns)
	sst = binary.LittleEndian.AppendUint16(sst, 1)          // cch
	sst = append(sst, 0x0C)                                 // flags: rich + ext
	sst = binary.LittleEndian.AppendUint16(sst, 0xFFFF)     // rich runs
	sst = binary.LittleEndian.AppendUint32(sst, 0xFFFFFFFF) // ext bytes
	sst = append(sst, 'A')

	start := time.Now()
	_, err := parseBIFFSharedStrings([][]byte{sst}, DefaultLimits())
	if err == nil || !errors.Is(err, ErrMalformedWorkbook) {
		t.Fatalf("expected malformed workbook error, got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("parse took too long: %v", time.Since(start))
	}

	allocs := testing.AllocsPerRun(5, func() {
		_, _ = parseBIFFSharedStrings([][]byte{sst}, DefaultLimits())
	})
	if allocs > 50 {
		t.Fatalf("unexpected allocations: %v", allocs)
	}
}

func TestSSTCursorReadRawRejectsOversizedRequests(t *testing.T) {
	cur := &sstCursor{parts: [][]byte{{1, 2}, {3}}}
	if _, ok := cur.readRaw(-1); ok {
		t.Fatal("negative read should fail")
	}
	if _, ok := cur.readRaw(int(^uint(0) >> 1)); ok {
		t.Fatal("oversized read should fail")
	}
	if !cur.skip(2) {
		t.Fatal("skip within bounds should succeed")
	}
	b, ok := cur.readRaw(1)
	if !ok || b[0] != 3 {
		t.Fatalf("readRaw after skip = %v %v", b, ok)
	}
	if cur.skip(1) {
		t.Fatal("skip past end should fail")
	}
}
