package handler

import (
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (a registryHandler) generate(c *gin.Context) {
	var input struct {
		Language string `json:"language"`
	}
	if !readJSON(c, &input) {
		return
	}
	name, version := c.Param("name"), c.Param("version")
	archive, err := a.registry.GenerateClient(c.Request.Context(), name, version, input.Language)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": name + "-" + version + "-go-client.zip",
	}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/zip", archive)
}
