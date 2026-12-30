package services

import (
	"errors"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
)

var ErrFeedKind = errors.New("invalid feed kind")

type FeedService interface {
	GetFeed(viewerUid uint, param models.FeedParam) (models.FeedList, error)
}

type NuboFeedService struct{ repos *repositories.Repository }

func NewNuboFeedService(repos *repositories.Repository) *NuboFeedService {
	return &NuboFeedService{repos: repos}
}

func (s *NuboFeedService) GetFeed(viewerUid uint, param models.FeedParam) (models.FeedList, error) {
	switch viewer := contentViewer(s.repos, viewerUid); param.Kind {
	case models.FEED_POSTS:
		return s.repos.Feed.FindPosts(viewer, param)
	case models.FEED_REPLIES:
		return s.repos.Feed.FindComments(viewer, param)
	}
	return models.FeedList{Items: []models.FeedItem{}}, ErrFeedKind
}
