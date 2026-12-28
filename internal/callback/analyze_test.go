package callback

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"time"
)

var today = time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

func day(s string) time.Time { t, _ := ParseDate(s); return t }

func job(id int, no, date string, kind Kind, asset, tech string) Job {
	return Job{ID: id, JobNo: no, Date: date, Kind: kind, Asset: asset, Technician: tech, Parts: []string{}}
}

func linkOf(a Analysis, no string) Link {
	for _, l := range a.Links {
		if l.JobNo == no {
			return l
		}
	}
	return Link{}
}

func group(d Dimension, label string) Group {
	for _, g := range d.Groups {
		if g.Label == label {
			return g
		}
	}
	return Group{}
}

// Hazard 1: the callback is charged to the visit that failed, not the repeat.
func TestCallbackChargedToEarlierVisit(t *testing.T) {
	jobs := []Job{
		job(1, "J1", "2026-09-01", Repair, "AC-1", "Asha"),
		job(2, "J2", "2026-09-10", Repair, "AC-1", "Ben"),
	}
	jobs[0].Model, jobs[1].Model = "Split 1.5T", "Split 1.5T"
	jobs[0].Fault, jobs[1].Fault = "E4", "E4"
	jobs[0].Parts = []string{"Capacitor 45uF"}
	a := Analyze(jobs, DefaultSettings(), today)
	l := linkOf(a, "J2")
	if !l.Counted || l.PriorJobNo != "J1" || l.GapDays != 9 || l.Basis != "asset" || !l.SameFault {
		t.Fatalf("J2 should be a 9-day asset callback of J1, got %+v", l)
	}
	tech := a.Dimensions[0]
	if g := group(tech, "Asha"); g.Jobs != 1 || g.CalledBack != 1 || g.RateTenths != 1000 {
		t.Fatalf("Asha's repair failed: %+v", g)
	}
	if g := group(tech, "Ben"); g.Jobs != 1 || g.CalledBack != 0 {
		t.Fatalf("Ben did the repeat visit and is not to blame for it: %+v", g)
	}
	if g := group(a.Dimensions[3], "Capacitor 45uF"); g.CalledBack != 1 {
		t.Fatalf("the part fitted on the failed visit carries the callback: %+v", g)
	}
	if g := group(a.Dimensions[3], noParts); g.Jobs != 1 || !g.NotRecorded {
		t.Fatalf("J2 fitted no part and is shown as such: %+v", g)
	}
}

// Chains: the third visit is charged to the second, the last repair that did not hold.
func TestChainChargesImmediatePrior(t *testing.T) {
	jobs := []Job{
		job(1, "J1", "2026-08-01", Repair, "F-9", "Asha"),
		job(2, "J2", "2026-08-11", Repair, "F-9", "Ben"),
		job(3, "J3", "2026-08-21", Repair, "F-9", "Asha"),
	}
	a := Analyze(jobs, DefaultSettings(), today)
	if l := linkOf(a, "J3"); l.PriorJobNo != "J2" || !l.Counted {
		t.Fatalf("J3 belongs to J2: %+v", l)
	}
	if g := group(a.Dimensions[0], "Ben"); g.CalledBack != 1 {
		t.Fatalf("Ben's J2 was called back: %+v", g)
	}
	if a.Summary.Callbacks != 2 || a.Summary.ClosedCalledBack != 2 || a.Summary.ClosedJobs != 3 || a.Summary.RateTenths != 667 {
		t.Fatalf("2 of 3 jobs came back = 66.7%%: %+v", a.Summary)
	}
}

// Hazard 6: the window boundary. Day 30 with a 30-day window is inside.
func TestWindowBoundaryInclusive(t *testing.T) {
	s := DefaultSettings()
	for _, c := range []struct {
		date string
		want bool
	}{{"2026-10-01", true}, {"2026-10-02", false}} { // 30 and 31 days after 1 Sep
		jobs := []Job{job(1, "A", "2026-09-01", Repair, "X1", "T"), job(2, "B", c.date, Repair, "X1", "T")}
		if got := linkOf(Analyze(jobs, s, today), "B").Callback; got != c.want {
			t.Errorf("%s: callback %v, want %v", c.date, got, c.want)
		}
	}
}

// Hazard 2: a job whose window has not closed is not counted as a success.
func TestOpenWindowLeftOutOfRate(t *testing.T) {
	s := DefaultSettings()
	jobs := []Job{
		job(1, "old", "2026-10-01", Repair, "A", "T"),
		job(2, "recent", "2026-12-20", Repair, "B", "T"),
		job(3, "edge", "2026-11-29", Repair, "C", "T"), // exactly 30 days before today: a callback can still come today
		job(4, "closed", "2026-11-28", Repair, "D", "T"),
	}
	a := Analyze(jobs, s, today)
	if a.Summary.ClosedJobs != 2 || a.Summary.OpenJobs != 2 {
		t.Fatalf("old and closed are judged; recent and edge are open: %+v", a.Summary)
	}
	g := group(a.Dimensions[0], "T")
	if g.Jobs != 2 || g.Open != 2 {
		t.Fatalf("open jobs must not dilute the rate: %+v", g)
	}

	// A job still open that has already come back is counted as open-and-called-back.
	jobs = append(jobs, job(5, "back", "2026-12-25", Repair, "B", "U"))
	a = Analyze(jobs, s, today)
	if a.Summary.OpenCalledBack != 1 || a.Summary.ClosedCalledBack != 0 || a.Summary.Callbacks != 1 {
		t.Fatalf("recent came back but stays out of the rate: %+v", a.Summary)
	}

	// Nothing closed: rate is zero with zero closed jobs, which the UI shows as "no closed jobs".
	a = Analyze([]Job{job(1, "x", "2026-12-28", Repair, "A", "T")}, s, today)
	if a.Summary.ClosedJobs != 0 || a.Summary.RateTenths != 0 {
		t.Fatalf("%+v", a.Summary)
	}
}

// Hazard 3: spellings that differ only in case, spaces and punctuation are one appliance.
func TestSpellingsMergeAndLookAlikesShown(t *testing.T) {
	jobs := []Job{
		job(1, "J1", "2026-09-01", Repair, "SN-12 34", "Asha Rao"),
		job(2, "J2", "2026-09-05", Repair, "sn1234", "asha rao"),
		job(3, "J3", "2026-09-06", Repair, "SN98765432", "A. Rao"),
		job(4, "J4", "2026-09-07", Repair, "SN98765423", "Ben"),
	}
	a := Analyze(jobs, DefaultSettings(), today)
	if !linkOf(a, "J2").Counted {
		t.Fatal("SN-12 34 and sn1234 are one asset")
	}
	if linkOf(a, "J4").Callback {
		t.Fatal("different serials are not linked")
	}
	if len(a.AssetLookAlikes) != 1 || a.AssetLookAlikes[0] != (LookAlike{"SN98765423", "SN98765432"}) {
		t.Fatalf("a transposed serial is shown as a look-alike: %+v", a.AssetLookAlikes)
	}
	tech := a.Dimensions[0]
	g := group(tech, "Asha Rao")
	if g.Jobs != 2 || !reflect.DeepEqual(g.Variants, []string{"asha rao"}) {
		t.Fatalf("Asha Rao and asha rao merge and the variant is named: %+v", g)
	}
	if len(tech.LookAlikes) != 0 {
		// "A. Rao" vs "Asha Rao" is 3 edits away: not caught, documented as a limit.
		t.Logf("look-alikes: %+v", tech.LookAlikes)
	}
}

// Hazard 4: false links.
func TestCustomerFallbackNeedsCustomerAndModel(t *testing.T) {
	mk := func(id int, no, date, asset, cust, model string) Job {
		j := job(id, no, date, Repair, asset, "T")
		j.Customer, j.Model = cust, model
		return j
	}
	jobs := []Job{
		mk(1, "1", "2026-09-01", "", "Mrs Dela Cruz", "Fridge R-200"),
		mk(2, "2", "2026-09-03", "", "mrs dela cruz", "Aircon W-1"),   // other appliance: not a callback
		mk(3, "3", "2026-09-04", "", "Mrs Dela Cruz", "Fridge R-200"), // same customer and model: callback of 1
		mk(4, "4", "2026-09-05", "AC-77", "Mrs Dela Cruz", "Aircon W-1"),
		mk(5, "5", "2026-09-06", "AC-88", "Mrs Dela Cruz", "Aircon W-1"), // different asset ID: not linked to 4, and 2 is older
		mk(6, "6", "2026-09-07", "", "", ""),                             // cannot be linked at all
	}
	a := Analyze(jobs, DefaultSettings(), today)
	if linkOf(a, "2").PriorID != 0 {
		t.Fatal("a different model at the same customer is a different appliance")
	}
	if l := linkOf(a, "3"); l.PriorJobNo != "1" || l.Basis != "customer+model" {
		t.Fatalf("%+v", l)
	}
	if l := linkOf(a, "4"); l.PriorJobNo != "2" || l.Basis != "customer+model" {
		t.Fatalf("4 has an asset ID, 2 had none: linked weakly %+v", l)
	}
	if l := linkOf(a, "5"); l.PriorJobNo != "2" {
		t.Fatalf("5 is not 4's appliance; only the asset-less job 2 can be it: %+v", l)
	}
	if !linkOf(a, "6").Unlinkable || a.Summary.Unlinkable != 1 {
		t.Fatalf("an unlinkable job is counted, not ignored: %+v", a.Summary)
	}
}

func TestPlannedVisitIsNotACallbackButCanBeCalledBack(t *testing.T) {
	jobs := []Job{
		job(1, "I1", "2026-09-01", Installation, "W-1", "Asha"),
		job(2, "P1", "2026-09-10", Planned, "W-1", "Ben"),
		job(3, "R1", "2026-09-15", Repair, "W-1", "Cy"),
	}
	a := Analyze(jobs, DefaultSettings(), today)
	if linkOf(a, "P1").Callback {
		t.Fatal("a planned service is not a callback")
	}
	if l := linkOf(a, "R1"); !l.Counted || l.PriorJobNo != "P1" {
		t.Fatalf("a breakdown after a service is a callback of that service: %+v", l)
	}
}

func TestNotCallbackIsCountedSeparately(t *testing.T) {
	jobs := []Job{job(1, "A", "2026-09-01", Repair, "X", "T"), job(2, "B", "2026-09-05", Repair, "X", "U")}
	jobs[1].NotCallback, jobs[1].NotCallbackReason = true, "dropped by customer"
	a := Analyze(jobs, DefaultSettings(), today)
	if a.Summary.Callbacks != 0 || a.Summary.Excluded != 1 || a.Summary.ClosedCalledBack != 0 {
		t.Fatalf("an excluded callback leaves the rate but is still counted: %+v", a.Summary)
	}
	if l := linkOf(a, "B"); !l.Callback || l.Counted {
		t.Fatalf("%+v", l)
	}
}

// Trap 24: a note that no longer applies after the data or window changed is named.
func TestStaleNotesNamed(t *testing.T) {
	jobs := []Job{job(1, "A", "2026-09-01", Repair, "X", "T"), job(2, "B", "2026-09-25", Repair, "X", "U")}
	jobs[1].RootCause = "wrong diagnosis"
	s := DefaultSettings()
	if a := Analyze(jobs, s, today); len(a.Summary.StaleNotes) != 0 {
		t.Fatal(a.Summary.StaleNotes)
	}
	s.WindowDays = 14
	if a := Analyze(jobs, s, today); !reflect.DeepEqual(a.Summary.StaleNotes, []string{"B"}) {
		t.Fatalf("B's root cause no longer applies at 14 days: %v", a.Summary.StaleNotes)
	}
}

// Hazard 6 / trap 16: the order jobs were typed in must not change any result.
func TestRecordingOrderDoesNotMatter(t *testing.T) {
	jobs := []Job{
		job(1, "JC-10", "2026-09-01", Repair, "X", "Asha"),
		job(2, "JC-9", "2026-09-01", Repair, "X", "Ben"), // same day: JC-9 came first by its number
		job(3, "JC-11", "2026-09-20", Repair, "X", "Cy"),
		job(4, "JC-12", "2026-08-25", Repair, "X", "Dee"), // typed late, dated early
		job(5, "JC-13", "2026-10-05", Repair, "Y", "Asha"),
	}
	want := Analyze(jobs, DefaultSettings(), today)
	if l := linkOf(want, "JC-10"); l.PriorJobNo != "JC-9" || !l.SameDay {
		t.Fatalf("JC-9 sorts before JC-10: %+v", l)
	}
	if l := linkOf(want, "JC-9"); l.PriorJobNo != "JC-12" {
		t.Fatalf("the late-typed early job is the first visit: %+v", l)
	}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 50; n++ {
		shuffled := append([]Job(nil), jobs...)
		rng.Shuffle(len(shuffled), func(i, k int) { shuffled[i], shuffled[k] = shuffled[k], shuffled[i] })
		// IDs follow typing order, as they would in the register.
		for i := range shuffled {
			shuffled[i].ID = i + 1
		}
		got := Analyze(shuffled, DefaultSettings(), today)
		if !reflect.DeepEqual(got.Summary, want.Summary) || !reflect.DeepEqual(got.Dimensions, want.Dimensions) || !reflect.DeepEqual(got.Pareto, want.Pareto) {
			t.Fatalf("shuffle %d changed the result:\n%+v\n%+v", n, got.Summary, want.Summary)
		}
		for _, l := range want.Links {
			g := linkOf(got, l.JobNo)
			if g.PriorJobNo != l.PriorJobNo || g.Counted != l.Counted {
				t.Fatalf("shuffle %d: %s linked to %s, want %s", n, l.JobNo, g.PriorJobNo, l.PriorJobNo)
			}
		}
	}
}

// Hazard 5: a group with too few closed jobs never tops the chart.
func TestTooFewJobsSortLast(t *testing.T) {
	jobs := []Job{}
	id := 0
	add := func(tech, asset, date string) {
		id++
		jobs = append(jobs, job(id, fmt.Sprint("N", id), date, Repair, asset, tech))
	}
	add("New", "Z", "2026-06-01")
	add("Old", "Z", "2026-06-05") // New's single job is called back: 100% of 1
	for i := 0; i < 12; i++ {
		add("Old", fmt.Sprint("Q", i), "2026-07-01")
	}
	add("Old", "Q0", "2026-07-02") // one of Old's jobs called back
	s := DefaultSettings()
	a := Analyze(jobs, s, today)
	tech := a.Dimensions[0]
	if tech.Groups[0].Label != "Old" || tech.Groups[0].TooFew {
		t.Fatalf("Old (14 jobs) leads; New (1 job) is marked too few: %+v", tech.Groups)
	}
	if last := tech.Groups[len(tech.Groups)-1]; last.Label != "New" || !last.TooFew || last.RateTenths != 1000 {
		t.Fatalf("%+v", last)
	}
}

func TestJobsAfterAsOfLeftOut(t *testing.T) {
	jobs := []Job{job(1, "A", "2026-09-01", Repair, "X", "T"), job(2, "B", "2026-09-05", Repair, "X", "T")}
	a := Analyze(jobs, DefaultSettings(), day("2026-09-03"))
	if a.Summary.Jobs != 1 || a.Summary.LaterThanAsOf != 1 || a.Summary.Callbacks != 0 {
		t.Fatalf("%+v", a.Summary)
	}
}

func TestRateRoundsHalfUp(t *testing.T) {
	for _, c := range []struct{ n, d, want int }{{1, 3, 333}, {2, 3, 667}, {1, 8, 125}, {1, 16, 63}, {0, 5, 0}, {5, 5, 1000}, {1, 0, 0}, {1, 2000, 1}, {1, 2001, 0}} {
		if got := rate(c.n, c.d); got != c.want {
			t.Errorf("rate(%d,%d)=%d want %d", c.n, c.d, got, c.want)
		}
	}
}

func TestParetoKeepsUnrecordedAndMarksVitalFew(t *testing.T) {
	causes := []string{"Wrong diagnosis", "wrong  diagnosis", "Faulty spare", "", "", "", "Workmanship", "Faulty spare", "Wrong Diagnosis", "Customer misuse"}
	p := Pareto(causes)
	want := []struct {
		label string
		n     int
		cum   int
		vital bool
	}{
		{"Wrong diagnosis", 3, 300, true},
		{"(not recorded)", 3, 600, true},
		{"Faulty spare", 2, 800, true},
		{"Customer misuse", 1, 900, false},
		{"Workmanship", 1, 1000, false},
	}
	if len(p) != len(want) {
		t.Fatalf("%+v", p)
	}
	for i, w := range want {
		if p[i].Label != w.label || p[i].Count != w.n || p[i].CumTenths != w.cum || p[i].VitalFew != w.vital {
			t.Errorf("bar %d = %+v, want %+v", i, p[i], w)
		}
	}
	if !p[1].NotRecorded {
		t.Error("unrecorded causes are marked")
	}
	// Ties sort recorded causes before "(not recorded)".
	if q := Pareto([]string{"", "x"}); q[0].Label != "x" {
		t.Errorf("%+v", q)
	}
	if len(Pareto(nil)) != 0 {
		t.Error("no callbacks, no bars")
	}
}

func TestLookAlikesThresholds(t *testing.T) {
	got := LookAlikes([]string{"Ram", "Rm", "Rama", "AB", "AC", "SN1234567", "SN1234576", "SN1234500", "Lee", "Lee"})
	want := []LookAlike{{"SN1234567", "SN1234500"}, {"SN1234567", "SN1234576"}, {"SN1234500", "SN1234576"}, {"Ram", "Rama"}}
	// "Rm" and "AB"/"AC" are under three characters and never paired.
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			found = found || g == w || (g.A == w.B && g.B == w.A)
		}
		if !found {
			t.Errorf("missing %+v in %+v", w, got)
		}
	}
	if editDistance("abcd", "abdc", 2) != 1 {
		t.Error("a swap is one edit")
	}
}

func TestNaturalLess(t *testing.T) {
	if !naturalLess("JC-9", "JC-10") || naturalLess("JC-10", "JC-9") || !naturalLess("A-007", "A-8") || !naturalLess("A", "B") || !naturalLess("A1", "A1X") {
		t.Fatal("natural order")
	}
}
