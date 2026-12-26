package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/Max252t/SpecStore/internal/domain"
	"github.com/Max252t/SpecStore/internal/service"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

type registryHandler struct {
	registry *service.Registry
	logger   *slog.Logger
}

func registerRegistry(router *gin.Engine, logger *slog.Logger, registry *service.Registry) {
	api := registryHandler{registry: registry, logger: logger}
	services := router.Group("/services")
	services.GET("", api.list)
	services.GET("/:name", api.card)
	services.GET("/:name/versions", api.listVersions)
	services.GET("/:name/versions/:version", api.rawSpec)
	services.GET("/:name/versions/:version/spec.json", api.jsonSpec)
	services.GET("/:name/diff", api.diff)

	postLimit := rate.NewLimiter(10, 20)
	services.POST("", api.authenticate, limitPosts(postLimit), api.create)
	services.POST("/:name/versions", api.authenticate, limitPosts(postLimit), api.upload)
	services.POST("/:name/versions/:version/generate", api.authenticate, limitPosts(postLimit), api.generate)
	services.PATCH("/:name", api.authenticate, api.update)
	services.DELETE("/:name", api.authenticate, api.delete)

	router.GET("/docs", api.docsPortal)
	router.GET("/docs/:name/:version", api.redoc)
}

func (a registryHandler) authenticate(c *gin.Context) {
	headers := c.Request.Header.Values("X-API-Key")
	if len(headers) != 1 {
		a.fail(c, domain.ErrUnauthorized)
		return
	}
	actor, err := a.registry.Authenticate(c.Request.Context(), headers[0])
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Set("apiKeyID", actor)
	c.Next()
}

func limitPosts(limiter *rate.Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !limiter.Allow() {
			c.Header("Retry-After", "1")
			writeError(c, http.StatusTooManyRequests, "rate_limit", "too many write requests")
			return
		}
		c.Next()
	}
}

func (a registryHandler) create(c *gin.Context) {
	var input domain.ServiceInput
	if !readJSON(c, &input) {
		return
	}
	result, err := a.registry.Create(c.Request.Context(), input)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Header("Location", "/services/"+result.Name)
	c.JSON(http.StatusCreated, result)
}

func (a registryHandler) list(c *gin.Context) {
	limit, offset, ok := readPage(c, false)
	if !ok {
		return
	}
	results, err := a.registry.List(c.Request.Context(), limit, offset)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"services": results, "limit": limit, "offset": offset})
}

func readPage(c *gin.Context, optional bool) (int, int, bool) {
	query := c.Request.URL.Query()
	if optional && !query.Has("limit") && !query.Has("offset") {
		return 0, 0, true
	}
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if limitErr != nil || offsetErr != nil || limit < 1 || limit > 100 || offset < 0 {
		writeError(c, http.StatusBadRequest, "invalid_request", "limit must be 1–100 and offset must be non-negative")
		return 0, 0, false
	}
	return limit, offset, true
}

func (a registryHandler) card(c *gin.Context) {
	limit, offset, ok := readPage(c, true)
	if !ok {
		return
	}
	result, err := a.registry.Card(c.Request.Context(), c.Param("name"), limit, offset)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a registryHandler) update(c *gin.Context) {
	var patch domain.ServicePatch
	if !readJSON(c, &patch) {
		return
	}
	result, err := a.registry.Update(c.Request.Context(), c.Param("name"), patch)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a registryHandler) delete(c *gin.Context) {
	if err := a.registry.Delete(c.Request.Context(), c.Param("name")); err != nil {
		a.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (a registryHandler) listVersions(c *gin.Context) {
	limit, offset, ok := readPage(c, true)
	if !ok {
		return
	}
	versions, err := a.registry.Versions(c.Request.Context(), c.Param("name"), limit, offset)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, versions)
}

func (a registryHandler) rawSpec(c *gin.Context) {
	spec, err := a.registry.SpecContent(c.Request.Context(), c.Param("name"), c.Param("version"), false)
	if err != nil {
		a.fail(c, err)
		return
	}
	mediaType := "application/yaml"
	if json.Valid(spec) {
		mediaType = "application/json"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, mediaType, spec)
}

func (a registryHandler) jsonSpec(c *gin.Context) {
	spec, err := a.registry.SpecContent(c.Request.Context(), c.Param("name"), c.Param("version"), true)
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/json", spec)
}

func (a registryHandler) fail(c *gin.Context, err error) {
	var input *service.InputError
	switch {
	case errors.As(err, &input):
		body := gin.H{"code": input.Code, "message": input.Message}
		if len(input.Details) != 0 {
			body["details"] = input.Details
		}
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": body})
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(c, http.StatusUnauthorized, "invalid_api_key", "a valid X-API-Key is required")
	case errors.Is(err, domain.ErrNotFound):
		writeError(c, http.StatusNotFound, "not_found", "service or specification version not found")
	case errors.Is(err, domain.ErrConflict):
		writeError(c, http.StatusConflict, "conflict", "service name or specification version already exists")
	case errors.Is(err, domain.ErrDiffTooComplex):
		writeError(c, http.StatusUnprocessableEntity, "diff_too_complex", "specifications exceed the comparison limits")
	case errors.Is(err, domain.ErrGenerationTooComplex):
		writeError(c, http.StatusUnprocessableEntity, "generation_too_complex", "specification exceeds the Go client generation limits")
	default:
		a.logger.Error("registry request failed", "route", c.FullPath(), "error", err)
		writeError(c, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func readJSON(c *gin.Context, target any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeBodyError(c, err, "invalid JSON request body")
		return false
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		writeBodyError(c, err, "request body must contain one JSON object")
		return false
	}
	return true
}
