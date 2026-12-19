package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/VsemoGosi-Adventure/events/internal/domain"
	"github.com/VsemoGosi-Adventure/events/internal/dto"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type participantsService struct {
	EventService
	requester uuid.UUID
	filter    domain.GeoFilter
}

func (s *participantsService) GetNearbyEvents(_ context.Context, filter domain.GeoFilter) ([]dto.GeoEventItemResponse, error) {
	s.filter = filter
	return []dto.GeoEventItemResponse{}, nil
}

func TestNearbyPassesInterestFilterSeparatelyFromRanking(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	service := &participantsService{}
	NewEventHandler(service).RegisterRoutes(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet,
		"/api/events/nearby?lat=55.76&lng=37.64&interest=music&filter_interest=cinema&filter_interest=quizzes&sort=time", nil))
	if response.Code != http.StatusOK || !service.filter.SortByTime ||
		!slices.Equal(service.filter.Interests, []string{"music"}) ||
		!slices.Equal(service.filter.FilterInterests, []string{"cinema", "quizzes"}) {
		t.Fatalf("status = %d, filter = %+v", response.Code, service.filter)
	}
}

func (s *participantsService) GetParticipants(_ context.Context, _, requester uuid.UUID) ([]dto.ParticipantResponse, error) {
	s.requester = requester
	return []dto.ParticipantResponse{}, nil
}

func TestParticipantsPassesVerifiedIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	service := &participantsService{}
	NewEventHandler(service).RegisterRoutes(router)
	user := uuid.New()
	path := "/api/events/" + uuid.NewString() + "/participants"
	anonymous := httptest.NewRecorder()
	router.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", anonymous.Code)
	}
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("X-User-ID", user.String())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.requester != user {
		t.Fatalf("participant route status = %d, requester = %s", response.Code, service.requester)
	}
}
