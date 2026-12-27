package validator

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	updater "github.com/tim-riep/go-invoice-checker-updater"
)

const (
	idCore      = "urn:cen.eu:en16931:2017"
	idXRechnung = "urn:cen.eu:en16931:2017#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0"
	idCVD       = idXRechnung + "#compliant#urn:xeinkauf.de:kosit:xrechnung:cvd_0.9"
)

// invoiceCII is a valid invoice in CII with the identifier idCore.
//
//go:embed testdata/invoice-cii.xml
var invoiceCII string

// schemaFiles are the files of the official schema of CII, unchanged.
//
//go:embed testdata/cii
var schemaFiles embed.FS

// schemaWeb has only the schema of CII.
type schemaWeb struct{}

func (schemaWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	data, err := schemaFiles.ReadFile("testdata/cii/" + path.Base(r.URL.Path))
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

// withSchema has accepted the licence of the schema of CII and downloaded it.
func withSchema(t *testing.T) *Validator {
	t.Helper()
	v := newValidator(t, signedRelease, schemaWeb{})
	r := Request{Invoice: []byte(invoiceCII), Country: "DE"}
	_, err := v.Validate(t.Context(), r)
	var required *updater.LicenseRequiredError
	if !errors.As(err, &required) || len(required.Licenses) != 1 {
		t.Fatalf("no licence was asked for: %v", err)
	}
	text, err := v.updater.LicenseText(t.Context(), required.Licenses[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Validate(t.Context(), r, text.Answer(updater.AcceptOnce)); err != nil {
		t.Fatal(err)
	}
	return v
}

func validate(t *testing.T, v *Validator, r Request) *Report {
	t.Helper()
	report, err := v.Validate(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// steps writes the steps of a report as a text.
func steps(r *Report) string {
	var out []string
	for _, s := range r.Steps {
		out = append(out, string(s.Kind)+" "+s.ID+" "+s.Version+" "+string(s.Status))
	}
	return strings.Join(out, ", ")
}

func TestChecksThatApply(t *testing.T) {
	v := withSchema(t)
	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	const schema = "schema cii D16B passed"
	for name, test := range map[string]struct {
		identifier, country string
		received            time.Time
		want                string
	}{
		"core":               {idCore, "DE", time.Time{}, ", check en16931 1.3.17 not-run"},
		"xrechnung":          {idXRechnung, "DE", time.Time{}, ", check en16931 1.3.16 not-run, check xrechnung 2.6.0 not-run"},
		"xrechnung, earlier": {idXRechnung, "DE", day("2025-08-01"), ", check en16931 1.3.14.2 not-run, check xrechnung 2.4.0 not-run"},
		"xrechnung abroad":   {idXRechnung, "FR", time.Time{}, ", check en16931 1.3.16 not-run, check xrechnung 2.6.0 not-run"},
		"cvd too early":      {idCVD, "DE", day("2025-04-01"), ", check en16931 1.3.13 not-run"},
		"unknown":            {"urn:unknown", "DE", time.Time{}, ", check en16931 1.3.17 not-run"},
		"unknown abroad":     {"urn:unknown", "FR", time.Time{}, ""},
		"white space counts": {idXRechnung + " ", "DE", time.Time{}, ", check en16931 1.3.17 not-run"},
		"before all":         {idCore, "DE", day("2020-01-01"), ""},
		"own time zone":      {idCore, "DE", time.Date(2026, 11, 15, 0, 30, 0, 0, time.FixedZone("", 3600)), ", check en16931 1.3.17 not-run"},
	} {
		t.Run(name, func(t *testing.T) {
			r := validate(t, v, Request{Country: test.country, Received: test.received,
				Invoice: []byte(strings.Replace(invoiceCII, idCore, test.identifier, 1))})
			if got := steps(r); got != schema+test.want {
				t.Errorf("got %s", got)
			}
			if !slices.Equal(r.Context.Identifiers, []string{test.identifier}) || r.Context.CountryKnown != (test.country == "DE") {
				t.Errorf("got %+v", r.Context)
			}
		})
	}
}

func TestIdentifiers(t *testing.T) {
	v := withSchema(t)
	const parameter = "<ram:GuidelineSpecifiedDocumentContextParameter><ram:ID>" + idCore + "</ram:ID></ram:GuidelineSpecifiedDocumentContextParameter>"
	start := strings.Index(invoiceCII, "<ram:GuidelineSpecified")
	const end = "</ram:GuidelineSpecifiedDocumentContextParameter>"
	stop := strings.Index(invoiceCII, end) + len(end)
	other := strings.Replace(parameter, idCore, idXRechnung, 1)
	for name, test := range map[string]struct {
		parameters string
		want       []string
	}{
		"none":     {"", []string{}},
		"the same": {parameter + parameter, []string{idCore}},
		"two":      {parameter + other, []string{idCore, idXRechnung}},
	} {
		t.Run(name, func(t *testing.T) {
			r := validate(t, v, Request{Invoice: []byte(invoiceCII[:start] + test.parameters + invoiceCII[stop:]), Country: "DE"})
			if !slices.Equal(r.Context.Identifiers, test.want) {
				t.Errorf("got %q", r.Context.Identifiers)
			}
			// In any case what DE always wants.
			if got := steps(r); !strings.HasSuffix(got, ", check en16931 1.3.17 not-run") || strings.Contains(got, "xrechnung") {
				t.Errorf("got %s", got)
			}
		})
	}
}

func TestAllSchemaErrors(t *testing.T) {
	v := withSchema(t)
	// The invoice without its ExchangedDocumentContext.
	head, rest, _ := strings.Cut(invoiceCII, "<rsm:ExchangedDocumentContext>")
	_, rest, _ = strings.Cut(rest, "</rsm:ExchangedDocumentContext>")
	doc := head + rest
	for _, change := range [][2]string{
		{"<ram:TypeCode>380</ram:TypeCode>", "<ram:Nonsense/><ram:TypeCode>380</ram:TypeCode>"},
		{`<ram:BilledQuantity unitCode="C62">1<`, `<ram:BilledQuantity unitCode="C62">one<`},
	} {
		changed := strings.Replace(doc, change[0], change[1], 1)
		if changed == doc {
			t.Fatalf("%s is not in the invoice", change[0])
		}
		doc = changed
	}
	r := validate(t, v, Request{Invoice: []byte(doc), Country: "DE"})
	s := r.Steps[0]
	if s.Status != StatusFailed || len(s.Findings) != 3 {
		t.Fatalf("got %+v", s)
	}
	const ram = "{urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100}"
	const quantity = "/CrossIndustryInvoice[1]/SupplyChainTradeTransaction[1]/IncludedSupplyChainTradeLineItem[1]" +
		"/SpecifiedLineTradeDelivery[1]/BilledQuantity[1]"
	for i, want := range []Finding{
		{Rule: "cvc-complex-type.2.4", Path: "/CrossIndustryInvoice[1]", Problem: ProblemMissing, Element: "{" + nsCII + "}ExchangedDocumentContext"},
		{Rule: "cvc-complex-type.2.4", Path: "/CrossIndustryInvoice[1]/ExchangedDocument[1]/Nonsense[1]", Problem: ProblemUnexpected, Element: ram + "Nonsense"},
		{Rule: "cvc-datatype-valid", Path: quantity},
	} {
		got := s.Findings[i]
		if got.Severity != SeverityError || got.Message == "" || got.Line == 0 || got.Col == 0 {
			t.Errorf("got %+v", got)
		}
		got.Severity, got.Message, got.Line, got.Col = "", "", 0, 0
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

// What an invoice says about its schema does not matter.
func TestSchemaLocation(t *testing.T) {
	v := withSchema(t)
	doc := strings.Replace(invoiceCII, "<rsm:CrossIndustryInvoice ", `<rsm:CrossIndustryInvoice xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" `+
		`xsi:schemaLocation="`+nsCII+` file:///etc/hostname urn:other https://example.com/x.xsd" `, 1)
	if got := validate(t, v, Request{Invoice: []byte(doc), Country: "DE"}).Steps[0]; doc == invoiceCII || got.Status != StatusPassed {
		t.Errorf("got %+v", got)
	}
}

func TestReportAsJSON(t *testing.T) {
	r := validate(t, withSchema(t), Request{Invoice: []byte(invoiceCII), Country: "FR", Received: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)})
	if len(r.Warnings) == 0 {
		t.Error("the warnings of the release are missing") // there are no revocation lists
	}
	r.Warnings = []updater.Warning{}
	got, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"context":{"release":"v4.0","syntax":"cii","identifiers":["urn:cen.eu:en16931:2017"],"country":"FR",` +
		`"countryKnown":false,"received":"2026-01-02","skipped":[]},"steps":[` +
		`{"kind":"schema","id":"cii","version":"D16B","name":"UN/CEFACT Cross Industry Invoice","status":"passed","findings":[]},` +
		`{"kind":"check","id":"en16931","version":"1.3.15","name":"EN 16931","status":"not-run","findings":[]}],"warnings":[]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestValidateErrors(t *testing.T) {
	v := withSchema(t)
	for _, country := range []string{"", "de", "DEU", "Germany"} {
		if _, err := v.Validate(t.Context(), Request{Invoice: []byte(invoiceCII), Country: country}); err == nil {
			t.Errorf("country %q was accepted", country)
		}
	}
	var malformed *MalformedError
	if _, err := v.Validate(t.Context(), Request{Invoice: []byte("<a>"), Country: "DE"}); !errors.As(err, &malformed) {
		t.Errorf("got %v", err)
	}
	var unknown *UnknownSyntaxError
	if _, err := v.Validate(t.Context(), Request{Invoice: []byte("<a/>"), Country: "DE"}); !errors.As(err, &unknown) {
		t.Errorf("got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Validate(ctx, Request{Invoice: []byte(invoiceCII), Country: "DE"}); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestDeniedLicense(t *testing.T) {
	v := newValidator(t, signedRelease, schemaWeb{})
	r := Request{Invoice: []byte(invoiceCII), Country: "DE"}
	_, err := v.Validate(t.Context(), r)
	var required *updater.LicenseRequiredError
	if !errors.As(err, &required) {
		t.Fatalf("got %v", err)
	}
	text, err := v.updater.LicenseText(t.Context(), required.Licenses[0])
	if err != nil {
		t.Fatal(err)
	}
	var denied *updater.LicenseDeniedError
	if _, err := v.Validate(t.Context(), r, text.Answer(updater.Deny)); !errors.As(err, &denied) {
		t.Errorf("got %v", err)
	}
}

func TestConcurrentValidate(t *testing.T) {
	v := withSchema(t)
	v.schemas.Clear()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			r, err := v.Validate(t.Context(), Request{Invoice: []byte(invoiceCII), Country: "DE"})
			if err != nil || r.Steps[0].Status != StatusPassed {
				t.Errorf("got %+v, %v", r, err)
			}
		})
	}
	wg.Wait()
}
