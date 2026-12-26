package validator

import (
	"context"
	_ "embed"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	updater "github.com/tim-riep/go-invoice-checker-updater"
)

const (
	nsInvoice    = "urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"
	nsCreditNote = "urn:oasis:names:specification:ubl:schema:xsd:CreditNote-2"
	nsCII        = "urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100"
)

// signedRelease is the published release v3.0, with its signature.
//
//go:embed testdata/release-v3.0.xml
var signedRelease []byte

type memStore map[string][]byte

func (s memStore) Load(_ context.Context, key string) ([]byte, error) {
	if data, ok := s[key]; ok {
		return data, nil
	}
	return nil, fs.ErrNotExist
}

func (s memStore) Save(context.Context, string, []byte) error { return errors.New("read only") }

type noWeb struct{}

func (noWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, errors.New("unexpected request: " + r.URL.String())
}

// newValidator has a real updater without a network.
func newValidator(t *testing.T, store memStore) *Validator {
	t.Helper()
	u, err := updater.New(updater.Config{Store: store, Engine: Engine,
		HTTPClient: &http.Client{Transport: noWeb{}},
		Now:        func() time.Time { return time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	v, err := New(u)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func withRelease(t *testing.T) *Validator {
	return newValidator(t, memStore{"release/" + updater.DefaultRepository: signedRelease})
}

func utf16LE(s string) string {
	b := []byte{0xff, 0xfe}
	for _, c := range utf16.Encode([]rune(s)) {
		b = append(b, byte(c), byte(c>>8))
	}
	return string(b)
}

func TestSyntax(t *testing.T) {
	v := withRelease(t)
	for name, test := range map[string]struct{ doc, want string }{
		"invoice":      {`<Invoice xmlns="` + nsInvoice + `"/>`, "ubl-invoice"},
		"credit note":  {`<CreditNote xmlns="` + nsCreditNote + `"/>`, "ubl-creditnote"},
		"cii":          {`<rsm:CrossIndustryInvoice xmlns:rsm="` + nsCII + `"/>`, "cii"},
		"other prefix": {`<x:Invoice xmlns:x="` + nsInvoice + `" xmlns="urn:other"><y/></x:Invoice>`, "ubl-invoice"},
		"prolog":       {"\ufeff<?xml version=\"1.0\"?>\n<!-- CreditNote -->\n<?p i?><Invoice xmlns='" + nsInvoice + "'/>\n", "ubl-invoice"},
		"latin 1":      {"<?xml version='1.0' encoding='ISO-8859-1'?><Invoice xmlns='" + nsInvoice + "'>\xe4</Invoice>", "ubl-invoice"},
		"utf 16":       {utf16LE("<?xml version='1.0' encoding='UTF-16'?><Invoice xmlns='" + nsInvoice + "'/>"), "ubl-invoice"},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := v.Syntax(t.Context(), []byte(test.doc))
			if err != nil {
				t.Fatal(err)
			}
			if s.ID != test.want {
				t.Errorf("got %s, want %s", s.ID, test.want)
			}
		})
	}
}

func TestUnknownSyntax(t *testing.T) {
	v := withRelease(t)
	for name, test := range map[string]struct {
		doc  string
		want UnknownSyntaxError
	}{
		"no namespace":    {`<Invoice/>`, UnknownSyntaxError{"", "Invoice"}},
		"other root":      {`<CreditNote xmlns="` + nsInvoice + `"/>`, UnknownSyntaxError{nsInvoice, "CreditNote"}},
		"other namespace": {`<Order xmlns="urn:order"/>`, UnknownSyntaxError{"urn:order", "Order"}},
		"invoice inside":  {`<a xmlns="urn:a"><Invoice xmlns="` + nsInvoice + `"/></a>`, UnknownSyntaxError{"urn:a", "a"}},
		"line feed":       {`<a xmlns="urn:a&#10;b"/>`, UnknownSyntaxError{"urn:a\nb", "a"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := v.Syntax(t.Context(), []byte(test.doc))
			var unknown *UnknownSyntaxError
			if !errors.As(err, &unknown) || *unknown != test.want {
				t.Errorf("got %v, want %v", err, &test.want)
			}
		})
	}
}

func TestMalformed(t *testing.T) {
	v := withRelease(t)
	for name, test := range map[string]struct {
		doc  string
		line int
	}{
		"empty":             {"", 0},
		"no XML":            {"%PDF-1.7", 1},
		"cut off":           {`<Invoice xmlns="` + nsInvoice + `">`, 0},
		"broken after root": {"<Invoice xmlns='" + nsInvoice + "'>\n<a></b></Invoice>", 2},
		"two roots":         {"<Invoice xmlns='" + nsInvoice + "'/><a/>", 0},
		"file entity": {`<!DOCTYPE Invoice [<!ENTITY e SYSTEM "file:///etc/hostname">]>` +
			`<Invoice xmlns="` + nsInvoice + `">&e;</Invoice>`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := v.Syntax(t.Context(), []byte(test.doc))
			var malformed *MalformedError
			if !errors.As(err, &malformed) {
				t.Fatalf("got %v", err)
			}
			if malformed.Line != test.line || malformed.Message == "" {
				t.Errorf("got %+v, want line %d", malformed, test.line)
			}
		})
	}
}

// Documents of other applications are no invoices, even if the release knows
// their syntax.
func TestOtherApplication(t *testing.T) {
	r := &updater.Release{SchemaVersion: 3, Syntaxes: []updater.Syntax{
		{ID: "order", Application: "order", Namespace: "urn:order", Root: "Order"},
		{ID: "bill", Application: "invoice", Namespace: "urn:bill", Root: "Bill"},
	}}
	if s, err := syntaxOf(r, name{"urn:bill", "Bill"}); err != nil || s.ID != "bill" {
		t.Errorf("got %v, %v", s, err)
	}
	var unknown *UnknownSyntaxError
	if s, err := syntaxOf(r, name{"urn:order", "Order"}); !errors.As(err, &unknown) {
		t.Errorf("got %v, %v", s, err)
	}
}

func TestNoRelease(t *testing.T) {
	v := newValidator(t, memStore{})
	if _, err := v.Syntax(t.Context(), []byte(`<Invoice xmlns="`+nsInvoice+`"/>`)); !errors.Is(err, updater.ErrNoRelease) {
		t.Errorf("got %v", err)
	}
	changed := strings.Replace(string(signedRelease), nsInvoice, "urn:forged", 1)
	v = newValidator(t, memStore{"release/" + updater.DefaultRepository: []byte(changed)})
	if s, err := v.Syntax(t.Context(), []byte(`<Invoice xmlns="urn:forged"/>`)); err == nil {
		t.Errorf("used a changed release: %v", s)
	}
}

func TestNewNeedsUpdater(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Error("no error")
	}
}

func TestConcurrentUse(t *testing.T) {
	v := withRelease(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if s, err := v.Syntax(t.Context(), []byte(`<Invoice xmlns="`+nsInvoice+`"/>`)); err != nil || s.ID != "ubl-invoice" {
				t.Errorf("got %v, %v", s, err)
			}
		})
	}
	wg.Wait()
}
