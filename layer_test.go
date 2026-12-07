package bluememo_test

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeomyeonggeori/bluememo"
	"github.com/yeomyeonggeori/bluememo/bluememotest"
)

type countingEmbedder struct {
	bluememotest.HashEmbedder
	calls *atomic.Int64
}

func (embedder countingEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	embedder.calls.Add(1)
	return embedder.HashEmbedder.EmbedQuery(ctx, text)
}

func (embedder countingEmbedder) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	embedder.calls.Add(1)
	return embedder.HashEmbedder.EmbedDocuments(ctx, texts)
}

type record []string

func (held record) Search(_ context.Context, _ string, limit int) ([]bluememo.RecalledMemory, error) {
	found := []bluememo.RecalledMemory{}
	for index, content := range held[:min(limit, len(held))] {
		found = append(found, bluememo.RecalledMemory{Memory: bluememo.Memory{MemoryID: "record-" + string(rune('a'+index)), Content: content}})
	}
	return found, nil
}

func TestAStoreOnNothingAsksTheJudgeOncePerStatement(t *testing.T) {
	person := newFixture(t)
	person.settle(t, "처음", statement("이샘플 parks on level 3."))

	if len(person.judge.Seen) != 1 {
		t.Fatalf("a store standing on nothing should judge each statement once, judged %d times", len(person.judge.Seen))
	}
}

func TestAStatementTheLayerBeneathKnowsIsNotWrittenAgain(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The weekly meeting is on Monday."))
	person := newFixture(t)
	person.store = person.store.On(company.store)

	person.judge.Queue(bluememo.Judgement{Relation: bluememo.RelationSame, TargetIndex: 0, Importance: 3})
	report := person.settle(t, "회의 언제야", statement("The weekly meeting is held on Mondays."))

	if report.Known != 1 || report.Inserted != 0 || len(person.memories(t)) != 0 {
		t.Fatalf("what the company already knows should not enter the person's memory, got %+v and %v", report, contents(person.memories(t)))
	}
	if !slices.Contains(person.judge.Seen[0], "The weekly meeting is on Monday.") {
		t.Fatalf("the judge should have been shown what the layer beneath knows, saw %v", person.judge.Seen[0])
	}
}

func TestAStatementTheLayerBeneathOnlyResemblesIsWritten(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The weekly meeting is on Monday."))
	person := newFixture(t)
	person.store = person.store.On(company.store)

	person.judge.Queue(bluememo.Judgement{Relation: bluememo.RelationUnrelated, TargetIndex: -1, Importance: 3})
	report := person.settle(t, "회의 불참", statement("이샘플 skips the weekly meeting this month."))

	if report.Known != 0 || report.Inserted != 1 {
		t.Fatalf("a statement the layer beneath does not hold should be written, got %+v", report)
	}
}

func TestARecordThatIsNotAStoreIsALayerToo(t *testing.T) {
	person := newFixture(t)
	person.store = person.store.On(record{"Task 'Quarterly report' was completed on 2026-09-28."})

	person.judge.Queue(bluememo.Judgement{Relation: bluememo.RelationSame, TargetIndex: 0, Importance: 2})
	report := person.settle(t, "보고서 끝냈어", statement("이샘플 completed the quarterly report on 2026-09-28."))

	if report.Known != 1 || len(person.memories(t)) != 0 {
		t.Fatalf("a fact the record holds should not be copied into memory, got %+v", report)
	}
}

func TestRecallReadsThroughTheLayersOwnMemoriesFirst(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The office closes at 7pm."))
	person := newFixture(t)
	person.settle(t, "내 습관", trait("이샘플 leaves the office at 6pm."))
	person.store = person.store.On(company.store)

	recalled := recalledContents(person.recall(t, "office", 5))

	if !slices.Equal(recalled, []string{"이샘플 leaves the office at 6pm.", "The office closes at 7pm."}) {
		t.Fatalf("expected the person's memory then the company's, got %v", recalled)
	}
}

func TestRecallThroughALayerLeavesTheLayerUnchanged(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The office closes at 7pm."))
	before := company.memoryWithContent(t, "The office closes at 7pm.")
	person := newFixture(t)
	person.store = person.store.On(company.store)

	person.clock.advance(48 * time.Hour)
	person.recall(t, "office", 5)

	after := company.memoryWithContent(t, "The office closes at 7pm.")
	if after.StorageStrength != before.StorageStrength || !after.LastRecalledAt.Equal(before.LastRecalledAt) {
		t.Fatalf("reading through a layer should not reinforce it, before %+v after %+v", before, after)
	}
}

func TestLayersStack(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The office closes at 7pm."))
	circle := newFixture(t)
	circle.settle(t, "서클 공지", trait("Leadership meets in the office on Fridays."))
	person := newFixture(t)
	person.store = person.store.On(circle.store.On(company.store))

	recalled := recalledContents(person.recall(t, "office", 5))

	if !slices.Contains(recalled, "The office closes at 7pm.") || !slices.Contains(recalled, "Leadership meets in the office on Fridays.") {
		t.Fatalf("a layer standing on another should read through it, got %v", recalled)
	}
}

func TestALayeredStoreEmbedsAndJudgesEachStatementOnce(t *testing.T) {
	calls := &atomic.Int64{}
	counted := func(configuration *bluememo.Configuration) {
		configuration.Embedder = countingEmbedder{calls: calls}
	}
	company := newFixture(t, counted)
	company.settle(t, "회사 공지", trait("The office closes at 7pm."))
	circle := newFixture(t, counted)
	circle.settle(t, "서클 공지", trait("Leadership meets in the office on Fridays."))
	person := newFixture(t, counted)
	person.store = person.store.On(circle.store.On(company.store), record{"Task 'Office move' is due on 2026-10-01."})

	calls.Store(0)
	person.settle(t, "사무실", statement("이샘플 works from the office on Tuesdays."))

	if calls.Load() != 1 || len(person.judge.Seen) != 1 {
		t.Fatalf("a statement over three layers should be embedded once and judged once, embedded %d times and judged %d times", calls.Load(), len(person.judge.Seen))
	}
	for _, held := range []string{"The office closes at 7pm.", "Leadership meets in the office on Fridays.", "Task 'Office move' is due on 2026-10-01."} {
		if !slices.Contains(person.judge.Seen[0], held) {
			t.Fatalf("the one judgement should see every layer, missing %q in %v", held, person.judge.Seen[0])
		}
	}
}

func TestAStatementItsOwnStoreHoldsIsReinforcedOverALayer(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The office closes at 7pm."))
	person := newFixture(t)
	person.settle(t, "내 습관", trait("이샘플 leaves the office at 6pm."))
	person.store = person.store.On(company.store)

	person.judge.Queue(bluememo.Judgement{Relation: bluememo.RelationSame, TargetIndex: 0, Importance: 3})
	report := person.settle(t, "퇴근", statement("이샘플 leaves the office at 6pm every day."))

	if person.judge.Seen[1][0] != "이샘플 leaves the office at 6pm." {
		t.Fatalf("the store's own memories should come first, saw %v", person.judge.Seen[1])
	}
	if report.Reinforced != 1 || report.Known != 0 {
		t.Fatalf("a statement the store itself holds should reinforce that memory, got %+v", report)
	}
}

func TestAStatementThatUpdatesALayerIsWrittenAndLeavesTheLayerAlone(t *testing.T) {
	company := newFixture(t)
	company.settle(t, "회사 공지", trait("The weekly meeting is on Monday."))
	person := newFixture(t)
	person.store = person.store.On(company.store)

	person.judge.Queue(bluememo.Judgement{Relation: bluememo.RelationUpdates, TargetIndex: 0, Importance: 3})
	report := person.settle(t, "회의 변경", statement("The weekly meeting moved to Tuesday."))

	if report.Inserted != 1 || report.Superseded != 0 {
		t.Fatalf("a store cannot supersede what a layer beneath holds, so the statement is written beside it, got %+v", report)
	}
	if len(company.memories(t)) != 1 {
		t.Fatalf("the layer beneath should be untouched, holds %v", contents(company.memories(t)))
	}
}

func TestTheJudgeIsNeverShownMoreCandidatesThanItCanNumber(t *testing.T) {
	company := newFixture(t)
	person := newFixture(t)
	held := record{}
	for index := range 8 {
		company.settle(t, "회사 공지", trait(fmt.Sprintf("Office rule %d applies to the office.", index)))
		person.settle(t, "내 메모", trait(fmt.Sprintf("이샘플 note %d about the office.", index)))
		held = append(held, fmt.Sprintf("Office record %d.", index))
	}
	person.store = person.store.On(company.store, held)

	person.settle(t, "사무실", statement("이샘플 likes the office."))

	shown := person.judge.Seen[len(person.judge.Seen)-1]
	if len(shown) != bluememo.MostJudgedCandidates {
		t.Fatalf("the judge numbers candidates with one digit and keeps one for none, so it should see %d, saw %d", bluememo.MostJudgedCandidates, len(shown))
	}
}

func TestARecordRowNearTheStatementIsShownHoweverManyCirclesSitAbove(t *testing.T) {
	company := newFixture(t)
	for index := range 3 {
		company.settle(t, "회사 공지", trait(fmt.Sprintf("Company rule %d is posted in the lobby.", index)))
	}
	layers := []bluememo.Known{}
	for circle := range 4 {
		held := newFixture(t)
		for index := range 3 {
			held.settle(t, "서클 공지", trait(fmt.Sprintf("Circle %d keeps note %d about lunch.", circle, index)))
		}
		layers = append(layers, held.store)
	}
	answered := record{"{\"content\":\"요금제 개편 가격 페이지 반영\",\"endDate\":\"2026-12-04\",\"status\":\"in_progress\"}"}
	person := newFixture(t)
	for index := range 5 {
		person.settle(t, "내 메모", trait(fmt.Sprintf("이샘플 keeps personal note %d.", index)))
	}
	person.store = person.store.On(append(append(layers, company.store), answered)...)

	person.settle(t, "마감", statement("요금제 개편 가격 페이지 반영은 12월 4일 마감이다."))

	shown := person.judge.Seen[len(person.judge.Seen)-1]
	if !slices.Contains(shown, answered[0]) {
		t.Fatalf("the row the statement restates should reach the judge whatever sits above it, saw %v", shown)
	}
}
