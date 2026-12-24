package services

import (
	"context"

	"github.com/mertbahardogan/escope/internal/interfaces"
	"github.com/mertbahardogan/escope/internal/models"
)

type SystemService interface {
	GetSystemIndices(ctx context.Context) ([]models.IndexInfo, error)
	GetSystemShards(ctx context.Context) ([]models.ShardInfo, error)
}

type systemService struct {
	client interfaces.ElasticClient
}

func NewSystemService(client interfaces.ElasticClient) SystemService {
	return &systemService{
		client: client,
	}
}

func (s *systemService) GetSystemIndices(ctx context.Context) ([]models.IndexInfo, error) {
	return NewIndexService(s.client).GetAllIndexInfos(ctx)
}

func (s *systemService) GetSystemShards(ctx context.Context) ([]models.ShardInfo, error) {
	return NewShardService(s.client).GetAllShardInfos(ctx)
}
