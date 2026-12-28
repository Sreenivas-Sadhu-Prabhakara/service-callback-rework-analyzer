// Package callback links service jobs to the earlier visit on the same
// appliance, decides which repeat visits fall inside the firm's callback
// window, and works out callback rates and a Pareto of root causes.
//
// It is pure: no clock, no disk, no network. The caller passes "today".
package callback

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Kind says whether a visit was asked for by the customer because something
// broke (a repair), or was planned. Only a repair can be a callback; any kind
// of visit can be the one that a callback is charged to.
type Kind string

const (
	Repair       Kind = "repair"
	Installation Kind = "installation"
	Planned      Kind = "planned" // maintenance, AMC service, inspection
)

// ParseKind accepts the three kinds and nothing else, so a typo is refused
// rather than silently treated as a repair.
func ParseKind(s string) (Kind, error) {
	switch k := Kind(strings.ToLower(strings.TrimSpace(s))); k {
	case Repair, Installation, Planned:
		return k, nil
	case "":
		return "", errors.New("say what kind of visit it was: repair, installation or planned")
	default:
		return "", fmt.Errorf("%q is not a kind of visit: use repair, installation or planned", s)
	}
}

// Job is one completed service visit. Date is the day the work was done, as
// the firm records it; RecordedAt is when it was typed into this tool. They are
// different things and only Date is used in any calculation.
type Job struct {
	ID         int      `json:"id"`
	JobNo      string   `json:"jobNo"`
	Date       string   `json:"date"`
	Kind       Kind     `json:"kind"`
	Asset      string   `json:"asset"`
	Customer   string   `json:"customer"`
	Model      string   `json:"model"`
	Technician string   `json:"technician"`
	Fault      string   `json:"fault"`
	Parts      []string `json:"parts"`
	// RootCause is the manager's finding on a callback: why the earlier
	// repair did not hold. It means nothing on a job that is not a callback.
	RootCause string `json:"rootCause"`
	// NotCallback is the manager saying this repeat visit is unrelated to the
	// earlier one. It needs a reason, and it is counted and shown, never hidden.
	NotCallback       bool   `json:"notCallback"`
	NotCallbackReason string `json:"notCallbackReason"`
	RecordedAt        string `json:"recordedAt"`
}

const maxField = 200

// ParseDate reads a YYYY-MM-DD date. Only that one shape is accepted: 03/04/2026
// is the 3rd of April in Manila offices and the 4th of March in some exports,
// and guessing wrong would move a callback in or out of the window.
func ParseDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("a date is needed")
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date in the form YYYY-MM-DD", s)
	}
	return t, nil
}

// DaysBetween counts calendar days from a to b (b later gives a positive number).
func DaysBetween(a, b time.Time) int {
	return int(b.Sub(a).Hours()/24 + 0.5)
}

// Clean trims every field, splits nothing and checks the job can be analysed.
// today is the day of entry, so a job cannot be dated in the future.
func (j Job) Clean(today time.Time) (Job, error) {
	j.JobNo = strings.TrimSpace(j.JobNo)
	j.Date = strings.TrimSpace(j.Date)
	j.Asset = strings.TrimSpace(j.Asset)
	j.Customer = strings.TrimSpace(j.Customer)
	j.Model = strings.TrimSpace(j.Model)
	j.Technician = strings.TrimSpace(j.Technician)
	j.Fault = strings.TrimSpace(j.Fault)
	j.RootCause = strings.TrimSpace(j.RootCause)
	j.NotCallbackReason = strings.TrimSpace(j.NotCallbackReason)
	parts := []string{}
	seen := map[string]bool{}
	for _, p := range j.Parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[Key(p)] {
			continue
		}
		seen[Key(p)] = true
		parts = append(parts, p)
	}
	j.Parts = parts

	if Key(j.JobNo) == "" {
		return j, errors.New("every job needs its job or ticket number")
	}
	d, err := ParseDate(j.Date)
	if err != nil {
		return j, fmt.Errorf("job %s: %w", j.JobNo, err)
	}
	if d.After(today) {
		return j, fmt.Errorf("job %s is dated %s, after today (%s): record a visit once it is done", j.JobNo, j.Date, today.Format("2006-01-02"))
	}
	if j.Kind, err = ParseKind(string(j.Kind)); err != nil {
		return j, fmt.Errorf("job %s: %w", j.JobNo, err)
	}
	if Key(j.Technician) == "" {
		return j, fmt.Errorf("job %s: say which technician did the work", j.JobNo)
	}
	if j.NotCallback && j.NotCallbackReason == "" {
		return j, fmt.Errorf("job %s: give the reason it is not a callback", j.JobNo)
	}
	if !j.NotCallback {
		j.NotCallbackReason = ""
	}
	for _, f := range append([]string{j.JobNo, j.Asset, j.Customer, j.Model, j.Technician, j.Fault, j.RootCause, j.NotCallbackReason}, j.Parts...) {
		if len(f) > maxField {
			return j, fmt.Errorf("job %s: a field is longer than %d characters", j.JobNo, maxField)
		}
	}
	return j, nil
}

// Key is how two spellings are compared: case, spaces and punctuation removed,
// so "SN-12 34" and "sn1234" are one appliance and "Asha  Rao" is "asha rao".
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// naturalLess orders job numbers so that JC-9 comes before JC-10. It decides
// which of two visits on the same day came first, so the answer must not
// depend on the order the jobs were typed in.
func naturalLess(a, b string) bool {
	a, b = Key(a), Key(b)
	for a != "" && b != "" {
		da, db := digitsPrefix(a), digitsPrefix(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitsPrefix(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

// Settings are the firm's own policy. Nothing here comes from a law.
type Settings struct {
	// WindowDays: a repair visit on the same appliance this many days or fewer
	// after the earlier visit is a callback. Set it to your repair warranty.
	WindowDays int `json:"windowDays"`
	// MinJobs: a group with fewer closed jobs than this is marked "too few
	// jobs to judge", so one bad week does not top the chart.
	MinJobs int `json:"minJobs"`
	// Confirmed is false until the manager has saved the settings once; the
	// interface says the window is a starting value until then.
	Confirmed bool `json:"confirmed"`
}

// DefaultSettings is a starting point, not a standard.
func DefaultSettings() Settings { return Settings{WindowDays: 30, MinJobs: 10} }

// Validate refuses settings that would make the analysis meaningless.
func (s Settings) Validate() error {
	if s.WindowDays < 1 || s.WindowDays > 730 {
		return fmt.Errorf("the callback window must be 1 to 730 days, not %d", s.WindowDays)
	}
	if s.MinJobs < 1 || s.MinJobs > 10000 {
		return fmt.Errorf("the minimum jobs to judge a group must be 1 to 10000, not %d", s.MinJobs)
	}
	return nil
}

// ParseWholeNumber reads a count typed by a person. A comma is accepted only
// as a thousands separator in Indian (1,00,000) or international (100,000)
// grouping; "1,5" or "1,00,00" is refused and the message repeats what was typed.
func ParseWholeNumber(s string) (int, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, errors.New("a number is needed")
	}
	plain := t
	if strings.Contains(t, ",") {
		if !wellGrouped(t) {
			return 0, fmt.Errorf("%q is not a whole number: a comma may only separate thousands, as in 1,000 or 1,00,000", s)
		}
		plain = strings.ReplaceAll(t, ",", "")
	}
	for _, r := range plain {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not a whole number", s)
		}
	}
	n, err := strconv.Atoi(plain)
	if err != nil || len(plain) > 9 {
		return 0, fmt.Errorf("%q is too large", s)
	}
	return n, nil
}

func wellGrouped(s string) bool {
	g := strings.Split(s, ",")
	if len(g[0]) < 1 || len(g[0]) > 3 || g[0][0] == '0' {
		return false
	}
	last := g[len(g)-1]
	if len(last) != 3 {
		return false
	}
	mid := g[1 : len(g)-1]
	international, indian := len(g[0]) <= 3, len(g[0]) <= 2
	for _, m := range mid {
		international = international && len(m) == 3
		indian = indian && len(m) == 2
	}
	if len(mid) == 0 { // 1,000 and 10,000 and 100,000 read the same in both
		return true
	}
	return international || indian
}

// DateOf is the calendar day of t where t was taken, as a UTC midnight so it
// compares with dates read by ParseDate. Pass time.Now() at the moment of entry.
func DateOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
