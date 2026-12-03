package matching

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

func TestOptimalKnownExample(t *testing.T) {
	// 3 jobs x 3 riders. Greedy in order 0,1,2: job 0 takes rider 0 (1 min),
	// so job 1 is left with rider 2 (8) and job 2 with rider 1 (8) = 17.
	// Optimal gives job 0 rider 1 (2), job 1 rider 0 (2), job 2 rider 2 (3) = 7.
	cost := [][]float64{
		{1, 2, 8},
		{2, 9, 8},
		{8, 8, 3},
	}
	opt := Optimal(cost)
	if want := []int{1, 0, 2}; fmt.Sprint(opt) != fmt.Sprint(want) {
		t.Fatalf("Optimal = %v, want %v", opt, want)
	}
	optSum, _ := Total(cost, opt)
	greedySum, _ := Total(cost, Greedy(cost, []int{0, 1, 2}))
	if optSum != 7 || greedySum != 17 {
		t.Fatalf("totals: optimal %v (want 7), greedy %v (want 17)", optSum, greedySum)
	}
}

func TestForbiddenPairsAreNeverUsed(t *testing.T) {
	cost := [][]float64{
		{Forbidden, Forbidden}, // job 0 has nobody in range
		{5, Forbidden},
		{Forbidden, 4},
	}
	got := Optimal(cost)
	if got[0] != Unassigned || got[1] != 0 || got[2] != 1 {
		t.Fatalf("Optimal = %v, want [-1 0 1]", got)
	}
}

func TestMoreJobsThanRidersAndViceVersa(t *testing.T) {
	jobsHeavy := [][]float64{{3}, {1}, {2}} // 3 jobs, 1 rider: the cheapest job gets it
	if got := Optimal(jobsHeavy); fmt.Sprint(got) != "[-1 0 -1]" {
		t.Fatalf("3x1: %v", got)
	}
	ridersHeavy := [][]float64{{9, 2, 7, 1}} // 1 job, 4 riders
	if got := Optimal(ridersHeavy); fmt.Sprint(got) != "[3]" {
		t.Fatalf("1x4: %v", got)
	}
	if got := Optimal(nil); got != nil {
		t.Fatalf("empty: %v", got)
	}
}

// Property test: on hundreds of random small problems (including
// rectangular ones and forbidden pairs), Optimal must
//   - match as many jobs as the best possible assignment,
//   - with the minimum total among those,
//   - and never do worse than Greedy.
//
// "Best possible" is found by brute force over all assignments.
func TestOptimalMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 7))
	for trial := 0; trial < 500; trial++ {
		jobs, riders := 1+rng.IntN(6), 1+rng.IntN(6)
		cost := make([][]float64, jobs)
		for i := range cost {
			cost[i] = make([]float64, riders)
			for j := range cost[i] {
				if rng.Float64() < 0.2 {
					cost[i][j] = Forbidden
				} else {
					cost[i][j] = float64(1 + rng.IntN(100))
				}
			}
		}

		bestMatched, bestSum := bruteForce(cost)
		sum, matched := Total(cost, Optimal(cost))
		if matched != bestMatched || sum != bestSum {
			t.Fatalf("trial %d %v:\n optimal matched %d total %v; brute force matched %d total %v",
				trial, cost, matched, sum, bestMatched, bestSum)
		}

		order := rng.Perm(jobs)
		gSum, gMatched := Total(cost, Greedy(cost, order))
		if gMatched > matched || (gMatched == matched && gSum < sum) {
			t.Fatalf("trial %d: greedy beat optimal (%d/%v vs %d/%v)", trial, gMatched, gSum, matched, sum)
		}
	}
}

// bruteForce tries every assignment: maximise matched jobs, then minimise
// total cost.
func bruteForce(cost [][]float64) (matched int, total float64) {
	riders := len(cost[0])
	used := make([]bool, riders)
	bestM, bestT := -1, math.Inf(1)
	var rec func(i, m int, t float64)
	rec = func(i, m int, t float64) {
		if i == len(cost) {
			if m > bestM || (m == bestM && t < bestT) {
				bestM, bestT = m, t
			}
			return
		}
		rec(i+1, m, t) // job i unassigned
		for j := 0; j < riders; j++ {
			if !used[j] && !math.IsInf(cost[i][j], 1) {
				used[j] = true
				rec(i+1, m+1, t+cost[i][j])
				used[j] = false
			}
		}
	}
	rec(0, 0, 0)
	return bestM, bestT
}

func BenchmarkOptimal(b *testing.B) {
	for _, n := range []int{10, 30, 50, 100} {
		b.Run(fmt.Sprintf("%dx%d", n, n*3), func(b *testing.B) {
			rng := rand.New(rand.NewPCG(1, 2))
			cost := make([][]float64, n)
			for i := range cost {
				cost[i] = make([]float64, n*3)
				for j := range cost[i] {
					cost[i][j] = float64(60 + rng.IntN(1200))
				}
			}
			b.ResetTimer()
			for b.Loop() {
				Optimal(cost)
			}
		})
	}
}
