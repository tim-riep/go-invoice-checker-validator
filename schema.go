package validator

import (
	"context"
	"errors"
	"fmt"
	"strings"

	updater "github.com/tim-riep/go-invoice-checker-updater"
	"github.com/tim-riep/go-xslt/engine"
)

// schema returns the compiled schema of a version of a syntax. Compiled schemas
// are kept, by the hashes of their files.
func (v *Validator) schema(ctx context.Context, syntax string, version *updater.SyntaxVersion, answers []updater.Answer) (*engine.Schema, error) {
	var key strings.Builder
	for _, f := range version.Schema {
		fmt.Fprintln(&key, f.SHA256, f.Entry, f.Path)
	}
	if s, ok := v.schemas.Load(key.String()); ok {
		return s.(*engine.Schema), nil
	}
	item := updater.SchemaItem(syntax, version.ID)
	bundles, err := v.updater.Fetch(ctx, []updater.Item{item}, answers...)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", item, err)
	}
	content := bundles[0].Artifacts[0]
	// The files refer to each other by namespace, so they stay in memory.
	// Without a BaseDir nothing else can be read.
	texts := []string{string(content.Files[content.Entry])}
	for path, data := range content.Files {
		if path != content.Entry {
			texts = append(texts, string(data))
		}
	}
	s, diags := engine.CompileSchema(engine.ValidateRequest{Schemas: texts})
	if s == nil {
		return nil, fmt.Errorf("compile %s: %s", item, firstError(diags).Message)
	}
	v.schemas.Store(key.String(), s)
	return s, nil
}

// checkSchema returns all violations of a schema, not only the first.
func checkSchema(ctx context.Context, schema *engine.Schema, doc *engine.Document) ([]Finding, error) {
	r := schema.ValidateContext(ctx, engine.InstanceRequest{Document: doc, MaxErrors: 0})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	findings := []Finding{}
	for _, d := range r.Diagnostics {
		if d.Severity != engine.SeverityError {
			continue
		}
		// Without a place it is not about the invoice: the validation itself
		// has failed.
		if d.Line == 0 {
			return nil, fmt.Errorf("validate against the schema: %s", d.Message)
		}
		findings = append(findings, Finding{
			Severity: SeverityError,
			Rule:     d.Code,
			Message:  d.Message,
			Line:     d.Line,
			Col:      d.Col,
			Path:     d.Path,
			Problem:  Problem(d.Kind),
			Element:  d.Particle,
		})
	}
	if r.Valid != (len(findings) == 0) {
		return nil, errors.New("validate against the schema: no clear result")
	}
	return findings, nil
}
