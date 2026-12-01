package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"

	"portfoliolens/backend/internal/repository"
)

type ConversationStore interface {
	ListConversations(context.Context, int64) ([]repository.ConversationSummary, error)
	Conversation(context.Context, int64, string) ([]repository.ConversationTurn, error)
	ConversationTurn(context.Context, int64, string, string) (repository.ConversationTurn, error)
	AddConversationTurn(context.Context, int64, string, string, repository.ConversationTurn) error
}

var conversationID = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func (a *Accounts) ListConversations(ctx context.Context, userID int64) ([]repository.ConversationSummary, error) {
	if a.conversations == nil {
		return nil, repository.ErrUnavailable
	}
	return a.conversations.ListConversations(ctx, userID)
}

func (a *Accounts) Conversation(ctx context.Context, userID int64, id string) ([]repository.ConversationTurn, error) {
	if !conversationID.MatchString(id) {
		return nil, repository.ErrInvalid
	}
	if a.conversations == nil {
		return nil, repository.ErrUnavailable
	}
	return a.conversations.Conversation(ctx, userID, id)
}

func (a *Accounts) AddConversationTurn(ctx context.Context, userID int64, id, turnID, question string, research *ResearchResult) error {
	question, err := cleanQuestion(question)
	if !conversationID.MatchString(id) || !conversationID.MatchString(turnID) || err != nil {
		return repository.ErrInvalid
	}
	if a.conversations == nil {
		return repository.ErrUnavailable
	}
	turn := repository.ConversationTurn{Question: question}
	if research != nil {
		if research.Demo || research.Evidence == nil || research.Sources == nil {
			return repository.ErrInvalid
		}
		for _, evidence := range research.Evidence {
			if evidence.URL != "" && !publicWebLink(evidence.URL) {
				return repository.ErrInvalid
			}
		}
		for _, source := range research.Sources {
			if !publicWebLink(source.URL) {
				return repository.ErrInvalid
			}
		}
		data, err := json.Marshal(research)
		if err != nil {
			return repository.ErrInvalid
		}
		turn.Research = data
	}
	return a.conversations.AddConversationTurn(ctx, userID, id, turnID, turn)
}

func (a *Accounts) AnswerConversationTurn(ctx context.Context, userID int64, id, turnID string, input QuestionInput, answer func(context.Context, QuestionInput) (QuestionReply, error)) (repository.ConversationTurn, error) {
	question, err := cleanQuestion(input.Question)
	if !conversationID.MatchString(id) || !conversationID.MatchString(turnID) || err != nil || input.Example {
		return repository.ConversationTurn{}, repository.ErrInvalid
	}
	if a.conversations == nil {
		return repository.ConversationTurn{}, repository.ErrUnavailable
	}
	read := func() (repository.ConversationTurn, error) {
		turn, err := a.conversations.ConversationTurn(ctx, userID, id, turnID)
		if err == nil && turn.Question != question {
			return repository.ConversationTurn{}, repository.ErrConflict
		}
		return turn, err
	}
	if turn, err := read(); !errors.Is(err, repository.ErrNotFound) {
		return turn, err
	}
	reply, err := answer(ctx, input)
	if err != nil {
		return repository.ConversationTurn{}, err
	}
	data, err := json.Marshal(reply)
	if err != nil {
		return repository.ConversationTurn{}, err
	}
	if err := a.conversations.AddConversationTurn(ctx, userID, id, turnID, repository.ConversationTurn{Question: question, Reply: data}); err != nil {
		return repository.ConversationTurn{}, err
	}
	return read()
}

func publicWebLink(raw string) bool {
	link, err := url.Parse(raw)
	return err == nil && (link.Scheme == "https" || link.Scheme == "http") && link.Host != "" && link.User == nil
}
