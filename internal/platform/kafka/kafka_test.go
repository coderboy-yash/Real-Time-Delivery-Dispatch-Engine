package kafka

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// PartitionFor must agree with where the producer really puts a record —
// dispatch ownership depends on it. Checked against a real broker.
func TestPartitionForMatchesRealProducer(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker; skipped with -short")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	ctr, err := testcontainers.Run(ctx, "apache/kafka:4.1.0",
		testcontainers.WithExposedPorts("9092/tcp"),
		testcontainers.WithHostConfigModifier(func(hc *container.HostConfig) {
			hc.PortBindings = network.PortMap{network.MustParsePort("9092/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: strconv.Itoa(port)}}}
		}),
		testcontainers.WithEnv(map[string]string{
			"KAFKA_NODE_ID": "1", "KAFKA_PROCESS_ROLES": "broker,controller",
			"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@localhost:9093",
			"KAFKA_LISTENERS":                                "PLAINTEXT://:9092,CONTROLLER://:9093",
			"KAFKA_ADVERTISED_LISTENERS":                     fmt.Sprintf("PLAINTEXT://localhost:%d", port),
			"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT",
			"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
			"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
			"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
			"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
		}),
		testcontainers.WithWaitStrategy(wait.ForLog("Kafka Server started").WithStartupTimeout(2*time.Minute)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatal(err)
	}
	brokers := []string{fmt.Sprintf("localhost:%d", port)}

	admin, _ := kgo.NewClient(kgo.SeedBrokers(brokers...))
	defer admin.Close()
	if _, err := kadm.NewClient(admin).CreateTopic(ctx, JobEventsPartitions, 1, nil, TopicJobEvents); err != nil {
		t.Fatal(err)
	}

	producer, err := NewProducer(brokers) // same settings as production
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()

	for i := 0; i < 200; i++ {
		key := fmt.Sprintf("8661892%02dffffff-%d", i%97, i)
		res := producer.ProduceSync(ctx, &kgo.Record{Topic: TopicJobEvents, Key: []byte(key), Value: []byte("x")})
		if err := res.FirstErr(); err != nil {
			t.Fatal(err)
		}
		got := res[0].Record.Partition
		if want := PartitionFor(TopicJobEvents, key, JobEventsPartitions); got != want {
			t.Fatalf("key %q: producer used partition %d, PartitionFor says %d", key, got, want)
		}
	}
}
