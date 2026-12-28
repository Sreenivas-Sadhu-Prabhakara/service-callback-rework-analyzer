package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/service-callback-rework-analyzer/internal/callback"
)

func newTestServer(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	srv := NewServer(store, ui)
	srv.now = func() time.Time { return time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local) }
	return srv
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, _ := json.Marshal(b)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	if _, isCSV := body.(string); isCSV {
		req.Header.Set("Content-Type", "text/csv") // what the page sends
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

// A page on another site can POST text/plain or a form without a preflight: it must not import jobs.
func TestCrossSiteWritesRefused(t *testing.T) {
	srv := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	for _, h := range []map[string]string{{"Content-Type": "text/plain"}, {"Content-Type": "application/x-www-form-urlencoded"}, {}, {"Content-Type": "text/csv", "Sec-Fetch-Site": "cross-site"}} {
		req := httptest.NewRequest("POST", "/api/jobs.csv", strings.NewReader(csvIn))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Errorf("%v: status %d, want 403", h, rec.Code)
		}
	}
	req := httptest.NewRequest("PUT", "/api/settings", strings.NewReader(`{"windowDays":"1","minJobs":"1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	if srv.ServeHTTP(rec, req); rec.Code != 403 {
		t.Errorf("cross-site PUT: status %d, want 403", rec.Code)
	}
	if st := decode[stateResponse](t, do(t, srv, "GET", "/api/state", nil)); len(st.Jobs) != 0 || st.Settings.WindowDays != 30 {
		t.Fatalf("a refused write changed the register: %+v", st)
	}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

const csvIn = "job_no,date,kind,asset,customer,model,technician,fault,parts,root_cause\n" +
	"JC-1,2026-10-01,repair,AC-1,Rao,Split 1.5T,Asha,E4,Capacitor,\n" +
	"JC-2,2026-10-12,repair,AC-1,Rao,Split 1.5T,Ben,E4,,Faulty spare\n" +
	"JC-3,2026-10-02,repair,AC-2,Lim,Window 1T,Ben,E1,,\n"

func TestEmptyStateIsNotNull(t *testing.T) {
	srv := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	st := decode[stateResponse](t, do(t, srv, "GET", "/api/state", nil))
	if st.Jobs == nil || st.Today != "2026-12-29" || st.Settings.WindowDays != 30 || st.Settings.Confirmed {
		t.Fatalf("%+v", st)
	}
	a := decode[analysisResponse](t, do(t, srv, "GET", "/api/analysis", nil))
	if a.Links == nil || a.Pareto == nil || len(a.Dimensions) != 4 {
		t.Fatalf("%+v", a)
	}
}

func TestImportAnalyseExportAndSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.json")
	srv := newTestServer(t, path)
	if rec := do(t, srv, "POST", "/api/jobs.csv", csvIn); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// Importing the same file again is refused whole, not half-added.
	if rec := do(t, srv, "POST", "/api/jobs.csv", csvIn); rec.Code != 400 {
		t.Fatalf("re-import %d", rec.Code)
	}
	srv = newTestServer(t, path) // restart
	a := decode[analysisResponse](t, do(t, srv, "GET", "/api/analysis", nil))
	if a.Summary.Jobs != 3 || a.Summary.Callbacks != 1 || a.Summary.ClosedJobs != 3 || a.Summary.RateTenths != 333 {
		t.Fatalf("%+v", a.Summary)
	}
	if len(a.Pareto) != 1 || a.Pareto[0].Label != "Faulty spare" {
		t.Fatalf("%+v", a.Pareto)
	}
	rec := do(t, srv, "GET", "/api/links.csv?asOf=2026-12-01", nil)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "callbacks-2026-12-01.csv") ||
		!strings.Contains(rec.Body.String(), "JC-2,2026-10-12,repair,AC-1,Rao,Split 1.5T,Ben,E4,,JC-1,11,asset,yes,yes") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestAsOfAfterTodayRefused(t *testing.T) {
	srv := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	if rec := do(t, srv, "GET", "/api/analysis?asOf=2026-12-30", nil); rec.Code != 400 {
		t.Fatalf("a future date would close open windows: %d", rec.Code)
	}
	if rec := do(t, srv, "GET", "/api/analysis?asOf=29/12/2026", nil); rec.Code != 400 {
		t.Fatalf("%d", rec.Code)
	}
}

func TestPutJobValidatesAndRefusesFutureAndUnknownFields(t *testing.T) {
	srv := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	ok := map[string]any{"jobNo": "A", "date": "2026-12-29", "kind": "repair", "asset": "X", "technician": "T"}
	if rec := do(t, srv, "PUT", "/api/job", ok); rec.Code != 200 {
		t.Fatalf("today is allowed: %s", rec.Body)
	}
	for name, body := range map[string]any{
		"future":   map[string]any{"jobNo": "B", "date": "2026-12-30", "kind": "repair", "asset": "X", "technician": "T"},
		"unknown":  map[string]any{"jobNo": "C", "date": "2026-12-01", "kind": "repair", "asset": "X", "technician": "T", "tech": "x"},
		"bad kind": map[string]any{"jobNo": "D", "date": "2026-12-01", "kind": "", "asset": "X", "technician": "T"},
		"dup":      map[string]any{"jobNo": "a", "date": "2026-12-01", "kind": "repair", "asset": "X", "technician": "T"},
	} {
		if rec := do(t, srv, "PUT", "/api/job", body); rec.Code != 400 {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := do(t, srv, "DELETE", "/api/job?id=99", nil); rec.Code != 404 {
		t.Errorf("delete missing: %d", rec.Code)
	}
	if rec := do(t, srv, "DELETE", "/api/job?id=1", nil); rec.Code != 200 {
		t.Errorf("delete: %d", rec.Code)
	}
}

func TestSettingsParseTypedNumbers(t *testing.T) {
	srv := newTestServer(t, filepath.Join(t.TempDir(), "d.json"))
	for _, bad := range []map[string]string{{"windowDays": "9,0", "minJobs": "10"}, {"windowDays": "0", "minJobs": "10"}, {"windowDays": "30", "minJobs": "1.5"}} {
		if rec := do(t, srv, "PUT", "/api/settings", bad); rec.Code != 400 {
			t.Errorf("%v: %d", bad, rec.Code)
		}
	}
	rec := do(t, srv, "PUT", "/api/settings", map[string]string{"windowDays": "90", "minJobs": "1,000"})
	got := decode[callback.Settings](t, rec)
	if rec.Code != 200 || got.WindowDays != 90 || got.MinJobs != 1000 || !got.Confirmed {
		t.Fatalf("%d %+v", rec.Code, got)
	}
}

func TestDamagedDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"empty":      "",
		"cut off":    `{"settings":{"windowDays":30,"minJobs":10},"jobs":[{"id":1,"jobNo":"A"`,
		"bad window": `{"settings":{"windowDays":0,"minJobs":10},"jobs":[],"nextId":1}`,
		"null":       "null",
		"bare":       "{}",
		"other tool": `{"settings":{"firm":"x","currency":"INR","warnPenaltyBP":300},"technicians":[],"entries":[]}`,
		"bad job":    `{"settings":{"windowDays":30,"minJobs":10},"jobs":[{"id":1,"jobNo":"A","date":"2026-02-30","kind":"repair","technician":"T"}],"nextId":2}`,
	} {
		path := filepath.Join(dir, strings.ReplaceAll(name, " ", "")+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s: a damaged data file opened", name)
		}
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "d.json"))
	if err != nil {
		t.Fatal(err)
	}
	window := func() (n int) { s.Read(func(r *callback.Register) { n = r.Settings.WindowDays }); return }
	set := func(to int, fail error) error {
		return s.Write(func(r *callback.Register) error { r.Settings.WindowDays = to; return fail })
	}
	if err := set(60, nil); err != nil {
		t.Fatal(err)
	}
	if err := set(7, errors.New("no")); err == nil || window() != 60 {
		t.Fatalf("a rejected edit left %d in memory", window())
	}
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600) // the folder is now a file, so every save fails
	if err := set(9, nil); err == nil || window() != 60 {
		t.Fatalf("a failed save left %d in memory (err %v)", window(), err)
	}
}
