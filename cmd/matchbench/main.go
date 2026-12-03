// Command matchbench compares greedy and optimal (Hungarian) matching on
// identical inputs with real road travel times from Valhalla.
//
// For each trial it places riders and a batch of jobs at random (seeded, so
// reproducible), asks Valhalla for every rider -> pickup travel time, then
// assigns the batch both ways:
//
//	greedy:  jobs in arrival order, each takes its fastest free rider
//	optimal: lowest total pickup time over the batch (Hungarian)
//
//	go run ./cmd/matchbench -trials 30 -jobs 15 -riders 40
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"time"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/matching"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/valhalla"
)

type scenario struct {
	name string
	area geo.BBox
}

var scenarios = []scenario{
	// Jobs spread over the busy core of the city: they rarely compete.
	{"city-wide", geo.BBox{MinLat: 12.86, MinLng: 77.50, MaxLat: 13.08, MaxLng: 77.74}},
	// Lunch rush around Koramangala (~3.5 x 3.5 km): many jobs, same riders.
	{"hotspot", geo.BBox{MinLat: 12.918, MinLng: 77.605, MaxLat: 12.950, MaxLng: 77.640}},
}

func main() {
	trials := flag.Int("trials", 30, "random scenarios per area")
	nJobs := flag.Int("jobs", 15, "jobs in each batch")
	nRiders := flag.Int("riders", 40, "available riders")
	radius := flag.Float64("radius", 5000, "max straight-line distance rider -> pickup (m), like dispatch's search")
	seed := flag.Uint64("seed", 1, "random seed (same seed = same scenarios)")
	url := flag.String("valhalla", "http://localhost:8012", "Valhalla URL")
	flag.Parse()

	client := valhalla.New(*url, 30*time.Second)
	fmt.Printf("Matching benchmark — %d trials per area, %d jobs per batch, %d riders, search radius %.0f m, seed %d\n\n",
		*trials, *nJobs, *nRiders, *radius, *seed)
	fmt.Println("| Area | Strategy | Avg pickup ETA | 90th pct | Worst | Jobs matched |")
	fmt.Println("|---|---|---|---|---|---|")

	for _, sc := range scenarios {
		var greedyETAs, optimalETAs []float64
		var greedyMatched, optimalMatched, total int
		rng := rand.New(rand.NewPCG(*seed, 99))
		for t := 0; t < *trials; t++ {
			riders := points(rng, *nRiders, sc.area)
			pickups := points(rng, *nJobs, sc.area)
			cost, err := costMatrix(client, riders, pickups, *radius)
			if err != nil {
				fmt.Fprintln(os.Stderr, "valhalla:", err)
				os.Exit(1)
			}
			order := rng.Perm(*nJobs) // arrival order
			g := matching.Greedy(cost, order)
			o := matching.Optimal(cost)
			greedyETAs = append(greedyETAs, etas(cost, g)...)
			optimalETAs = append(optimalETAs, etas(cost, o)...)
			_, gm := matching.Total(cost, g)
			_, om := matching.Total(cost, o)
			greedyMatched += gm
			optimalMatched += om
			total += *nJobs
		}
		row(sc.name, "greedy", greedyETAs, greedyMatched, total)
		row(sc.name, "optimal", optimalETAs, optimalMatched, total)
		g, o := mean(greedyETAs), mean(optimalETAs)
		fmt.Printf("| %s | **improvement** | **%.1f%% lower** | | | |\n", sc.name, 100*(g-o)/g)
	}
}

func costMatrix(client *valhalla.Client, riders, pickups []geo.LatLng, radius float64) ([][]float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	times, err := client.Matrix(ctx, riders, pickups, valhalla.CostingMotorcycle)
	if err != nil {
		return nil, err
	}
	cost := make([][]float64, len(pickups))
	for j := range pickups {
		cost[j] = make([]float64, len(riders))
		for i := range riders {
			t := times[i][j]
			if t == valhalla.Unreachable || geo.DistanceMeters(riders[i], pickups[j]) > radius {
				t = matching.Forbidden
			}
			cost[j][i] = t
		}
	}
	return cost, nil
}

func etas(cost [][]float64, assign []int) []float64 {
	var out []float64
	for j, i := range assign {
		if i != matching.Unassigned {
			out = append(out, cost[j][i])
		}
	}
	return out
}

func row(area, strategy string, etas []float64, matched, total int) {
	s := slices.Clone(etas)
	slices.Sort(s)
	p90 := s[int(math.Ceil(0.9*float64(len(s))))-1]
	fmt.Printf("| %s | %s | %.1f min | %.1f min | %.1f min | %d / %d |\n",
		area, strategy, mean(etas)/60, p90/60, s[len(s)-1]/60, matched, total)
}

func mean(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func points(rng *rand.Rand, n int, b geo.BBox) []geo.LatLng {
	out := make([]geo.LatLng, n)
	for i := range out {
		out[i] = geo.LatLng{
			Lat: b.MinLat + rng.Float64()*(b.MaxLat-b.MinLat),
			Lng: b.MinLng + rng.Float64()*(b.MaxLng-b.MinLng),
		}
	}
	return out
}
