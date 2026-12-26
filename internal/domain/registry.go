package domain

import (
	"errors"
	"time"
)

var (
	ErrNotFound             = errors.New("record not found")
	ErrConflict             = errors.New("record already exists")
	ErrUnauthorized         = errors.New("invalid or inactive API key")
	ErrGenerationTooComplex = errors.New("Go client generation limits exceeded")
)

type Service struct {
	ID int64 `json:"id"`
	ServiceInput
	CreatedAt time.Time `json:"created_at"`
}

type ServiceInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	OwnerTeam   string `json:"owner_team"`
}

type ServicePatch struct {
	Description *string `json:"description"`
	OwnerTeam   *string `json:"owner_team"`
}

type ServiceCard struct {
	Service
	Versions []Version `json:"versions"`
}

type Version struct {
	Version     string    `json:"version"`
	ContentHash string    `json:"content_hash"`
	Changelog   string    `json:"changelog"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

type Spec struct {
	Metadata   Version
	Raw        []byte
	Normalized []byte
}

type DocumentedService struct {
	Name          string
	Description   string
	Versions      []string
	LatestVersion string
}
