package whochart

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"sync"

	"github.com/xuri/excelize/v2"
)

//go:embed data/*.xlsx data/sources.json
var files embed.FS

const manifestSHA = "87da1d96f4895b033024d7355249d92b9e52d190dd35b4c8931163bf9b22284c"

type Source struct {
	Step        float64  `json:"step"`
	File        string   `json:"file"`
	Indicator   string   `json:"indicator"`
	Title       string   `json:"title"`
	Unit        string   `json:"unit"`
	Sex         string   `json:"sex"`
	URL         string   `json:"url"`
	Page        string   `json:"page"`
	SHA256      string   `json:"sha256"`
	Accessed    string   `json:"accessed"`
	Year        string   `json:"year"`
	Attribution string   `json:"attribution"`
	Sheet       string   `json:"sheet"`
	Headers     []string `json:"headers"`
	Rows        int      `json:"rows"`
	MinIndex    float64  `json:"min_index"`
	MaxIndex    float64  `json:"max_index"`
	Axis        string   `json:"axis"`
}

type Table struct {
	Source Source
	Rows   []Row
}

var loadTables = sync.OnceValues(func() ([]Table, error) {
	b, err := files.ReadFile("data/sources.json")
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != manifestSHA {
		return nil, fmt.Errorf("chart manifest hash mismatch")
	}
	var sources []Source
	if err := json.Unmarshal(b, &sources); err != nil {
		return nil, err
	}
	if len(sources) != 18 {
		return nil, fmt.Errorf("unexpected chart source count")
	}
	var tables []Table
	keys := map[string]bool{}
	for _, source := range sources {
		key := source.Indicator + "/" + source.Sex + "/" + source.Axis
		if keys[key] || source.Sex != "male" && source.Sex != "female" {
			return nil, fmt.Errorf("invalid chart source identity")
		}
		keys[key] = true
		b, err := files.ReadFile("data/" + source.File)
		if err != nil {
			return nil, err
		}
		t, err := readTable(source, b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", source.File, err)
		}
		tables = append(tables, t)
	}
	return tables, nil
})

func Tables() ([]Table, error) {
	tables, err := loadTables()
	if err != nil {
		return nil, err
	}
	out := make([]Table, len(tables))
	for i, t := range tables {
		out[i] = t
		out[i].Rows = append([]Row(nil), t.Rows...)
		out[i].Source.Headers = append([]string(nil), t.Source.Headers...)
	}
	return out, nil
}

func readTable(source Source, data []byte) (Table, error) {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != source.SHA256 {
		return Table{}, fmt.Errorf("source hash mismatch")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return Table{}, err
	}
	defer f.Close()
	if !reflect.DeepEqual(f.GetSheetList(), []string{source.Sheet}) {
		return Table{}, fmt.Errorf("source sheet mismatch")
	}
	records, err := f.GetRows(source.Sheet, excelize.Options{RawCellValue: true})
	if err != nil {
		return Table{}, err
	}
	if len(records) != source.Rows+1 || !reflect.DeepEqual(records[0], source.Headers) {
		return Table{}, fmt.Errorf("source shape mismatch")
	}
	columns := map[string]int{}
	for i, h := range records[0] {
		if _, exists := columns[h]; exists {
			return Table{}, fmt.Errorf("duplicate column")
		}
		columns[h] = i
	}
	var indices [7]int
	for i, name := range []string{"SD3neg", "SD2neg", "SD1neg", "SD0", "SD1", "SD2", "SD3"} {
		j, ok := columns[name]
		if !ok {
			return Table{}, fmt.Errorf("missing published SD column %s", name)
		}
		indices[i] = j
	}
	var rows []Row
	for i, record := range records[1:] {
		if len(record) != len(source.Headers) {
			return Table{}, fmt.Errorf("incomplete source row %d", i+2)
		}
		age, err := strconv.ParseFloat(record[0], 64)
		if err != nil || !finite(age) || math.Abs(age-source.MinIndex-float64(i)*source.Step) > 1e-8 {
			return Table{}, fmt.Errorf("source axis mismatch at row %d", i+2)
		}
		r := Row{Index: age}
		for j, column := range indices {
			v, err := strconv.ParseFloat(record[column], 64)
			if err != nil || !finite(v) {
				return Table{}, fmt.Errorf("invalid published SD at row %d", i+2)
			}
			r.SD[j] = v
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 || rows[len(rows)-1].Index != source.MaxIndex {
		return Table{}, fmt.Errorf("source endpoint mismatch")
	}
	if _, err := geometry(rows); err != nil {
		return Table{}, err
	}
	return Table{Source: source, Rows: rows}, nil
}

func (t Table) Geometry() (Geometry, error) { return geometry(t.Rows) }

func (t Table) Breaks() map[float64]bool {
	if t.Source.Indicator == "length_height_for_age" && t.Source.Axis == "days" {
		return map[float64]bool{731: true}
	}
	return nil
}
