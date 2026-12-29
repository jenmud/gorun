//go:build !js

package gorun

import (
	"log"
	"os"
	"sync"

	natsCore "github.com/nats-io/nats.go"

	"github.com/jenmud/gorun/internal/nats"
)

// publisher is the NATS connection events are published on, once StartNATS has connected.
var (
	publisher *natsCore.Conn
	startNATS sync.Once
)

// StartNATS connects to NATS so that runs publish their events (see docs/integrations.md). It
// connects once, however often it is called. NATS is optional: when it can't be reached, or
// GORUN_SKIP_NATS is set, runs carry on without publishing.
func StartNATS() {
	if os.Getenv("GORUN_SKIP_NATS") != "" {
		return
	}
	startNATS.Do(func() {
		conn, err := nats.NewClient()
		if err != nil {
			log.Printf("gorun: NATS publisher disabled: %v", err)
			return
		}
		publisher = conn
		log.Printf("gorun: NATS publisher connected")
	})
}

// publish sends an event, as JSON, to NATS.
func publish(data []byte) {
	_ = publisher.Publish(nats.Topic(), data)
	_ = publisher.Flush()
}

// publishing reports whether there is a NATS connection to publish on.
func publishing() bool { return publisher != nil }
