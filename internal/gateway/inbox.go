package gateway

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/valkey-io/valkey-go"
	"google.golang.org/protobuf/proto"

	riderv1 "github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/gen/go/rider/v1"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
)

// Inboxes routes messages for riders (offers, offer results) to the stream
// of each rider connected to THIS gateway instance.
type Inboxes struct {
	mu    sync.Mutex
	boxes map[string]chan *riderv1.ConnectResponse
}

// NewInboxes returns an empty registry.
func NewInboxes() *Inboxes {
	return &Inboxes{boxes: make(map[string]chan *riderv1.ConnectResponse)}
}

// Register gives a connected rider an inbox. A newer connection for the same
// rider replaces an older one (e.g. the app reconnected).
func (in *Inboxes) Register(riderID string) chan *riderv1.ConnectResponse {
	box := make(chan *riderv1.ConnectResponse, 8)
	in.mu.Lock()
	in.boxes[riderID] = box
	in.mu.Unlock()
	return box
}

// Unregister removes the inbox, but only if it is still this connection's
// (a reconnect may already have replaced it).
func (in *Inboxes) Unregister(riderID string, box chan *riderv1.ConnectResponse) {
	in.mu.Lock()
	if in.boxes[riderID] == box {
		delete(in.boxes, riderID)
	}
	in.mu.Unlock()
}

// Deliver hands msg to the rider's stream if they are connected here. It
// never blocks: if the rider isn't here (another gateway has them) or their
// inbox is full, the message is dropped — an unanswered offer expires and
// goes to the next rider.
func (in *Inboxes) Deliver(riderID string, msg *riderv1.ConnectResponse) bool {
	in.mu.Lock()
	box, ok := in.boxes[riderID]
	in.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case box <- msg:
		return true
	default:
		return false
	}
}

// Subscribe listens to every rider's inbox channel in Valkey and delivers
// messages to locally connected riders. It resubscribes if the connection
// drops, until ctx is cancelled.
func (in *Inboxes) Subscribe(ctx context.Context, client valkey.Client, log *slog.Logger) error {
	for {
		err := client.Receive(ctx, client.B().Psubscribe().Pattern(dispatch.InboxPattern).Build(),
			func(m valkey.PubSubMessage) {
				var msg riderv1.ConnectResponse
				if err := proto.Unmarshal([]byte(m.Message), &msg); err != nil {
					log.Warn("bad inbox message", "channel", m.Channel, "error", err)
					return
				}
				in.Deliver(dispatch.RiderIDFromChannel(m.Channel), &msg)
			})
		if ctx.Err() != nil {
			return nil
		}
		log.Warn("inbox subscription lost, resubscribing", "error", err)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}
