package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

func NearbyRecipients(client *http.Client, personalURL string) func(context.Context, float64, float64, int) ([]uuid.UUID, error) {
	return func(ctx context.Context, latitude, longitude float64, radius int) ([]uuid.UUID, error) {
		params := url.Values{
			"lat":    {strconv.FormatFloat(latitude, 'f', -1, 64)},
			"lng":    {strconv.FormatFloat(longitude, 'f', -1, 64)},
			"radius": {strconv.Itoa(radius)},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			strings.TrimRight(personalURL, "/")+"/internal/v1/profiles/nearby?"+params.Encode(), nil)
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
