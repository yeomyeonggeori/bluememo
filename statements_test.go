package bluememo_test

import (
	"context"
	"slices"
	"testing"

	"github.com/yeomyeonggeori/bluememo"
)

func TestStatementsAnswerByWording(t *testing.T) {
	statements := bluememo.Statements{
		{MemoryID: "a", Content: "The weekly meeting is on Monday."},
		{MemoryID: "b", Content: "Lunch is at noon."},
		{MemoryID: "c", Content: "The weekly report is due on Friday."},
	}

	found, errorValue := statements.Search(context.Background(), "weekly meeting", 2)
	if errorValue != nil {
		t.Fatalf("search: %v", errorValue)
	}

	identifiers := []string{}
	for _, entry := range found {
		identifiers = append(identifiers, entry.Memory.MemoryID)
	}
	if !slices.Equal(identifiers, []string{"a", "c"}) {
		t.Fatalf("expected the closest wording first and nothing unrelated, got %v", identifiers)
	}
}

func TestAStoreStandsOnStatements(t *testing.T) {
	person := newFixture(t)
	person.store = person.store.On(bluememo.Statements{{MemoryID: "answer-1", Content: "Task 'Quarterly report' was completed on 2026-09-28."}})

	person.judge.Queue(bluememo.Judgement{Relation: bluememo.RelationSame, TargetIndex: 0, Importance: 2})
	report := person.settle(t, "보고서 끝냈어", statement("이샘플 completed the quarterly report on 2026-09-28."))

	if report.Known != 1 || len(person.memories(t)) != 0 {
		t.Fatalf("a sentence the statements hold should not be written, got %+v", report)
	}
}
