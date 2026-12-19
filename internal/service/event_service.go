package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/domain"
	"github.com/VsemoGosi-Adventure/events/internal/dto"
	"github.com/VsemoGosi-Adventure/events/internal/repo/db"
	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type EventService struct {
	storage          *storage.Storage
	nearbyRecipients RecipientLookup
}

func NewEventService(s *storage.Storage, recipients RecipientLookup) *EventService {
	return &EventService{storage: s, nearbyRecipients: recipients}
}

func (s *EventService) GetNearbyEvents(ctx context.Context, filter domain.GeoFilter) ([]dto.GeoEventItemResponse, error) {
	if filter.RadiusMeters <= 0 {
		filter.RadiusMeters = 3000
	}
	if filter.RadiusMeters < 100 || filter.RadiusMeters > 10000 {
		return nil, domain.ErrInvalidRadius
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 20
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}

	interestTags := make([]string, 0, len(filter.Interests))
	if !filter.SortByTime {
		interestTags = prefixedTags("interest:", filter.Interests)
	}
	rows, err := s.storage.Queries.GetNearbyEvents(ctx, db.GetNearbyEventsParams{
		UserLng:              filter.UserLng,
		UserLat:              filter.UserLat,
		RadiusMeters:         float64(filter.RadiusMeters),
		LimitVal:             int32(filter.Limit),
		OffsetVal:            int32(filter.Offset),
		CategoryTags:         prefixedTags("category:", filter.Categories),
		InterestTags:         interestTags,
		FilterInterestTags:   prefixedTags("interest:", filter.FilterInterests),
		SortByTime:           filter.SortByTime,
		IncludeUncategorized: slices.Contains(filter.Categories, "Без категории"),
	})
	if err != nil {
		return nil, err
	}

	items := make([]dto.GeoEventItemResponse, 0, len(rows))
	for _, r := range rows {
		lat, lng := approximate(r.LocLat), approximate(r.LocLng)
		items = append(items, dto.GeoEventItemResponse{
			Status:          r.Status,
			ID:              uuid.UUID(r.ID.Bytes),
			Title:           r.Title,
			Description:     pgTextToPtr(r.Description),
			StartsAt:        r.StartsAt.Time,
			EndsAt:          effectiveEnd(r.StartsAt.Time, r.EndsAt),
			MaxParticipants: pgInt4ToPtr(r.MaxParticipants),
			DistanceMeters:  int(r.DistanceMeters),
			CurrentMembers:  int(r.CurrentMembers),
			LocationName:    r.LocName,
			Latitude:        &lat,
			Longitude:       &lng,
			Tags:            r.Tags,
			Category:        category(r.Tags),
			InterestMatches: int(r.InterestMatches),
		})
	}

	return items, nil
}

func (s *EventService) GetEventByID(ctx context.Context, eventID uuid.UUID, userID *uuid.UUID) (*dto.EventDetailResponse, error) {
	row, err := s.storage.Queries.GetEventByID(ctx, pgtype.UUID{Bytes: eventID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrEventNotFound
	}
	if err != nil {
		return nil, err
	}

	isParticipant := false
	if userID != nil {
		status, err := s.storage.Queries.GetParticipantStatus(ctx, db.GetParticipantStatusParams{
			EventID: pgtype.UUID{Bytes: eventID, Valid: true},
			UserID:  pgtype.UUID{Bytes: *userID, Valid: true},
		})
		if err == nil && status == "joined" {
			isParticipant = true
		}
	}

	var latitude, longitude *float64
	address := ""
	if row.HasCoordinates {
		latitude, longitude = &row.LocLat, &row.LocLng
		if !isParticipant {
			lat, lng := approximate(row.LocLat), approximate(row.LocLng)
			latitude, longitude = &lat, &lng
		}
	}
	if isParticipant {
		address = row.LocAddress
	}

	return &dto.EventDetailResponse{
		ID:              uuid.UUID(row.ID.Bytes),
		Title:           row.Title,
		Description:     pgTextToPtr(row.Description),
		StartsAt:        row.StartsAt.Time,
		EndsAt:          effectiveEnd(row.StartsAt.Time, row.EndsAt),
		Status:          row.Status,
		MaxParticipants: pgInt4ToPtr(row.MaxParticipants),
		CurrentMembers:  int(row.CurrentMembers),
		IsParticipant:   isParticipant,
		LocationName:    row.LocName,
		Address:         address,
		Latitude:        latitude,
		Longitude:       longitude,
		ExternalURL:     pgTextToPtr(row.ExternalUrl),
		Category:        category(row.Tags),
		Tags:            row.Tags,
	}, nil
}

func (s *EventService) JoinEvent(ctx context.Context, eventID, userID uuid.UUID) error {
	event := pgtype.UUID{Bytes: eventID, Valid: true}
	user := pgtype.UUID{Bytes: userID, Valid: true}
	return s.storage.InTransaction(ctx, func(q *db.Queries) error {
		if _, err := q.LockEvent(ctx, event); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.ErrEventNotFound
			}
			return err
		}
		status, err := q.GetParticipantStatus(ctx, db.GetParticipantStatusParams{EventID: event, UserID: user})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if status == "joined" {
			return nil
		}
		if status == "kicked" {
			return domain.ErrNotParticipant
		}
		row, err := q.GetEventByID(ctx, event)
		if err != nil {
			return err
		}
		if row.Status == "finished" || !effectiveEnd(row.StartsAt.Time, row.EndsAt).After(time.Now()) {
			return domain.ErrEventFinished
		}
		if row.Status != "active" {
			return domain.ErrEventCancelled
		}
		if row.MaxParticipants.Valid && row.CurrentMembers >= row.MaxParticipants.Int32 {
			return domain.ErrEventFull
		}
		return q.UpsertParticipant(ctx, db.UpsertParticipantParams{EventID: event, UserID: user})
	})
}

func (s *EventService) LeaveEvent(ctx context.Context, eventID, userID uuid.UUID) error {
	err := s.storage.Queries.LeaveParticipant(ctx, db.LeaveParticipantParams{
		EventID: pgtype.UUID{Bytes: eventID, Valid: true},
		UserID:  pgtype.UUID{Bytes: userID, Valid: true},
	})
	return err
}

func (s *EventService) GetMyEvents(ctx context.Context, userID uuid.UUID, limit, offset int) ([]dto.GeoEventItemResponse, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.storage.Queries.GetMyEvents(ctx, db.GetMyEventsParams{
		UserID:    pgtype.UUID{Bytes: userID, Valid: true},
		LimitVal:  int32(limit),
		OffsetVal: int32(offset),
	})
	if err != nil {
		return nil, err
	}

	items := make([]dto.GeoEventItemResponse, 0, len(rows))
	for _, r := range rows {
		var lat, lng *float64
		if r.HasCoordinates {
			lat, lng = &r.LocLat, &r.LocLng
		}

		items = append(items, dto.GeoEventItemResponse{
			Status:          r.Status,
			ID:              uuid.UUID(r.ID.Bytes),
			Title:           r.Title,
			Description:     pgTextToPtr(r.Description),
			StartsAt:        r.StartsAt.Time,
			EndsAt:          effectiveEnd(r.StartsAt.Time, r.EndsAt),
			MaxParticipants: pgInt4ToPtr(r.MaxParticipants),
			CurrentMembers:  int(r.CurrentMembers),
			LocationName:    r.LocName,
			Address:         r.LocAddress,
			Latitude:        lat,
			Longitude:       lng,
			Tags:            r.Tags,
			Category:        category(r.Tags),
		})
	}

	return items, nil
}

func (s *EventService) CreatePing(ctx context.Context, eventID, authorID uuid.UUID, req dto.CreatePingRequest) (*dto.PingResponse, error) {
	status, err := s.storage.Queries.GetParticipantStatus(ctx, db.GetParticipantStatusParams{
		EventID: pgtype.UUID{Bytes: eventID, Valid: true},
		UserID:  pgtype.UUID{Bytes: authorID, Valid: true},
	})
	if err != nil || status != "joined" {
		return nil, domain.ErrNotParticipant
	}

	if req.RadiusMeters < 100 || req.RadiusMeters > 10000 {
		return nil, domain.ErrInvalidRadius
	}

	event, err := s.storage.Queries.GetEventByID(ctx, pgtype.UUID{Bytes: eventID, Valid: true})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	end := effectiveEnd(event.StartsAt.Time, event.EndsAt)
	if event.Status == "finished" || !end.After(now) {
		return nil, domain.ErrEventFinished
	}
	if event.Status != "active" {
		return nil, domain.ErrEventCancelled
	}
	if event.MaxParticipants.Valid && event.CurrentMembers >= event.MaxParticipants.Int32 {
		return nil, domain.ErrEventFull
	}
	expiresAt := now.Add(30 * time.Minute)
	if end.Before(expiresAt) {
		expiresAt = *end
	}
	var recipients []uuid.UUID
	interests := eventInterestSlugs(event.Tags)
	if s.nearbyRecipients != nil && event.HasCoordinates && len(interests) > 0 {
		recipients, err = s.nearbyRecipients(ctx, event.LocLat, event.LocLng, req.RadiusMeters, interests)
		if err != nil {
			return nil, err
		}
	}
	p, err := s.storage.StorePing(ctx, db.CreatePingParams{
		EventID:      pgtype.UUID{Bytes: eventID, Valid: true},
		AuthorID:     pgtype.UUID{Bytes: authorID, Valid: true},
		Message:      req.Message,
		RadiusMeters: int32(req.RadiusMeters),
		ExpiresAt:    pgtype.Timestamptz{Time: expiresAt, Valid: true},
	}, func(ping db.EventsPing) ([]storage.Notification, error) {
		notifications := make([]storage.Notification, 0, len(recipients))
		for _, user := range recipients {
			if user == authorID {
				continue
			}
			id := uuid.New()
			payload, err := json.Marshal(map[string]any{
				"schema_version": 1, "request_id": id, "recipient_user_id": user,
				"source": "events", "type": "nearby_ping", "occurred_at": ping.CreatedAt.Time,
				"title": "Пинг рядом", "body": req.Message,
				"payload": map[string]uuid.UUID{"event_id": eventID, "ping_id": uuid.UUID(ping.ID.Bytes)},
			})
			if err != nil {
				return nil, err
			}
			notifications = append(notifications, storage.Notification{ID: id, Recipient: user, Payload: payload})
		}
		return notifications, nil
	})
	if err != nil {
		return nil, err
	}

	return &dto.PingResponse{
		ID:           uuid.UUID(p.ID.Bytes),
		EventID:      uuid.UUID(p.EventID.Bytes),
		AuthorID:     uuid.UUID(p.AuthorID.Bytes),
		Message:      p.Message,
		RadiusMeters: int(p.RadiusMeters),
		ExpiresAt:    p.ExpiresAt.Time,
		CreatedAt:    p.CreatedAt.Time,
	}, nil
}

func (s *EventService) GetParticipants(ctx context.Context, eventID, requesterID uuid.UUID) ([]dto.ParticipantResponse, error) {
	status, err := s.storage.Queries.GetParticipantStatus(ctx, db.GetParticipantStatusParams{
		EventID: pgtype.UUID{Bytes: eventID, Valid: true},
		UserID:  pgtype.UUID{Bytes: requesterID, Valid: true},
	})
	if err != nil || status != "joined" {
		return nil, domain.ErrNotParticipant
	}

	rows, err := s.storage.Queries.ListEventParticipants(ctx, pgtype.UUID{Bytes: eventID, Valid: true})
	if err != nil {
		return nil, err
	}

	result := make([]dto.ParticipantResponse, 0, len(rows))
	for _, r := range rows {
		result = append(result, dto.ParticipantResponse{
			UserID:   uuid.UUID(r.UserID.Bytes),
			Status:   r.Status,
			JoinedAt: r.JoinedAt.Time,
		})
	}

	return result, nil
}

func (s *EventService) GetNearbyPings(ctx context.Context, lat, lng float64, limit, offset int) ([]dto.PingResponse, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.storage.Queries.GetNearbyPings(ctx, db.GetNearbyPingsParams{
		UserLng:   lng,
		UserLat:   lat,
		LimitVal:  int32(limit),
		OffsetVal: int32(offset),
	})
	if err != nil {
		return nil, err
	}

	result := make([]dto.PingResponse, 0, len(rows))
	for _, r := range rows {
		latVal := approximate(r.Lat)
		lngVal := approximate(r.Lng)

		result = append(result, dto.PingResponse{
			ID:             uuid.UUID(r.ID.Bytes),
			EventID:        uuid.UUID(r.EventID.Bytes),
			EventTitle:     r.EventTitle,
			AuthorID:       uuid.UUID(r.AuthorID.Bytes),
			Message:        r.Message,
			RadiusMeters:   int(r.RadiusMeters),
			DistanceMeters: int(r.DistanceMeters),
			Latitude:       latVal,
			Longitude:      lngVal,
			ExpiresAt:      r.ExpiresAt.Time,
			CreatedAt:      r.CreatedAt.Time,
		})
	}

	return result, nil
}

func (s *EventService) CheckAccess(ctx context.Context, eventID, userID uuid.UUID) (bool, error) {
	status, err := s.storage.Queries.GetParticipantStatus(ctx, db.GetParticipantStatusParams{
		EventID: pgtype.UUID{Bytes: eventID, Valid: true},
		UserID:  pgtype.UUID{Bytes: userID, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return status == "joined", nil
}

func approximate(value float64) float64 {
	return math.Round(value*1000) / 1000
}

func prefixedTags(prefix string, values []string) []string {
	tags := make([]string, len(values))
	for i, value := range values {
		tags[i] = prefix + value
	}
	return tags
}

func category(tags []string) string {
	for _, tag := range tags {
		if name, ok := strings.CutPrefix(tag, "category:"); ok && name != "" {
			return name
		}
	}
	return "Без категории"
}

func pgTextToPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func effectiveEnd(start time.Time, end pgtype.Timestamptz) *time.Time {
	if end.Valid {
		return &end.Time
	}
	fallback := start.Add(12 * time.Hour)
	return &fallback
}

func pgInt4ToPtr(t pgtype.Int4) *int {
	if !t.Valid {
		return nil
	}
	v := int(t.Int32)
	return &v
}
