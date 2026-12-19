package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"
)

type capturedEvent struct{ message CrawledEventMessage }

func (s *capturedEvent) UpsertCrawledEvent(_ context.Context, event CrawledEventMessage) error {
	s.message = event
	return nil
}

func TestTimepadConsumerPreparesJobWithoutModel(t *testing.T) {
	store := &capturedEvent{}
	consumer := Consumer{store: store}
	event := CrawledEventMessage{
		ExternalSource: "timepad", ExternalSourceID: "123", Title: "Суббота в студии",
		Description: "Слепим чашку из глины.", StartsAt: time.Now(), Location: LocationDTO{Name: "Студия"},
	}
	send := func() CrawledEventMessage {
		t.Helper()
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if err := consumer.processMessage(t.Context(), data); err != nil {
			t.Fatal(err)
		}
		return store.message
	}
	first := send()
	if first.CategoryInputKey == "" || !slices.Equal(first.Tags, []string{"category:Без категории"}) {
		t.Fatalf("unexpected provisional classification: %+v", first)
	}
	if next := send(); next.CategoryInputKey != first.CategoryInputKey {
		t.Fatal("unchanged import received a different job key")
	}
	event.Description = "Распишем готовую чашку."
	if next := send(); next.CategoryInputKey == first.CategoryInputKey {
		t.Fatal("changed description did not invalidate the job key")
	}
	event.Title = "Квиз по кино"
	event.Tags = []string{"Кино"}
	known := send()
	if known.CategoryInputKey != "" || !slices.Equal(known.Tags, []string{
		"Кино", "category:Игры и квизы", "interest:cinema", "interest:quizzes",
	}) {
		t.Fatalf("unexpected rule classification: %+v", known)
	}
}

func TestCategorizerValidatesModelOutput(t *testing.T) {
	for _, test := range []struct {
		code string
		want []string
	}{
		{"Мастер-классы", []string{"category:Мастер-классы", "interest:workshops"}},
		{"Без категории", []string{"category:Без категории"}},
		{"вне справочника", nil},
	} {
		t.Run(test.code, func(t *testing.T) {
			const description = "Слепим чашку из глины."
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input struct{ Messages []struct{ Content string } }
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) != 2 ||
					input.Messages[1].Content != "Суббота в студии\n"+description {
					t.Errorf("invalid model request: %+v, %v", input, err)
				}
				fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, test.code)
			}))
			defer model.Close()

			tags, err := NewCategorizer(model.URL, "test-model").Classify(t.Context(), CrawledEventMessage{
				Title: "Суббота в студии", Description: description, Tags: []string{"category:Без категории"},
			})
			if (err != nil) != (test.want == nil) || !slices.Equal(tags, test.want) {
				t.Fatalf("tags = %v, error = %v, want %v", tags, err, test.want)
			}
		})
	}
}

func TestLocalModelDescriptionClassification(t *testing.T) {
	endpoint := os.Getenv("CATEGORY_MODEL_TEST_URL")
	if endpoint == "" {
		t.Skip("local model server not requested")
	}
	categorizer := NewCategorizer(endpoint, "qwen2.5-0.5b-instruct")
	for _, test := range []struct{ title, description, category string }{
		{"Суббота в студии", "Под руководством керамиста каждый участник слепит чашку из глины и украсит её ангобами.", "Мастер-классы"},
		{"Вечер пятницы", "Струнный квартет исполнит произведения Вивальди и Моцарта. Выступление музыкантов длится 90 минут.", "Концерты"},
		{"Тайны старого города", "Гид проведёт группу по улицам Москвы и расскажет об истории старинных особняков.", "Экскурсии и прогулки"},
	} {
		t.Run(test.title, func(t *testing.T) {
			start := time.Now()
			label, err := categorizer.classify(t.Context(), categoryInput{test.title, test.description})
			t.Logf("category = %q in %s", label, time.Since(start).Round(time.Millisecond))
			if err != nil || label != test.category {
				t.Fatalf("category = %q, error = %v, want %q", label, err, test.category)
			}
		})
	}
}
