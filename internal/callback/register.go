package callback

import (
	"fmt"
	"time"
)

// Register is everything saved in the data file.
type Register struct {
	Settings Settings `json:"settings"`
	Jobs     []Job    `json:"jobs"`
	NextID   int      `json:"nextId"`
}

// New is an empty register with the starting settings.
func New() *Register { return &Register{Settings: DefaultSettings(), Jobs: []Job{}, NextID: 1} }

// Normalise repairs what a hand-edited file may leave out.
func (r *Register) Normalise() {
	if r.Jobs == nil {
		r.Jobs = []Job{}
	}
	for i, j := range r.Jobs {
		if j.ID >= r.NextID {
			r.NextID = j.ID + 1
		}
		if j.Parts == nil {
			r.Jobs[i].Parts = []string{}
		}
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
}

// Put adds a job (ID 0) or replaces the job with that ID. A job number may be
// used once: a job imported twice would otherwise read as its own callback.
func (r *Register) Put(in Job, now time.Time) (Job, error) {
	j, err := in.Clean(now)
	if err != nil {
		return j, err
	}
	at := -1
	for i, e := range r.Jobs {
		if e.ID == j.ID && j.ID != 0 {
			at = i
			continue
		}
		if Key(e.JobNo) == Key(j.JobNo) {
			return j, fmt.Errorf("job number %s is already used by the job dated %s", e.JobNo, e.Date)
		}
	}
	if j.ID != 0 && at < 0 {
		return j, fmt.Errorf("there is no job with id %d to change", j.ID)
	}
	if at >= 0 {
		j.RecordedAt = r.Jobs[at].RecordedAt
		r.Jobs[at] = j
		return j, nil
	}
	j.ID = r.NextID
	r.NextID++
	j.RecordedAt = now.Format(time.RFC3339)
	r.Jobs = append(r.Jobs, j)
	return j, nil
}

// AddAll adds imported jobs, all or none.
func (r *Register) AddAll(jobs []Job, now time.Time) error {
	for _, j := range jobs {
		j.ID = 0
		if _, err := r.Put(j, now); err != nil {
			return fmt.Errorf("nothing was imported: %w", err)
		}
	}
	return nil
}

// Remove deletes one job, for a job typed in by mistake.
func (r *Register) Remove(id int) (Job, bool) {
	for i, j := range r.Jobs {
		if j.ID == id {
			r.Jobs = append(r.Jobs[:i], r.Jobs[i+1:]...)
			return j, true
		}
	}
	return Job{}, false
}

// Check refuses a loaded file that the analysis cannot trust: settings out of
// range (a window of 0 days would report no callbacks at all), a job that
// would not pass entry, or the same ID or job number twice.
func (r *Register) Check(today time.Time) error {
	if err := r.Settings.Validate(); err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	ids, nos := map[int]bool{}, map[string]bool{}
	for i, j := range r.Jobs {
		if j.ID < 1 || ids[j.ID] {
			return fmt.Errorf("job %d in the file has a missing or repeated id", i+1)
		}
		ids[j.ID] = true
		if nos[Key(j.JobNo)] {
			return fmt.Errorf("job number %s appears twice in the file", j.JobNo)
		}
		nos[Key(j.JobNo)] = true
		if _, err := j.Clean(today); err != nil {
			return err
		}
	}
	return nil
}
