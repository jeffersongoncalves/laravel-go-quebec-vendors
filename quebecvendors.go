// Package quebecvendors is the vendor register under Quebec Law 25 for Laravel for Go: the service
// providers and third parties you communicate personal information to, the written contract terms
// of s. 18.3, the privacy impact assessment before communicating outside Quebec (s. 17), periodic
// reviews and offboarding. Issues tells what each vendor still owes.
package quebecvendors

import (
	"context"
	"encoding/json"
	"flag"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Role is who receives the personal information.
type Role string

const (
	// ServiceProvider receives the information to carry out a mandate or a service contract
	// (s. 18.3). Needs a written contract.
	ServiceProvider Role = "service_provider"
	// ThirdParty is anyone else you communicate the information to.
	ThirdParty Role = "third_party"
)

// NeedsAgreement reports whether s. 18.3 requires a written mandate or contract with the role.
func (r Role) NeedsAgreement() bool { return r == ServiceProvider }

// Risk sets how often the vendor is reviewed.
type Risk string

const (
	Low    Risk = "low"
	Medium Risk = "medium"
	High   Risk = "high"
)

// Issue is a gap to fix.
type Issue string

const (
	AgreementMissing    Issue = "agreement_missing"
	AgreementExpired    Issue = "agreement_expired"
	AgreementIncomplete Issue = "agreement_incomplete"
	AssessmentMissing   Issue = "assessment_missing"
	ReviewDue           Issue = "review_due"
	DataReturnPending   Issue = "data_return_pending"
)

var descriptions = map[Issue]string{
	AgreementMissing:    "No written mandate or service contract (s. 18.3)",
	AgreementExpired:    "The contract has expired",
	AgreementIncomplete: "The contract misses checklist items (s. 18.3)",
	AssessmentMissing:   "Outside Quebec without a privacy impact assessment (s. 17)",
	ReviewDue:           "Periodic review is due",
	DataReturnPending:   "Relationship ended, destruction or return of the information not confirmed",
}

// Description is the issue in words.
func (i Issue) Description() string { return descriptions[i] }

// Vendor is someone you communicate personal information to: a service provider (s. 18.3) or a
// third party.
type Vendor struct {
	ID   int64
	Name string
	// Document is the NEQ or foreign registration.
	Document       *string
	Role           Role
	Services       *string
	DataCategories *db.JSON[[]string]
	// Location is the province (QC, ON...) or ISO 3166-1 alpha-2 country where the information is
	// held; QC when empty.
	Location string
	// PiaCompletedAt is the privacy impact assessment before communicating outside Quebec (s. 17).
	PiaCompletedAt *date.Date
	PiaReference   *string
	// Risk is medium when empty.
	Risk         Risk
	DpaSignedAt  *date.Date
	DpaExpiresAt *date.Date
	// DpaChecklist is checklist key => ticked.
	DpaChecklist   *db.JSON[map[string]bool]
	Contact        *string
	ReviewedAt     *time.Time
	TerminatedAt   *time.Time
	DataReturnedAt *time.Time
	Notes          *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Vendor) TableName() string { return "quebec_vendors" }

// Creating fills the defaults of the table.
func (v *Vendor) Creating(context.Context) error {
	if v.Location == "" {
		v.Location = "QC"
	}
	if v.Risk == "" {
		v.Risk = Medium
	}
	return nil
}

// ChecklistItem is what the written contract with a service provider must cover.
type ChecklistItem struct{ Key, Text string }

// OutsideQuebecItem is the checklist item that only applies outside Quebec.
const OutsideQuebecItem = "outside_quebec_protection"

// Config is the contract checklist, the review intervals and the home locations.
type Config struct {
	// Checklist of s. 18.3; OutsideQuebecItem only counts outside Quebec.
	Checklist []ChecklistItem
	// ReviewMonths between reviews, per risk tier (12 when missing).
	ReviewMonths map[Risk]int
	// Home are the locations that count as Quebec (no assessment needed); anything else is
	// outside Quebec.
	Home []string
}

// DefaultConfig is the s. 18.3 checklist, reviews every 36/24/12 months and QC.
func DefaultConfig() Config {
	return Config{
		Checklist: []ChecklistItem{
			{"confidentiality_measures", "Measures the provider must take to protect the confidentiality of the information (s. 18.3)"},
			{"mandate_only", "The information is used only to carry out the mandate or the contract (s. 18.3)"},
			{"no_retention", "The information is not kept after the contract ends (s. 18.3)"},
			{"incident_notice", "The provider notifies your person in charge without delay of any breach, or attempted breach, of confidentiality (s. 18.3)"},
			{"verification", "You may conduct any verification relating to confidentiality (s. 18.3)"},
			{OutsideQuebecItem, "Outside Quebec: the information receives adequate protection, as the privacy impact assessment requires (s. 17)"},
		},
		ReviewMonths: map[Risk]int{Low: 36, Medium: 24, High: 12},
		Home:         []string{"QC"},
	}
}

// Package registers the quebec_vendors migration and quebec:vendors.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := DefaultConfig()
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(&VendorsCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// IsOutsideQuebec reports a location that is not one of the home ones (case-insensitive).
func (p *Package) IsOutsideQuebec(v Vendor) bool {
	return !slices.ContainsFunc(p.config.Home, func(home string) bool { return strings.EqualFold(home, v.Location) })
}

// MissingChecklistItems lists the checklist keys not ticked yet. OutsideQuebecItem only counts
// outside Quebec.
func (p *Package) MissingChecklistItems(v Vendor) []string {
	outside := p.IsOutsideQuebec(v)
	missing := []string{}
	for _, item := range p.config.Checklist {
		if item.Key == OutsideQuebecItem && !outside {
			continue
		}
		if v.DpaChecklist == nil || !v.DpaChecklist.V[item.Key] {
			missing = append(missing, item.Key)
		}
	}
	return missing
}

// NextReviewAt is the last review (or the creation) plus the risk tier's interval.
func (p *Package) NextReviewAt(v Vendor) time.Time {
	months, ok := p.config.ReviewMonths[v.Risk]
	if !ok {
		months = 12
	}
	from := v.CreatedAt
	if v.ReviewedAt != nil {
		from = *v.ReviewedAt
	}
	return from.AddDate(0, months, 0)
}

// Issues lists the gaps to fix. An ended relationship only owes the confirmation that the
// information was destroyed or returned.
func (p *Package) Issues(ctx context.Context, v Vendor) []Issue {
	issues := []Issue{}
	if v.TerminatedAt != nil {
		if v.DataReturnedAt == nil {
			issues = append(issues, DataReturnPending)
		}
		return issues
	}
	if v.Role.NeedsAgreement() {
		switch {
		case v.DpaSignedAt == nil:
			issues = append(issues, AgreementMissing)
		case v.DpaExpiresAt != nil && v.DpaExpiresAt.Before(date.Today(ctx)):
			issues = append(issues, AgreementExpired)
		}
		if v.DpaSignedAt != nil && len(p.MissingChecklistItems(v)) > 0 {
			issues = append(issues, AgreementIncomplete)
		}
	}
	if p.IsOutsideQuebec(v) && v.PiaCompletedAt == nil {
		issues = append(issues, AssessmentMissing)
	}
	if p.NextReviewAt(v).Before(date.Now(ctx)) {
		issues = append(issues, ReviewDue)
	}
	return issues
}

// Active returns the vendors not terminated, by name.
func Active(ctx context.Context) ([]Vendor, error) {
	return model.Query[Vendor]().WhereNull("terminated_at").OrderBy("name").Get(ctx)
}

// MarkReviewed records a review now.
func MarkReviewed(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"reviewed_at": date.Now(ctx)})
}

// Terminate records that the contract ended.
func Terminate(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"terminated_at": date.Now(ctx)})
}

// ConfirmDataReturned records that the vendor destroyed or returned the information.
func ConfirmDataReturned(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"data_returned_at": date.Now(ctx)})
}

// Row is one row of the quebec:vendors report.
type Row struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Role       Role    `json:"role"`
	Location   string  `json:"location"`
	Risk       Risk    `json:"risk"`
	NextReview string  `json:"next_review,omitempty"`
	Issues     []Issue `json:"issues"`
}

// Report lists every vendor (or only those with issues), by name.
func (p *Package) Report(ctx context.Context, onlyIssues bool) ([]Row, error) {
	vendors, err := model.Query[Vendor]().OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	rows := []Row{}
	for _, v := range vendors {
		row := Row{ID: v.ID, Name: v.Name, Role: v.Role, Location: v.Location, Risk: v.Risk, Issues: p.Issues(ctx, v)}
		if v.TerminatedAt == nil {
			row.NextReview = p.NextReviewAt(v).Format(time.DateOnly)
		}
		if !onlyIssues || len(row.Issues) > 0 {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// VendorsCommand is quebec:vendors [--json] [--issues].
type VendorsCommand struct{ json, issues bool }

func (*VendorsCommand) Name() string { return "quebec:vendors" }
func (*VendorsCommand) Description() string {
	return "List the vendors you communicate personal information to and what each one still owes"
}
func (c *VendorsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.json, "json", false, "Output as JSON")
	flags.BoolVar(&c.issues, "issues", false, "Only vendors with issues")
}
func (c *VendorsCommand) Run(ctx context.Context, out *console.Console) error {
	rows, err := From(ctx).Report(ctx, c.issues)
	if err != nil {
		return err
	}
	if c.json {
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		out.Line(string(b))
		return nil
	}
	if len(rows) == 0 {
		out.Info("No vendors to show.")
		return nil
	}
	withIssues := 0
	for _, row := range rows {
		next := row.NextReview
		if next == "" {
			next = "-"
		}
		out.Linef("#%d %s (%s, %s, %s risk) next review: %s", row.ID, row.Name, row.Role, row.Location, row.Risk, next)
		for _, issue := range row.Issues {
			out.Linef("    - %s", issue.Description())
		}
		if len(row.Issues) > 0 {
			withIssues++
		}
	}
	if withIssues > 0 {
		out.Linef("%d vendor(s) with issues.", withIssues)
	}
	return nil
}

// Migrations creates quebec_vendors; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_999300_create_quebec_vendors_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "quebec_vendors", func(t *schema.Blueprint) {
		t.ID()
		t.String("name")
		t.String("document").Nullable()
		t.String("role")
		t.Text("services").Nullable()
		t.JSON("data_categories").Nullable()
		t.String("location").Default("QC")
		t.Date("pia_completed_at").Nullable()
		t.String("pia_reference").Nullable()
		t.String("risk").Default("medium")
		t.Date("dpa_signed_at").Nullable()
		t.Date("dpa_expires_at").Nullable()
		t.JSON("dpa_checklist").Nullable()
		t.String("contact").Nullable()
		t.Timestamp("reviewed_at").Nullable()
		t.Timestamp("terminated_at").Nullable()
		t.Timestamp("data_returned_at").Nullable()
		t.Text("notes").Nullable()
		t.Timestamps()
	})
}}}
