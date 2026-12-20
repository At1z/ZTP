// Package terraform is the scanning adapter that reads Terraform (.tf) files.
// It only turns HCL into domain resources; it holds no security logic.
package terraform

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/scanning/app"
	"iacscanner/internal/scanning/domain"
)

var _ app.Parser = Parser{}

// Parser reads resource blocks of Terraform files. Other blocks (provider, variable,
// module, output...) are skipped. Values are computed without a context, so variables,
// references and function calls become domain.Unknown.
type Parser struct{}

// Supports reports whether the path is a Terraform file.
func (Parser) Supports(path string) bool { return strings.HasSuffix(path, ".tf") }

// Parse reads the resources of one Terraform file, in file order.
func (Parser) Parse(path string, content []byte) ([]domain.Resource, error) {
	file, diags := hclsyntax.ParseConfig(content, path, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, apperr.Invalid(diags.Error())
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, fmt.Errorf("terraform: unexpected body type %T", file.Body)
	}

	var resources []domain.Resource
	for _, b := range body.Blocks {
		if b.Type != "resource" {
			continue
		}
		line := b.DefRange().Start.Line
		if len(b.Labels) != 2 {
			return nil, apperr.Invalid(fmt.Sprintf("%s:%d: resource block needs a type and a name", path, line))
		}
		resources = append(resources, domain.Resource{
			Type: b.Labels[0],
			Name: b.Labels[1],
			File: path,
			Line: line,
			Body: readBody(b.Body),
		})
	}
	return resources, nil
}

func readBody(b *hclsyntax.Body) domain.Body {
	body := domain.Body{Attributes: make(map[string]domain.Value, len(b.Attributes))}
	for name, attr := range b.Attributes {
		if isNull(attr.Expr) {
			continue // in Terraform, null means the attribute is not set
		}
		body.Attributes[name] = readValue(attr.Expr)
	}
	for _, nb := range b.Blocks {
		body.Blocks = append(body.Blocks, domain.Block{
			Type: nb.Type,
			Line: nb.DefRange().Start.Line,
			Body: readBody(nb.Body),
		})
	}
	return body
}

func isNull(expr hclsyntax.Expression) bool {
	lit, ok := expr.(*hclsyntax.LiteralValueExpr)
	return ok && lit.Val.IsNull()
}

// readValue computes a value without variables or functions. A list is read item by item,
// so ["0.0.0.0/0", var.office] keeps its known item.
func readValue(expr hclsyntax.Expression) domain.Value {
	if tuple, ok := expr.(*hclsyntax.TupleConsExpr); ok {
		items := make([]domain.Value, 0, len(tuple.Exprs))
		for _, e := range tuple.Exprs {
			items = append(items, readValue(e))
		}
		return domain.List(items)
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() {
		return domain.Unknown
	}
	return fromCty(v)
}

func fromCty(v cty.Value) domain.Value {
	if !v.IsKnown() || v.IsNull() {
		return domain.Unknown
	}
	ty := v.Type()
	switch {
	case ty == cty.String:
		return domain.String(v.AsString())
	case ty == cty.Bool:
		return domain.Bool(v.True())
	case ty == cty.Number:
		f, _ := v.AsBigFloat().Float64()
		return domain.Number(f)
	case ty.IsTupleType() || ty.IsListType() || ty.IsSetType():
		items := make([]domain.Value, 0, v.LengthInt())
		for it := v.ElementIterator(); it.Next(); {
			_, item := it.Element()
			items = append(items, fromCty(item))
		}
		return domain.List(items)
	case ty.IsObjectType() || ty.IsMapType():
		fields := make(map[string]domain.Value, v.LengthInt())
		for it := v.ElementIterator(); it.Next(); {
			key, field := it.Element()
			fields[key.AsString()] = fromCty(field)
		}
		return domain.Object(fields)
	}
	return domain.Unknown
}
