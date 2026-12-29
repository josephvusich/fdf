package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/josephvusich/fdf/report"
	"github.com/stretchr/testify/require"
)

func TestWriteReport_EmptyPath(t *testing.T) {
	assert := require.New(t)
	assert.NoError(writeReport("", nil, nil, nil, newDB()))
}

func TestWriteReport_ValidJSON(t *testing.T) {
	assert := require.New(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")

	pairs := [][]string{{"a.txt", "b.txt"}}
	namePairs := [][]string{{"c.txt", "d.txt"}}

	assert.NoError(writeReport(path, pairs, namePairs, nil, newDB()))

	data, err := os.ReadFile(path)
	assert.NoError(err)

	var r report.Report
	assert.NoError(json.Unmarshal(data, &r))
	assert.Equal(pairs, r.ContentMatches)
	assert.Equal(namePairs, r.NameMatches)
}

func TestWriteReport_EmptyData(t *testing.T) {
	assert := require.New(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")

	assert.NoError(writeReport(path, nil, nil, nil, newDB()))

	data, err := os.ReadFile(path)
	assert.NoError(err)

	var r report.Report
	assert.NoError(json.Unmarshal(data, &r))
	assert.Nil(r.ContentMatches)
	assert.Nil(r.NameMatches)
}

func TestWriteReport_InvalidPath(t *testing.T) {
	assert := require.New(t)
	err := writeReport("/nonexistent/dir/report.json", nil, nil, nil, newDB())
	assert.Error(err)
}

func TestWriteReport_Unmatched(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		files  map[string]string
		expect []string
	}{
		{"different contents", nil, map[string]string{"z": "1", "a": "22", "m": "333"}, []string{"a", "m", "z"}},
		{"some matched", nil, map[string]string{"a": "dup", "b": "dup", "c": "other"}, []string{"c"}},
		{"all matched", nil, map[string]string{"a": "dup", "b": "dup"}, nil},
		{"repeated root", []string{".", "."}, map[string]string{"a": "1"}, []string{"a"}},
		{"empty file", nil, map[string]string{"z": "1", "m": "", "a": "22"}, []string{"a", "m", "z"}},
		{"empty file, repeated root", []string{".", "."}, map[string]string{"a": ""}, []string{"a"}},
		{"empty files compared", []string{"-z", "0"}, map[string]string{"a": "", "b": ""}, nil},
		{"below --minimum-size", []string{"-z", "4"}, map[string]string{"a": "dup", "b": "dup", "c": "four", "d": "four"}, []string{"a", "b"}},
		{"nothing left after --skip-header", []string{"--skip-header", "3"}, map[string]string{"a": "dup", "b": "dup"}, []string{"a", "b"}},
		{"contents not compared", []string{"-m", "size"}, map[string]string{"a": "1", "b": "2"}, []string{"a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert := require.New(t)
			setupTestLayout(assert, &testLayout{}, func(*testLayout, func(*testLayout)) {
				for name, content := range c.files {
					assert.NoError(os.WriteFile(name, []byte(content), 0644))
				}
				scanner := newScanner()
				assert.NoError(scanner.Scan(scanner.options.ParseArgs(append([]string{"fdf"}, c.args...))...))
				assert.NoError(writeReport("report.json", scanner.table.pairs, scanner.table.namePairs, scanner.table.tooSmall, scanner.table.db))

				data, err := os.ReadFile("report.json")
				assert.NoError(err)
				var r report.Report
				assert.NoError(json.Unmarshal(data, &r))
				assert.NotNil(r.Unmatched)
				var names []string
				for _, path := range r.Unmatched {
					names = append(names, filepath.Base(path))
				}
				assert.Equal(c.expect, names)
			})
		})
	}
}
