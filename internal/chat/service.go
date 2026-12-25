package chat

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/llm"
)

const maxQuestionLength = 2000

// The token limit includes tokens that the model uses before its answer.
const maxAnswerTokens = 4096

const answerTimeout = 2 * time.Minute

const systemPrompt = "You are a helpful assistant in a web app. Answer briefly, in plain text."

// Service checks questions and limits the cost of each answer.
type Service struct {
	models llm.Provider
	model  string
}

// NewService selects the model for chat questions.
func NewService(models llm.Provider, model string) *Service {
	return &Service{models: models, model: model}
}

// Model returns the configured model reference.
func (s *Service) Model() string { return s.model }

// Stream asks question and calls onText with each part of the answer. It
// returns ValidationError for bad input.
func (s *Service) Stream(ctx context.Context, question string, onText func(string) error) (llm.Response, error) {
	req, err := s.request(question)
	if err != nil {
		return llm.Response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	return s.models.Stream(ctx, req, onText)
}

// Answer asks question and waits for the complete answer. It returns
// ValidationError for bad input.
func (s *Service) Answer(ctx context.Context, question string) (llm.Response, error) {
	req, err := s.request(question)
	if err != nil {
		return llm.Response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	return llm.Generate(ctx, s.models, req)
}

// request checks the question and builds the model call.
func (s *Service) request(question string) (llm.Request, error) {
	if !utf8.ValidString(question) || strings.ContainsRune(question, '\x00') {
		return llm.Request{}, ValidationError("question must contain valid text")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return llm.Request{}, ValidationError("question must not be empty")
	}
	if utf8.RuneCountInString(question) > maxQuestionLength {
		return llm.Request{}, ValidationError(fmt.Sprintf("question must be at most %d characters", maxQuestionLength))
	}
	return llm.Request{
		Model:     s.model,
		System:    systemPrompt,
		Messages:  []llm.Message{{Role: llm.RoleUser, Text: question}},
		MaxTokens: maxAnswerTokens,
	}, nil
}
