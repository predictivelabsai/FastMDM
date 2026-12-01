package views

import (
	"fmt"

	"github.com/predictivelabsai/FastMDM/core/agent"
	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/catalog"
	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/excel"
	"github.com/predictivelabsai/FastMDM/core/integrations"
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
	User        string // signed-in email
	Chat        bool   // the chat page: main area holds chat + canvas
}

// Card is a suggestion card on the empty chat.
type Card struct {
	Title, Sub, Prompt string
	Primary            bool
}

type ChatData struct {
	Page
	Turns   []agent.Turn
	HasData bool
	Rows    int
	Goldens int
	Cards   []Card
	Chips   []string
	Recent  []*artifact.Artifact
}

type CatalogueData struct {
	Page
	Tab     string
	Query   string
	Hits    []catalog.Hit
	Values  []catalog.Value
	Quality []catalog.RuleResult
	Counts  map[string]int
	HasData bool
}

type AssetData struct {
	Page
	Asset catalog.Asset
	Up    []catalog.Edge
	Down  []catalog.Edge
}

type IntegrationsData struct {
	Page
}

type IntegrationData struct {
	Page
	It integrations.Integration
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
