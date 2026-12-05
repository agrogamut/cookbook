package growth

import (
	"crypto/sha256"
	"embed"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

const referenceRevision = "b776d8a12b1c97369c748b561159fd2ec4f4db58"

//go:embed data/*.txt data/*.md data/*DESCRIPTION
var referenceFiles embed.FS

// ReferenceDocumentation keeps attribution and licence texts accessible in distributed binaries.
func ReferenceDocumentation() map[string]string {
	out := map[string]string{}
	for _, name := range []string{"README.md", "LICENSE.md", "LICENSE-anthroplus.md", "anthro-DESCRIPTION", "anthroplus-DESCRIPTION"} {
		data, err := referenceFiles.ReadFile("data/" + name)
		if err != nil {
			panic(err)
		}
		out[name] = string(data)
	}
	return out
}

type referenceTable struct {
	file, hash, axis              string
	minimum, maximum              int
	step                          float64
	rows                          map[string][]ReferenceRow
	repository, revision, license string
}

var referenceTables = map[Indicator]*referenceTable{
	WeightForAge:            {file: "weianthro.txt", hash: "bc15a6a623dd1d5beaeed1497666332aa54bc4ccd15ff9658c487d79694ab77b", axis: "age", maximum: 1826, step: 1},
	LengthHeightForAge:      {file: "lenanthro.txt", hash: "709f7a11881451daf7820f022d363d5bdb93746b5361d6bd9218af6ff838e0c2", axis: "age", maximum: 1826, step: 1},
	BMIForAge:               {file: "bmianthro.txt", hash: "78a4364e99303114fb2c458d28d64c6d10ac33832a5d5b2d437bc5cea1c93a0d", axis: "age", maximum: 1826, step: 1},
	HeadCircumferenceForAge: {file: "hcanthro.txt", hash: "e794e46f06b91223ad2c6435148dc08794a1d75b67613a652c3151201a98bf7c", axis: "age", maximum: 1826, step: 1},
	WeightForLength:         {file: "wflanthro.txt", hash: "ad470cf41b147bd2a16026e57fd17968df7bf746b9f0bf2ff85df95239643778", axis: "length", minimum: 450, maximum: 1100, step: .1},
	WeightForHeight:         {file: "wfhanthro.txt", hash: "0050d31041c2f7d4f8a34f27e8066fd73a24806835b9e4a0de1a7ee46d54d582", axis: "height", minimum: 650, maximum: 1200, step: .1},
}

var olderReferenceTables = map[Indicator]*referenceTable{
	WeightForAge:       {file: "wfawho2007.txt", hash: "9234dc640ba54001a9afd42ef15ab675b211a721c8f3c0a07c3431fd9cea0e1c", axis: "age", minimum: 60, maximum: 121, step: 1},
	LengthHeightForAge: {file: "hfawho2007.txt", hash: "9ac02aa4908f8ec3c6ba2362a4c7e1356043408b2873548ca22eedc016c235ad", axis: "age", minimum: 60, maximum: 229, step: 1},
	BMIForAge:          {file: "bfawho2007.txt", hash: "70ef3260df08e48ce560c28cff4e733db78fb952cbd881eba63c9d3a15f38a6a", axis: "age", minimum: 60, maximum: 229, step: 1},
}

func init() {
	for indicator, table := range referenceTables {
		table.repository, table.revision, table.license = "anthro", referenceRevision, "GPL-3"
		if err := table.load(); err != nil {
			panic(fmt.Sprintf("growth reference %s: %v", indicator, err))
		}
	}
	for indicator, table := range olderReferenceTables {
		table.repository, table.revision, table.license = "anthroplus", "7cfcdb39026e9a55de55732bc3cf14c82261bcf7", "GPL-3-or-later"
		if err := table.load(); err != nil {
			panic(fmt.Sprintf("growth reference 2007 %s: %v", indicator, err))
		}
	}
}

func (t *referenceTable) load() error {
	data, err := referenceFiles.ReadFile("data/" + t.file)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != t.hash {
		return fmt.Errorf("source hash mismatch")
	}
	r := csv.NewReader(strings.NewReader(string(data)))
	r.Comma = '\t'
	records, err := r.ReadAll()
	if err != nil {
		return err
	}
	if len(records) != 1+2*(t.maximum-t.minimum+1) || len(records[0]) < 5 || strings.Join(records[0][:5], ",") != "sex,"+t.axis+",l,m,s" {
		return fmt.Errorf("unexpected table shape")
	}
	t.rows = map[string][]ReferenceRow{"male": {}, "female": {}}
	for _, record := range records[1:] {
		sex := map[string]string{"1": "male", "2": "female"}[record[0]]
		if sex == "" {
			return fmt.Errorf("unexpected sex")
		}
		var values [4]float64
		for i := range values {
			values[i], err = strconv.ParseFloat(record[i+1], 64)
			if err != nil || !finite(values[i]) {
				return fmt.Errorf("invalid coefficient")
			}
		}
		row := ReferenceRow{Index: values[0], L: values[1], M: values[2], S: values[3]}
		wantIndex := float64(t.minimum+len(t.rows[sex])) * t.step
		if abs(row.Index-wantIndex) > 1e-9 || row.M <= 0 || row.S <= 0 {
			return fmt.Errorf("invalid row axis or coefficients")
		}
		if len(record) == 6 {
			row.Position = map[string]string{"L": Recumbent, "H": Standing}[record[5]]
			if row.Position == "" {
				return fmt.Errorf("invalid reference position")
			}
		}
		t.rows[sex] = append(t.rows[sex], row)
	}
	for _, rows := range t.rows {
		if len(rows) != t.maximum-t.minimum+1 {
			return fmt.Errorf("incomplete sex-specific table")
		}
	}
	return nil
}

func (t *referenceTable) source() Source {
	return Source{ID: "who/" + t.repository + "/" + t.file, URL: "https://raw.githubusercontent.com/WorldHealthOrganization/" + t.repository + "/" + t.revision + "/data-raw/growthstandards/" + t.file, SHA256: t.hash, Revision: t.revision, License: t.license + " (upstream package declaration; see data/README.md)"}
}

// ReferenceRows2007 includes the upper supporting row for fractional-month interpolation.
func ReferenceRows2007(indicator Indicator, sex string) ([]ReferenceRow, Source, error) {
	t, ok := olderReferenceTables[indicator]
	if !ok {
		return nil, Source{}, fmt.Errorf("unsupported 2007 indicator %q", indicator)
	}
	rows, ok := t.rows[sex]
	if !ok {
		return nil, Source{}, fmt.Errorf("sex-specific reference unavailable for %q", sex)
	}
	return append([]ReferenceRow(nil), rows...), t.source(), nil
}

// ReferenceRows returns a copy; daily rows stop at this calculator's supported age.
func ReferenceRows(indicator Indicator, sex string) ([]ReferenceRow, Source, error) {
	t, ok := referenceTables[indicator]
	if !ok {
		return nil, Source{}, fmt.Errorf("unsupported indicator %q", indicator)
	}
	rows, ok := t.rows[sex]
	if !ok {
		return nil, Source{}, fmt.Errorf("sex-specific reference unavailable for %q", sex)
	}
	if t.axis == "age" {
		rows = rows[:MaxAgeDays+1]
	}
	return append([]ReferenceRow(nil), rows...), t.source(), nil
}
