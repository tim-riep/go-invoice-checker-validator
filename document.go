package validator

import (
	"fmt"
	"strings"
	"sync"

	"github.com/tim-riep/go-xslt/engine"
)

// name is the expanded name of an element.
type name struct{ namespace, local string }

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

// rootStylesheet returns the name of the root element and its namespace. The
// name comes first because it cannot contain a line feed.
const rootStylesheet = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:output method="text"/>
  <xsl:template match="/*">
    <xsl:value-of select="local-name(), namespace-uri()" separator="&#10;"/>
  </xsl:template>
</xsl:stylesheet>`

var compiledRoot = sync.OnceValues(func() (*engine.Stylesheet, error) {
	s, diags := engine.Compile(engine.Request{Stylesheet: rootStylesheet})
	if s == nil {
		return nil, fmt.Errorf("compile stylesheet: %s", firstError(diags).Message)
	}
	return s, nil
})

// rootOf returns the name of the root element. The document cannot make the
// parser read files or use the network, because it gets no BaseDir.
func rootOf(document []byte) (name, error) {
	doc, diags := engine.ParseDocument(engine.DocumentRequest{Source: string(document)})
	if doc == nil {
		d := firstError(diags)
		return name{}, &MalformedError{d.Line, d.Col, strings.TrimPrefix(d.Message, "source: ")}
	}
	sheet, err := compiledRoot()
	if err != nil {
		return name{}, err
	}
	r := sheet.Transform(engine.TransformRequest{Document: doc})
	if r.HasErrors() {
		return name{}, fmt.Errorf("read root element: %s", firstError(r.Diagnostics).Message)
	}
	local, namespace, _ := strings.Cut(r.Output, "\n")
	return name{namespace, local}, nil
}

func firstError(diags []engine.Diagnostic) engine.Diagnostic {
	for _, d := range diags {
		if d.Severity == engine.SeverityError {
			return d
		}
	}
	return engine.Diagnostic{Message: "unknown error"}
}
