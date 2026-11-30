package views

import (
	"fmt"

	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/excel"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
)

// Page is the shared layout data for every screen.
type Page struct {
	Title       string
	Nav         string
	WorkspaceID string
	Version     string
	LLMEnabled  bool
	StoreKind   string
	OpenTasks   int
	Notice      string
	NoticeKind  string // info, warn, ok
	Err         string
}

type HomeData struct {
	Page
	Stats  pipeline.Stats
	HasWS  bool
	Report eval.Report
}

type SourcesData struct {
	Page
	Sources []model.Source
	Counts  map[string]int
	Files   []model.SourceFile
}

type UploadData struct {
	Page
	Token   string
	File    string
	Headers []string
	Guess   map[string]string
	Canon   []string
	Preview [][]string
}

type RecordsData struct {
	Page
	Rows  []model.Row
	Query string
	Total int
}

type QueueData struct {
	Page
	Tasks []QueueItem
}

type QueueItem struct {
	Task      model.StewardTask
	Candidate model.Candidate
	Left      model.Row
	Right     model.Row
}

type TaskData struct {
	Page
	Item     QueueItem
	Features map[string]any
}

type GoldensData struct {
	Page
	Goldens []model.Golden
	Sizes   map[string]int
}

type GoldenData struct {
	Page
	Golden   model.Golden
	Attrs    []model.GoldenAttr
	Members  []model.Row
	Parent   *model.Golden
	Children []model.Golden
}

type LineageData struct {
	Page
	Golden model.Golden
	Events []model.LineageEvent
	Rows   map[string]model.Row
}

type AuditData struct {
	Page
	Events []model.AuditEvent
}

type EvalsData struct {
	Page
	Report eval.Report
}

func FmtScore(v float64) string { return fmt.Sprintf("%.3f", v) }

func SourceLabel(slug string) string {
	switch slug {
	case model.SrcCoreBanking:
		return "Core banking"
	case model.SrcPayments:
		return "Payments"
	case model.SrcKYC:
		return "KYC"
	case model.SrcMarkets:
		return "Markets"
	case model.SrcUpload:
		return "Upload"
	default:
		return slug
	}
}

var Canonical = excel.Canonical
