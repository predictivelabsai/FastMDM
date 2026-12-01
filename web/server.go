package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/predictivelabsai/FastMDM/core"
	"github.com/predictivelabsai/FastMDM/core/agent"
	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/auth"
	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/excel"
	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
	"github.com/predictivelabsai/FastMDM/web/views"
)

//go:embed static/*
var staticFS embed.FS

const cookieName = "fastmdm_ws"

type pendingFile struct {
	Table    excel.Table
	Filename string
	At       time.Time
}

type Server struct {
	Store     store.Store
	Svc       *pipeline.Service
	LLM       *llm.Client
	Log       *slog.Logger
	Agent     *agent.Agent
	Artifacts *artifact.Store
	Signer    *auth.Signer
	Limiter   *auth.Limiter
	dummyHash string
	mu        sync.Mutex
	pend      map[string]pendingFile
}

// pendingTTL bounds how long an uploaded-but-unmapped file is kept in memory.
const pendingTTL = 30 * time.Minute

const maxPending = 64

func NewServer(st store.Store, svc *pipeline.Service, client *llm.Client, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	signer, usedSecret := auth.NewSigner(os.Getenv("SESSION_SECRET"), 12*time.Hour)
	if !usedSecret {
		log.Warn("SESSION_SECRET not set; using a random per-process secret (sessions end on restart)")
	}
	arts := artifact.NewStore(2000)
	dh, _ := auth.HashPassword(newToken())
	return &Server{
		Store: st, Svc: svc, LLM: client, Log: log, pend: map[string]pendingFile{},
		Agent: agent.New(st, svc, client, arts), Artifacts: arts,
		Signer: signer, Limiter: auth.NewLimiter(8, 15*time.Minute), dummyHash: dh,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", http.HandlerFunc(s.health))
	mux.Handle("GET /health", http.HandlerFunc(s.health))
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	mux.Handle("GET /login", http.HandlerFunc(s.loginForm))
	mux.Handle("POST /login", http.HandlerFunc(s.loginPost))
	mux.Handle("POST /logout", http.HandlerFunc(s.logout))
	mux.Handle("GET /favicon.ico", http.RedirectHandler("/static/favicon.svg", http.StatusMovedPermanently))
	mux.Handle("GET /{$}", http.HandlerFunc(s.chatPage))
	mux.Handle("GET /chat/new", http.HandlerFunc(s.chatNew))
	mux.Handle("POST /chat/stream", http.HandlerFunc(s.chatStream))
	mux.Handle("POST /chat/upload", http.HandlerFunc(s.chatUpload))
	mux.Handle("GET /chat/status", http.HandlerFunc(s.chatStatus))
	mux.Handle("GET /canvas/{id}", http.HandlerFunc(s.canvasItem))
	mux.Handle("GET /artifacts/{file}", http.HandlerFunc(s.artifactFile))
	mux.Handle("GET /export/{file}", http.HandlerFunc(s.export))
	mux.Handle("GET /overview", http.HandlerFunc(s.home))
	mux.Handle("GET /catalogue", http.HandlerFunc(s.catalogue))
	mux.Handle("GET /catalogue/{key}", http.HandlerFunc(s.asset))
	mux.Handle("GET /integrations", http.HandlerFunc(s.integrations))
	mux.Handle("GET /integrations/{key}", http.HandlerFunc(s.integration))
	mux.Handle("POST /integrations/{key}/test", http.HandlerFunc(s.integrationTest))
	mux.Handle("POST /demo/load", http.HandlerFunc(s.loadDemo))
	mux.Handle("GET /sources", http.HandlerFunc(s.sources))
	mux.Handle("GET /sources/template.xlsx", http.HandlerFunc(s.templateXLSX))
	mux.Handle("GET /sources/upload", http.HandlerFunc(s.uploadForm))
	mux.Handle("POST /sources/upload", http.HandlerFunc(s.uploadPost))
	mux.Handle("POST /sources/ingest", http.HandlerFunc(s.ingest))
	mux.Handle("GET /records", http.HandlerFunc(s.records))
	mux.Handle("GET /records/{id}", http.HandlerFunc(s.record))
	mux.Handle("GET /queue", http.HandlerFunc(s.queue))
	mux.Handle("GET /queue/{id}", http.HandlerFunc(s.task))
	mux.Handle("POST /queue/{id}/decide", http.HandlerFunc(s.decide))
	mux.Handle("GET /golden", http.HandlerFunc(s.goldens))
	mux.Handle("GET /golden/{id}", http.HandlerFunc(s.golden))
	mux.Handle("GET /golden/{id}/lineage", http.HandlerFunc(s.lineage))
	mux.Handle("GET /audit", http.HandlerFunc(s.audit))
	mux.Handle("GET /evals", http.HandlerFunc(s.evals))
	mux.Handle("GET /", http.HandlerFunc(http.NotFound))
	return securityHeaders(sameOrigin(s.requireAuth(mux)))
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		h.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":  "ok",
		"version": core.Version,
		"store":   s.Store.Kind(),
		"llm":     s.LLM != nil && s.LLM.Enabled(),
	})
}

func (s *Server) page(r *http.Request, title, nav string) views.Page {
	p := views.Page{
		Title:      title,
		Nav:        nav,
		Version:    core.Display(),
		LLMEnabled: s.LLM != nil && s.LLM.Enabled(),
		StoreKind:  s.Store.Kind(),
		User:       userFrom(r),
	}
	if ws, ok := s.currentWS(r); ok {
		id := ws.ID
		p.WorkspaceID = id
		if tasks, err := s.Store.ListTasks(r.Context(), id, "open"); err == nil {
			p.OpenTasks = len(tasks)
		}
	}
	if m := r.URL.Query().Get("notice"); m != "" {
		p.Notice = m
		p.NoticeKind = "ok"
	}
	if m := r.URL.Query().Get("err"); m != "" {
		p.Err = m
	}
	return p
}

func workspaceID(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	return c.Value
}

func (s *Server) requireWS(w http.ResponseWriter, r *http.Request) (string, bool) {
	ws, ok := s.currentWS(r)
	if !ok {
		http.Redirect(w, r, "/overview?err=Load+the+demo+first+to+create+a+workspace.", http.StatusSeeOther)
		return "", false
	}
	return ws.ID, true
}

func (s *Server) setWorkspaceCookie(w http.ResponseWriter, id string) {
	secure := os.Getenv("COOKIE_SECURE") == "true" || os.Getenv("COOKIE_SECURE") == "1"
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: secure, MaxAge: 60 * 60 * 24 * 14,
	})
}

func render(w http.ResponseWriter, r *http.Request, n int, err error, cmp interface {
	Render(context.Context, io.Writer) error
}) {
	if err != nil {
		slog.Error("render", "path", r.URL.Path, "err", err)
		http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if n != 0 {
		w.WriteHeader(n)
	}
	if err := cmp.Render(r.Context(), w); err != nil {
		// too late to change the status
	}
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	d := views.HomeData{Page: s.page(r, "Overview", "home")}
	if ws, ok := s.currentWS(r); ok {
		id := ws.ID
		{
			d.HasWS = true
			rows, _ := s.Store.ListRows(r.Context(), id)
			goldens, _ := s.Store.ListGoldens(r.Context(), id)
			cands, _ := s.Store.ListCandidates(r.Context(), id)
			tasks, _ := s.Store.ListTasks(r.Context(), id, "open")
			auto := 0
			for _, c := range cands {
				if c.Status == "auto_merged" || c.Status == "approved" {
					auto++
				}
			}
			d.Stats = pipeline.Stats{Rows: len(rows), AutoMerged: auto, Queued: len(tasks), Goldens: len(goldens), Candidates: len(cands), LLMEnabled: d.LLMEnabled}
			if rep, err := eval.Run(r.Context(), s.Store, id); err == nil {
				d.Report = rep
			}
		}
	}
	render(w, r, 0, nil, views.Home(d))
}

func (s *Server) loadDemo(w http.ResponseWriter, r *http.Request) {
	var err error
	var ws model.Workspace
	if cur, ok := s.currentWS(r); ok {
		ws, _, err = s.Svc.ResetDemo(r.Context(), cur.ID, userFrom(r), 0)
	} else {
		ws, _, err = s.Svc.LoadDemoFor(r.Context(), 0, userFrom(r))
	}
	if err != nil {
		s.Log.Error("load demo", "err", err)
		http.Redirect(w, r, "/overview?err=Could+not+load+the+demo.", http.StatusSeeOther)
		return
	}
	s.setWorkspaceCookie(w, ws.ID)
	http.Redirect(w, r, "/overview?notice=Demo+workspace+loaded.", http.StatusSeeOther)
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	srcs, err := s.Store.ListSources(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, _ := s.Store.ListRows(r.Context(), id)
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.SourceID]++
	}
	files, _ := s.Store.ListFiles(r.Context(), id)
	render(w, r, 0, nil, views.Sources(views.SourcesData{Page: s.page(r, "Sources", "sources"), Sources: srcs, Counts: counts, Files: files}))
}

func (s *Server) templateXLSX(w http.ResponseWriter, r *http.Request) {
	b, err := excel.TemplateXLSX()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="fastmdm-counterparties.xlsx"`)
	_, _ = w.Write(b)
}

func (s *Server) uploadForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireWS(w, r); !ok {
		return
	}
	render(w, r, 0, nil, views.Upload(views.UploadData{Page: s.page(r, "Upload", "sources"), Canon: excel.Canonical}))
}

func (s *Server) uploadPost(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		http.Redirect(w, r, "/sources/upload?err=Could+not+read+the+file.", http.StatusSeeOther)
		return
	}
	fh, hdr, err := r.FormFile("file")
	if err != nil {
		http.Redirect(w, r, "/sources/upload?err=Choose+a+file.", http.StatusSeeOther)
		return
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, 12<<20))
	if err != nil {
		http.Redirect(w, r, "/sources/upload?err=Could+not+read+the+file.", http.StatusSeeOther)
		return
	}
	tab, err := excel.Parse(hdr.Filename, data)
	if err != nil {
		http.Redirect(w, r, "/sources/upload?err="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	token := newToken()
	s.mu.Lock()
	s.purgePendingLocked(time.Now())
	s.pend[token] = pendingFile{Table: tab, Filename: sanitizeFilename(hdr.Filename), At: time.Now()}
	s.mu.Unlock()
	preview := tab.Rows
	if len(preview) > 8 {
		preview = preview[:8]
	}
	_ = id
	render(w, r, 0, nil, views.Upload(views.UploadData{
		Page: s.page(r, "Map columns", "sources"), Token: token, File: hdr.Filename,
		Headers: tab.Headers, Guess: excel.GuessMap(tab.Headers), Canon: excel.Canonical, Preview: preview,
	}))
}

func (s *Server) ingest(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/sources/upload?err=Bad+form.", http.StatusSeeOther)
		return
	}
	token := r.FormValue("token")
	s.mu.Lock()
	s.purgePendingLocked(time.Now())
	pend, okp := s.pend[token]
	if okp {
		delete(s.pend, token)
	}
	s.mu.Unlock()
	if !okp {
		http.Redirect(w, r, "/sources/upload?err=Upload+expired.+Try+again.", http.StatusSeeOther)
		return
	}
	colmap := map[string]string{}
	for _, h := range pend.Table.Headers {
		colmap[h] = r.FormValue("map." + h)
	}
	src, err := s.ensureUploadSource(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/sources?err=Could+not+register+the+upload+source.", http.StatusSeeOther)
		return
	}
	file := model.SourceFile{
		ID: store.NewID(), WorkspaceID: id, SourceID: src.ID, Filename: pend.Filename,
		Checksum: pend.Table.Checksum, ColumnMap: colmap, UploadedAt: time.Now().UTC(),
	}
	rows, err := excel.ApplyMap(pend.Table, colmap, id, src.ID, src.Slug, file.ID)
	if err != nil {
		http.Redirect(w, r, "/sources/upload?err="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	file.RowCount = len(rows)
	if _, err := s.Svc.IngestRows(r.Context(), id, rows, file, "upload:"+userFrom(r)); err != nil {
		s.Log.Error("ingest", "err", err)
		http.Redirect(w, r, "/sources?err=Ingest+failed.", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/records?notice=Uploaded+"+urlQuery(fmt.Sprintf("%d rows from %s.", len(rows), pend.Filename)), http.StatusSeeOther)
}

func (s *Server) ensureUploadSource(ctx context.Context, workspaceID string) (model.Source, error) {
	src, err := s.Store.GetSourceBySlug(ctx, workspaceID, model.SrcUpload)
	if err == nil {
		return src, nil
	}
	src = model.Source{ID: store.NewID(), WorkspaceID: workspaceID, Slug: model.SrcUpload, Name: "Upload", Description: "Files uploaded in this workspace"}
	if err := s.Store.InsertSources(ctx, []model.Source{src}); err != nil {
		return src, err
	}
	return src, nil
}

func (s *Server) records(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	rows, err := s.Store.ListRows(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q != "" {
		ql := strings.ToLower(q)
		var filtered []model.Row
		for _, row := range rows {
			blob := strings.ToLower(strings.Join([]string{row.LegalName, row.TradingName, row.LEI, row.BIC, row.RegistryNumber, row.Country, row.City}, " "))
			if strings.Contains(blob, ql) {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	if len(rows) > 500 {
		rows = rows[:500]
	}
	render(w, r, 0, nil, views.Records(views.RecordsData{Page: s.page(r, "Records", "records"), Rows: rows, Query: q, Total: len(rows)}))
}

func (s *Server) record(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	row, err := s.Store.GetRow(r.Context(), id, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	goldenID := ""
	if cl, err := s.Store.ClusterForRow(r.Context(), id, row.ID); err == nil {
		goldens, _ := s.Store.ListGoldens(r.Context(), id)
		for _, g := range goldens {
			if g.ClusterID == cl.ID {
				goldenID = g.ID
				break
			}
		}
	}
	render(w, r, 0, nil, views.Record(s.page(r, row.LegalName, "records"), row, goldenID))
}

func (s *Server) queueItems(ctx context.Context, workspaceID, status string) ([]views.QueueItem, error) {
	tasks, err := s.Store.ListTasks(ctx, workspaceID, status)
	if err != nil {
		return nil, err
	}
	var out []views.QueueItem
	for _, t := range tasks {
		c, err := s.Store.GetCandidate(ctx, workspaceID, t.CandidateID)
		if err != nil {
			continue
		}
		left, err1 := s.Store.GetRow(ctx, workspaceID, t.LeftID)
		right, err2 := s.Store.GetRow(ctx, workspaceID, t.RightID)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, views.QueueItem{Task: t, Candidate: c, Left: left, Right: right})
	}
	return out, nil
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	items, err := s.queueItems(r.Context(), id, "open")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	render(w, r, 0, nil, views.Queue(views.QueueData{Page: s.page(r, "Review queue", "queue"), Tasks: items}))
}

func (s *Server) task(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	items, err := s.queueItems(r.Context(), id, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var item views.QueueItem
	found := false
	for _, it := range items {
		if it.Task.ID == r.PathValue("id") {
			item, found = it, true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	var feat map[string]any
	_ = json.Unmarshal([]byte(item.Candidate.FeaturesJSON), &feat)
	render(w, r, 0, nil, views.Task(views.TaskData{Page: s.page(r, "Review", "queue"), Item: item, Features: feat}))
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/queue?err=Bad+form.", http.StatusSeeOther)
		return
	}
	action := r.FormValue("action")
	if err := s.Svc.Decide(r.Context(), id, r.PathValue("id"), action, "steward"); err != nil {
		s.Log.Error("decide", "err", err)
		http.Redirect(w, r, "/queue?err="+urlQuery(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/queue?notice=Decision+saved.", http.StatusSeeOther)
}

func (s *Server) goldens(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	goldens, err := s.Store.ListGoldens(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	clusters, _ := s.Store.ListClusters(r.Context(), id)
	clSize := map[string]int{}
	for _, c := range clusters {
		clSize[c.ID] = len(c.MemberIDs)
	}
	sizes := map[string]int{}
	for _, g := range goldens {
		sizes[g.ID] = clSize[g.ClusterID]
	}
	render(w, r, 0, nil, views.Goldens(views.GoldensData{Page: s.page(r, "Golden records", "golden"), Goldens: goldens, Sizes: sizes}))
}

func (s *Server) golden(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	g, err := s.Store.GetGolden(r.Context(), id, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	attrs, _ := s.Store.ListGoldenAttrs(r.Context(), g.ID)
	cl, err := s.Store.ListClusters(r.Context(), id)
	var members []model.Row
	if err == nil {
		for _, c := range cl {
			if c.ID == g.ClusterID {
				for _, rid := range c.MemberIDs {
					if row, err := s.Store.GetRow(r.Context(), id, rid); err == nil {
						members = append(members, row)
					}
				}
			}
		}
	}
	var parent *model.Golden
	var children []model.Golden
	all, _ := s.Store.ListGoldens(r.Context(), id)
	for i := range all {
		if g.ParentGoldenID != "" && all[i].ID == g.ParentGoldenID {
			cp := all[i]
			parent = &cp
		}
		if all[i].ParentGoldenID == g.ID {
			children = append(children, all[i])
		}
	}
	render(w, r, 0, nil, views.Golden(views.GoldenData{Page: s.page(r, g.LegalName, "golden"), Golden: g, Attrs: attrs, Members: members, Parent: parent, Children: children}))
}

func (s *Server) lineage(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	g, err := s.Store.GetGolden(r.Context(), id, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	evs, err := s.Store.ListLineage(r.Context(), id, g.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows := map[string]model.Row{}
	for _, ev := range evs {
		if ev.SourceRowID == "" {
			continue
		}
		if _, ok := rows[ev.SourceRowID]; ok {
			continue
		}
		if row, err := s.Store.GetRow(r.Context(), id, ev.SourceRowID); err == nil {
			rows[ev.SourceRowID] = row
		}
	}
	render(w, r, 0, nil, views.Lineage(views.LineageData{Page: s.page(r, "Lineage", "golden"), Golden: g, Events: evs, Rows: rows}))
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	evs, err := s.Store.ListAudit(r.Context(), id, 200)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	render(w, r, 0, nil, views.Audit(views.AuditData{Page: s.page(r, "Audit", "audit"), Events: evs}))
}

func (s *Server) evals(w http.ResponseWriter, r *http.Request) {
	id, ok := s.requireWS(w, r)
	if !ok {
		return
	}
	rep, err := eval.Run(r.Context(), s.Store, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	render(w, r, 0, nil, views.Evals(views.EvalsData{Page: s.page(r, "Evals", "evals"), Report: rep}))
}

func newToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func urlQuery(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, " ", "+"), "&", "+")
}

// purgePendingLocked drops expired uploads and caps the map size. Caller holds s.mu.
func (s *Server) purgePendingLocked(now time.Time) {
	for k, p := range s.pend {
		if now.Sub(p.At) > pendingTTL {
			delete(s.pend, k)
		}
	}
	for len(s.pend) >= maxPending {
		var oldK string
		var oldT time.Time
		for k, p := range s.pend {
			if oldK == "" || p.At.Before(oldT) {
				oldK, oldT = k, p.At
			}
		}
		delete(s.pend, oldK)
	}
}

// Janitor deletes workspaces older than ttl, now and then once a day.
func (s *Server) Janitor(ctx context.Context, ttl time.Duration) {
	run := func() {
		n, err := s.Store.DeleteWorkspacesBefore(ctx, time.Now().Add(-ttl))
		if err != nil {
			s.Log.Warn("workspace cleanup", "err", err)
			return
		}
		if n > 0 {
			s.Log.Info("workspace cleanup", "deleted", n)
		}
	}
	run()
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// fail logs the real error and shows a generic message.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.Error("request failed", "path", r.URL.Path, "err", err)
	http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
}
