package triage

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/systemone"
)

const maxMessageLength = 4000

// A person reviews messages below this threshold.
const minConfidence = 0.6

const urgentThreshold = 0.7

// Leave time to send the page before the HTTP write deadline.
const triageTimeout = 10 * time.Second

const (
	topicQuestion  = "topic"
	urgentQuestion = "urgent"
)

// Service validates messages and applies the decision thresholds.
type Service struct {
	models systemone.Provider
	model  string
}

// NewService selects the model for support messages.
func NewService(models systemone.Provider, model string) *Service {
	return &Service{models: models, model: model}
}

// Model returns the configured model reference.
func (s *Service) Model() string { return s.model }

// Triage asks the model about message and returns the decision. It returns
// ValidationError for bad input and ErrInvalidAnswer when the answer of the
// model does not match the questions.
func (s *Service) Triage(ctx context.Context, message string) (Decision, error) {
	message, err := normalizeMessage(message)
	if err != nil {
		return Decision{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, triageTimeout)
	defer cancel()
	resp, err := s.models.Ask(ctx, systemone.Request{
		Model:     s.model,
		State:     message,
		Questions: questions(),
	})
	if err != nil {
		return Decision{}, fmt.Errorf("asking the model: %w", err)
	}
	return decide(resp)
}

func normalizeMessage(message string) (string, error) {
	if !utf8.ValidString(message) || strings.ContainsRune(message, '\x00') {
		return "", ValidationError("message must contain valid text")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return "", ValidationError("message must not be empty")
	}
	if utf8.RuneCountInString(message) > maxMessageLength {
		return "", ValidationError(fmt.Sprintf("message must be at most %d characters", maxMessageLength))
	}
	return message, nil
}

func questions() map[string]systemone.Question {
	return map[string]systemone.Question{
		topicQuestion: {
			Type:         systemone.Choice,
			Instructions: "Which team must handle this support message?",
			Options:      topicOptions(),
		},
		urgentQuestion: {
			Type:         systemone.Noul,
			Instructions: "The customer needs help within one hour.",
		},
	}
}

func topicOptions() map[string]string {
	return map[string]string{
		string(QueueBilling): "Payments, invoices, refunds, and prices.",
		string(QueueBug):     "The product does not work as expected.",
		string(QueueAccount): "Login, password, profile, and access to the account.",
	}
}

// The model response is external data. Check each value before use.
func decide(resp systemone.Response) (Decision, error) {
	topic, ok := resp.Answers[topicQuestion]
	_, known := topicOptions()[topic.Choice]
	if !ok || !known || topic.Type != systemone.Choice || !isProbability(topic.Confidence) {
		return Decision{}, fmt.Errorf("%w: question %q", ErrInvalidAnswer, topicQuestion)
	}
	urgent, ok := resp.Answers[urgentQuestion]
	if !ok || urgent.Type != systemone.Noul || !isProbability(urgent.Noul) {
		return Decision{}, fmt.Errorf("%w: question %q", ErrInvalidAnswer, urgentQuestion)
	}

	decision := Decision{
		Queue:      Queue(topic.Choice),
		Urgent:     urgent.Noul >= urgentThreshold,
		Confidence: topic.Confidence,
		Urgency:    urgent.Noul,
		Model:      resp.Model,
	}
	// A wrong queue costs more than a review by a person.
	if topic.Confidence < minConfidence {
		decision.Queue = QueueReview
	}
	return decision, nil
}

// isProbability reports whether p is a probability. NaN is not.
func isProbability(p float64) bool {
	return p >= 0 && p <= 1
}
