package outbox

import (
	"context"
	"fmt"
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Header names every published record carries, in addition to the
// event's own Headers.
const (
	HeaderEventID       = "event_id"
	HeaderEventType     = "event_type"
	HeaderAggregateType = "aggregate_type"
)

// TopicFor names the topic an aggregate type's events go to:
// "borderless.<aggregate_type>.v1". One topic per aggregate keeps every
// event of an aggregate on one partition, in order.
func TopicFor(aggregateType string) string {
	return "borderless." + strings.ReplaceAll(aggregateType, "_", "-") + ".v1"
}

// KafkaPublisher publishes outbox batches with franz-go. The client is
// idempotent by default (no duplicates from producer retries), and
// RequiredAcks(AllISRAcks) is enforced so Publish returns only once the
// batch is durable.
type KafkaPublisher struct {
	Client *kgo.Client
	// Topic overrides TopicFor when set.
	Topic func(Event) string
}

// NewKafkaPublisher connects to brokers (comma-separated host:port).
func NewKafkaPublisher(brokers string, opts ...kgo.Opt) (*KafkaPublisher, error) {
	base := []kgo.Opt{
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchCompression(kgo.ZstdCompression(), kgo.NoCompression()),
		kgo.AllowAutoTopicCreation(),
	}
	c, err := kgo.NewClient(append(base, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("outbox: kafka client: %w", err)
	}
	return &KafkaPublisher{Client: c}, nil
}

// Publish implements Publisher.
func (p *KafkaPublisher) Publish(ctx context.Context, events []Event) error {
	records := make([]*kgo.Record, len(events))
	for i, e := range events {
		records[i] = Record(e, p.topic(e))
	}
	if err := p.Client.ProduceSync(ctx, records...).FirstErr(); err != nil {
		return fmt.Errorf("outbox: publish: %w", err)
	}
	return nil
}

// Close flushes and closes the client.
func (p *KafkaPublisher) Close() { p.Client.Close() }

func (p *KafkaPublisher) topic(e Event) string {
	if p.Topic != nil {
		return p.Topic(e)
	}
	return TopicFor(e.AggregateType)
}

// Record converts an event to a Kafka record: keyed by aggregate ID,
// with the event's identity and Headers as record headers.
func Record(e Event, topic string) *kgo.Record {
	headers := []kgo.RecordHeader{
		{Key: HeaderEventID, Value: []byte(e.ID)},
		{Key: HeaderEventType, Value: []byte(e.EventType)},
		{Key: HeaderAggregateType, Value: []byte(e.AggregateType)},
	}
	for k, v := range e.Headers {
		headers = append(headers, kgo.RecordHeader{Key: k, Value: []byte(v)})
	}
	return &kgo.Record{
		Topic:   topic,
		Key:     []byte(e.AggregateID),
		Value:   e.Payload,
		Headers: headers,
	}
}
