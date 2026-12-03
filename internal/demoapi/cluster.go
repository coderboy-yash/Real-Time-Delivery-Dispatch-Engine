package demoapi

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/valkey-io/valkey-go"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/dispatch"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/platform/kafka"
)

// ClusterView is the dispatch cluster as the console shows it.
type ClusterView struct {
	Instances []InstanceView          `json:"instances"`
	Zones     []ZoneView              `json:"zones"`
	Events    []dispatch.ClusterEvent `json:"events"`
}

// InstanceView is one dispatch instance.
type InstanceView struct {
	ID         string          `json:"id"`
	PID        int             `json:"pid"`
	Status     string          `json:"status"` // running | paused | down
	Partitions []int32         `json:"partitions"`
	Epochs     map[int32]int64 `json:"epochs"`
	OpenJobs   int             `json:"openJobs"`
	LastSeenMs int64           `json:"lastSeenMsAgo"`
}

// ZoneView is one hexagonal zone of the city and who owns it.
type ZoneView struct {
	ID        string       `json:"id"`
	Partition int32        `json:"partition"`
	Owner     string       `json:"owner"` // instance ID, "" if nobody (yet)
	Ring      [][2]float64 `json:"ring"`  // [lng, lat] corners, closed
}

// Cluster reads the dispatch registry and drives the failure demos.
type Cluster struct {
	client valkey.Client
	zones  []ZoneView // static geometry, computed once
}

// NewCluster precomputes the city's zones.
func NewCluster(client valkey.Client) (*Cluster, error) {
	regions, err := geo.RegionsIn(geo.Bengaluru)
	if err != nil {
		return nil, err
	}
	zones := make([]ZoneView, 0, len(regions))
	for _, r := range regions {
		corners, err := geo.RegionBoundary(r)
		if err != nil {
			return nil, err
		}
		ring := make([][2]float64, 0, len(corners)+1)
		for _, c := range corners {
			ring = append(ring, [2]float64{round5(c.Lng), round5(c.Lat)})
		}
		ring = append(ring, ring[0])
		zones = append(zones, ZoneView{
			ID:        string(r),
			Partition: kafka.PartitionFor(kafka.TopicJobEvents, string(r), kafka.JobEventsPartitions),
			Ring:      ring,
		})
	}
	return &Cluster{client: client, zones: zones}, nil
}

// View returns the current state of the cluster.
func (c *Cluster) View(ctx context.Context) (ClusterView, error) {
	instances, err := dispatch.ReadInstances(ctx, c.client)
	if err != nil {
		return ClusterView{}, err
	}
	events, err := dispatch.ReadEvents(ctx, c.client, 40)
	if err != nil {
		return ClusterView{}, err
	}

	now := time.Now().UnixMilli()
	views := make([]InstanceView, 0, len(instances))
	owner := map[int32]string{} // partition -> live owner with the highest epoch
	ownerEpoch := map[int32]int64{}
	for _, in := range instances {
		v := InstanceView{
			ID: in.ID, PID: in.PID, Status: processStatus(in.PID), Epochs: in.Partitions,
			OpenJobs: in.OpenJobs, LastSeenMs: now - in.LastSeen,
		}
		for p, epoch := range in.Partitions {
			v.Partitions = append(v.Partitions, p)
			if v.Status != "down" && epoch > ownerEpoch[p] {
				owner[p], ownerEpoch[p] = in.ID, epoch
			}
		}
		sort.Slice(v.Partitions, func(i, j int) bool { return v.Partitions[i] < v.Partitions[j] })
		views = append(views, v)
	}

	zones := make([]ZoneView, len(c.zones))
	for i, z := range c.zones {
		z.Owner = owner[z.Partition]
		zones[i] = z
	}
	return ClusterView{Instances: views, Zones: zones, Events: events}, nil
}

// Signal runs a failure demo on a dispatch instance: kill (SIGKILL, like a
// crash), pause (SIGSTOP, like a long GC pause or a frozen VM) or resume.
//
// Safety: only a PID registered by a dispatch instance, and only if that
// process really is bin/dispatch — never an arbitrary process.
func (c *Cluster) Signal(ctx context.Context, id, action string) error {
	sig, ok := map[string]syscall.Signal{"kill": syscall.SIGKILL, "pause": syscall.SIGSTOP, "resume": syscall.SIGCONT}[action]
	if !ok {
		return fmt.Errorf("unknown action %q", action)
	}
	instances, err := dispatch.ReadInstances(ctx, c.client)
	if err != nil {
		return err
	}
	for _, in := range instances {
		if in.ID != id {
			continue
		}
		if !isDispatchProcess(in.PID) {
			return fmt.Errorf("%s (pid %d) is not running", id, in.PID)
		}
		return syscall.Kill(in.PID, sig)
	}
	return errors.New("no such dispatch instance")
}

// processStatus reads the real process state: T = stopped (paused).
func processStatus(pid int) string {
	if !isDispatchProcess(pid) {
		return "down"
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "T") {
		return "paused"
	}
	return "running"
}

func isDispatchProcess(pid int) bool {
	if pid <= 1 {
		return false
	}
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && strings.Contains(string(out), "bin/dispatch")
}
