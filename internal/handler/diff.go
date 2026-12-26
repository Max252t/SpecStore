package handler

import (
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/gin-gonic/gin"
)

func (a registryHandler) diff(c *gin.Context) {
	format := c.DefaultQuery("format", "json")
	if format != "json" && format != "markdown" {
		writeError(c, http.StatusBadRequest, "invalid_request", "format must be json or markdown")
		return
	}
	result, err := a.registry.Diff(c.Request.Context(), c.Param("name"), c.Query("from"), c.Query("to"))
	if err != nil {
		a.fail(c, err)
		return
	}
	if format == "markdown" {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, "text/markdown; charset=utf-8", []byte(diffMarkdown(result)))
		return
	}
	c.JSON(http.StatusOK, result)
}

func diffMarkdown(result domain.DiffResult) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# OpenAPI diff for %s\n\n%s → %s\n\n",
		markdownText(result.Service), markdownText(result.From), markdownText(result.To))
	fmt.Fprintf(&out, "- Breaking: %d\n- Non-breaking: %d\n- Deprecated: %d\n\n",
		result.Summary.Breaking, result.Summary.NonBreaking, result.Summary.Deprecated)
	if len(result.Changes) == 0 {
		out.WriteString("No changes detected.\n")
		return out.String()
	}
	out.WriteString("| Classification | Change | Location | Before | After |\n| --- | --- | --- | --- | --- |\n")
	for _, change := range result.Changes {
		fmt.Fprintf(&out, "| %s | %s | %s | %s | %s |\n", change.Classification, strings.ReplaceAll(change.Kind, "_", " "),
			markdownText(change.Location), markdownText(change.Before), markdownText(change.After))
	}
	return out.String()
}

var markdownEscapes = strings.NewReplacer(
	"\\", "\\\\", "|", "\\|", "`", "\\`", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_",
	"~", "\\~", "\r", " ", "\n", " ",
)

func markdownText(value string) string {
	return markdownEscapes.Replace(html.EscapeString(value))
}
