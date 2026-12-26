package openapi

import "github.com/getkin/kin-openapi/openapi3"

// ParameterEncoding returns the effective style and explode values from OpenAPI 3.0.
func ParameterEncoding(p *openapi3.Parameter) (style string, explode bool) {
	style = p.Style
	if style == "" {
		style = "simple"
		if p.In == "query" || p.In == "cookie" {
			style = "form"
		}
	}
	explode = style == "form"
	if p.Explode != nil {
		explode = *p.Explode
	}
	return style, explode
}
