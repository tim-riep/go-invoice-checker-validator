package validator

import (
	"fmt"
	"slices"
	"strings"

	updater "github.com/tim-riep/go-invoice-checker-updater"
	"github.com/tim-riep/go-xslt/engine"
)

// MalformedError means that a document is not well-formed XML.
type MalformedError struct {
	Line, Col int // 0 if unknown
	Message   string
}

func (e *MalformedError) Error() string {
	if e.Line == 0 {
		return "not well-formed XML: " + e.Message
	}
	return fmt.Sprintf("not well-formed XML: line %d, column %d: %s", e.Line, e.Col, e.Message)
}

// parse reads a document and returns it with its root element. The document
// cannot make the parser read files or use the network, because it gets no
// BaseDir.
func parse(document []byte) (*engine.Document, engine.Node, error) {
	doc, diags := engine.ParseDocument(engine.DocumentRequest{Source: string(document)})
	if doc == nil {
		d := firstError(diags)
		return nil, engine.Node{}, &MalformedError{d.Line, d.Col, strings.TrimPrefix(d.Message, "source: ")}
	}
	for root := range doc.Root().Elements() {
		return doc, root, nil // a well-formed document has exactly one
	}
	return nil, engine.Node{}, &MalformedError{Message: "no root element"}
}

func firstError(diags []engine.Diagnostic) engine.Diagnostic {
	for _, d := range diags {
		if d.Severity == engine.SeverityError {
			return d
		}
	}
	return engine.Diagnostic{Message: "unknown error"}
}

// identifiers returns the different values at the place where a syntax has the
// identifier of a document, in the order they appear and exactly as they are
// written.
func identifiers(root engine.Node, at *updater.DocumentIdentifier) ([]string, error) {
	nodes := []engine.Node{root}
	for step := range strings.SplitSeq(at.Path, "/") {
		prefix, local, _ := strings.Cut(step, ":")
		i := slices.IndexFunc(at.Namespaces, func(b updater.NamespaceBinding) bool { return b.Prefix == prefix })
		if i < 0 || local == "" {
			return nil, fmt.Errorf("the release has an identifier path that cannot be read: %q", at.Path)
		}
		var next []engine.Node
		for _, n := range nodes {
			for e := range n.Elements() {
				if e.Is(at.Namespaces[i].URI, local) {
					next = append(next, e)
				}
			}
		}
		nodes = next
	}
	var out []string
	for _, n := range nodes {
		if v := n.Value(); !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}
