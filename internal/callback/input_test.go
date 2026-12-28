package callback

import (
	"bytes"
	"strings"
	"testing"
)

const goodCSV = "job_no,date,kind,asset,customer,model,technician,fault,parts,root_cause\n" +
	"JC-1,2026-09-01,repair,SN-1,Rao,W-1,Asha,E4,Capacitor; Fan motor ;,\n" +
	"JC-2,2026-09-08,Repair,sn1,Rao,W-1,Ben,E4,,=wrong diagnosis\n"

func TestReadJobsCSV(t *testing.T) {
	jobs, err := ReadJobsCSV(strings.NewReader("\ufeff"+goodCSV), today)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || jobs[1].Kind != Repair || len(jobs[0].Parts) != 2 || jobs[0].Parts[1] != "Fan motor" {
		t.Fatalf("%+v", jobs)
	}
}

func TestReadJobsCSVRefusesWholeFile(t *testing.T) {
	cases := map[string]string{
		"unknown column":    "job_no,date,kind,asset_id,technician\nA,2026-09-01,repair,X,T\n",
		"missing required":  "job_no,date,asset,technician\nA,2026-09-01,X,T\n",
		"no link columns":   "job_no,date,kind,technician\nA,2026-09-01,repair,T\n",
		"duplicate job":     "job_no,date,kind,asset,technician\nA,2026-09-01,repair,X,T\nB,2026-09-02,repair,X,T\na,2026-09-03,repair,X,T\n",
		"ambiguous date":    "job_no,date,kind,asset,technician\nA,03/09/2026,repair,X,T\n",
		"future date":       "job_no,date,kind,asset,technician\nA,2027-01-05,repair,X,T\n",
		"bad kind":          "job_no,date,kind,asset,technician\nA,2026-09-01,callback,X,T\n",
		"no technician":     "job_no,date,kind,asset,technician\nA,2026-09-01,repair,X,\n",
		"cut off":           "job_no,date,kind,asset,technician\nA,2026-09-01,repair,\"X,T\n",
		"empty":             "",
		"headings only":     "job_no,date,kind,asset,technician\n",
		"too many fields":   "job_no,date,kind,asset,technician\nA,2026-09-01,repair,X,T,extra\n",
		"one good, one bad": "job_no,date,kind,asset,technician\nA,2026-09-01,repair,X,T\nB,2026-13-01,repair,X,T\n",
	}
	for name, in := range cases {
		jobs, err := ReadJobsCSV(strings.NewReader(in), today)
		if err == nil || jobs != nil {
			t.Errorf("%s: imported %d jobs, want a refusal", name, len(jobs))
		}
	}
	_, err := ReadJobsCSV(strings.NewReader(cases["one good, one bad"]), today)
	if !strings.Contains(err.Error(), "line 3") || !strings.Contains(err.Error(), "nothing was imported") {
		t.Errorf("the refusal names the line: %v", err)
	}
}

func TestRegisterRefusesDuplicateJobNumber(t *testing.T) {
	r := New()
	if _, err := r.Put(Job{JobNo: "JC 7", Date: "2026-09-01", Kind: Repair, Asset: "X", Technician: "T"}, today); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Put(Job{JobNo: "jc-7", Date: "2026-09-02", Kind: Repair, Asset: "X", Technician: "T"}, today); err == nil {
		t.Fatal("the same job number twice would read as a 0-day callback")
	}
	imported, _ := ReadJobsCSV(strings.NewReader("job_no,date,kind,asset,technician\nJC-8,2026-09-01,repair,X,T\nJC-7,2026-09-01,repair,X,T\n"), today)
	if err := r.AddAll(imported, today); err == nil {
		t.Fatal("importing a job already on the register is refused")
	}
}

func TestRegisterEditKeepsRecordedAtAndRechecks(t *testing.T) {
	r := New()
	j, _ := r.Put(Job{JobNo: "A", Date: "2026-09-01", Kind: Repair, Asset: "X", Technician: "T"}, today)
	j.Technician = "U"
	j.RecordedAt = "forged"
	got, err := r.Put(j, today.AddDate(0, 0, 1))
	if err != nil || got.RecordedAt != r.Jobs[0].RecordedAt || r.Jobs[0].RecordedAt == "forged" || r.Jobs[0].Technician != "U" {
		t.Fatalf("%v %+v", err, r.Jobs[0])
	}
	j.NotCallback = true
	if _, err := r.Put(j, today); err == nil {
		t.Fatal("not-a-callback without a reason is refused")
	}
	if _, err := r.Put(Job{ID: 99, JobNo: "Z", Date: "2026-09-01", Kind: Repair, Asset: "X", Technician: "T"}, today); err == nil {
		t.Fatal("editing a job that is not there is refused")
	}
	if _, ok := r.Remove(j.ID); !ok || len(r.Jobs) != 0 {
		t.Fatal("remove")
	}
}

func TestRegisterCheckRefusesBadFile(t *testing.T) {
	r := New()
	r.Put(Job{JobNo: "A", Date: "2026-09-01", Kind: Repair, Asset: "X", Technician: "T"}, today)
	if err := r.Check(today); err != nil {
		t.Fatal(err)
	}
	r.Settings.WindowDays = 0
	if r.Check(today) == nil {
		t.Fatal("a 0-day window would find no callbacks")
	}
	r.Settings = DefaultSettings()
	r.Jobs = append(r.Jobs, r.Jobs[0])
	if r.Check(today) == nil {
		t.Fatal("a repeated job")
	}
}

func TestParseWholeNumber(t *testing.T) {
	ok := map[string]int{"30": 30, " 90 ": 90, "1,000": 1000, "1,00,000": 100000, "100,000": 100000, "1,000,000": 1000000, "12,34,567": 1234567}
	for in, want := range ok {
		if got, err := ParseWholeNumber(in); err != nil || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"1,5", "1,00,00", "80,50", "123,45,678", ",100", "1,", "01,000", "1.5", "-3", "", "3 0", "1e3", "9999999999"} {
		if _, err := ParseWholeNumber(in); err == nil {
			t.Errorf("%q was accepted", in)
		} else if in != "" && !strings.Contains(err.Error(), in) {
			t.Errorf("%q: the message should repeat what was typed: %v", in, err)
		}
	}
}

func TestWriteLinksCSVNeutralisesFormulas(t *testing.T) {
	jobs, _ := ReadJobsCSV(strings.NewReader(goodCSV), today)
	jobs[0].ID, jobs[1].ID = 1, 2
	var b bytes.Buffer
	if err := WriteLinksCSV(&b, jobs, Analyze(jobs, DefaultSettings(), today)); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "'=wrong diagnosis") || !strings.Contains(out, "JC-2,2026-09-08,repair,sn1,Rao,W-1,Ben,E4,,JC-1,7,asset,yes,yes") {
		t.Fatalf("%s", out)
	}
	if !strings.Contains(out, "window_days=30") {
		t.Fatal("the export says which window it used")
	}
}
