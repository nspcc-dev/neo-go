package feebench

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// WriteCSV writes samples to dir/name.csv with the given header.
// Each row contains the parameter values followed by the execution time in NOPs.
func WriteCSV(t testing.TB, dir, name string, header []string, rows []Sample) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, os.ModePerm))
	f, err := os.Create(filepath.Join(dir, name+".csv"))
	require.NoError(t, err)
	defer func() {
		require.NoError(t, f.Close())
	}()
	w := csv.NewWriter(f)
	require.NoError(t, w.Write(header))
	for _, r := range rows {
		record := make([]string, 0, len(r.Deps)+1)
		for _, d := range r.Deps {
			record = append(record, fmt.Sprint(d))
		}
		record = append(record, strconv.FormatFloat(r.Value, 'f', 6, 64))
		require.NoError(t, w.Write(record))
	}
	w.Flush()
	require.NoError(t, w.Error())
}
