package pricing

import (
	"strings"
	"testing"
)

const csvTestHeader = "model,input_per_mtok,output_per_mtok,cache_read_per_mtok,cache_write_per_mtok,source\n"

func TestCSVRoundTrip(t *testing.T) {
	raw := csvTestHeader +
		"default,1,3,0.1,1.25,default\n" +
		"claude-sonnet-4-5,3,15,0.3,3.75,pricing\n" +
		"some/free-model,0,0,0,0,fallback\n"

	rows, err := ParseCSV(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	if rows[0].Model != "default" || rows[0].Price.Input != 1 || rows[0].Source != "default" {
		t.Errorf("unexpected default row: %+v", rows[0])
	}
	if rows[2].Model != "some/free-model" || rows[2].Source != "fallback" {
		t.Errorf("unexpected fallback row: %+v", rows[2])
	}

	var buf strings.Builder
	if err := WriteCSV(&buf, rows); err != nil {
		t.Fatalf("write: %v", err)
	}
	again, err := ParseCSV(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	if len(again) != len(rows) {
		t.Fatalf("round-trip rows = %d, want %d", len(again), len(rows))
	}
	for i := range rows {
		if rows[i].Model != again[i].Model || rows[i].Price != again[i].Price || rows[i].Source != again[i].Source {
			t.Errorf("row %d = %+v, want %+v", i, again[i], rows[i])
		}
	}
}

func TestCSVParseErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"empty", ""},
		{"missing column", "model,input_per_mtok,output_per_mtok,cache_read_per_mtok\ndefault,1,2,3\n"},
		{"unexpected column", "model,input_per_mtok,output_per_mtok,cache_read_per_mtok,cache_write_per_mtok,source,notes\nm,1,2,3,4,pricing,x\n"},
		{"bad number", csvTestHeader + "m,1,x,0,0,pricing\n"},
		{"negative", csvTestHeader + "m,-1,0,0,0,pricing\n"},
		{"nan", csvTestHeader + "m,NaN,0,0,0,pricing\n"},
		{"duplicate model", csvTestHeader + "m,1,0,0,0,pricing\nm,2,0,0,0,pricing\n"},
		{"empty model", csvTestHeader + ",1,0,0,0,pricing\n"},
		{"no rows", csvTestHeader},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ParseCSV(strings.NewReader(tt.body)); err == nil {
				t.Error("expected an error, got nil")
			}
		})
	}
}
