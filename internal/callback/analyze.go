package callback

import (
	"sort"
	"time"
)

// Link is what the analysis found for one job.
type Link struct {
	JobID int    `json:"jobId"`
	JobNo string `json:"jobNo"`
	Date  string `json:"date"`
	// PriorID is the most recent earlier visit on the same appliance, 0 if none.
	PriorID    int    `json:"priorId"`
	PriorJobNo string `json:"priorJobNo"`
	GapDays    int    `json:"gapDays"`
	// Basis is how the earlier visit was found: "asset" when both jobs carry
	// the same asset ID, "customer+model" when one of them has no asset ID.
	Basis string `json:"basis"`
	// Callback: this job is a repair inside the window of the earlier visit.
	Callback bool `json:"callback"`
	// Counted: a callback the manager has not marked as unrelated.
	Counted   bool `json:"counted"`
	SameFault bool `json:"sameFault"`
	// SameDay: both visits fell on one date, so which came first was taken
	// from the job numbers.
	SameDay bool `json:"sameDay"`
	// Unlinkable: the job has no asset ID and lacks a customer or a model, so
	// no earlier visit could ever be found for it.
	Unlinkable bool `json:"unlinkable"`
}

// Group is one bar of a chart: jobs done by one technician, on one model, for
// one fault or using one part, and how many of them were called back.
type Group struct {
	Label string `json:"label"`
	// Variants are the other spellings merged into this group by Key.
	Variants []string `json:"variants"`
	// Jobs counts jobs whose window has closed: only they can be judged.
	Jobs       int `json:"jobs"`
	CalledBack int `json:"calledBack"`
	// RateTenths is the callback rate in tenths of a per cent, rounded half up.
	RateTenths int `json:"rateTenths"`
	// Open counts jobs still inside the window, left out of the rate, and
	// OpenCalledBack how many of those have already come back.
	Open           int  `json:"open"`
	OpenCalledBack int  `json:"openCalledBack"`
	TooFew         bool `json:"tooFew"`
	NotRecorded    bool `json:"notRecorded"`
}

// LookAlike is a pair of values that did not merge but differ by a character
// or two: maybe a typo that is hiding a callback, maybe two real things.
type LookAlike struct {
	A string `json:"a"`
	B string `json:"b"`
}

// Dimension is one chart.
type Dimension struct {
	Name       string      `json:"name"`
	Groups     []Group     `json:"groups"`
	LookAlikes []LookAlike `json:"lookAlikes"`
}

// Cause is one bar of the root-cause Pareto.
type Cause struct {
	Label       string `json:"label"`
	Count       int    `json:"count"`
	ShareTenths int    `json:"shareTenths"`
	CumTenths   int    `json:"cumTenths"`
	// VitalFew marks the causes that together make up the first 80 per cent.
	VitalFew    bool `json:"vitalFew"`
	NotRecorded bool `json:"notRecorded"`
}

// Summary is the headline.
type Summary struct {
	AsOf             string `json:"asOf"`
	WindowDays       int    `json:"windowDays"`
	Jobs             int    `json:"jobs"`
	LaterThanAsOf    int    `json:"laterThanAsOf"`
	ClosedJobs       int    `json:"closedJobs"`
	ClosedCalledBack int    `json:"closedCalledBack"`
	RateTenths       int    `json:"rateTenths"`
	OpenJobs         int    `json:"openJobs"`
	OpenCalledBack   int    `json:"openCalledBack"`
	Callbacks        int    `json:"callbacks"`
	Excluded         int    `json:"excluded"`
	Unlinkable       int    `json:"unlinkable"`
	SameDay          int    `json:"sameDay"`
	// StaleNotes are job numbers carrying a root cause or a "not a callback"
	// mark although, as the data stands now, they are not callbacks.
	StaleNotes []string `json:"staleNotes"`
}

// Analysis is everything the interface shows.
type Analysis struct {
	Summary    Summary     `json:"summary"`
	Links      []Link      `json:"links"`
	Dimensions []Dimension `json:"dimensions"`
	Pareto     []Cause     `json:"pareto"`
	// AssetLookAlikes are asset IDs that differ by a character or two. If they
	// are one appliance, callbacks between them are being missed.
	AssetLookAlikes    []LookAlike `json:"assetLookAlikes"`
	CustomerLookAlikes []LookAlike `json:"customerLookAlikes"`
}

const notRecorded = "(not recorded)"
const noParts = "(no part fitted)"

// Order sorts jobs by the day the work was done, then by job number. It never
// uses the order jobs were typed in, so a job entered late links the same way
// as one entered on time.
func Order(jobs []Job) []Job {
	out := make([]Job, len(jobs))
	copy(out, jobs)
	sort.SliceStable(out, func(i, k int) bool {
		if out[i].Date != out[k].Date {
			return out[i].Date < out[k].Date // YYYY-MM-DD sorts as text
		}
		if Key(out[i].JobNo) != Key(out[k].JobNo) {
			return naturalLess(out[i].JobNo, out[k].JobNo)
		}
		return out[i].ID < out[k].ID
	})
	return out
}

// Analyze links every job dated on or before asOf to its earlier visit and
// works out the rates. Jobs are assumed to have passed Clean.
func Analyze(all []Job, s Settings, asOf time.Time) Analysis {
	asOfText := asOf.Format("2006-01-02")
	jobs := []Job{}
	later := 0
	for _, j := range all {
		if j.Date > asOfText {
			later++
			continue
		}
		jobs = append(jobs, j)
	}
	jobs = Order(jobs)

	links := make([]Link, len(jobs))
	lastByAsset := map[string]int{}       // asset key -> index of latest job
	lastByCM := map[string]int{}          // customer+model key -> latest job of any kind
	lastByCMNoAsset := map[string]int{}   // customer+model key -> latest job without an asset ID
	calledBack := make([]bool, len(jobs)) // by index of the earlier job
	for i, j := range jobs {
		l := Link{JobID: j.ID, JobNo: j.JobNo, Date: j.Date}
		asset := Key(j.Asset)
		cm := ""
		if Key(j.Customer) != "" && Key(j.Model) != "" {
			cm = Key(j.Customer) + "\x00" + Key(j.Model)
		}
		prior, basis := -1, ""
		if asset != "" {
			if p, ok := lastByAsset[asset]; ok {
				prior, basis = p, "asset"
			}
		}
		if cm != "" {
			// With an asset ID of its own, a job may only be linked by
			// customer and model to a visit that recorded no asset ID: a
			// different asset ID means a different appliance.
			from := lastByCM
			if asset != "" {
				from = lastByCMNoAsset
			}
			if p, ok := from[cm]; ok && p > prior {
				prior, basis = p, "customer+model"
			}
		}
		l.Unlinkable = asset == "" && cm == ""
		if prior >= 0 {
			p := jobs[prior]
			pd, _ := ParseDate(p.Date)
			jd, _ := ParseDate(j.Date)
			l.PriorID, l.PriorJobNo, l.Basis = p.ID, p.JobNo, basis
			l.GapDays = DaysBetween(pd, jd)
			l.SameDay = l.GapDays == 0
			l.SameFault = Key(p.Fault) != "" && Key(p.Fault) == Key(j.Fault)
			l.Callback = j.Kind == Repair && l.GapDays <= s.WindowDays
			l.Counted = l.Callback && !j.NotCallback
			if l.Counted {
				calledBack[prior] = true
			}
		}
		links[i] = l
		if asset != "" {
			lastByAsset[asset] = i
		}
		if cm != "" {
			lastByCM[cm] = i
			if asset == "" {
				lastByCMNoAsset[cm] = i
			}
		}
	}

	sum := Summary{AsOf: asOfText, WindowDays: s.WindowDays, Jobs: len(jobs), LaterThanAsOf: later, StaleNotes: []string{}}
	closed := make([]bool, len(jobs))
	for i, j := range jobs {
		jd, _ := ParseDate(j.Date)
		// On the last day of the window a callback can still arrive, so a job
		// is judged only from the day after.
		closed[i] = DaysBetween(jd, asOf) > s.WindowDays
		if closed[i] {
			sum.ClosedJobs++
			if calledBack[i] {
				sum.ClosedCalledBack++
			}
		} else {
			sum.OpenJobs++
			if calledBack[i] {
				sum.OpenCalledBack++
			}
		}
		l := links[i]
		switch {
		case l.Counted:
			sum.Callbacks++
		case l.Callback:
			sum.Excluded++
		}
		if l.Unlinkable {
			sum.Unlinkable++
		}
		if l.SameDay {
			sum.SameDay++
		}
		if !l.Callback && (j.RootCause != "" || j.NotCallback) {
			sum.StaleNotes = append(sum.StaleNotes, j.JobNo)
		}
	}
	sum.RateTenths = rate(sum.ClosedCalledBack, sum.ClosedJobs)

	pick := func(f func(Job) []string) func(int) []string {
		return func(i int) []string { return f(jobs[i]) }
	}
	one := func(f func(Job) string) func(Job) []string {
		return func(j Job) []string { return []string{f(j)} }
	}
	dims := []Dimension{
		dimension("Technician", len(jobs), pick(one(func(j Job) string { return j.Technician })), closed, calledBack, s.MinJobs),
		dimension("Product model", len(jobs), pick(one(func(j Job) string { return j.Model })), closed, calledBack, s.MinJobs),
		dimension("Fault code", len(jobs), pick(one(func(j Job) string { return j.Fault })), closed, calledBack, s.MinJobs),
		dimension("Spare part", len(jobs), pick(func(j Job) []string { return j.Parts }), closed, calledBack, s.MinJobs),
	}

	causes := []string{}
	for i, l := range links {
		if l.Counted {
			causes = append(causes, jobs[i].RootCause)
		}
	}
	var assets, customers []string
	for _, j := range jobs {
		assets = append(assets, j.Asset)
		customers = append(customers, j.Customer)
	}
	return Analysis{
		Summary:            sum,
		Links:              links,
		Dimensions:         dims,
		Pareto:             Pareto(causes),
		AssetLookAlikes:    LookAlikes(assets),
		CustomerLookAlikes: LookAlikes(customers),
	}
}

// rate is n/d in tenths of a per cent, rounded half up; 0 when d is 0 (the
// interface shows "no closed jobs" rather than a rate in that case).
func rate(n, d int) int {
	if d == 0 {
		return 0
	}
	return (n*2000 + d) / (2 * d)
}

type groupAcc struct {
	g     Group
	seen  map[string]bool
	order int
}

// dimension groups the earlier jobs by the values f gives (a job fitted with
// two parts counts once under each part). Callbacks are charged to the visit
// that did not hold, so the technician, model, fault and parts are those of
// the earlier job, not the repeat visit.
func dimension(name string, n int, f func(int) []string, closed, calledBack []bool, minJobs int) Dimension {
	acc := map[string]*groupAcc{}
	values := []string{}
	for i := 0; i < n; i++ {
		vals := f(i)
		if len(vals) == 0 {
			if name == "Spare part" {
				vals = []string{noParts}
			} else {
				vals = []string{""}
			}
		}
		for _, v := range vals {
			k := Key(v)
			label := v
			if k == "" {
				label = notRecorded
			}
			a, ok := acc[k]
			if !ok {
				a = &groupAcc{g: Group{Label: label, Variants: []string{}, NotRecorded: k == "" || v == noParts}, seen: map[string]bool{label: true}, order: len(acc)}
				acc[k] = a
				if !a.g.NotRecorded {
					values = append(values, v)
				}
			}
			if !a.seen[v] && k != "" {
				a.seen[v] = true
				a.g.Variants = append(a.g.Variants, v)
			}
			if closed[i] {
				a.g.Jobs++
				if calledBack[i] {
					a.g.CalledBack++
				}
			} else {
				a.g.Open++
				if calledBack[i] {
					a.g.OpenCalledBack++
				}
			}
		}
	}
	groups := make([]Group, 0, len(acc))
	for _, a := range acc {
		a.g.RateTenths = rate(a.g.CalledBack, a.g.Jobs)
		a.g.TooFew = a.g.Jobs < minJobs
		groups = append(groups, a.g)
	}
	// Groups that can be judged come first, worst rate first; then the ones
	// with too few closed jobs, so a 1-of-1 never sits at the top.
	sort.Slice(groups, func(i, k int) bool {
		a, b := groups[i], groups[k]
		if a.TooFew != b.TooFew {
			return !a.TooFew
		}
		if a.RateTenths != b.RateTenths {
			return a.RateTenths > b.RateTenths
		}
		if a.Jobs != b.Jobs {
			return a.Jobs > b.Jobs
		}
		return a.Label < b.Label
	})
	return Dimension{Name: name, Groups: groups, LookAlikes: LookAlikes(values)}
}

// Pareto counts callbacks by root cause, largest first, with the running
// share. Callbacks with no root cause recorded are a bar of their own: dropping
// them would make the recorded causes look like the whole story.
func Pareto(causes []string) []Cause {
	type acc struct {
		label string
		n     int
	}
	byKey := map[string]*acc{}
	for _, c := range causes {
		k := Key(c)
		if byKey[k] == nil {
			label := c
			if k == "" {
				label = notRecorded
			}
			byKey[k] = &acc{label: label}
		}
		byKey[k].n++
	}
	out := []Cause{}
	for k, a := range byKey {
		out = append(out, Cause{Label: a.label, Count: a.n, NotRecorded: k == ""})
	}
	sort.Slice(out, func(i, k int) bool {
		if out[i].Count != out[k].Count {
			return out[i].Count > out[k].Count
		}
		if out[i].NotRecorded != out[k].NotRecorded {
			return !out[i].NotRecorded
		}
		return out[i].Label < out[k].Label
	})
	total, run := len(causes), 0
	for i := range out {
		before := run
		run += out[i].Count
		out[i].ShareTenths = rate(out[i].Count, total)
		// cumulative share from the running count, so rounding never adds up
		// past 100 per cent
		out[i].CumTenths = rate(run, total)
		out[i].VitalFew = before*10 < total*8
	}
	return out
}

// LookAlikes lists pairs of distinct keys that are one or two edits apart
// (two only for keys of eight characters or more, such as serial numbers).
// shortcut: compares every pair, fine to a few thousand distinct values; index by length if a firm has far more.
func LookAlikes(values []string) []LookAlike {
	first := map[string]string{}
	keys := []string{}
	for _, v := range values {
		k := Key(v)
		if k == "" {
			continue
		}
		if _, ok := first[k]; !ok {
			first[k] = v
			keys = append(keys, k)
		}
	}
	if len(keys) > 5000 {
		keys = keys[:5000]
	}
	sort.Strings(keys)
	out := []LookAlike{}
	for i := 0; i < len(keys); i++ {
		for k := i + 1; k < len(keys); k++ {
			a, b := keys[i], keys[k]
			limit := 1
			if len(a) >= 8 && len(b) >= 8 {
				limit = 2
			}
			if len(a) < 3 || len(b) < 3 || abs(len(a)-len(b)) > limit {
				continue
			}
			if editDistance(a, b, limit) <= limit {
				out = append(out, LookAlike{A: first[a], B: first[b]})
			}
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// editDistance is the optimal-string-alignment distance (a swap of two
// neighbouring characters counts as one edit), stopping early above limit.
func editDistance(a, b string, limit int) int {
	ra, rb := []rune(a), []rune(b)
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for k := range prev {
		prev[k] = k
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		best := cur[0]
		for k := 1; k <= len(rb); k++ {
			cost := 1
			if ra[i-1] == rb[k-1] {
				cost = 0
			}
			cur[k] = min(prev[k]+1, cur[k-1]+1, prev[k-1]+cost)
			if i > 1 && k > 1 && ra[i-1] == rb[k-2] && ra[i-2] == rb[k-1] {
				cur[k] = min(cur[k], prev2[k-2]+1)
			}
			best = min(best, cur[k])
		}
		if best > limit {
			return limit + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}
