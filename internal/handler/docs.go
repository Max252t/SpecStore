package handler

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
)

//go:embed templates/*.html
var docsFiles embed.FS

var docsTemplates = template.Must(template.New("docs").Funcs(template.FuncMap{
	"pathSegment": url.PathEscape,
}).ParseFS(docsFiles, "templates/*.html"))

func (a registryHandler) docsPortal(c *gin.Context) {
	services, err := a.registry.Documentation(c.Request.Context())
	if err != nil {
		a.fail(c, err)
		return
	}
	a.renderDocs(c, "portal.html", services)
}

func (a registryHandler) redoc(c *gin.Context) {
	name, version := c.Param("name"), c.Param("version")
	if err := a.registry.CheckVersion(c.Request.Context(), name, version); err != nil {
		a.fail(c, err)
		return
	}
	a.renderDocs(c, "redoc.html", struct {
		Name, Version string
	}{name, version})
}

func (a registryHandler) renderDocs(c *gin.Context, page string, data any) {
	var out bytes.Buffer
	if err := docsTemplates.ExecuteTemplate(&out, page, data); err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Content-Security-Policy", "default-src 'none'; script-src https://cdn.redoc.ly; connect-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "text/html; charset=utf-8", out.Bytes())
}
