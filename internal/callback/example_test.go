package callback

import (
	"os"
	"strings"
	"testing"
)

// The worked example on docs/index.html, figure for figure.
func TestDocsWorkedExample(t *testing.T) {
	csv := `job_no,date,kind,asset,customer,model,technician,fault,parts,root_cause
JC-101,2026-09-02,repair,AC-1001,Mehta,Split 1.5T,Ramesh Kumar,E4,Capacitor 35uF,
JC-102,2026-09-05,repair,AC-2002,Lim,Window 1T,Joy Santos,E1,Fan motor,
JC-103,2026-09-20,repair,ac 1001,Mehta,Split 1.5T,Joy Santos,E4,Capacitor 35uF,Faulty spare
JC-104,2026-10-01,installation,AC-3003,Reyes,Split 1T,Ramesh Kumar,,,
JC-105,2026-10-09,repair,AC-3003,Reyes,Split 1T,Joy Santos,Gas leak,Flare nut,Workmanship
JC-106,2026-10-15,planned,AC-2002,Lim,Window 1T,Ramesh Kumar,,,
JC-107,2026-10-20,repair,,Gupta,Fridge R-200,Joy Santos,Not cooling,Thermostat,
JC-108,2026-11-04,repair,,gupta,Fridge R200,Ramesh Kumar,Not cooling,,
JC-109,2026-11-10,repair,AC-1001,Mehta,Split 1.5T,Ramesh Kumar,E4,Capacitor 35uF,
JC-110,2026-12-10,repair,AC-4004,Shah,Split 1.5T,Joy Santos,E2,PCB,
JC-111,2026-12-20,repair,AC-4004,Shah,Split 1.5T,Ramesh Kumar,E2,,Wrong diagnosis
`
	jobs, err := ReadJobsCSV(strings.NewReader(csv), today)
	if err != nil {
		t.Fatal(err)
	}
	for i := range jobs {
		jobs[i].ID = i + 1
	}
	check := func(overall, ramesh, joy int) {
		t.Helper()
		a := Analyze(jobs, DefaultSettings(), today)
		if a.Summary.ClosedJobs != 9 || a.Summary.RateTenths != overall || a.Summary.OpenCalledBack != 1 {
			t.Fatalf("%+v", a.Summary)
		}
		if g := group(a.Dimensions[0], "Ramesh Kumar"); g.Jobs != 5 || g.RateTenths != ramesh {
			t.Fatalf("Ramesh %+v", g)
		}
		if g := group(a.Dimensions[0], "Joy Santos"); g.Jobs != 4 || g.RateTenths != joy {
			t.Fatalf("Joy %+v", g)
		}
		if l := linkOf(a, "JC-108"); l.Basis != "customer+model" || l.GapDays != 15 || !l.Counted {
			t.Fatalf("%+v", l)
		}
		if linkOf(a, "JC-109").Callback || linkOf(a, "JC-106").Callback {
			t.Fatal("51 days, and a planned visit, are not callbacks")
		}
	}
	check(333, 400, 250)
	jobs[4].NotCallback, jobs[4].NotCallbackReason = true, "customer drilled through the pipe"
	check(222, 200, 250)

	docs, err := os.ReadFile("../../docs/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"<strong>33.3%</strong>", "<strong>40.0%</strong>", "<strong>25.0%</strong>", "<strong>22.2%</strong>", "<strong>20.0%</strong>"} {
		if !strings.Contains(string(docs), s) {
			t.Errorf("docs no longer print %s", s)
		}
	}
}
