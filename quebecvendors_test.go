package quebecvendors_test

import (
	"slices"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/jeffersongoncalves/laravel-go-quebec-vendors"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestServiceProvidersNeedTheContract(t *testing.T) {
	cfg := quebecvendors.DefaultConfig()
	if len(cfg.Checklist) != 6 || cfg.Checklist[0].Key != "confidentiality_measures" || !slices.Equal(cfg.Home, []string{"QC"}) {
		t.Errorf("defaults = %+v", cfg)
	}
	if !quebecvendors.ServiceProvider.NeedsAgreement() || quebecvendors.ThirdParty.NeedsAgreement() {
		t.Error("s. 18.3 covers service providers")
	}
}

func TestIssuesFollowTheVendorLifecycle(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{quebecvendors.New(func(cfg *quebecvendors.Config) {
			cfg.Checklist = []quebecvendors.ChecklistItem{{"mandate_only", "Mandate only"}, {quebecvendors.OutsideQuebecItem, "Outside"}}
		})},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
	ctx := client.Context()
	vendors := quebecvendors.From(ctx)
	issues := func(v quebecvendors.Vendor, want ...quebecvendors.Issue) {
		t.Helper()
		if got := vendors.Issues(ctx, v); !slices.Equal(got, want) {
			t.Errorf("%s issues = %v, want %v", v.Name, got, want)
		}
	}
	signed := must(date.Parse("2026-01-10"))
	ticked := db.NewJSON(map[string]bool{"mandate_only": true})

	shipping := quebecvendors.Vendor{Name: "ShipFast", Role: quebecvendors.ServiceProvider, Risk: quebecvendors.High,
		DpaSignedAt: &signed, DpaChecklist: &ticked}
	ok(t, model.Create(ctx, &shipping))
	if shipping.Location != "QC" || vendors.IsOutsideQuebec(shipping) {
		t.Errorf("location = %s", shipping.Location)
	}
	if got := vendors.MissingChecklistItems(shipping); len(got) != 0 {
		t.Errorf("missing = %v: outside_quebec_protection only counts outside Quebec", got)
	}
	issues(shipping)

	hosting := quebecvendors.Vendor{Name: "CloudBox", Role: quebecvendors.ServiceProvider, Location: "us",
		DpaSignedAt: &signed, DpaChecklist: &ticked}
	ok(t, model.Create(ctx, &hosting))
	if got := vendors.MissingChecklistItems(hosting); !slices.Equal(got, []string{quebecvendors.OutsideQuebecItem}) {
		t.Errorf("missing = %v", got)
	}
	issues(hosting, quebecvendors.AgreementIncomplete, quebecvendors.AssessmentMissing)

	mailer := quebecvendors.Vendor{Name: "MailCo", Role: quebecvendors.ServiceProvider, Location: "qc"}
	ok(t, model.Create(ctx, &mailer))
	issues(mailer, quebecvendors.AgreementMissing)

	pia := must(date.Parse("2026-02-01"))
	ads := quebecvendors.Vendor{Name: "AdNet", Role: quebecvendors.ThirdParty, Location: "ON", PiaCompletedAt: &pia,
		CreatedAt: time.Now().AddDate(-4, 0, 0)}
	ok(t, model.Create(ctx, &ads))
	if ads.Risk != quebecvendors.Medium {
		t.Errorf("risk = %s", ads.Risk)
	}
	issues(ads, quebecvendors.ReviewDue) // third parties need no contract; the assessment is done
	if n := len(must(vendors.Report(ctx, true))); n != 3 {
		t.Errorf("report with issues = %d", n)
	}
	client.Command("quebec:vendors --issues").AssertSuccessful().
		AssertOutputContains("Outside Quebec without a privacy impact assessment").AssertOutputContains("3 vendor(s) with issues.")

	ok(t, quebecvendors.Terminate(ctx, &shipping))
	issues(shipping, quebecvendors.DataReturnPending)
	ok(t, quebecvendors.ConfirmDataReturned(ctx, &shipping))
	issues(shipping)
	var names []string
	for _, v := range must(quebecvendors.Active(ctx)) {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"AdNet", "CloudBox", "MailCo"}) {
		t.Errorf("active = %v", names)
	}

	ok(t, quebecvendors.MarkReviewed(ctx, &ads))
	issues(ads)
	rows := must(vendors.Report(ctx, false))
	if len(rows) != 4 || rows[1].Location != "us" || rows[3].NextReview != "" {
		t.Errorf("rows = %+v: terminated vendors are not reviewed", rows)
	}
}
