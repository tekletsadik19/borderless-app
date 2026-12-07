package wire

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/borderless/backend/services/chat/internal/chat"
)

// What goes over the socket is the same shape as ListMessages returns, and
// carries no file hash or other internal field.
func TestJSON_LiveDeliveryShape(t *testing.T) {
	b, err := JSON(chat.Message{ID: "m1", ThreadID: "t1", Seq: 7, SenderID: "amira", Kind: chat.Text, Body: "selam", CreatedAt: time.Unix(100, 0)})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["messageId"] != "m1" || got["text"] != "selam" || got["kind"] != "MESSAGE_KIND_TEXT" {
		t.Fatalf("%s", b)
	}
	photo, _ := JSON(chat.Message{ID: "m2", Kind: chat.BillPhoto, Body: "sha256-of-file", MediaID: "x"})
	var p map[string]any
	_ = json.Unmarshal(photo, &p)
	if _, leaked := p["text"]; leaked {
		t.Fatalf("file hash leaked: %s", photo)
	}
}
