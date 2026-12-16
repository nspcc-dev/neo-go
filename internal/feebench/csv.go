package feebench

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
)

// WriteCSV writes samples to dir/name.csv with the given header.
// Each row contains the parameter values followed by the execution time in NOPs.
func WriteCSV(dir, name string, header []string, rows []Sample) error {
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(dir, name+".csv"))
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		record := make([]string, 0, len(r.Deps)+1)
		for _, d := range r.Deps {
			record = append(record, strconv.Itoa(d))
		}
		record = append(record, strconv.FormatFloat(r.Value, 'f', 6, 64))
		if err := w.Write(record); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}
