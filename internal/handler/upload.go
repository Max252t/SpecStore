package handler

import (
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/Max252t/SpecStore/internal/service"
	"github.com/gin-gonic/gin"
)

var errPartTooLarge = errors.New("multipart field exceeds its size limit")

func (a registryHandler) upload(c *gin.Context) {
	const maxUploadBody = service.MaxFileBytes + (64 << 10)
	if c.Request.ContentLength > maxUploadBody {
		writeBodyError(c, errPartTooLarge, "")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBody)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid_request", "expected multipart/form-data with file and version fields")
		return
	}

	fields := make(map[string][]byte, 3)
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeBodyError(c, err, "invalid multipart request")
			return
		}
		name := part.FormName()
		limit, ok := uploadLimit(name)
		if _, duplicate := fields[name]; !ok || duplicate || (part.FileName() != "") != (name == "file") {
			writeError(c, http.StatusBadRequest, "invalid_request", "expected one file, one version and optional changelog")
			return
		}
		data, err := io.ReadAll(io.LimitReader(part, int64(limit)+1))
		if len(data) > limit {
			writeBodyError(c, errPartTooLarge, "")
			return
		}
		if err != nil {
			writeBodyError(c, err, "could not read multipart field")
			return
		}
		fields[name] = data
	}
	if len(fields["file"]) == 0 || len(fields["version"]) == 0 {
		writeError(c, http.StatusBadRequest, "invalid_request", "file and version are required")
		return
	}

	name := c.Param("name")
	version := string(fields["version"])
	result, err := a.registry.Upload(c.Request.Context(), name, version, string(fields["changelog"]), c.GetString("apiKeyID"), fields["file"])
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Location", "/services/"+url.PathEscape(name)+"/versions/"+url.PathEscape(version))
	c.JSON(http.StatusCreated, result)
}

func uploadLimit(field string) (int, bool) {
	switch field {
	case "file":
		return service.MaxFileBytes, true
	case "version":
		return service.MaxVersion, true
	case "changelog":
		return service.MaxChangelog, true
	default:
		return 0, false
	}
}

func writeBodyError(c *gin.Context, err error, message string) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || errors.Is(err, errPartTooLarge) {
		writeError(c, http.StatusRequestEntityTooLarge, "payload_too_large", "request field or body exceeds its size limit")
		return
	}
	writeError(c, http.StatusBadRequest, "invalid_request", message)
}
