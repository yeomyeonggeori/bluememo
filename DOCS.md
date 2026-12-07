# Overview

bluememo is long-term memory for an agent that works for one person. It keeps what the agent learned in a single SQLite file of self-contained sentences, settles what it hears in the background, answers a question without calling a model, and forgets only when it runs out of room.

## Why it exists

An agent that forgets everything between conversations makes a person repeat themselves. An agent that remembers everything forever drowns its own answers in stale notes. bluememo sits between the two. It keeps the sentences that change how the agent should act next time, lets a newer sentence replace an older one, and clears out what nobody has needed once the store is full.

## What it is

- Three fields connect it. An embedder that answers `EmbeddingModelName() string` names its own vectors, so `EmbeddingModel` is only set when it does not, and a `Chooser` is made into the judge, so `Judge` is only set to replace that mechanism. A store opened with none of them still remembers what it is given and ranks it by wording, saying `no embedder is configured` as the reason its recall is thin.
- One file per person. `Open` takes a path and creates the file with `FileMode`, `0600` unless set. It gives that mode to the file and the WAL files SQLite keeps beside it each time it opens them, so a host that lets a group read a memory sets `0640` and changes nothing else. There is no access-control model inside: whoever can open the file can read all of it, so a host that serves several people opens a different file for each one, as that person.
- One sentence per memory. A memory stands on its own: `Alex wants meeting notes in Markdown every time.` Conditions, time and source stay inside the sentence.
- Pure Go. It depends on the standard library and `modernc.org/sqlite`. The host supplies the embedder, the language model and the judge through small interfaces.

## What it is not

It is not a document store: files are turned into text by the host before they arrive. It is not shared memory either. Knowledge a whole company should agree on belongs in the company's documents and database.

## Where to go next

- [Quickstart](#quickstart) runs the whole path in a few lines.
- [Concepts](#concepts) defines the words the rest of the pages use.
- [Lifecycle](#lifecycle) follows a note from arrival to tombstone.
- [Ports](#ports) lists what a host has to supply.

# Quickstart

This runs on a laptop with [Ollama](https://ollama.com) and two small models:

```bash
ollama pull qwen3.5:4b
ollama pull embeddinggemma
go get github.com/yeomyeonggeori/bluememo
```

Alex tells the agent three things once. Later the agent has to write to Alex and asks the store how:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/yeomyeonggeori/bluememo"
	"github.com/yeomyeonggeori/bluememo/ollama"
)

func main() {
	ctx := context.Background()
	model := ollama.New("qwen3.5:4b", "embeddinggemma")

	store, errorValue := bluememo.Open(ctx, "alex.db", bluememo.Configuration{
		Embedder: model,
		Model:    model,
		Chooser:  model,
	})
	if errorValue != nil {
		log.Fatal(errorValue)
	}
	defer store.Close()

	store.Memorize(ctx, bluememo.Note{
		SpeakerName: "Alex",
		Body:        "I lead the payments team. Send me meeting notes in Markdown, and I'm off every Friday this month.",
	})
	if _, errorValue := store.Settle(ctx); errorValue != nil {
		log.Fatal(errorValue)
	}

	result, errorValue := store.Recall(ctx, "How should I send Alex the notes from today's meeting?", 3)
	if errorValue != nil {
		log.Fatal(errorValue)
	}
	for _, recalled := range result.Memories {
		fmt.Println(recalled.Memory.Content)
	}
}
```

```text
Alex wants meeting notes in Markdown.
Alex leads the payments team.
Alex is off every Friday this month.
```

The one message became three sentences that each stand on their own, and the one about notes answers first. `Alex leads the payments team.` is stored as a permanent trait, so `store.Profile(ctx)` returns it for every conversation, and the Friday sentence expires on the first of next month without anyone deleting it.

The same program is in [`examples/quickstart`](https://github.com/yeomyeonggeori/bluememo/tree/main/examples/quickstart). `ollama` is a small adapter for local models; a host with its own model client implements the three [ports](#ports) instead.

# Concepts

## Memory

One self-contained sentence the store keeps, with the dates and strength the runtime attached to it.

The model supplies these when it writes one:

| field | meaning |
| --- | --- |
| `content` | the sentence, at most 240 characters, with pronouns resolved |
| `isStatic` | a permanent trait of the person, such as a name, a role or a lasting preference |
| `occurredOn` | when it happened, when it describes an event: a day, a time of day, or two of those joined by a slash |
| `expiry` | when it stops being true, chosen from a closed list |

The runtime adds the rest: an identifier, the origin it came from, its importance rating, its storage strength, and timestamps. A memory is live, cold, or gone.

`TimeReference` renders an occurrence in the store's location, as the range it holds and no narrower: a day, a time of day, an instant with its own offset, or two of those joined by a slash. It is what a dated memory carries into its vector, so a host showing a memory to a model shows the same text the store embedded.

## Note

The raw text a host hands to `Memorize`. Settling turns it into memories and the note stays, because a sentence the decomposer compressed is still readable in what was said.

A note carries a group identifier, the speaker's name and whether the person asked for it to be remembered. Notes that share a group are decomposed together, so the model reads a conversation as one unit. Until a note settles, `Recall` returns it under `Unsettled` when it shares words with the question. Afterwards, `RecallSources` makes `Recall` return the text behind the memories it ranked, under `Sources`, one entry per origin in rank order. A group settles as one origin, so its entry holds every note of the group, joined in arrival order.

## Origin

The group of memories that came out of one settled group of notes.

Decomposition splits one message into several sentences, and those siblings belong together: `A release ships admind and capabilityd together` and `Shipping only one of them breaks the protocol` answer the same question. A recall that finds one of them brings the others along, up to a quarter of what it was asked for, so one long conversation leaves room for the hits that follow it. Eviction moves or keeps a whole origin at once.

## Expiry

The point at which a memory stops being true, chosen by the model and computed by the runtime.

The model picks one of `none`, `end_of_today`, `end_of_week`, `end_of_month`, `end_of_quarter`, `end_of_year`, or `on_date` with an `expiryDate`. The runtime turns that choice into an instant from the note's arrival time in the configured `Location`, so "only this quarter" said on 21 September becomes 1 October 00:00. Date arithmetic stays out of the model because small models get it wrong far more often than they get the period wrong.

## Strength

How much a memory has been needed, which decides what survives when the store is full.

`storage_strength` starts at 1, or 2 when the person asked for the memory to be kept, and only ever grows. The runtime computes retrievability from storage strength; it halves every `HalfLife × storage_strength` since the memory was last recalled. Usefulness is their product, and it orders eviction. It never orders search results.

## Cold

A memory that has left the live set but still exists.

A memory goes cold for one of three reasons. `pressure`: the store was over capacity and its origin was the least useful. `superseded`: a newer memory replaced it. `expired`: its expiry passed. Superseded and expired memories never answer a recall. A memory that pressure pushed out still answers, comes back live, and gains the maximum reinforcement.

## File

A file is an artifact, so it has its own table and does not fade. A memory
weakens, goes cold under pressure and is swept; a company's audit report must
still be findable when the store is full, because its bytes are still on disk.
That is the whole reason `file` is not a kind of memory.

| column | holds |
| --- | --- |
| `file_id` | the identity its host assigned, stable across renames |
| `name` | the name it carries now |
| `extension` | the type read from its bytes |
| `medium` | `document`, `image`, `video`, `audio` or `other` |
| `summary` | what a search reads, and what the embedding is taken from |
| `data` | JSON whose shape `medium` decides: a document's text, an image's description, a recording's transcript |
| `category` | the host's classification code, one to four ASCII letters or digits, one per level; empty until something classifies it |
| `occurred_at`, `occurred_until` | the time the file speaks from, as one instant or a span |
| `supersedes` | the file this one replaces |

`medium` carries `other` and never null, because null would say the store has not
looked, which is a different state from having looked and found none of the four.
It is called `medium` because a host has its own `kind`: a document may be
issued, received or internal, which is a different question from whether a file
is a picture.

A file speaks from a time the way a memory does, and `TimeReference` renders it
the same way. Under `EmbedTimeReference` that rendering goes in front of the
summary before the summary is embedded, by the same `matchableText` a memory
goes through, so the two tables embed a date the same way and `Reembed` puts
back exactly what was there.

There is no column for where the bytes are, and that is the contract: a path is
the host's layout, and holding one here would be a second copy of it that drifts
the first time a file moves. What the host owes in exchange is that **a row
determines where its bytes are**. `file_id`, `name`, `extension` and `category`
are what they are so that a host can lay its storage out and then work the
location back out of the row. Narrowing to a few candidates a host can search
through is allowed; landing on exactly one is what to aim for.

A host that lays out its storage by category gets this for nothing, because a
category is already a path: one segment per level, each segment the prefix that
level ends at. The code is the host's to assign and its meaning is the host's to
know; this library only stores it and matches prefixes against it.

A category is a code and not a name, so each character is a level and a prefix
is a subtree: a file in `0312` answers a search of `031` and of `03`. Four ASCII letters or
digits is the width, which is what bounds the depth and keeps a prefix of the
stored text a prefix of its code. The store does not own
the list of codes; a host that has one passes it in, and an empty code means
nothing has classified the file yet.

A request carries several codes and reaches the union of their subtrees, because
a reader is usually allowed a set of them rather than one. A code that another
code already covers is dropped before the query runs, so passing both `F` and
`FS` asks once.

**This narrows a search. It is not an access boundary.** A host that decides who
may read what owns that decision: it knows about grants, expiry, revocation and
who is asking, and this store knows none of those. Passing no codes searches
every file, so a host enforcing access passes its reader's codes on every call
and never reads the absence of codes as the absence of access.

`StoreFile` embeds the summary and writes the row, replacing a row that already
holds that identifier. `File` reads one back by identity, including one that has
been superseded. `RecallFiles` ranks by cosine over the summaries, narrowed to the subtree of a
category code when the request names one, and leaves out any file another file
supersedes — so what comes back is current, and `supersedes` is unique, so which
file is current always has one answer.

`Reembed` moves files onto a new embedding model alongside memories. Without
that a model change would leave every file silently unreachable, since recall
only considers a file embedded by the model it is asking with.

## Reading a store you do not keep

A store has one keeper, the process that writes it. Another process may be
allowed to read the file and nothing more, as when a host lets each person read
their own memory under their own identity while a service writes it on their
behalf. `Open` cannot serve that reader: it creates the file when it is
missing, migrates it, and every recall reinforces what it returned.

`OpenToRead` opens the file as it is. It creates nothing, refuses a file whose
schema is not the one this library reads rather than migrating it, and its
`Recall` writes nothing. What a reader recalled is still worth reinforcing, so
the reader hands the memory identifiers back and the keeper calls `Reinforce`
with them.

A reader that cannot write a WAL database needs the `-wal` and `-shm` files to
exist already (https://sqlite.org/wal.html#readonly). They do while the keeper
holds the store open, so a host opens the store as its keeper before it asks a
reader to read it.

## Moving a store

A store is one file and it is the whole memory. Copy it anywhere, open it, and
the facts, their occurrences, their strengths, the notes they were
settled from and the files are all there to read. An older file upgrades itself
on open: the migrations run in order against `user_version`, so a store written
months ago opens against today's schema without a step.

What does not travel is the index. Every vector is stamped with the model that
produced it, and a recall only considers vectors made by the model it is asking
with, so a store opened beside a different embedder answers nothing. The memory
is intact and unreachable, which looks exactly like an empty store.

`IndexState` is how a host tells those apart before it concludes anything:

```go
state, _ := store.IndexState(ctx)
if state.Stale > 0 {
    store.Reembed(ctx, 64)
}
```

`Current` counts what a recall can see and `Stale` counts what it cannot, over
the memories, their trigger phrases and the files together. `Reembed` moves the
stale ones onto the configured model, rebuilding each one's text the way it was
built the first time, and after it `Stale` is zero. The cost is one embedding
call per batch, paid once per move.

## Adopt

Copying the file moves a store that is already a store. `Adopt` is for memory
that is not one yet: a person's facts held in some other system, or in a shape
this library stopped using.

```go
store.Adopt(ctx, []bluememo.AdoptedMemory{{
    Memory:         bluememo.Memory{MemoryID: "carried-1", Content: "박예시 keeps the ledger."},
    Embedding:      vector,
    EmbeddingModel: "the model that produced it",
}})
```

Nothing is decomposed, judged, or reworded. A memory keeps the identifier and
the sentence it arrived with, which is what lets the host match the two sides
afterwards and run the move again where it stopped: adoption is idempotent on
the identifier. An identifier the store has buried counts as held too, so a
second run never brings back what a person asked to forget.

An embedding travels with the model that made it, under the same rule a move
follows. Recall reads only the configured model's vectors, so an adopted
memory answers on its wording until `Reembed` gives it one of its own, and
`IndexState` counts it as stale until then. A memory adopted with no embedding
at all is in that same state by a shorter road. An embedding has to be finite
and as wide as every other vector the store holds from its model, or the whole
adoption is refused with `ErrInvalidEmbedding` or `ErrEmbeddingWidthMismatch`
before anything is written.

Importance, strength and the creation time are filled in when they arrive
empty, so a caller carrying memory out of an older shape supplies the wording
and the dates and nothing else.

## Tombstone

What remains after a memory is deleted.

A tombstone keeps the sentence, whether it was static, when it happened, its origin, why it died (`asked`, `pressure`, `superseded` or `expired`) and, when a person asked, the phrase they used. A deleted memory can be read back from its tombstone alone. Tombstones have their own cap.

## Layers

What a store stands on.

```go
type Known interface {
	Search(ctx context.Context, query string, limit int) ([]RecalledMemory, error)
}

func (store *Store) On(beneath ...Known) *Store
func (store *Store) Search(ctx context.Context, query string, limit int) ([]RecalledMemory, error)
```

A person's memory rarely stands alone: a team knows things, a company knows more, and the host may keep records that already hold some of what a person says. `On` stands a store on those layers. A sentence a layer already knows is not written again, and a recall reads through every layer with the store's own memories first. A layer is anything that answers `Search`, including another store, which may stand on layers of its own, and a host's record that is no store at all. `Statements` is such a layer for sentences a host holds only for a while, ranked by wording. `Search` is recall without its side effects: nothing beneath is reinforced by being read through.

Only the top store is written to or forgotten from. The layered store shares its database with the one it came from, so closing either closes both. A store on nothing behaves exactly as it does without `On`.

# Lifecycle

## Memorize

Queues a note and returns without deciding anything.

```go
func (store *Store) Memorize(ctx context.Context, note Note) error
```

An empty body fails with `ErrEmptyNote`. A note without a group identifier gets a group of its own. What goes in is the host's call; a host that keeps confidential documents out of memory simply never memorizes a document tool's output.

## Settle

Turns pending notes into memories, one group at a time.

```go
func (store *Store) Settle(ctx context.Context) (SettleReport, error)
```

For each group, settling claims the group with a lease so two workers never process it at once, asks the language model to decompose it into sentences, and then, for each sentence, shows the judge the five nearest live memories and applies its verdict:

| relation | effect |
| --- | --- |
| `unrelated` | inserted |
| `extends` | inserted, and the memory it adds detail to stays live beside it |
| `updates` | inserted, and the old memory goes cold as superseded |
| `same` | the higher-rated wording stays live and is reinforced; the other goes cold |
| `noise` | dropped: the judge rated the sentence 1, nothing worth keeping |

Each sentence is embedded once and judged once. The judge sees at most nine candidates, because it numbers them with one digit and keeps one for none: the store's own five nearest memories, then what its layers offer, ordered by how many character pairs each shares with the sentence. A layer's place in the stack does not buy it a seat, so a circle's unrelated memories do not crowd out the record row the sentence restates. A sentence that says what a layer holds is counted as known and goes no further; one that updates or extends a layer is written to the store, since a layer is never changed from above. A store layer with the same embedding model is searched with the sentence's embedding; any other layer answers `Search`. Embeddings only gather the candidates; the judge decides. When the store holds nothing close yet, there is nothing to relate to, and the sentence is kept unless it is noise. A sentence the judge rates 3 or higher is rehearsed: the model writes up to four trigger phrases a person might use when the memory matters, and a phrase is kept only if it sits at least 0.05 closer to its own memory than to the average live memory. A group whose settling fails keeps its lease until it runs out, then the next `Settle` takes it again.

The report counts groups, proposals, sentences already known beneath, inserts, reinforcements, supersessions, extensions, drops, rejected sentences and failed rehearsals.

## Recall

Answers a question from the store without a model call.

```go
func (store *Store) Recall(ctx context.Context, query string, limit int) (RecallResult, error)
func (store *Store) Profile(ctx context.Context) ([]Memory, error)
```

Three lanes are ranked and fused by reciprocal rank: cosine similarity over memory vectors, character-bigram overlap over the text, and cosine similarity over trigger phrases. Character bigrams let a two-character word count, which matters in Korean, where many nouns are two syllables long. The leading hit brings the rest of its origin with it. Age plays no part in ranking, because a question about last year wants last year's memory; the store keeps what is current by superseding what is not.

Every memory returned is reinforced by `1 − retrievability`, so a memory recalled just before it would have faded gains the most, and one recalled a minute after it was written gains nothing. Without an embedder, or when embedding fails, recall answers from the text lane and says why in `DegradedReason`.

A store standing on layers interleaves their answers with its own by rank, its own first at each rank, and reinforces only its own.

`Profile` returns the live static memories, most useful first.

### Reranking

`Recall` makes no model call, and it stays that way unless the host sets `Configuration.Reranker`. With one set, the fused list is cut to `RerankDepth`, the reranker scores that shortlist, the order it returns is used, and only then does the leading hit's origin travel with it. A reranker that fails keeps the fused order and says so in `DegradedReason`, so a recall never fails because a reranker did.

```go
type Reranker interface {
	Rerank(ctx context.Context, query string, contents []string) ([]float64, error)
}
```

**`RerankDepth` is not optional in practice.** It defaults to three times the caller's limit, which at the default limit of 12 is a shortlist of 36, and a reranker with a smaller capacity fails on it. A decision model answering a choice question takes at most 32 criteria and reserves two, so 30 is its real ceiling. Set `RerankDepth` to what the host's reranker accepts.

The host supplies the reranker; this library never names a model or a provider. A decision model answering one choice question over the candidate sentences is enough: measured on the evaluation set, that takes overall recall@1 from 0.804 to 0.880 and recall@3 to 1.000 in every category, for 46 calls and about a tenth of a cent.

## Forget

Deletes what a person asked to forget, and asks when the request is ambiguous.

```go
func (store *Store) Forget(ctx context.Context, target string) (ForgetOutcome, error)
func (store *Store) ForgetMemories(ctx context.Context, memoryIDs []string, requestPhrase string) ([]Memory, error)
```

`Forget` resolves the phrase in order: an exact memory identifier, then an exact sentence, then a phrase exactly one live memory contains. A single match is deleted. Several matches, or none, come back as `Candidates` and nothing is deleted; the caller shows them to the person and passes the chosen identifiers to `ForgetMemories`. Every deletion leaves a tombstone that records the phrase.

## Sweep

Clears room, and only when there is no room left.

```go
func (store *Store) Sweep(ctx context.Context) (SweepReport, error)
```

1. Memories past their expiry go cold.
2. Static memories beyond `StaticShare` of `Capacity` lose the static flag, weakest first. They stay in the store.
3. While live memories exceed `Capacity`, the least useful origins go cold together. An origin that holds a static memory within its quota is left alone.
4. While stored memories exceed `Capacity`, cold memories older than `ColdGrace` are deleted: superseded first, then expired, then pressure, least useful first within each.
5. Tombstones beyond `TombstoneCapacity` are pruned, oldest first.

A sweep with headroom deletes nothing, however old or cold its memories are. Deleting when there is room is pure loss.

# Ports

## Embedder

Turns text into vectors for the vector and trigger lanes.

```go
type Embedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
}
```

Every stored vector records `EmbeddingModel`. Vectors from another model never rank; `Reembed` moves memories and trigger phrases onto the current model in batches, and until it runs those memories answer through the text lane.

## LanguageModel

Produces structured output for decomposition and rehearsal.

```go
type LanguageModel interface {
	GenerateStructured(ctx context.Context, request StructuredRequest) (string, error)
}
```

The request carries a schema name, a JSON schema, an instruction and the subject. bluememo owns the prompts and schemas (`DecompositionInstruction`, `DecompositionSchemaDocument`, `TriggerInstruction`, `TriggerSchemaDocument`); the host only moves them to a model and returns the JSON it produced.

## Judge

Decides how a new sentence relates to the memories already held.

```go
type Judge interface {
	Judge(ctx context.Context, proposition string, candidates []string) (Judgement, error)
}
```

`DistributionJudge` is the implementation bluememo ships. It asks up to three closed questions through a `Chooser` and reads the probability of each single-digit answer: how much the sentence is worth (1 to 5), how it relates to the candidates, and which candidate that is. A rating of 1 is noise and the sentence is dropped. The relation is only asked when there are candidates. When the leading answer is not ahead of the runner-up by 0.10, or by 0.25 for `same`, the verdict falls back to `unrelated`, which keeps both sentences. Keeping two sentences apart can be fixed later; merging them loses one.

```go
type Chooser interface {
	Choose(ctx context.Context, request ChoiceRequest) (map[string]float64, error)
}
```

A host that already has a decision model returning answer probabilities adapts it to `Chooser` in a few lines. `ollama.Client` implements it with the log probabilities Ollama returns.


# Configuration

Every field of `Configuration`, and what happens when it is left empty.

| field | default | effect |
| --- | --- | --- |
| `Embedder` | none | without it, recall answers from text only, and settling, storing a file and recalling files fail with `ErrNoEmbedder` |
| `EmbeddingModel` | `""` | the name stamped on every vector; vectors with another name do not rank |
| `FileMode` | `0600` | the mode of the database file and its WAL files |
| `Model` | none | required for settling (`ErrNoLanguageModel`) |
| `Judge` | none | required for settling (`ErrNoJudge`) |
| `RecallSources` | false | when set, `Recall` also returns the note bodies behind the memories it ranked |
| `Capacity` | 10,000 | live memories kept before eviction starts |
| `StaticShare` | 0.2 | share of `Capacity` static memories may take |
| `TombstoneCapacity` | `Capacity` | tombstones kept |
| `ColdGrace` | 30 days | how long a cold memory waits before it may be deleted |
| `HalfLife` | 30 days | retrievability half-life for a memory stored once |
| `ClaimDuration` | 10 minutes | how long a settling worker holds a group |
| `Location` | UTC | the time zone expiry periods end in |
| `Logger` | `slog.Default()` | where rejected sentences and failed rehearsals are reported |
| `Now` | `time.Now` | the clock, replaceable in tests |

The numeric defaults are starting points. Nothing has measured them yet.

Measured on an Apple-silicon laptop with 1,024-dimension vectors, a recall over 10,000 memories takes about 85 ms, and settling one sentence against that many costs about 30 ms before the judge's model calls.

# Q&A

**Why SQLite?** One file per person makes the operating system the access boundary. A host that opens the file as the person it serves cannot read anyone else's memory, and there is no permission model to get wrong.

**Why does time not affect ranking?** Measured, it only hurt. Decay buried the right answer to questions about the past, and a recency bonus lifted near-duplicates over the correct older memory. Time decides what gets evicted.

**Why use a separate judge?** A similarity score cannot tell `Alex likes apples` from `Alex likes pears more than apples`, and merging them loses a fact for good. Embeddings gather candidates; a model reads them.

**Where did the design come from?** [Issue #3](https://github.com/yeomyeonggeori/bluememo/issues/3) holds the decisions and the measurements behind each of them.
