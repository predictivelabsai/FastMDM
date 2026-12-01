// Package model holds the FastMDM domain types shared by the store, pipeline and web UI.
package model

import "time"

type Workspace struct {
	ID        string
	CreatedAt time.Time
	Seed      int64
	Label     string
	Owner     string // email of the signed-in user who created it
}

// User is a person who can sign in. PasswordHash is bcrypt; plaintext is never stored.
type User struct {
	Email        string
	PasswordHash string
	Role         string
	CreatedAt    time.Time
}

type Source struct {
	ID          string
	WorkspaceID string
	Slug        string
	Name        string
	Description string
}

type SourceFile struct {
	ID          string
	WorkspaceID string
	SourceID    string
	Filename    string
	Checksum    string
	ColumnMap   map[string]string
	RowCount    int
	UploadedAt  time.Time
}

// Row is one ingested source record (a mention of a legal entity).
type Row struct {
	ID              string
	WorkspaceID     string
	SourceID        string
	FileID          string
	SourceSlug      string
	LegalName       string
	TradingName     string
	NormalizedName  string
	LegalForm       string
	Country         string
	AddressLine     string
	City            string
	Postcode        string
	NormalizedAddr  string
	LEI             string
	BIC             string
	RegistryNumber  string
	RegistryCountry string
	ParentName      string
	Raw             map[string]string
}

type Candidate struct {
	ID           string
	WorkspaceID  string
	LeftID       string
	RightID      string
	Score        float64
	FeaturesJSON string
	Rule         string
	Proposed     string // merge, review, reject
	Status       string // auto_merged, queued, approved, rejected, skipped
	DecidedBy    string // rule, llm, steward
	Explanation  string
}

type Cluster struct {
	ID          string
	WorkspaceID string
	MemberIDs   []string
}

type Golden struct {
	ID             string
	WorkspaceID    string
	ClusterID      string
	Version        int
	LegalName      string
	TradingName    string
	Country        string
	AddressLine    string
	City           string
	Postcode       string
	LEI            string
	BIC            string
	RegistryNumber string
	ParentName     string
	ParentGoldenID string
}

type GoldenAttr struct {
	GoldenID    string
	Name        string
	Value       string
	Rule        string
	SourceRowID string
	SourceSlug  string
	FileID      string
	DecisionID  string
}

type StewardTask struct {
	ID          string
	WorkspaceID string
	CandidateID string
	Status      string // open, approved, rejected, split
	LeftID      string
	RightID     string
	Note        string
	DecidedAt   *time.Time
}

type LineageEvent struct {
	ID          string
	WorkspaceID string
	At          time.Time
	GoldenID    string
	Attr        string
	Value       string
	Rule        string
	SourceRowID string
	SourceSlug  string
	FileID      string
	DecisionID  string
	Version     int
}

type AuditEvent struct {
	ID          string
	WorkspaceID string
	At          time.Time
	Actor       string
	Action      string
	Detail      string
	EntityID    string
}

type EvalTruth struct {
	WorkspaceID string
	RowID       string
	ClusterKey  string
}

// Source slugs used by the bank demo.
const (
	SrcCoreBanking = "core_banking"
	SrcPayments    = "payments"
	SrcKYC         = "kyc"
	SrcMarkets     = "markets"
	SrcUpload      = "upload"
)

// Survivorship rank: lower is better (KYC wins for name and address).
var SourceRank = map[string]int{
	SrcKYC:         0,
	SrcCoreBanking: 1,
	SrcMarkets:     2,
	SrcPayments:    3,
	SrcUpload:      4,
}
