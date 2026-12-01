package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/predictivelabsai/FastMDM/core/agent"
	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/excel"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/store"
	"github.com/predictivelabsai/FastMDM/web/views"
)

var emptyCards = []views.Card{
	{Title: "Load the bank demo", Sub: "200 messy counterparty records from KYC, core banking, markets and payments, matched into golden records", Prompt: "Load the bank demo", Primary: true},
	{Title: "Review queue", Sub: "Borderline pairs a steward still needs to decide", Prompt: "Show the review queue"},
	{Title: "Explain a match", Sub: "Side-by-side evidence, score breakdown and a recommendation", Prompt: "Explain #1"},
	{Title: "Golden record lineage", Sub: "Which source and rule produced each attribute", Prompt: "Show lineage for Swedbank"},
	{Title: "Matching accuracy", Sub: "Precision and recall against hidden ground truth", Prompt: "How accurate is the matching?"},
	{Title: "Data catalogue", Sub: "Assets that feed the golden counterparty, owners and certification", Prompt: "Which assets feed the golden record?"},
	{Title: "Semantic layer", Sub: "Duplicate rate, automation rate, LEI coverage, backlog", Prompt: "Show semantic-layer metrics"},
	{Title: "Integrations", Sub: "Databricks, Snowflake, Redshift, Azure SQL, BigQuery", Prompt: "Which integrations are supported?"},
}

// currentWS returns the browser's workspace if it exists and belongs to the user.
func (s *Server) currentWS(r *http.Request) (model.Workspace, bool) {
	id := workspaceID(r)
	if id == "" {
		return model.Workspace{}, false
	}
	ws, err := s.Store.GetWorkspace(r.Context(), id)
	if err != nil {
		return model.Workspace{}, false
	}
	if ws.Owner != userFrom(r) {
		return model.Workspace{}, false
	}
	return ws, true
}

// ensureWS returns the user's workspace, creating an empty one (and its cookie) when needed.
// It must run before any response bytes are written.
func (s *Server) ensureWS(w http.ResponseWriter, r *http.Request) (model.Workspace, error) {
	if ws, ok := s.currentWS(r); ok {
		return ws, nil
	}
	ws, err := s.Svc.CreateEmpty(r.Context(), userFrom(r))
	if err != nil {
		return ws, err
	}
	s.setWorkspaceCookie(w, ws.ID)
	return ws, nil
}

func (s *Server) chatPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	p := s.page(r, "Chat", "chat")
	p.Chat = true
	d := views.ChatData{Page: p, Cards: emptyCards}
	if ws, ok := s.currentWS(r); ok {
		conv := s.Agent.Conversation(ws.ID, userFrom(r))
		d.Turns = conv.Snapshot()
		rows, _ := s.Store.ListRows(r.Context(), ws.ID)
		goldens, _ := s.Store.ListGoldens(r.Context(), ws.ID)
		d.HasData = len(rows) > 0
		d.Rows, d.Goldens = len(rows), len(goldens)
		d.Recent = s.Artifacts.List(ws.ID, 20)
	}
	if d.HasData {
		d.Cards = emptyCards[1:]
		d.Chips = []string{"Show the review queue", "How accurate is the matching?", "Show lineage for JPMorgan"}
	} else {
		d.Chips = []string{"Load the bank demo", "What can FastMDM do?", "Which integrations are supported?"}
	}
	render(w, r, 0, nil, views.Chat(d))
}

func (s *Server) chatNew(w http.ResponseWriter, r *http.Request) {
	if ws, ok := s.currentWS(r); ok {
		s.Agent.Reset(ws.ID)
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// sseWriter serialises writes from the agent and the keep-alive ticker.
type sseWriter struct {
	mu sync.Mutex
	w  http.ResponseWriter
	f  http.Flusher
}

func (s *sseWriter) send(ev agent.Event) {
	b, _ := json.Marshal(ev)
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", ev.Type, b)
	s.f.Flush()
}

func (s *sseWriter) ping() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = io.WriteString(s.w, ": ping\n\n")
	s.f.Flush()
}

func (s *Server) chatStream(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		_ = r.ParseForm()
	}
	msg := strings.TrimSpace(r.FormValue("message"))
	if msg == "" {
		http.Error(w, "empty message", http.StatusBadRequest)
		return
	}
	ws, err := s.ensureWS(w, r)
	if err != nil {
		s.Log.Error("workspace", "err", err)
		http.Error(w, "could not open a workspace", http.StatusInternalServerError)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sw := &sseWriter{w: w, f: fl}
	sw.ping()

	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
	defer cancel()
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				sw.ping()
			case <-stop:
				return
			}
		}
	}()
	defer close(stop)

	conv := s.Agent.Conversation(ws.ID, userFrom(r))
	if err := s.Agent.Run(ctx, conv, msg, sw.send); err != nil {
		text := "Something went wrong while answering."
		if errors.Is(err, agent.ErrBusy) {
			text = err.Error()
		} else if ctx.Err() != nil {
			return // client went away or timed out
		} else {
			s.Log.Error("chat", "err", err)
		}
		sw.send(agent.Event{Type: "error", Text: text})
		sw.send(agent.Event{Type: "done"})
	}
}

// chatUpload ingests an Excel/CSV dropped into the chat with an automatic column map.
func (s *Server) chatUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, msg string) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
	}
	r.Body = http.MaxBytesReader(w, r.Body, 13<<20)
	if err := r.ParseMultipartForm(13 << 20); err != nil {
		fail(http.StatusBadRequest, "The file is too large or unreadable (12 MB max).")
		return
	}
	fh, hdr, err := r.FormFile("file")
	if err != nil {
		fail(http.StatusBadRequest, "Choose a CSV or Excel file.")
		return
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, 12<<20))
	if err != nil {
		fail(http.StatusBadRequest, "Could not read the file.")
		return
	}
	name := sanitizeFilename(hdr.Filename)
	tab, err := excel.Parse(name, data)
	if err != nil {
		fail(http.StatusBadRequest, "Could not parse the file: "+err.Error())
		return
	}
	guess := excel.GuessMap(tab.Headers)
	mapped := map[string]string{}
	hasName := false
	for h, c := range guess {
		if c != "" {
			mapped[h] = c
			if c == "legal_name" || c == "trading_name" {
				hasName = true
			}
		}
	}
	if !hasName {
		fail(http.StatusUnprocessableEntity, "I could not find a name column (legal_name, name, company, counterparty…). Use the Excel template or the upload page to map columns by hand.")
		return
	}
	ws, err := s.ensureWS(w, r)
	if err != nil {
		fail(http.StatusInternalServerError, "Could not open a workspace.")
		return
	}
	src, err := s.ensureUploadSource(r.Context(), ws.ID)
	if err != nil {
		fail(http.StatusInternalServerError, "Could not register the upload source.")
		return
	}
	file := model.SourceFile{ID: store.NewID(), WorkspaceID: ws.ID, SourceID: src.ID, Filename: name, Checksum: tab.Checksum, ColumnMap: mapped, UploadedAt: time.Now().UTC()}
	rows, err := excel.ApplyMap(tab, mapped, ws.ID, src.ID, src.Slug, file.ID)
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}
	file.RowCount = len(rows)
	st, err := s.Svc.IngestRows(r.Context(), ws.ID, rows, file, "upload:"+userFrom(r))
	if err != nil {
		s.Log.Error("chat upload ingest", "err", err)
		fail(http.StatusInternalServerError, "Ingest failed.")
		return
	}
	art := &artifact.Artifact{Owner: ws.ID, Kind: "table", Title: "Upload · " + name,
		Subtitle: fmt.Sprintf("%d rows ingested, columns mapped automatically", len(rows)),
		Columns:  []string{"file column", "mapped to", "example"}}
	for i, h := range tab.Headers {
		ex := ""
		if len(tab.Rows) > 0 && i < len(tab.Rows[0]) {
			ex = tab.Rows[0][i]
		}
		to := guess[h]
		if to == "" {
			to = "(kept in raw)"
		}
		art.Rows = append(art.Rows, []string{h, to, ex})
	}
	art.Note = fmt.Sprintf("After matching: %d golden records, %d open review items.", st.Goldens, st.Queued)
	s.Artifacts.Put(art, store.NewID)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true, "file": name, "rows": len(rows), "goldens": st.Goldens, "queued": st.Queued,
		"artifact_id": art.ID, "artifact_title": art.Title,
		"message": fmt.Sprintf("I uploaded %s (%d rows). What changed?", name, len(rows)),
	})
}

func sanitizeFilename(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' {
			return -1
		}
		return r
	}, n)
	if len(n) > 120 {
		n = n[:120]
	}
	if n == "" {
		n = "upload"
	}
	return n
}

func (s *Server) canvasItem(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.currentWS(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	a, err := s.Artifacts.Get(ws.ID, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	render(w, r, 0, nil, views.CanvasItem(a))
}

func (s *Server) artifactFile(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.currentWS(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	name := r.PathValue("file")
	var id, ext string
	switch {
	case strings.HasSuffix(name, ".csv"):
		id, ext = strings.TrimSuffix(name, ".csv"), "csv"
	case strings.HasSuffix(name, ".xlsx"):
		id, ext = strings.TrimSuffix(name, ".xlsx"), "xlsx"
	default:
		http.NotFound(w, r)
		return
	}
	a, err := s.Artifacts.Get(ws.ID, id)
	if err != nil || !a.Tabular() {
		http.NotFound(w, r)
		return
	}
	s.sendTable(w, a, ext)
}

func (s *Server) sendTable(w http.ResponseWriter, a *artifact.Artifact, ext string) {
	base := slug(a.Title)
	var b []byte
	var err error
	if ext == "csv" {
		b, err = a.CSV()
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	} else {
		b, err = a.XLSX()
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	}
	if err != nil {
		http.Error(w, "export failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="fastmdm-%s.%s"`, base, ext))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() > 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "export"
	}
	return out
}

// export serves the main tables of the existing pages as CSV/XLSX.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	name := r.PathValue("file")
	ext := "csv"
	if strings.HasSuffix(name, ".xlsx") {
		ext = "xlsx"
	} else if !strings.HasSuffix(name, ".csv") {
		http.NotFound(w, r)
		return
	}
	what := strings.TrimSuffix(strings.TrimSuffix(name, ".csv"), ".xlsx")
	tool := map[string]string{"golden": "list_golden", "records": "search_records", "queue": "list_queue"}[what]
	if tool == "" {
		http.NotFound(w, r)
		return
	}
	args := `{"limit":500}`
	if what == "records" {
		args = `{"query":"","limit":200}`
		rows, _ := s.Store.ListRows(r.Context(), id)
		args = fmt.Sprintf(`{"query":"","limit":%d}`, len(rows)+1)
	}
	if what == "queue" {
		args = `{"limit":100}`
	}
	conv := s.Agent.Conversation(id, userFrom(r))
	out, err := s.Agent.Call(r.Context(), conv, tool, args)
	if err != nil || out.Artifact == nil {
		http.Error(w, "export failed", http.StatusInternalServerError)
		return
	}
	s.sendTable(w, out.Artifact, ext)
}

func (s *Server) chatStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	out := map[string]any{"has_data": false}
	if ws, ok := s.currentWS(r); ok {
		rows, _ := s.Store.ListRows(r.Context(), ws.ID)
		goldens, _ := s.Store.ListGoldens(r.Context(), ws.ID)
		tasks, _ := s.Store.ListTasks(r.Context(), ws.ID, "open")
		out = map[string]any{"has_data": len(rows) > 0, "rows": len(rows), "goldens": len(goldens), "open": len(tasks)}
	}
	_ = json.NewEncoder(w).Encode(out)
}
