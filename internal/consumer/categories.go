package consumer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var categories = []struct {
	name string
	tags []string
}{
	{"Игры и квизы", []string{"интеллектуальные игры", "настольные игры", "настольных игр", "настолки", "квиз", "квизы", "board games", "quiz"}},
	{"Мастер-классы", []string{"мастер класс", "мастер классы", "хобби и творчество", "воркшоп", "workshop"}},
	{"Спорт и активный отдых", []string{"спорт", "фитнес", "йога", "забег", "sports", "fitness"}},
	{"Экскурсии и прогулки", []string{"городской квест", "экскурсии и путешествия", "экскурсии", "экскурсия", "прогулки", "прогулка", "walking", "tours"}},
	{"Вечеринки", []string{"вечеринки", "вечеринка", "party"}},
	{"Театр и стендап", []string{"театры", "театр", "спектакль", "стендап", "stand up"}},
	{"Концерты", []string{"концерты", "концерт", "музыка", "music", "concerts"}},
	{"Выставки и музеи", []string{"выставки", "выставка", "музеи", "exhibitions", "museums"}},
	{"Лекции и встречи", []string{"лекция", "лекции", "встреча", "книжный клуб", "литература", "наука", "lecture"}},
	{"Кино", []string{"кино", "кинопоказ", "cinema", "film"}},
}

var interestRules = []struct {
	slug     string
	category string
	terms    []string
}{
	{"coffee", "", []string{"кофе", "кофейная дегустация", "coffee"}},
	{"board-games", "", []string{"настолки", "настольные игры", "настольных игр", "board games"}},
	{"walks", "Экскурсии и прогулки", nil},
	{"sports", "Спорт и активный отдых", nil},
	{"music", "Концерты", []string{"музыка", "концерт", "джаз"}},
	{"cinema", "Кино", []string{"кино", "кинофильм", "фильм", "кинопоказ"}},
	{"books", "", []string{"книги", "книга", "книжный клуб", "литература", "books"}},
	{"exhibitions", "Выставки и музеи", nil},
	{"theatre", "", []string{"театр", "театры", "спектакль"}},
	{"stand-up", "", []string{"стендап", "stand up"}},
	{"workshops", "Мастер-классы", nil},
	{"lectures", "", []string{"лекция", "лекции", "лекторий", "lecture"}},
	{"quizzes", "", []string{"квиз", "квизы", "интеллектуальные игры", "quiz"}},
	{"parties", "Вечеринки", nil},
}

type Categorizer struct {
	endpoint string
	model    string
	http     *http.Client
}

type categoryInput struct {
	title, description string
}

func NewCategorizer(endpoint, model string) *Categorizer {
	return &Categorizer{endpoint: strings.TrimSpace(endpoint), model: strings.TrimSpace(model),
		http: &http.Client{Timeout: 12 * time.Second}}
}

func prepareTimepad(event *CrawledEventMessage) {
	if !strings.EqualFold(event.ExternalSource, "timepad") {
		return
	}
	tags, oldLabel := sourceTags(event.Tags)

	label := categoryForTags(tags)
	titleCategory := categoryForTitle(event.Title)
	switch titleCategory {
	case "Игры и квизы", "Мастер-классы", "Экскурсии и прогулки":
		label = titleCategory
	default:
		if label == "" {
			label = titleCategory
		}
	}
	if label == "" {
		// Include the source tags so changes to the card invalidate an older job.
		hash := sha256.New()
		fmt.Fprintf(hash, "%q\n%q\n%q", event.Title, event.Description, tags)
		event.CategoryInputKey = hex.EncodeToString(hash.Sum(nil))
		label = oldLabel
	}
	event.Tags = applyCategory(*event, tags, label)
}

func sourceTags(incoming []string) ([]string, string) {
	tags := make([]string, 0, len(incoming)+1)
	var oldLabel string
	for _, tag := range incoming {
		if previous, ok := strings.CutPrefix(tag, "category:"); ok {
			oldLabel = categoryForTags([]string{previous})
		} else if !strings.HasPrefix(tag, "interest:") {
			tags = append(tags, tag)
		}
	}
	return tags, oldLabel
}

func applyCategory(event CrawledEventMessage, tags []string, label string) []string {
	if label == "" {
		label = "Без категории"
	}
	text := " " + normalizeTag(strings.Join(tags, " ")+" "+event.Title+" "+event.Description) + " "
	tags = append(tags, "category:"+label)
	for _, interest := range interestRules {
		if interest.category == label || containsTerm(text, interest.terms) {
			tags = append(tags, "interest:"+interest.slug)
		}
	}
	return tags
}

func (p *Categorizer) Classify(ctx context.Context, event CrawledEventMessage) ([]string, error) {
	label, err := p.classify(ctx, categoryInput{event.Title, truncateDescription(event.Description)})
	if err != nil {
		return nil, err
	}
	if label == "Без категории" {
		return event.Tags, nil
	}
	tags, _ := sourceTags(event.Tags)
	return applyCategory(event, tags, label), nil
}

func categoryForTags(tags []string) string {
	for _, tag := range tags {
		normalized := normalizeTag(tag)
		for _, category := range categories {
			if slices.Contains(category.tags, normalized) || normalized == normalizeTag(category.name) {
				return category.name
			}
		}
	}
	return ""
}

func categoryForTitle(title string) string {
	text := " " + normalizeTag(title) + " "
	// A quiz about cinema or a film-themed workshop keeps its format.
	for _, category := range categories {
		if containsTerm(text, category.tags) {
			return category.name
		}
	}
	return ""
}

func normalizeTag(tag string) string {
	return strings.ToLower(strings.Join(strings.FieldsFunc(tag, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " "))
}

func containsTerm(text string, terms []string) bool {
	for _, term := range terms {
		if strings.Contains(text, " "+term+" ") {
			return true
		}
	}
	return false
}
func truncateDescription(value string) string {
	description := []rune(strings.TrimSpace(value))
	if len(description) > 800 {
		description = description[:800]
	}
	return string(description)
}

func (p *Categorizer) classify(ctx context.Context, event categoryInput) (string, error) {
	choices := []string{"Без категории"}
	for _, category := range categories {
		choices = append(choices, category.name)
	}
	grammar := make([]string, len(choices))
	for i, choice := range choices {
		grammar[i] = strconv.Quote(choice)
	}
	prompt := "Classify the format of the event from its Russian title and description. " +
		"A hands-on pottery class is Мастер-классы, a guided city tour is Экскурсии и прогулки, " +
		"a live string quartet performance is Концерты, and a movie trivia quiz is Игры и квизы. " +
		"Use Без категории if the available text is insufficient. Output just one category from this list: " +
		strings.Join(choices, "; ")
	input := map[string]any{
		"model": p.model, "temperature": 0, "max_tokens": 32,
		"grammar":              "root ::= " + strings.Join(grammar, " | "),
		"chat_template_kwargs": map[string]bool{"enable_thinking": false},
		"messages": []map[string]string{
			{"role": "system", "content": prompt},
			{"role": "user", "content": event.title + "\n" + event.description},
		},
	}
	body, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := p.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("category model unavailable")
	}
	var output struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&output); err != nil {
		return "", err
	}
	if len(output.Choices) == 0 {
		return "", errors.New("category model returned no choices")
	}
	label := strings.TrimSpace(output.Choices[0].Message.Content)
	for _, choice := range choices {
		if strings.EqualFold(label, choice) {
			return choice, nil
		}
	}
	return "", errors.New("category model returned an unknown category")
}
