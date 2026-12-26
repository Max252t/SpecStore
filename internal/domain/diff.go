package domain

import "errors"

var ErrDiffTooComplex = errors.New("specifications are too complex to compare")

type Classification string

const (
	Breaking    Classification = "breaking"
	NonBreaking Classification = "non-breaking"
	Deprecated  Classification = "deprecated"
)

type Change struct {
	Kind           string         `json:"kind"`
	Classification Classification `json:"classification"`
	Location       string         `json:"location"`
	Before         string         `json:"before,omitempty"`
	After          string         `json:"after,omitempty"`
}

type DiffSummary struct {
	Breaking    int `json:"breaking"`
	NonBreaking int `json:"non_breaking"`
	Deprecated  int `json:"deprecated"`
}

type DiffResult struct {
	Service string      `json:"service"`
	From    string      `json:"from"`
	To      string      `json:"to"`
	Summary DiffSummary `json:"summary"`
	Changes []Change    `json:"changes"`
}
