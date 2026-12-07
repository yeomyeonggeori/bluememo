package bluememo_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/yeomyeonggeori/bluememo"
	"github.com/yeomyeonggeori/bluememo/bluememotest"
)

const recordRowCasesPath = "testdata/record-row-eval.json"

type recordRowCase struct {
	ID        string            `json:"id"`
	Kind      bluememo.Relation `json:"kind"`
	Statement string            `json:"statement"`
	Rows      []string          `json:"rows"`
	Sentences []string          `json:"sentences"`
	Target    int               `json:"target"`
}

type recordRowArm struct {
	name       string
	candidates func(recordRowCase) []string
}

var recordRowArms = []recordRowArm{
	{name: "rows", candidates: func(testCase recordRowCase) []string { return testCase.Rows }},
	{name: "sentences", candidates: func(testCase recordRowCase) []string { return testCase.Sentences }},
}

func loadRecordRowCases(t *testing.T) []recordRowCase {
	t.Helper()
	content, errorValue := os.ReadFile(recordRowCasesPath)
	if errorValue != nil {
		t.Fatal(errorValue)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var parsed struct {
		Cases []recordRowCase `json:"cases"`
	}
	if errorValue := decoder.Decode(&parsed); errorValue != nil {
		t.Fatalf("%s does not parse: %v", recordRowCasesPath, errorValue)
	}
	for _, testCase := range parsed.Cases {
		if errorValue := validateRecordRowCase(testCase); errorValue != nil {
			t.Fatalf("case %q: %v", testCase.ID, errorValue)
		}
	}
	return parsed.Cases
}

func validateRecordRowCase(testCase recordRowCase) error {
	if !slices.Contains(judgeExpectedRelations, testCase.Kind) {
		return fmt.Errorf("kind %q is not one of %v", testCase.Kind, judgeExpectedRelations)
	}
	if len(testCase.Rows) != len(testCase.Sentences) || len(testCase.Rows) > bluememo.MostJudgedCandidates {
		return fmt.Errorf("rows and sentences are one list said two ways, at most %d long; got %d and %d", bluememo.MostJudgedCandidates, len(testCase.Rows), len(testCase.Sentences))
	}
	if (testCase.Kind == bluememo.RelationUnrelated) != (testCase.Target == -1) {
		return fmt.Errorf("only an unrelated case has no target, got %s with target %d", testCase.Kind, testCase.Target)
	}
	if testCase.Target >= len(testCase.Rows) {
		return fmt.Errorf("target %d is outside the %d candidates", testCase.Target, len(testCase.Rows))
	}
	return nil
}

type recordRowTally struct {
	sameCases, knownWhenSame, otherCases, knownWhenNot, relationRight int
}

func (tally *recordRowTally) add(testCase recordRowCase, judgement bluememo.Judgement) bool {
	isKnown := judgement.Relation == bluememo.RelationSame && judgement.TargetIndex == testCase.Target
	if testCase.Kind == bluememo.RelationSame {
		tally.sameCases++
		if isKnown {
			tally.knownWhenSame++
		}
	} else {
		tally.otherCases++
		if judgement.Relation == bluememo.RelationSame {
			tally.knownWhenNot++
		}
	}
	isRight := judgement.Relation == testCase.Kind && (testCase.Kind == bluememo.RelationUnrelated || judgement.TargetIndex == testCase.Target)
	if isRight {
		tally.relationRight++
	}
	return isRight
}

func runRecordRowEval(t *testing.T, newChooser func() bluememo.Chooser) string {
	t.Helper()
	cases := loadRecordRowCases(t)
	var summary, detail strings.Builder
	summaryTable := tabwriter.NewWriter(&summary, 0, 0, 2, ' ', 0)
	detailTable := tabwriter.NewWriter(&detail, 0, 0, 2, ' ', 0)
	fmt.Fprintln(summaryTable, "arm\tsame known\tother called same\trelation right")
	fmt.Fprintln(detailTable, "arm\tcase\texpected\tgot\ttarget\tright")
	for _, arm := range recordRowArms {
		judged := make([]judgeCase, len(cases))
		for index, testCase := range cases {
			judged[index] = judgeCase{ID: arm.name + "/" + testCase.ID, Statement: testCase.Statement, Candidates: arm.candidates(testCase)}
		}
		outcomes := runJudgeEval(t, judged, judgeHTTPWorkerCount, newChooser)
		tally := recordRowTally{}
		for index, outcome := range outcomes {
			isRight := tally.add(cases[index], outcome.judgement)
			fmt.Fprintf(detailTable, "%s\t%s\t%s %d\t%s\t%d\t%t\n", arm.name, cases[index].ID, cases[index].Kind, cases[index].Target, outcome.judgement.Relation, outcome.judgement.TargetIndex, isRight)
		}
		fmt.Fprintf(summaryTable, "%s\t%d/%d\t%d/%d\t%d/%d\n", arm.name, tally.knownWhenSame, tally.sameCases, tally.knownWhenNot, tally.otherCases, tally.relationRight, len(cases))
	}
	summaryTable.Flush()
	detailTable.Flush()
	return "\n" + summary.String() + "\n" + detail.String()
}

func TestRecordRowCasesSayEachListTwoWays(t *testing.T) {
	always := func() bluememo.Chooser {
		return bluememotest.ScriptedChooser{Distributions: map[string]map[string]float64{
			bluememo.ImportanceInstruction: {"3": 0.9},
			bluememo.RelationInstruction:   {"1": 0.9},
			bluememo.TargetInstruction:     {"0": 0.9},
		}}
	}
	report := runRecordRowEval(t, always)
	if !strings.Contains(report, "rows") || !strings.Contains(report, "sentences") {
		t.Fatalf("both arms should be scored, got %s", report)
	}
	t.Log("scripted chooser; the numbers check the harness, not any model" + report)
}

func TestRecordRowsAgainstSentencesWithJev(t *testing.T) {
	endpoint, model, apiKey := os.Getenv(judgeJevURLVariable), os.Getenv(judgeJevModelVariable), os.Getenv(judgeJevKeyVariable)
	if endpoint == "" || model == "" || apiKey == "" {
		t.Skipf("set %s, %s and %s to measure Jev as the judge", judgeJevURLVariable, judgeJevModelVariable, judgeJevKeyVariable)
	}
	source := jevSource{url: endpoint, model: model, apiKey: apiKey, client: &http.Client{Timeout: time.Minute}}
	t.Log(runRecordRowEval(t, func() bluememo.Chooser { return instrumentChooser{source: source} }))
}
