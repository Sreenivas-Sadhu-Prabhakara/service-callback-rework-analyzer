package callback

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Columns is the import layout: this tool's own, not any published format.
// job_no, date, kind and technician are required; parts are separated by ";".
var Columns = []string{"job_no", "date", "kind", "asset", "customer", "model", "technician", "fault", "parts", "root_cause"}

var required = []string{"job_no", "date", "kind", "technician"}

// ReadJobsCSV reads a whole file or nothing. Every problem is reported with
// its line number, and one bad row refuses the file: a half-imported job list
// would give callback rates that look complete and are not.
func ReadJobsCSV(r io.Reader, today time.Time) ([]Job, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("the file could not be read as CSV: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("the file is empty")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		known := false
		for _, c := range Columns {
			known = known || c == h
		}
		if !known {
			// A misnamed asset column would leave every job unlinked and
			// every rate at zero, so an unknown heading is refused.
			return nil, fmt.Errorf("line 1: column %q is not one this tool reads; the columns are %s", h, strings.Join(Columns, ", "))
		}
		if _, dup := col[h]; dup {
			return nil, fmt.Errorf("line 1: column %q appears twice", h)
		}
		col[h] = i
	}
	for _, c := range required {
		if _, ok := col[c]; !ok {
			return nil, fmt.Errorf("line 1: the %q column is missing", c)
		}
	}
	_, hasAsset := col["asset"]
	_, hasCustomer := col["customer"]
	if !hasAsset && !hasCustomer {
		return nil, errors.New("line 1: there is neither an asset nor a customer column, so no job could be linked to an earlier one")
	}
	get := func(row []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return ""
		}
		return row[i]
	}

	var problems []string
	jobs := []Job{}
	seen := map[string]int{}
	for n, row := range rows[1:] {
		line := n + 2
		blank := true
		for _, f := range row {
			blank = blank && strings.TrimSpace(f) == ""
		}
		if blank {
			continue
		}
		if len(row) > len(rows[0]) {
			problems = append(problems, fmt.Sprintf("line %d: %d fields but only %d headings", line, len(row), len(rows[0])))
			continue
		}
		j := Job{
			JobNo: get(row, "job_no"), Date: get(row, "date"), Kind: Kind(get(row, "kind")),
			Asset: get(row, "asset"), Customer: get(row, "customer"), Model: get(row, "model"),
			Technician: get(row, "technician"), Fault: get(row, "fault"),
			Parts: strings.Split(get(row, "parts"), ";"), RootCause: get(row, "root_cause"),
		}
		cleaned, err := j.Clean(today)
		if err != nil {
			problems = append(problems, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if first, dup := seen[Key(cleaned.JobNo)]; dup {
			problems = append(problems, fmt.Sprintf("line %d: job %s is already on line %d", line, cleaned.JobNo, first))
			continue
		}
		seen[Key(cleaned.JobNo)] = line
		jobs = append(jobs, cleaned)
	}
	if len(problems) > 0 {
		if len(problems) > 20 {
			problems = append(problems[:20], fmt.Sprintf("and %d more", len(problems)-20))
		}
		return nil, fmt.Errorf("nothing was imported; fix these and import again:\n%s", strings.Join(problems, "\n"))
	}
	if len(jobs) == 0 {
		return nil, errors.New("the file has headings but no jobs")
	}
	return jobs, nil
}

// WriteLinksCSV writes every job with what the analysis found for it.
func WriteLinksCSV(w io.Writer, jobs []Job, a Analysis) error {
	byID := map[int]Job{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"# window_days=" + strconv.Itoa(a.Summary.WindowDays) + " as_of=" + a.Summary.AsOf + " (this tool's own layout)"})
	_ = cw.Write([]string{"job_no", "date", "kind", "asset", "customer", "model", "technician", "fault", "parts",
		"earlier_job_no", "days_after_earlier", "linked_by", "callback", "counted", "not_callback_reason", "root_cause", "same_fault"})
	for _, l := range a.Links {
		j := byID[l.JobID]
		yes := func(b bool) string {
			if b {
				return "yes"
			}
			return "no"
		}
		gap := ""
		if l.PriorID != 0 {
			gap = strconv.Itoa(l.GapDays)
		}
		if err := cw.Write(safe(j.JobNo, j.Date, string(j.Kind), j.Asset, j.Customer, j.Model, j.Technician, j.Fault,
			strings.Join(j.Parts, ";"), l.PriorJobNo, gap, l.Basis, yes(l.Callback), yes(l.Counted),
			j.NotCallbackReason, j.RootCause, yes(l.SameFault))); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// safe stops a spreadsheet from running a cell typed as =, +, - or @ as a formula.
func safe(fields ...string) []string {
	for i, f := range fields {
		if f != "" && strings.ContainsRune("=+-@\t\r", rune(f[0])) {
			fields[i] = "'" + f
		}
	}
	return fields
}
