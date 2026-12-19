package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

type RecipientLookup func(ctx context.Context, latitude, longitude float64, radius int, interests []string) ([]uuid.UUID, error)

func NearbyRecipients(client *http.Client, personalURL string) RecipientLookup {
	return func(ctx context.Context, latitude, longitude float64, radius int, interests []string) ([]uuid.UUID, error) {
		if len(interests) == 0 {
			return nil, nil
		}
		params := url.Values{
			"lat":      {strconv.FormatFloat(latitude, 'f', -1, 64)},
			"lng":      {strconv.FormatFloat(longitude, 'f', -1, 64)},
			"radius":   {strconv.Itoa(radius)},
			"interest": interests,
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			strings.TrimRight(personalURL, "/")+"/internal/v1/profiles/nearby-by-interest?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		response, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, errors.New("nearby profiles unavailable")
		}
		var users []uuid.UUID
		if err := json.NewDecoder(response.Body).Decode(&users); err != nil {
			return nil, err
		}
		return users, nil
	}
}

func eventInterestSlugs(tags []string) []string {
	var interests []string
	for _, tag := range tags {
		slug, ok := strings.CutPrefix(tag, "interest:")
		if ok && slug != "" && !slices.Contains(interests, slug) {
			interests = append(interests, slug)
		}
	}
	return interests
}
