package pricing

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// CSVRow is one row in a pricing CSV export/import. Source is informational:
// "default" for the fallback row, "pricing" for an explicitly priced model and
// "fallback" for a used model still priced by the default entry.
type CSVRow struct {
	Model  string
	Price  ModelPrice
	Source string
}

var csvHeader = []string{
	"model",
	"input_per_mtok",
	"output_per_mtok",
	"cache_read_per_mtok",
	"cache_write_per_mtok",
	"source",
}

// ParseCSV reads a pricing table. The five rate columns are required; an
// optional source column is accepted and preserved for export. A row with
// model "default" is the fallback price. Every rate must be finite and
// non-negative.
func ParseCSV(r io.Reader) ([]CSVRow, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1

	header, err := cr.Read()
	if err != nil {
		if err == io.EOF {
			return nil, fmt.Errorf("csv is empty")
		}
		return nil, fmt.Errorf("read csv header: %w", err)
	}

	idx := make(map[string]int, len(header))
	for i, raw := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff")))
		if key == "" {
			continue
		}
		if _, exists := idx[key]; exists {
			return nil, fmt.Errorf("duplicate csv column %q", key)
		}
		idx[key] = i
	}
	for _, col := range csvHeader[:5] {
		if _, ok := idx[col]; !ok {
			return nil, fmt.Errorf("missing csv column %q", col)
		}
	}
	for key := range idx {
		allowed := false
		for _, col := range csvHeader {
			if key == col {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("unexpected csv column %q", key)
		}
	}

	get := func(record []string, name string) string {
		i, ok := idx[name]
		if !ok || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}

	var rows []CSVRow
	seen := make(map[string]bool)
	for line := 2; ; line++ {
		record, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read csv line %d: %w", line, err)
		}
		if len(record) == 1 && strings.TrimSpace(record[0]) == "" {
			continue
		}

		model := get(record, "model")
		if model == "" {
			return nil, fmt.Errorf("line %d: empty model", line)
		}
		if seen[model] {
			return nil, fmt.Errorf("line %d: duplicate model %q", line, model)
		}
		seen[model] = true

		price := ModelPrice{}
		values := []struct {
			name string
			dst  *float64
		}{
			{"input_per_mtok", &price.Input},
			{"output_per_mtok", &price.Output},
			{"cache_read_per_mtok", &price.CacheRead},
			{"cache_write_per_mtok", &price.CacheWrite},
		}
		for _, f := range values {
			raw := get(record, f.name)
			if raw == "" {
				return nil, fmt.Errorf("line %d (%s): missing %s", line, model, f.name)
			}
			n, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return nil, fmt.Errorf("line %d (%s): invalid %s %q", line, model, f.name, raw)
			}
			if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
				return nil, fmt.Errorf("line %d (%s): %s must be a finite number >= 0", line, model, f.name)
			}
			*f.dst = n
		}

		source := get(record, "source")
		if source == "" {
			source = "pricing"
		}
		rows = append(rows, CSVRow{Model: model, Price: price, Source: source})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("csv contains no data rows")
	}
	return rows, nil
}

// WriteCSV writes a pricing table with a stable header. The source column is
// informational and is not used when importing.
func WriteCSV(w io.Writer, rows []CSVRow) error {
	cr := csv.NewWriter(w)
	if err := cr.Write(csvHeader); err != nil {
		return err
	}
	for _, r := range rows {
		source := r.Source
		if source == "" {
			source = "pricing"
		}
		record := []string{
			r.Model,
			formatRate(r.Price.Input),
			formatRate(r.Price.Output),
			formatRate(r.Price.CacheRead),
			formatRate(r.Price.CacheWrite),
			source,
		}
		if err := cr.Write(record); err != nil {
			return err
		}
	}
	cr.Flush()
	return cr.Error()
}

func formatRate(n float64) string {
	return strconv.FormatFloat(n, 'f', -1, 64)
}
