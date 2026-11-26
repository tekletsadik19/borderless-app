package outbox

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

// eventNamespace scopes DeterministicID so its UUIDs never collide with
// IDs minted elsewhere from the same strings.
var eventNamespace = uuid.MustParse("6f1f3a0e-3b7a-4c55-9d0e-0b5d2f9c7a11")

// DeterministicID derives a stable event ID (UUIDv5) from the parts that
// identify one logical event, e.g. DeterministicID("transfer", id,
// "STATUS_COMPLETED"). A retried write then inserts the same ID, which
// the outbox ignores, and consumers see the event once.
func DeterministicID(parts ...string) string {
	return uuid.NewSHA1(eventNamespace, []byte(strings.Join(parts, "\x1f"))).String()
}

// HeaderSimulated marks events whose money movement went through a
// simulated partner adapter, so no consumer mistakes demo traffic for
// real money (architecture: "demo builds cannot move real money").
const HeaderSimulated = "simulated"

// NewEvent builds an outbox event from a proto message in
// proto/borderless/events/v1. EventType is the message's full name
// (e.g. "borderless.events.v1.TransferStatusChanged"), which is what a
// consumer switches on to decode the payload.
//
// id must be stable across retries of the same logical event (derive it
// with DeterministicID) when the write that records it may be repeated.
func NewEvent(id, aggregateType, aggregateID string, msg proto.Message, simulated bool) (Event, error) {
	payload, err := proto.Marshal(msg)
	if err != nil {
		return Event{}, fmt.Errorf("outbox: marshal %T: %w", msg, err)
	}
	headers := map[string]string{}
	if simulated {
		headers[HeaderSimulated] = "true"
	}
	return Event{
		ID:            id,
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:     string(msg.ProtoReflect().Descriptor().FullName()),
		Payload:       payload,
		Headers:       headers,
	}, nil
}
