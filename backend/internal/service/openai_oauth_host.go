package service

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
)

const SettingKeyOpenAISIWCHostID = "openai_siwc_host_id"

type siwcHostIDRepository interface {
	EnsureSIWCHostID(ctx context.Context, proposed string) (string, error)
}

func (s *SettingService) GetOpenAISIWCHostID(ctx context.Context) (string, error) {
	value, err := s.settingRepo.GetValue(ctx, SettingKeyOpenAISIWCHostID)
	if errors.Is(err, ErrSettingNotFound) {
		repo, ok := s.settingRepo.(siwcHostIDRepository)
		if !ok {
			return "", errors.New("SIWC host ID storage unavailable")
		}
		value, err = repo.EnsureSIWCHostID(ctx, uuid.New().URN())
	}
	if err != nil {
		return "", err
	}
	id, err := uuid.Parse(value)
	if err != nil || !strings.HasPrefix(value, "urn:uuid:") || id.Version() != 4 || id.Variant() != uuid.RFC4122 {
		return "", errors.New("invalid stored SIWC host ID")
	}
	return value, nil
}
