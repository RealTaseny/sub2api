package service

import "github.com/Wei-Shaw/sub2api/internal/domain"

type PlatformCatalog struct {
	Platforms []domain.PlatformSpec `json:"platforms"`
}

func BuildPlatformCatalog() PlatformCatalog { return PlatformCatalog{Platforms: domain.Platforms()} }
