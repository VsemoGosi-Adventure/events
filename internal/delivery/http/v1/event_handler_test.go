package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/VsemoGosi-Adventure/events/internal/dto"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type participantsService struct {
	EventService
	requester uuid.UUID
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
