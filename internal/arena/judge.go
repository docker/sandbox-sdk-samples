package arena

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Judge ranks the lanes of a finished race. Commentary is streamed to say while it judges.
type Judge interface {
	Name() string
	Judge(ctx context.Context, brief Brief, say func(string)) (Verdict, error)
}

// Brief is everything a judge knows about a race.
type Brief struct {
	Task    string
	Verify  string
	Repo    string
	Entries []Entry
}

// Entry is one lane as the judge sees it.
type Entry struct {
	LaneID   string
	Agent    string
	Model    string
	Phase    Phase
	Error    string
	Summary  string
	Duration time.Duration
	Stats    Stats
	Verify   *VerifyResult
	Diff     *DiffSummary
	Patch    string
}

func (e Entry) changed() bool { return e.Diff != nil && len(e.Diff.Files) > 0 }

// Verdict is a judge's ranking of a race.
type Verdict struct {
	Judge    string  `json:"judge"`
	WinnerID string  `json:"winnerId"`
	Summary  string  `json:"summary"`
	Scores   []Score `json:"scores"`
}

// Score is a judge's assessment of one lane.
type Score struct {
	LaneID     string `json:"laneId"`
	Points     int    `json:"points"`
	Rank       int    `json:"rank"`
	Headline   string `json:"headline"`
	Strengths  string `json:"strengths"`
	Weaknesses string `json:"weaknesses"`
}

func (v Verdict) scoreOf(laneID string) (Score, bool) {
	for _, s := range v.Scores {
		if s.LaneID == laneID {
			return s, true
		}
	}
	return Score{}, false
}

// rank orders the scores by points and names the winner. Ties go to the entry listed first.
func (v *Verdict) rank() {
	sort.SliceStable(v.Scores, func(i, j int) bool { return v.Scores[i].Points > v.Scores[j].Points })
	for i := range v.Scores {
		v.Scores[i].Rank = i + 1
	}
	if len(v.Scores) > 0 {
		v.WinnerID = v.Scores[0].LaneID
	}
}

// HeuristicJudge scores lanes from facts alone: whether verification passed, whether anything
// changed, whether the agent finished, and how fast it was. It needs no model.
type HeuristicJudge struct{}

func (HeuristicJudge) Name() string { return "Scorekeeper (heuristic)" }

func (HeuristicJudge) Judge(_ context.Context, b Brief, say func(string)) (Verdict, error) {
	fastest, slowest := durationRange(b.Entries)
	v := Verdict{Judge: HeuristicJudge{}.Name()}
	for _, e := range b.Entries {
		s := Score{LaneID: e.LaneID}
		var good, bad []string
		switch {
		case e.Verify == nil:
			s.Points += 30
		case e.Verify.Passed:
			s.Points += 55
			good = append(good, "verification passed")
		default:
			s.Points += 10
			bad = append(bad, fmt.Sprintf("verification failed (exit %d)", e.Verify.ExitCode))
		}
		if e.changed() {
			s.Points += 20
			good = append(good, fmt.Sprintf("%d files, +%d/-%d", len(e.Diff.Files), e.Diff.Added, e.Diff.Removed))
		} else {
			bad = append(bad, "no changes")
		}
		if e.Phase == PhaseDone {
			s.Points += 10
		} else {
			bad = append(bad, "did not finish cleanly")
		}
		if e.changed() && e.Duration > 0 && slowest > fastest {
			s.Points += int(15 * float64(slowest-e.Duration) / float64(slowest-fastest))
		} else if e.changed() && e.Duration > 0 {
			s.Points += 15
		}
		s.Points -= min(10, e.Stats.FailedSteps)
		s.Points = max(0, min(100, s.Points))
		s.Headline = fmt.Sprintf("%s in %s", e.Agent, e.Duration.Round(time.Second))
		s.Strengths, s.Weaknesses = strings.Join(good, "; "), strings.Join(bad, "; ")
		v.Scores = append(v.Scores, s)
		say(fmt.Sprintf("**%s** — %d points. %s\n\n", e.Agent, s.Points, strings.Join(append(good, bad...), ", ")))
	}
	v.rank()
	if len(v.Scores) > 0 {
		v.Summary = fmt.Sprintf("%s takes it on the numbers.", entryName(b, v.WinnerID))
	}
	return v, nil
}

func durationRange(entries []Entry) (fastest, slowest time.Duration) {
	for _, e := range entries {
		if e.Duration <= 0 || !e.changed() {
			continue
		}
		if fastest == 0 || e.Duration < fastest {
			fastest = e.Duration
		}
		slowest = max(slowest, e.Duration)
	}
	return fastest, slowest
}

func entryName(b Brief, laneID string) string {
	for _, e := range b.Entries {
		if e.LaneID == laneID {
			return e.Agent
		}
	}
	return laneID
}

// FallbackJudge asks Primary and, when it fails, Secondary, saying why it switched.
type FallbackJudge struct {
	Primary, Secondary Judge
}

func (f FallbackJudge) Name() string { return f.Primary.Name() }

func (f FallbackJudge) Judge(ctx context.Context, b Brief, say func(string)) (Verdict, error) {
	v, err := f.Primary.Judge(ctx, b, say)
	if err == nil || ctx.Err() != nil {
		return v, err
	}
	say(fmt.Sprintf("\n\n_%s could not judge (%s); %s steps in._\n\n", f.Primary.Name(), describeError(err), f.Secondary.Name()))
	return f.Secondary.Judge(ctx, b, say)
}
