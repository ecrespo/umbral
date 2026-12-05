package domain

import (
	"math"
	"sort"
)

// PassAtK computes the unbiased pass@k estimator from Codex / tau-bench:
//
//	pass@k = 1 - C(n-c, k) / C(n, k)
//
// where n is total attempts, c is passing attempts, and k <= n.
func PassAtK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || c <= 0 {
		return 0
	}
	if k > n {
		k = n
	}
	if n-c < k {
		return 1.0
	}
	// Product_{i=0}^{k-1} (n - c - i) / (n - i) avoids factorial overflow.
	failProb := 1.0
	for i := range k {
		failProb *= float64(n-c-i) / float64(n-i)
	}
	return clamp01(1.0 - failProb)
}

// PassPowK computes pass^k = (c / n)^k, measuring reliability across k consecutive runs.
func PassPowK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || c <= 0 {
		return 0
	}
	if c >= n {
		return 1.0
	}
	return clamp01(math.Pow(float64(c)/float64(n), float64(k)))
}

// AggregateRun computes pass_rate, mean pass@k, mean pass^k, and total cost across results.
func AggregateRun(results []Result, k int) (passRate, passAtK, passPowK float64, totalCost int64) {
	if len(results) == 0 {
		return 0, 0, 0, 0
	}
	if k <= 0 {
		k = 1
	}
	type counts struct{ n, c int }
	byCase := make(map[string]*counts)
	var totalPassed int
	for _, r := range results {
		totalCost += r.CostMicroUSD
		if r.Passed {
			totalPassed++
		}
		cnt := byCase[r.CaseID]
		if cnt == nil {
			cnt = &counts{}
			byCase[r.CaseID] = cnt
		}
		cnt.n++
		if r.Passed {
			cnt.c++
		}
	}
	passRate = float64(totalPassed) / float64(len(results))
	var sumAt, sumPow float64
	for _, cnt := range byCase {
		sumAt += PassAtK(cnt.n, cnt.c, k)
		sumPow += PassPowK(cnt.n, cnt.c, k)
	}
	caseCount := float64(len(byCase))
	return passRate, sumAt / caseCount, sumPow / caseCount, totalCost
}

// CompareRuns produces a per-case regression comparison between baseline and candidate.
func CompareRuns(baseline, candidate RunDetail) Comparison {
	cmp := Comparison{
		BaselineID:     baseline.Run.ID,
		CandidateID:    candidate.Run.ID,
		PassRateDelta:  candidate.Run.PassRate - baseline.Run.PassRate,
		PassAtKDelta:   candidate.Run.PassAtK - baseline.Run.PassAtK,
		PassPowKDelta:  candidate.Run.PassPowK - baseline.Run.PassPowK,
		CostDeltaMicro: candidate.Run.TotalCostMicroUSD - baseline.Run.TotalCostMicroUSD,
	}

	type agg struct {
		name      string
		passed    bool
		scoreSum  float64
		attempts  int
		passCount int
	}
	summarize := func(rs []Result) map[string]*agg {
		m := make(map[string]*agg)
		for _, r := range rs {
			a := m[r.CaseID]
			if a == nil {
				a = &agg{name: r.CaseName}
				m[r.CaseID] = a
			}
			a.attempts++
			a.scoreSum += r.Score
			if r.Passed {
				a.passCount++
			}
			a.passed = a.passCount == a.attempts
		}
		return m
	}

	bMap := summarize(baseline.Results)
	cMap := summarize(candidate.Results)

	ids := make([]string, 0, len(bMap)+len(cMap))
	seen := make(map[string]bool)
	for id := range bMap {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range cMap {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	cmp.CaseDiffs = make([]CaseDiff, 0, len(ids))
	for _, id := range ids {
		b := bMap[id]
		c := cMap[id]
		var bPassed, cPassed bool
		var bScore, cScore float64
		name := id
		if b != nil {
			bPassed = b.passed
			bScore = b.scoreSum / float64(b.attempts)
			if b.name != "" {
				name = b.name
			}
		}
		if c != nil {
			cPassed = c.passed
			cScore = c.scoreSum / float64(c.attempts)
			if c.name != "" {
				name = c.name
			}
		}
		status := "unchanged"
		switch {
		case !bPassed && cPassed:
			status = "improved"
			cmp.Improved++
		case bPassed && !cPassed:
			status = "regressed"
			cmp.Regressed++
			cmp.HasRegression = true
		default:
			cmp.Unchanged++
		}
		cmp.CaseDiffs = append(cmp.CaseDiffs, CaseDiff{
			CaseID:         id,
			CaseName:       name,
			BaselinePassed: bPassed,
			CurrentPassed:  cPassed,
			BaselineScore:  bScore,
			CurrentScore:   cScore,
			Status:         status,
		})
	}
	if cmp.PassRateDelta < -1e-9 {
		cmp.HasRegression = true
	}
	return cmp
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
