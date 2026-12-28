package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/service-callback-rework-analyzer/internal/callback"
)

// maxBodyBytes caps every request body; a CSV of tens of thousands of jobs fits.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface and the JSON API over one Store. All
// same-origin on the loopback address; no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		// Another site open in the same browser can send a text/plain or form POST
		// with no preflight; a text/csv import, PUT or DELETE needs one this server never answers.
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Method == http.MethodPost && ct != "text/csv") {
			writeError(w, http.StatusForbidden, errors.New("writes are accepted only from this tool's own page"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/analysis", s.handleAnalysis)
	s.mux.HandleFunc("GET /api/links.csv", s.handleExport)
	s.mux.HandleFunc("PUT /api/job", s.handlePutJob)
	s.mux.HandleFunc("DELETE /api/job", s.handleDeleteJob)
	s.mux.HandleFunc("POST /api/jobs.csv", s.handleImport)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// today is taken at the moment of each request, never cached, so a page left
// open overnight is not judged against yesterday.
func (s *Server) today() time.Time { return callback.DateOf(s.now()) }

type stateResponse struct {
	Today    string            `json:"today"`
	DataFile string            `json:"dataFile"`
	Settings callback.Settings `json:"settings"`
	Jobs     []callback.Job    `json:"jobs"`
	Columns  []string          `json:"columns"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: s.today().Format("2006-01-02"), DataFile: s.store.Path(), Columns: callback.Columns}
	s.store.Read(func(reg *callback.Register) {
		out.Settings = reg.Settings
		out.Jobs = callback.Order(reg.Jobs)
	})
	// newest first for the job list
	for i, k := 0, len(out.Jobs)-1; i < k; i, k = i+1, k-1 {
		out.Jobs[i], out.Jobs[k] = out.Jobs[k], out.Jobs[i]
	}
	writeJSON(w, http.StatusOK, out)
}

type analysisResponse struct {
	callback.Analysis
	Settings callback.Settings `json:"settings"`
}

func (s *Server) analysis(r *http.Request) (analysisResponse, []callback.Job, error) {
	asOf, err := s.asOfParam(r)
	if err != nil {
		return analysisResponse{}, nil, err
	}
	var out analysisResponse
	var jobs []callback.Job
	s.store.Read(func(reg *callback.Register) {
		jobs = append(jobs, reg.Jobs...)
		out.Settings = reg.Settings
		out.Analysis = callback.Analyze(reg.Jobs, reg.Settings, asOf)
	})
	return out, jobs, nil
}

func (s *Server) handleAnalysis(w http.ResponseWriter, r *http.Request) {
	out, _, err := s.analysis(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	out, jobs, err := s.analysis(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The file name carries the date only, never a customer or technician.
	w.Header().Set("Content-Disposition", `attachment; filename="callbacks-`+out.Summary.AsOf+`.csv"`)
	_ = callback.WriteLinksCSV(w, jobs, out.Analysis)
}

func (s *Server) handlePutJob(w http.ResponseWriter, r *http.Request) {
	var in callback.Job
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved callback.Job
	if err := s.store.Write(func(reg *callback.Register) error {
		var err error
		saved, err = reg.Put(in, s.today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("which job? give its id"))
		return
	}
	var removed callback.Job
	if err := s.store.Write(func(reg *callback.Register) error {
		var ok bool
		if removed, ok = reg.Remove(id); !ok {
			return fmt.Errorf("there is no job with id %d", id)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": removed.JobNo})
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	today := s.today()
	jobs, err := callback.ReadJobsCSV(strings.NewReader(string(body)), today)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	total := 0
	if err := s.store.Write(func(reg *callback.Register) error {
		if err := reg.AddAll(jobs, today); err != nil {
			return err
		}
		total = len(reg.Jobs)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"imported": len(jobs), "total": total})
}

type settingsRequest struct {
	WindowDays string `json:"windowDays"`
	MinJobs    string `json:"minJobs"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	window, err := callback.ParseWholeNumber(in.WindowDays)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("callback window: %w", err))
		return
	}
	minJobs, err := callback.ParseWholeNumber(in.MinJobs)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("minimum jobs: %w", err))
		return
	}
	next := callback.Settings{WindowDays: window, MinJobs: minJobs, Confirmed: true}
	if err := next.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *callback.Register) error {
		reg.Settings = next
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, next)
}

// asOfParam reads the day the analysis is run for. Absent means today. A
// date after today is refused: it would treat windows that are still open
// as closed and report jobs as having held when nobody yet knows.
func (s *Server) asOfParam(r *http.Request) (time.Time, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asOf"))
	today := s.today()
	if raw == "" {
		return today, nil
	}
	d, err := callback.ParseDate(raw)
	if err != nil {
		return time.Time{}, err
	}
	if d.After(today) {
		return time.Time{}, fmt.Errorf("the analysis date %s is after today (%s): windows still open cannot be judged yet", raw, today.Format("2006-01-02"))
	}
	return d, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
