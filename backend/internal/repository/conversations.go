package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type ConversationSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type ConversationTurn struct {
	Question  string          `json:"question"`
	CreatedAt *time.Time      `json:"createdAt,omitempty"`
	Research  json.RawMessage `json:"research,omitempty"`
	Reply     json.RawMessage `json:"reply,omitempty"`
}

func (p *Postgres) ListConversations(ctx context.Context, userID int64) ([]ConversationSummary, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT id, title, updated_at FROM (
			SELECT DISTINCT ON (conversation_id) conversation_id AS id, question AS title,
				MAX(created_at) OVER (PARTITION BY conversation_id) AS updated_at
			FROM conversation_turns WHERE user_id = $1 ORDER BY conversation_id, sequence
		) AS threads ORDER BY updated_at DESC, id
	`, userID)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	threads := []ConversationSummary{}
	for rows.Next() {
		var thread ConversationSummary
		if err := rows.Scan(&thread.ID, &thread.Title, &thread.UpdatedAt); err != nil {
			return nil, storageError(err)
		}
		threads = append(threads, thread)
	}
	return threads, storageError(rows.Err())
}

func (p *Postgres) Conversation(ctx context.Context, userID int64, id string) ([]ConversationTurn, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT question, created_at, research, reply FROM conversation_turns
		WHERE user_id = $1 AND conversation_id = $2 ORDER BY sequence
	`, userID, id)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var turns []ConversationTurn
	for rows.Next() {
		var turn ConversationTurn
		var research, reply []byte
		if err := rows.Scan(&turn.Question, &turn.CreatedAt, &research, &reply); err != nil {
			return nil, storageError(err)
		}
		turn.Research, turn.Reply = research, reply
		turns = append(turns, turn)
	}
	if err := rows.Err(); err != nil {
		return nil, storageError(err)
	}
	if len(turns) == 0 {
		return nil, ErrNotFound
	}
	return turns, nil
}

func (p *Postgres) AddConversationTurn(ctx context.Context, userID int64, id, turnID string, turn ConversationTurn) error {
	var research, reply sql.NullString
	if len(turn.Research) > 0 {
		research = sql.NullString{String: string(turn.Research), Valid: true}
	}
	if len(turn.Reply) > 0 {
		reply = sql.NullString{String: string(turn.Reply), Valid: true}
	}
	_, err := p.db.ExecContext(ctx, `
		INSERT INTO conversation_turns (user_id, conversation_id, turn_id, question, research, reply)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (user_id, conversation_id, turn_id) DO NOTHING
	`, userID, id, turnID, turn.Question, research, reply)
	return storageError(err)
}

func (p *Postgres) ConversationTurn(ctx context.Context, userID int64, id, turnID string) (ConversationTurn, error) {
	var turn ConversationTurn
	var research, reply []byte
	err := p.db.QueryRowContext(ctx, `
		SELECT question, created_at, research, reply FROM conversation_turns
		WHERE user_id = $1 AND conversation_id = $2 AND turn_id = $3
	`, userID, id, turnID).Scan(&turn.Question, &turn.CreatedAt, &research, &reply)
	turn.Research, turn.Reply = research, reply
	return turn, storageError(err)
}
