package redisc

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// Message is one a Pub/Sub listener heard.
type Message struct {
	Seq     int64  `json:"seq"`
	At      int64  `json:"at"` // unix ms
	Channel string `json:"channel"`
	Pattern string `json:"pattern,omitempty"` // the pattern it matched (PSUBSCRIBE)
	Message string `json:"message"`
	Bin     bool   `json:"bin,omitempty"` // Message is escaped
}

// keepMessages is the most a listener keeps for the UI to pick up.
const keepMessages = 5000

// Sub listens to channels and patterns on a connection of its own.
type Sub struct {
	c    *conn
	mu   sync.Mutex
	msgs []Message
	seq  int64
	err  string
	done bool
}

// Subscribe starts listening to channels (SUBSCRIBE) and patterns
// (PSUBSCRIBE); Close stops.
func (cl *Client) Subscribe(ctx context.Context, channels, patterns []string) (*Sub, error) {
	if len(channels)+len(patterns) == 0 {
		return nil, errors.New("name a channel or a pattern to listen to")
	}
	c, err := dial(ctx, cl.spec)
	if err != nil {
		return nil, err
	}
	if len(channels) > 0 {
		writeCmd(c.w, append([]string{"SUBSCRIBE"}, channels...))
	}
	if len(patterns) > 0 {
		writeCmd(c.w, append([]string{"PSUBSCRIBE"}, patterns...))
	}
	_ = c.nc.SetDeadline(time.Now().Add(15 * time.Second))
	err = c.w.Flush()
	if err == nil { // the first reply says whether the server took it (an ACL can refuse channels)
		_, err = checked(readValue(c.r))
	}
	if err != nil {
		c.nc.Close()
		return nil, err
	}
	_ = c.nc.SetDeadline(time.Time{})
	s := &Sub{c: c}
	go s.listen()
	return s, nil
}

func (s *Sub) listen() {
	for {
		v, err := readValue(s.c.r)
		s.mu.Lock()
		if err != nil {
			if !s.done {
				s.err, s.done = err.Error(), true
			}
			s.mu.Unlock()
			return
		}
		if m, ok := message(v); ok {
			s.seq++
			m.Seq = s.seq
			s.msgs = append(s.msgs, m)
			if len(s.msgs) > keepMessages {
				s.msgs = append([]Message(nil), s.msgs[len(s.msgs)-keepMessages/2:]...)
			}
		} else if v.Kind == KErr {
			s.err = v.Str
		}
		s.mu.Unlock()
	}
}

// message reads a published message out of a reply (not a subscription's confirmation).
func message(v Value) (Message, bool) {
	a := v.Arr
	if v.Kind != KArr || len(a) < 3 {
		return Message{}, false
	}
	m := Message{At: time.Now().UnixMilli()}
	switch strings.ToLower(a[0].Str) {
	case "message":
		m.Channel, m.Message = a[1].Str, a[2].Str
	case "pmessage":
		if len(a) < 4 {
			return Message{}, false
		}
		m.Pattern, m.Channel, m.Message = a[1].Str, a[2].Str, a[3].Str
	default:
		return Message{}, false
	}
	m.Channel, _ = Shown(m.Channel)
	m.Message, m.Bin = Shown(m.Message)
	return m, true
}

// Since is what it heard after seq (oldest first), why it stopped (or a
// channel it was refused), and whether it stopped listening.
func (s *Sub) Since(seq int64) ([]Message, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := len(s.msgs)
	for i > 0 && s.msgs[i-1].Seq > seq {
		i--
	}
	return append([]Message(nil), s.msgs[i:]...), s.err, s.done
}

// Close stops listening.
func (s *Sub) Close() {
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
	_ = s.c.nc.Close()
}
