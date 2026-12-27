package validator

import (
	"errors"
	"os"
	"strings"
	"testing"

	updater "github.com/tim-riep/go-invoice-checker-updater"
)

// TestLive uses the real repository and all real schemas:
// VALIDATOR_LIVE=1 go test -run Live -v .
func TestLive(t *testing.T) {
	if os.Getenv("VALIDATOR_LIVE") == "" {
		t.Skip("set VALIDATOR_LIVE to use the network")
	}
	u, err := updater.New(updater.Config{Store: &memStore{}, Engine: Engine})
	if err != nil {
		t.Fatal(err)
	}
	s, err := u.Update(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Confirm(t.Context(), *s.NewMajor); err != nil {
		t.Fatal(err)
	}
	v, err := New(u)
	if err != nil {
		t.Fatal(err)
	}
	for id, doc := range map[string]string{
		"cii":            strings.Replace(invoiceCII, "380", "x", 1),
		"ubl-invoice":    `<Invoice xmlns="` + nsInvoice + `"/>`,
		"ubl-creditnote": `<CreditNote xmlns="` + nsCreditNote + `"/>`,
	} {
		r := Request{Invoice: []byte(doc), Country: "DE"}
		_, err := v.Validate(t.Context(), r)
		var required *updater.LicenseRequiredError
		if !errors.As(err, &required) {
			t.Fatalf("%s: got %v", id, err)
		}
		var answers []updater.Answer
		for _, l := range required.Licenses {
			text, err := u.LicenseText(t.Context(), l)
			if err != nil {
				t.Fatal(err)
			}
			answers = append(answers, text.Answer(updater.AcceptOnce))
		}
		report, err := v.Validate(t.Context(), r, answers...)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %s", report.Context.Release, steps(report))
		for _, f := range report.Steps[0].Findings {
			t.Logf("%+v", f)
		}
		if report.Context.Syntax != id {
			t.Errorf("%s: got %s", id, report.Context.Syntax)
		}
	}
}
