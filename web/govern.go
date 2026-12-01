package main

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/predictivelabsai/FastMDM/core/catalog"
	"github.com/predictivelabsai/FastMDM/core/integrations"
	"github.com/predictivelabsai/FastMDM/web/views"
)

func (s *Server) catalogue(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	nav := map[string]string{"semantic": "semantic", "glossary": "glossary", "quality": "quality"}[tab]
	if nav == "" {
		nav = "catalogue"
		if tab != "search" {
			tab = "assets"
		}
	}
	title := map[string]string{"catalogue": "Data catalogue", "semantic": "Semantic layer", "glossary": "Business glossary", "quality": "Data quality"}[nav]
	d := views.CatalogueData{Page: s.page(r, title, nav), Tab: tab, Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if d.Query != "" {
		d.Tab = "search"
		d.Hits = catalog.Search(d.Query)
	}
	if ws, ok := s.currentWS(r); ok {
		if rows, err := s.Store.ListRows(r.Context(), ws.ID); err == nil && len(rows) > 0 {
			d.HasData = true
			d.Counts = catalog.LiveCounts(rows)
			d.Quality = catalog.RunQuality(rows)
			if vals, err := catalog.Compute(r.Context(), s.Store, ws.ID); err == nil {
				d.Values = vals
			}
		}
	}
	render(w, r, 0, nil, views.Catalogue(d))
}

func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	a, ok := catalog.AssetByKey(r.PathValue("key"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	render(w, r, 0, nil, views.AssetPage(views.AssetData{Page: s.page(r, a.Name, "catalogue"), Asset: a, Up: catalog.Upstream(a.Key), Down: catalog.Downstream(a.Key)}))
}

func (s *Server) integrations(w http.ResponseWriter, r *http.Request) {
	render(w, r, 0, nil, views.Integrations(views.IntegrationsData{Page: s.page(r, "Integrations", "integrations")}))
}

func (s *Server) integration(w http.ResponseWriter, r *http.Request) {
	it, ok := integrations.Get(r.PathValue("key"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	render(w, r, 0, nil, views.IntegrationPage(views.IntegrationData{Page: s.page(r, it.Name, "int-"+it.Key), It: it}))
}

func (s *Server) integrationTest(w http.ResponseWriter, r *http.Request) {
	it, ok := integrations.Get(r.PathValue("key"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	ok2, msg := integrations.TestConnection(it.Key)
	cls := "notice warn"
	if ok2 {
		cls = "notice ok"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<div class="%s">%s</div>`, cls, html.EscapeString(msg))
}
