package bluememo_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/yeomyeonggeori/bluememo"
)

const (
	recordPoolPath                    = "testdata/record-row-pools.json"
	recordPoolEmbeddingPromptVariable = "BLUEMEMO_EVAL_EMBEDDING_PROMPTS"
)

var recordPoolDepths = []int{1, 2, 3, 5}

type recordPoolCase struct {
	ID        string `json:"id"`
	Pool      string `json:"pool"`
	Statement string `json:"statement"`
	Target    int    `json:"target"`
}

type recordPoolFile struct {
	Pools map[string][]string `json:"pools"`
	Cases []recordPoolCase    `json:"cases"`
}

type recordPoolRanker func(statement string, pool []string) []int

func loadRecordPools(t *testing.T) recordPoolFile {
	t.Helper()
	content, errorValue := os.ReadFile(recordPoolPath)
	if errorValue != nil {
		t.Fatal(errorValue)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	var parsed recordPoolFile
	if errorValue := decoder.Decode(&parsed); errorValue != nil {
		t.Fatalf("%s does not parse: %v", recordPoolPath, errorValue)
	}
	for _, testCase := range parsed.Cases {
		pool, isPresent := parsed.Pools[testCase.Pool]
		if !isPresent || testCase.Target < 0 || testCase.Target >= len(pool) {
			t.Fatalf("case %q points at row %d of pool %q, which holds %d", testCase.ID, testCase.Target, testCase.Pool, len(pool))
		}
	}
	return parsed
}

func rankByStatements(statement string, pool []string) []int {
	statements := make(bluememo.Statements, len(pool))
	for index, row := range pool {
		statements[index] = bluememo.Memory{MemoryID: fmt.Sprint(index), Content: row}
	}
	found, _ := statements.Search(context.Background(), statement, len(pool))
	order := make([]int, len(found))
	for index, entry := range found {
		fmt.Sscan(entry.Memory.MemoryID, &order[index])
	}
	return order
}

func rankOf(order []int, target int) int {
	for index, candidate := range order {
		if candidate == target {
			return index + 1
		}
	}
	return 0
}

func scoreRecordPools(t *testing.T, parsed recordPoolFile, rankers map[string]recordPoolRanker) string {
	t.Helper()
	names := make([]string, 0, len(rankers))
	for name := range rankers {
		names = append(names, name)
	}
	sort.Strings(names)
	var summary, detail strings.Builder
	summaryTable := tabwriter.NewWriter(&summary, 0, 0, 2, ' ', 0)
	detailTable := tabwriter.NewWriter(&detail, 0, 0, 2, ' ', 0)
	header := "ranker"
	for _, depth := range recordPoolDepths {
		header += fmt.Sprintf("\trecall@%d", depth)
	}
	fmt.Fprintln(summaryTable, header+"\tnot found")
	fmt.Fprintln(detailTable, "case\tpool size\t"+strings.Join(names, "\t"))
	ranks := map[string][]int{}
	for _, name := range names {
		for _, testCase := range parsed.Cases {
			ranks[name] = append(ranks[name], rankOf(rankers[name](testCase.Statement, parsed.Pools[testCase.Pool]), testCase.Target))
		}
		row := name
		for _, depth := range recordPoolDepths {
			within := 0
			for _, rank := range ranks[name] {
				if rank > 0 && rank <= depth {
					within++
				}
			}
			row += fmt.Sprintf("\t%d/%d", within, len(parsed.Cases))
		}
		missing := 0
		for _, rank := range ranks[name] {
			if rank == 0 {
				missing++
			}
		}
		fmt.Fprintf(summaryTable, "%s\t%d\n", row, missing)
	}
	for index, testCase := range parsed.Cases {
		row := fmt.Sprintf("%s\t%d", testCase.ID, len(parsed.Pools[testCase.Pool]))
		for _, name := range names {
			row += fmt.Sprintf("\t%d", ranks[name][index])
		}
		fmt.Fprintln(detailTable, row)
	}
	summaryTable.Flush()
	detailTable.Flush()
	return "\n" + summary.String() + "\n" + detail.String()
}

func TestRecordPoolCasesPointAtTheirRows(t *testing.T) {
	parsed := loadRecordPools(t)
	report := scoreRecordPools(t, parsed, map[string]recordPoolRanker{"wording": rankByStatements})
	t.Log("wording rank needs no model" + report)
}

type promptedEmbedder struct {
	httpEmbedder
	queryPrefix    string
	documentPrefix string
}

func (embedder promptedEmbedder) rank(t *testing.T, asQuery bool) recordPoolRanker {
	return func(statement string, pool []string) []int {
		documents := make([]string, len(pool))
		for index, row := range pool {
			documents[index] = embedder.documentPrefix + row
		}
		rowEmbeddings, errorValue := embedder.EmbedDocuments(context.Background(), documents)
		if errorValue != nil {
			t.Fatal(errorValue)
		}
		prefix := embedder.documentPrefix
		if asQuery {
			prefix = embedder.queryPrefix
		}
		statementEmbeddings, errorValue := embedder.EmbedDocuments(context.Background(), []string{prefix + statement})
		if errorValue != nil {
			t.Fatal(errorValue)
		}
		similarities := make([]float64, len(pool))
		order := make([]int, len(pool))
		for index, embedding := range rowEmbeddings {
			similarities[index] = cosine(statementEmbeddings[0], embedding)
			order[index] = index
		}
		sort.SliceStable(order, func(left int, right int) bool { return similarities[order[left]] > similarities[order[right]] })
		return order
	}
}

func cosine(first []float32, second []float32) float64 {
	var dot, firstNorm, secondNorm float64
	for index := range first {
		dot += float64(first[index]) * float64(second[index])
		firstNorm += float64(first[index]) * float64(first[index])
		secondNorm += float64(second[index]) * float64(second[index])
	}
	return dot / math.Sqrt(firstNorm*secondNorm)
}

func TestRecordPoolCandidatesWithAnEmbedder(t *testing.T) {
	endpoint, model := os.Getenv(evalEmbeddingURLVariable), os.Getenv(evalEmbeddingModelVariable)
	if endpoint == "" || model == "" {
		t.Skipf("set %s and %s (and optionally %s and %s=embeddinggemma) to rank with a real embedder", evalEmbeddingURLVariable, evalEmbeddingModelVariable, evalEmbeddingKeyVariable, recordPoolEmbeddingPromptVariable)
	}
	embedder := promptedEmbedder{httpEmbedder: httpEmbedder{url: endpoint, model: model, apiKey: os.Getenv(evalEmbeddingKeyVariable), client: &http.Client{Timeout: time.Minute}}}
	if os.Getenv(recordPoolEmbeddingPromptVariable) == "embeddinggemma" {
		embedder.queryPrefix, embedder.documentPrefix = "task: search result | query: ", "title: none | text: "
	}
	parsed := loadRecordPools(t)
	t.Log(scoreRecordPools(t, parsed, map[string]recordPoolRanker{
		"wording":               rankByStatements,
		"embedding as document": embedder.rank(t, false),
		"embedding as query":    embedder.rank(t, true),
	}))
}
