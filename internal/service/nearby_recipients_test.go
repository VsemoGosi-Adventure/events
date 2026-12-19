package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestNearbyRecipientsSendOnlyEventInterests(t *testing.T) {
	recipient := uuid.New()
	calls := make(chan struct{}, 2)
	personal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- struct{}{}
		query := r.URL.Query()
		if r.URL.Path != "/internal/v1/profiles/nearby-by-interest" ||
			query.Get("lat") != "55.76" || query.Get("lng") != "37.65" || query.Get("radius") != "500" ||
			!slices.Equal(query["interest"], []string{"board-games", "cinema"}) {
			t.Errorf("unexpected recipient lookup: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, "[%q]", recipient.String())
	}))
	defer personal.Close()

	lookup := NearbyRecipients(personal.Client(), personal.URL)
	tags := []string{"Кино", "category:Игры и квизы", "interest:board-games", "interest:cinema", "interest:cinema", "interest:"}
	ids, err := lookup(t.Context(), 55.76, 37.65, 500, eventInterestSlugs(tags))
	if err != nil || !slices.Equal(ids, []uuid.UUID{recipient}) {
		t.Fatalf("recipients = %v, error = %v", ids, err)
	}

	ids, err = lookup(t.Context(), 55.76, 37.65, 500, eventInterestSlugs([]string{"category:Кино", "Кино"}))
	if err != nil || len(ids) != 0 || len(calls) != 1 {
		t.Fatalf("lookup without interests: recipients = %v, error = %v, total requests = %d", ids, err, len(calls))
	}
}
