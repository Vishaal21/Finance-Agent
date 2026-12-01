package repository

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCredentialFormattingIsRedacted(t *testing.T) {
	credentials := BrokerCredentials{ClientCode: "fictional-client", APIKey: "fictional-api-key"}
	encoded, err := json.Marshal(credentials)
	if err != nil || string(encoded) != "{}" {
		t.Fatal("credential struct must not serialize its secrets")
	}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		if !strings.Contains(fmt.Sprintf(format, credentials), "redacted") {
			t.Fatal("credential formatting must redact secrets")
		}
	}
}

func TestPostgresStorage(t *testing.T) {
	databaseURL := os.Getenv("PORTFOLIO_LENS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set PORTFOLIO_LENS_TEST_DATABASE_URL to run Postgres integration checks")
	}
	dsn, err := url.Parse(databaseURL)
	if err != nil || dsn.Scheme != "postgres" && dsn.Scheme != "postgresql" {
		t.Fatal("set a PostgreSQL URL for the test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := sql.Open("postgres", databaseURL)
	if err != nil {
		t.Fatal("test database configuration failed")
	}
	defer admin.Close()
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal("generate isolated schema name")
	}
	schema := fmt.Sprintf("pl_test_%x", suffix)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal("create isolated test schema")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.ExecContext(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error("drop isolated test schema")
		}
	}()
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	key := bytes.Repeat([]byte{7}, 32)
	open := func(key []byte) *Postgres {
		t.Helper()
		store, err := Open(ctx, dsn.String(), key)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	if _, err := Open(ctx, dsn.String(), key[:31]); err != ErrConfig {
		t.Fatal("invalid encryption key length was accepted")
	}
	store := open(key)
	defer func() { _ = store.Close() }()
	for _, filename := range []string{"001_user_broker_credentials.sql", "002_app_account_passwords.sql", "003_app_usernames.sql", "004_conversation_turns.sql", "005_conversation_replies.sql", "006_conversation_question_length.sql"} {
		migration, err := os.ReadFile("../../migrations/" + filename)
		if err != nil {
			t.Fatal("read migration")
		}
		if _, err := store.db.ExecContext(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s to clean schema", filename)
		}
	}
	alice, err := store.CreateUser(ctx, "  ALICE@example.invalid ")
	if err != nil || alice.Email != "alice@example.invalid" || alice.ID <= 0 {
		t.Fatal("create user")
	}
	if _, err := store.CreateUser(ctx, "alice@example.invalid"); err != ErrConflict {
		t.Fatal("expected duplicate user error")
	}
	bob, err := store.CreateUser(ctx, "bob@example.invalid")
	if err != nil {
		t.Fatal("create second user")
	}
	if got, err := store.User(ctx, alice.ID); err != nil || got != alice {
		t.Fatal("read user")
	}
	t.Run("conversation history", func(t *testing.T) {
		const thread = "11111111-1111-4111-8111-111111111111"
		const first = "11111111-1111-4111-8111-111111111112"
		const second = "11111111-1111-4111-8111-111111111113"
		const third = "11111111-1111-4111-8111-111111111114"
		q := ConversationTurn{Question: "First question"}
		if err := store.AddConversationTurn(ctx, alice.ID, thread, first, q); err != nil {
			t.Fatal(err)
		}
		if err := store.AddConversationTurn(ctx, alice.ID, thread, first, ConversationTurn{Question: "Duplicate retry"}); err != nil {
			t.Fatal(err)
		}
		evidence := ConversationTurn{Question: "News for INFY", Research: json.RawMessage(`{"evidence":[]}`)}
		if err := store.AddConversationTurn(ctx, alice.ID, thread, second, evidence); err != nil {
			t.Fatal(err)
		}
		checked := ConversationTurn{Question: "How much have I invested?", Reply: json.RawMessage(`{"answer":"Total invested: ₹17,220.00."}`)}
		if err := store.AddConversationTurn(ctx, alice.ID, thread, third, checked); err != nil {
			t.Fatal(err)
		}
		reader := open(key)
		defer reader.Close()
		list, err := reader.ListConversations(ctx, alice.ID)
		if err != nil || len(list) != 1 || list[0].ID != thread || list[0].Title != q.Question {
			t.Fatal("expected persisted thread titled from its first message", err)
		}
		turns, err := reader.Conversation(ctx, alice.ID, thread)
		if err != nil || len(turns) != 3 || turns[0].Question != q.Question || turns[1].Question != evidence.Question ||
			!json.Valid(turns[1].Research) || !json.Valid(turns[2].Reply) {
			t.Fatal("expected ordered turns, no duplicate, and stored evidence", err)
		}
		turn, err := reader.ConversationTurn(ctx, alice.ID, thread, third)
		var savedReply struct{ Answer string }
		if err != nil || turn.Question != checked.Question || json.Unmarshal(turn.Reply, &savedReply) != nil || savedReply.Answer != "Total invested: ₹17,220.00." {
			t.Fatal("expected the answer saved with the turn", err)
		}
		if _, err := reader.ConversationTurn(ctx, bob.ID, thread, third); err != ErrNotFound {
			t.Fatal("another account must not read the turn", err)
		}
		if _, err := reader.Conversation(ctx, bob.ID, thread); err != ErrNotFound {
			t.Fatal("another account must not read this thread", err)
		}
		if list, err := reader.ListConversations(ctx, bob.ID); err != nil || len(list) != 0 {
			t.Fatal("another account must not list this thread", err)
		}
		const longID = "11111111-1111-4111-8111-111111111115"
		longQuestion := strings.Repeat("Please show the holdings and their weights. ", 10) + "Which stock is largest?"
		if err := store.AddConversationTurn(ctx, alice.ID, thread, longID, ConversationTurn{Question: longQuestion}); err != nil {
			t.Fatal("a longer transcript must fit in a saved turn", err)
		}
		if saved, err := reader.ConversationTurn(ctx, alice.ID, thread, longID); err != nil || saved.Question != longQuestion {
			t.Fatal("expected the full transcript after reopening the conversation", err)
		}
	})
	credentials := BrokerCredentials{
		ClientCode: "fictional-alice", APIKey: "fictional-key", LocalIP: "192.0.2.1",
		PublicIP: "198.51.100.1", MACAddress: "02:00:00:00:00:01",
	}
	if err := store.SaveBrokerCredentials(ctx, bob.ID+500, AngelOne, credentials); err != ErrNotFound {
		t.Fatal("orphan credentials must fail")
	}
	if err := store.SaveBrokerCredentials(ctx, alice.ID, AngelOne, credentials); err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := store.db.QueryRowContext(ctx, "SELECT encrypted_credentials FROM broker_credentials WHERE user_id = $1", alice.ID).Scan(&before); err != nil ||
		bytes.Contains(before, []byte(credentials.APIKey)) || bytes.Contains(before, []byte(credentials.ClientCode)) ||
		bytes.Contains(before, []byte(credentials.LocalIP)) || bytes.Contains(before, []byte(credentials.PublicIP)) ||
		bytes.Contains(before, []byte(credentials.MACAddress)) {
		t.Fatal("broker credentials must be encrypted in the database")
	}
	if err := store.SaveBrokerCredentials(ctx, alice.ID, AngelOne, credentials); err != nil {
		t.Fatal(err)
	}
	var after []byte
	if err := store.db.QueryRowContext(ctx, "SELECT encrypted_credentials FROM broker_credentials WHERE user_id = $1", alice.ID).Scan(&after); err != nil ||
		bytes.Equal(before, after) {
		t.Fatal("saving the same credential must use fresh encryption")
	}
	credentials.APIKey = "fictional-replacement"
	if err := store.SaveBrokerCredentials(ctx, alice.ID, AngelOne, credentials); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = open(key)
	if got, err := store.LoadBrokerCredentials(ctx, alice.ID, AngelOne); err != nil || got != credentials {
		t.Fatal("load the replacement credentials through a new connection pool")
	}
	withToken := credentials
	withToken.AccessToken, withToken.BrowserID, withToken.ExpiresAt = "fictional-access-token", "fictional-browser", time.Now().Add(time.Hour).Unix()
	if err := store.CompareAndSwapBrokerCredentials(ctx, alice.ID, AngelOne, credentials, withToken); err != nil {
		t.Fatal("save the token with its setup")
	}
	if err := store.db.QueryRowContext(ctx, "SELECT encrypted_credentials FROM broker_credentials WHERE user_id = $1", alice.ID).Scan(&after); err != nil ||
		bytes.Contains(after, []byte(withToken.AccessToken)) || bytes.Contains(after, []byte(withToken.BrowserID)) {
		t.Fatal("token and browser data must be encrypted")
	}
	reopened := open(key)
	defer reopened.Close()
	if got, err := reopened.LoadBrokerCredentials(ctx, alice.ID, AngelOne); err != nil || got != withToken {
		t.Fatal("token must load after opening a new pool")
	}
	if err := reopened.CompareAndSwapBrokerCredentials(ctx, alice.ID, AngelOne, credentials, credentials); err != ErrConflict {
		t.Fatal("obsolete state must not replace a saved token")
	}
	if err := reopened.CompareAndSwapBrokerCredentials(ctx, alice.ID, AngelOne, withToken, credentials); err != nil {
		t.Fatal("clear the token while preserving the setup")
	}
	if _, err := store.LoadBrokerCredentials(ctx, bob.ID, AngelOne); err != ErrNotFound {
		t.Fatal("unrelated user must have no saved credentials")
	}
	wrongKey := open(bytes.Repeat([]byte{8}, 32))
	defer wrongKey.Close()
	if _, err := wrongKey.LoadBrokerCredentials(ctx, alice.ID, AngelOne); err != ErrCredentials {
		t.Fatal("wrong encryption key must fail closed")
	}
	_, err = store.db.ExecContext(ctx, `
		INSERT INTO broker_credentials (user_id, broker, encrypted_credentials)
		SELECT $1, broker, encrypted_credentials FROM broker_credentials WHERE user_id = $2
	`, bob.ID, alice.ID)
	if err != nil {
		t.Fatal("copy synthetic ciphertext to test binding")
	}
	if _, err := store.LoadBrokerCredentials(ctx, bob.ID, AngelOne); err != ErrCredentials {
		t.Fatal("ciphertext copied from another user must fail to decrypt")
	}
	if _, err := store.db.ExecContext(ctx, `
		UPDATE broker_credentials
		SET encrypted_credentials = set_byte(encrypted_credentials, 0, get_byte(encrypted_credentials, 0) # 1)
		WHERE user_id = $1 AND broker = $2
	`, alice.ID, AngelOne); err != nil {
		t.Fatal("modify synthetic ciphertext")
	}
	if _, err := store.LoadBrokerCredentials(ctx, alice.ID, AngelOne); err != ErrCredentials {
		t.Fatal("modified ciphertext must fail to decrypt")
	}
	if err := store.DeleteBrokerCredentials(ctx, alice.ID, AngelOne); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadBrokerCredentials(ctx, alice.ID, AngelOne); err != ErrNotFound {
		t.Fatal("deleted credentials must be absent")
	}
	if _, err := store.db.ExecContext(ctx, "DELETE FROM users WHERE id = $1", bob.ID); err != nil {
		t.Fatal("delete synthetic user")
	}
	if _, err := store.LoadBrokerCredentials(ctx, bob.ID, AngelOne); err != ErrNotFound {
		t.Fatal("deleting a user must remove their broker credentials")
	}
}
