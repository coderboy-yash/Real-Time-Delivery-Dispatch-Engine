// Package matching assigns jobs to riders.
//
// Two strategies over the same cost matrix (cost[job][rider] = the rider's
// road travel time to the job's pickup, or Forbidden):
//
//   - Greedy: jobs in arrival order, each takes its fastest free rider. What
//     most simple dispatchers do, and what Phase 2 did.
//   - Optimal (Hungarian algorithm): the assignment with the lowest TOTAL
//     pickup time over the whole batch.
//
// Greedy is locally right and globally wrong: an early job can take a rider
// that a later job needed far more, leaving the later job with someone 20
// minutes away. Batching a couple of seconds of jobs and solving them
// together avoids that. See docs/decisions/0008.
package matching

import (
	"math"
)

// Forbidden marks a job-rider pair that may not be matched (rider outside
// the job's search area, or no road route).
var Forbidden = math.Inf(1)

// Unassigned in a result means the job got no rider.
const Unassigned = -1

// bigM stands in for Forbidden inside the algorithm: larger than any real
// total, so the solver always prefers real pairs, but finite so the
// arithmetic stays exact.
const bigM = 1e12

// Optimal returns, for each job (row), the rider (column) it gets, such
// that the total cost of the matched pairs is as small as possible.
// Jobs that can only be matched through Forbidden pairs get Unassigned.
// Works for any shape: more jobs than riders, or more riders than jobs.
//
// Classic O(n²m) Hungarian algorithm with dual potentials (u, v): for each
// job in turn it grows a shortest augmenting path over "reduced costs"
// cost - u - v, then flips the path. Potentials keep reduced costs
// non-negative, so each step is a Dijkstra-like scan.
func Optimal(cost [][]float64) []int {
	jobs := len(cost)
	if jobs == 0 {
		return nil
	}
	riders := len(cost[0])
	if riders == 0 {
		return filled(jobs, Unassigned)
	}

	// The algorithm needs rows <= columns. With more jobs than riders,
	// solve the transposed problem (riders choosing jobs) and invert.
	if jobs > riders {
		byRider := Optimal(transpose(cost))
		out := filled(jobs, Unassigned)
		for r, j := range byRider {
			if j != Unassigned {
				out[j] = r
			}
		}
		return out
	}

	n, m := jobs, riders
	a := func(i, j int) float64 { // 1-indexed, Forbidden -> bigM
		c := cost[i-1][j-1]
		if math.IsInf(c, 1) || math.IsNaN(c) {
			return bigM
		}
		return c
	}

	u := make([]float64, n+1) // potential per job
	v := make([]float64, m+1) // potential per rider
	p := make([]int, m+1)     // p[j] = job matched to rider j (0 = none)
	way := make([]int, m+1)   // previous rider on the augmenting path
	minv := make([]float64, m+1)
	used := make([]bool, m+1)

	for i := 1; i <= n; i++ {
		p[0] = i
		j0 := 0
		for j := range minv {
			minv[j] = math.Inf(1)
			used[j] = false
		}
		for {
			used[j0] = true
			i0, delta, j1 := p[j0], math.Inf(1), 0
			for j := 1; j <= m; j++ {
				if used[j] {
					continue
				}
				if cur := a(i0, j) - u[i0] - v[j]; cur < minv[j] {
					minv[j], way[j] = cur, j0
				}
				if minv[j] < delta {
					delta, j1 = minv[j], j
				}
			}
			for j := 0; j <= m; j++ {
				if used[j] {
					u[p[j]] += delta
					v[j] -= delta
				} else {
					minv[j] -= delta
				}
			}
			j0 = j1
			if p[j0] == 0 {
				break
			}
		}
		for j0 != 0 { // flip the augmenting path
			j1 := way[j0]
			p[j0] = p[j1]
			j0 = j1
		}
	}

	out := filled(n, Unassigned)
	for j := 1; j <= m; j++ {
		if i := p[j]; i != 0 && a(i, j) < bigM {
			out[i-1] = j - 1
		}
	}
	return out
}

// Greedy assigns jobs in the given order (arrival order), each to its
// cheapest rider not yet taken. Forbidden pairs are never used.
func Greedy(cost [][]float64, order []int) []int {
	out := filled(len(cost), Unassigned)
	if len(cost) == 0 {
		return out
	}
	taken := make([]bool, len(cost[0]))
	for _, i := range order {
		best, bestCost := Unassigned, math.Inf(1)
		for j, c := range cost[i] {
			if !taken[j] && c < bestCost {
				best, bestCost = j, c
			}
		}
		if best != Unassigned {
			out[i] = best
			taken[best] = true
		}
	}
	return out
}

// Total returns the summed cost of an assignment and how many jobs it
// matched.
func Total(cost [][]float64, assign []int) (sum float64, matched int) {
	for i, j := range assign {
		if j != Unassigned {
			sum += cost[i][j]
			matched++
		}
	}
	return sum, matched
}

func transpose(c [][]float64) [][]float64 {
	t := make([][]float64, len(c[0]))
	for j := range t {
		t[j] = make([]float64, len(c))
		for i := range c {
			t[j][i] = c[i][j]
		}
	}
	return t
}

func filled(n, v int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = v
	}
	return out
}
