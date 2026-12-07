# Tried

What was measured against this store and rejected, so nobody measures it twice.

An entry belongs here when a change was built far enough to score and then not
kept. It records the hypothesis, what the numbers said, and which part of the
hypothesis was wrong. A change that shipped is in the history; this file is for
the ones that did not, because their absence from the code is otherwise
indistinguishable from nobody having thought of them.

The evaluation sets are `recall_eval_test.go` with `testdata/recall-eval.json`
and `judge_eval_test.go` with `testdata/judge-eval.json`. Live runs use
`perplexity/pplx-embed-v1-4b` for embedding and `~typesafe/jev-latest` through
OpenRouter's decisions endpoint for judging and reranking. The recall baseline
without a reranker is overall recall@1 0.804, recall@3 0.967, MRR 0.931, evolve
0.833, holdout 0.750.

## Recency in ranking

Rejected before this file existed, in issue #3. A blanket decay, an always-on
recency bonus and a query-conditional bonus all scored 9/10 against plain
similarity's 9/10, and the two that moved old memories broke questions that ask
about the past: `exp(-400/90)` zeroes a 400-day-old episode that "채용 얘기
누구랑 했었지?" wants. The one configuration reaching 10/10 used a hand-labelled
oracle, and an embedding probe in its place fell back to 9/10. **Time does not
enter ranking.**

## Five changes measured on reused LoCoMo stores, one kept

Recall, answering and grading run against a store that is already ingested, so these
five share one set of stores and differ only in the change under test. The spread is two
runs of the same arm. **The answering and grading models alone move overall accuracy by
about 0.024 between runs**, which is four times the spread of a full re-ingest and is the
floor every verdict below is measured against. A single run cannot see a change this size.

| change | overall | verdict |
| --- | --- | --- |
| recall limit 20 to 50 | 0.626 to **0.669** | kept; real at 3.6x the floor |
| every memory carries a time, `coalesce(occurred_at, created_at)` | 0.653 to 0.655 | dropped; temporal fell 0.643 to 0.603 |
| sibling expansion seeded from the top 3 hits, 2 per origin | 0.669 to 0.658 | dropped; open-domain fell 0.474 to 0.395 |
| sibling expansion removed entirely | 0.669 to 0.658 | dropped; single-hop fell 0.746 to 0.728, real at 4.5x |
| the date taken out of the embedded text | 0.669 to 0.652 | dropped; single-hop fell 0.746 to 0.721, real at 6.5x |

### The recall limit was starving the questions that need several facts

Multi-hop went 0.443 to 0.557 when the limit went 20 to 50, the largest single move
measured on this benchmark. Sweeping to 100 bought nothing more (0.671 against 0.669,
inside the floor) and cost adversarial decline 0.881 to 0.858: past some point extra
context only persuades the answerer to assert. 50 is where the curve flattens and before
the harm starts, so `DefaultRecallLimit` is 50 rather than 12.

Hindsight spends a token budget here rather than a count (`fact_budget.py`). A count is
the simpler unit and works because a bluememo fact is capped at 240 characters, so the
count bounds the tokens. Hindsight's facts are narrative and vary in length, which is why
it has to count tokens.

### How much of the store carries a date is a tuned quantity, and it is already tuned

Three points, same stores, same limit:

| memories whose embedded text carries a date | overall |
| --- | --- |
| none | 0.652 |
| only those with a real occurrence, about a fifth | **0.669** |
| all of them, falling back to when they were mentioned | 0.655, and temporal 0.603 |

A sparse, genuine date is a discriminator. Put it on everything and a memory *mentioned*
in June competes with one that *happened* in June, which is the same failure as the
rejected entity lane: a key that every row carries says nothing. Take it off everything
and near-duplicates collide again — the loss shows up in **single-hop**, not temporal, so
the date is separating similar memories rather than answering questions about time.

### Sibling expansion earns its place, and the limit is why seeding did not

Seeding more hits was meant to fix a squeeze: expansion inserts a bundle ahead of ranked
hits and the tail is then truncated. Raising the limit removed the squeeze, so the
mechanism had nothing left to buy. Removing expansion altogether costs single-hop 0.018,
real at 4.5 times the floor, so it stays exactly as it is. A number replaced a mechanism;
the mechanism it replaced was the one proposed, not the one already there.

## Running the LoCoMo benchmark

`locomo_accuracy_test.go` ingests LoCoMo conversations, answers its questions from
recalled memories and grades the answers. It skips unless its variables are set.

The dataset is not in the repository. Fetch `locomo10.json` (2.7 MB, 10 conversations,
1986 questions) from `https://raw.githubusercontent.com/snap-research/locomo/main/data/locomo10.json`.

| variable | meaning |
| --- | --- |
| `BLUEMEMO_LOCOMO_DATASET` | path to `locomo10.json` |
| `BLUEMEMO_LOCOMO_OUTPUT` | directory for the store, the log and the result JSON |
| `BLUEMEMO_LOCOMO_CONVERSATION` | index 0 to 9; one process per conversation |
| `BLUEMEMO_LOCOMO_SESSION_LIMIT` | sessions to ingest; a question whose evidence lies beyond it is not scored |
| `BLUEMEMO_LOCOMO_ARM` | a name for the run, used in the result filename |
| `BLUEMEMO_LOCOMO_TURN_WINDOW` | turns per note; unset means one note per session |
| `BLUEMEMO_LOCOMO_RECALL_LIMIT` | memories passed to the answerer; unset means 20 |
| `BLUEMEMO_LOCOMO_REUSE_STORE` | skip ingestion and ask against the store already in the output directory |
| `BLUEMEMO_LOCOMO_REEMBED` | re-embed every memory before asking, for testing what the embedded text holds |
| `BLUEMEMO_LOCOMO_STORE_ARM` | read another arm's stores, so two answer paths can be compared on one ingestion |
| `BLUEMEMO_LOCOMO_SOURCES` | hand the answerer what was said, alongside the facts |

It also needs the embedder, reranker and answerer variables the other live evals use.
Ten conversations at a session limit of 10 take about 25 minutes when the ten run at
once, and cost about a dollar. Turn-level ingestion does not fit that budget: the
decompose calls are rate-limit bound, and three attempts stalled for around twenty
minutes each.

Score categories 1 to 4 on correctness and category 5 on whether the answer declines,
and report them separately. Published baselines grade categories 1 to 4.

Reuse the stores when the change under test only affects recall, answering or the
embedded text: an arm then takes about two minutes instead of twenty-five, and ingestion
variance disappears from the comparison. `BLUEMEMO_LOCOMO_REEMBED` needs the stored
`embedding_model` cleared first, since `Reembed` only touches rows whose model differs.

Run each arm twice. The within-arm spread on this benchmark is 0.026 overall and up to
0.079 on open-domain, so a single run cannot separate a small gain from noise.

## An occurrence-range filter

Branch `feat/recall-within-an-occurrence-range`. The hypothesis was that the
other use issue #3 keeps `occurred_at` for, range queries, was missing: a caller
who knows the period cannot ask for it. Time selected candidates and similarity
ranked them, so no recency score was involved.

Overall recall@1 did not move, 0.804 either way. Two cells moved in opposite
directions: `temporal-04` rose from rank 2 to 1 and `temporal-06` fell from 1 to
2, so evolve read 0.833 to 0.867 while **holdout read 0.750 to 0.688**. The
feature traded a held-out case for a development case. The probable mechanism is
its own consistency rule: restricting the origin bundle too, so context that was
lifting the right answer fell out of range with everything else.

An earlier reading of the same branch measured +0.25 on `temporal` recall@1 and
was worthless. Every distractor in the temporal cases was undated, so any range
excluded six of eight candidates for free. Dating them halved the gain.

**Untested:** a memory whose date reached `occurred_at` but never its prose, as
"어제 박예시랑 배포 얘기했다" becomes. A question about that week has no lexical
hook.

## Time as the signal separating recurring events

Six `periodic` cases, each an event recurring across four or more periods with
the question naming one. The hypothesis was that similarity cannot tell the
occurrences apart, so time is the only signal that can.

All six retrieved at rank 1 with no help at all. **A recurring event names its
own period in its own text**: "6월 정산 회의" and "7월 정산 회의" differ by one
character and the character-bigram lane separates them. The cases stay in the
fixture, saturated at 1.000, to record that this ground is covered.

## An entity lane keyed on a person

Branch `feat/entity-lane`. `resolved_entity_ids` is written at settle time and
read by nothing, and `cross_note` is the weakest category, failing in one shape:
a case needs two sentences and gets one at the top. The leading hit's entity
neighbours were pulled in the way `withSiblings` pulls its origin bundle.

`cross_note` recall@1 stayed at 0.375 while its recall@3 fell from 0.812 to
0.750 and overall recall@3 from 0.967 to 0.957. On the deterministic stack
`cross_note` recall@3 fell from 0.750 to 0.562. No case newly reached the top
ranks.

**The key was the fault, not the mechanism.** Three people appear in nearly
every memory of the fixture, so sharing an entity with the leading hit means
little more than naming the same person, and the promoted neighbours were the
ones already at ranks two to five. A narrower key is issue #3's `topic` axis,
which is specified there and not built.

## Julia-1 as the judge

Disqualified in #13. It took 3 of 23 at-risk cases cold, twice returning `same`
at margins of 0.722 and 0.777, far above the 0.25 the gate reserves for that
relation, so nothing stopped it. Accuracy was 0.250. Its distribution is
genuinely graded and its confidence does not track correctness, which is worse
than being uncalibrated in one direction. It answered a shortened question
because its 256-token budget for question plus options cannot hold the full
instruction; the handicap is recorded, and the margin failures are not
explained by it.

## Julia-1 as the reranker

Worse than no reranking in both modes: overall recall@1 0.228 pointwise and
0.522 listwise against a 0.804 baseline. Two `periodic` cases exceed its budget
even at a depth of ten, so the listwise figure is a partial run. Its answer also
moves with the option count: on one case it prefers the May meeting to the July
one the question names at three through seven options, and the July one at eight
through ten.

## Jev pointwise as the reranker

Beaten by Jev listwise and not kept. Pointwise took overall recall@1 to 0.837
and holdout to 0.781, but **regressed `update` from 1.000 to 0.875** and broke
`temporal-07`, `cross-01` and `cross-02`, because rescoring every candidate
alone reshuffles ranks that were already right. Listwise reached 0.880 and 0.844
with no category regressing, at a fifth of the cost. A pointwise scorer cannot
say which of two topically relevant memories answers the question.

## A cosine threshold as the read-time relevance signal

`RecallResult.Relevance` carries the closest cosine, because the vector lane
computed it and threw it away. The hypothesis was that exposing it would let a
caller decline when nothing relevant was found, and so escape a trade-off
measured on LoCoMo: instructing the answering model to decline when unsure
scores 0.404 on the 1,018 answerable questions and declines 0.922 of the 446
unanswerable ones, while instructing it to answer what the memories imply
scores 0.474 and 0.482. Seven points on one side cost forty-four on the other.

The signal is real. The fused RRF top score medians 0.0458 against 0.0443 and
separates the two sets with an AUC of 0.604; the closest cosine medians 0.6321
against 0.5325 and separates them at 0.772.

The threshold is not. Declining below it and answering above it was simulated
across the whole set at every threshold from 0.50 to 0.62, and the best lands
at 0.541 against the 0.561 of the decline-when-unsure instruction. The field
shipped anyway, for deciding whether to spend a model call, but the
accuracy claim did not.

What was wrong: a model reading the retrieved memories judges their relevance
better than their geometry does. The abstention gap is real and a threshold
does not close it.

## Where LoCoMo says the loss actually is

The first measurement on a benchmark with published numbers. Ten conversations,
the first twenty sessions of each, one note per session, 1,464 questions of
which 446 are unanswerable. Hindsight reports 89.61 and Backboard claims 90.00
on this set. bluememo's best whole-set score was 0.561.

Splitting the 600 wrong answers by where the gold answer's terms appear, which
needs no model calls, only a query over each store:

| the gold fact was | share | what that means |
| --- | --- | --- |
| in the recalled top 20 | 43% | the answering step, or the fact is present without being usable |
| in the store, outside the top 20 | 34% | ranking |
| absent from the store | 23% | the decomposer did not keep it |

Nothing was lost to forgetting, supersession or expiry: `only superseded
memories` and `only expired memories` are both 0.000 of the gold turns. Whatever
is wrong here, dedup and the forgetting curve did not cause it.

Retrieval by category, session-level evidence recall@20: multi-hop 0.670,
temporal 0.777, open-domain 0.751, single-hop 0.811. Accuracy by category:
multi-hop 0.288, temporal 0.340, open-domain 0.413, single-hop 0.591.
Multi-hop is the weakest on both. It was read as the same weakness as
`cross_note` in the Korean set, and that reading was wrong: a `cross_note` case
expects two sentences, so its recall@1 cannot exceed 0.500, and 0.438 is 87.5%
of that ceiling with recall@3 at 1.000. Both sentences are always in the top
three. LoCoMo multi-hop has no such ceiling, so 0.288 stands on its own, but the
Korean half of the argument does not.

Caveats on the number. The ingestion unit was one note per session, about
twenty-two turns of dialogue, chosen to fit a thirty-minute budget; memory
density was 0.42 per turn against 1.0 in a turn-level pilot, and relative time
words survive unresolved in the store ("Last year" against a gold answer of
"2022"). Turn-level ingestion could not be measured inside the budget: it makes
roughly ten times the decomposer calls and becomes rate-limit bound, stalling
about twenty-two minutes in every attempt. The answering model and the judge
were both `openai/gpt-6-luna`, while the published figures used GPT-OSS-120B
and GPT-4o, so the yardstick is not identical.

## Claims that were wrong

- **Jev returns a one-hot distribution.** It does not. Its relation margin ran
  from 0.110 to 1.000 across 19 distinct values, and criteria keyed by digit and
  by relation name both came back graded. The probes that looked degenerate were
  items Jev finds easy, where it saturates.
- **`choice` naming one winner makes it a poor reranker.** The opposite:
  promoting one candidate and leaving the rest in fused order is a minimal
  intervention that cannot scramble anything, which is why listwise beat
  pointwise.
- **The margin gate is what protects live memories.** On the judge fixture it
  prevented zero unsafe verdicts and cost two correct ones. What abstained was
  the target step: one case led with `updates` at a margin of 1.000 and ended
  `unrelated` only because the target question answered none.

## Iterative selection as the reranker

A `choice` question names one winner and zeroes the rest, so the merged reranker
lifts one memory and leaves the tail in fused order. The hypothesis was that a
question needing two memories wants a reranker that picks a set, so the choice
was run three times, excluding the winner each round and scoring by round.

`cross_note` recall@1 did not move, 0.438 either way, and recall@3 fell from
0.981 to 0.963 overall and from 0.875 to 0.750 on `metadata_date`. Rejected on
both clauses of its bar.

What was wrong: the premise. `cross_note` recall@1 is capped at 0.500 by the
metric and already sits at 87.5% of it, with recall@3 at 1.000, so there was no
headroom for a set-picking reranker to take. Three attempts in one session aimed
at that category before anyone worked out the ceiling.

The run was not wasted. Its table showed `metadata_date` at recall@1 0.000 with
a reranker against 0.500 without one, which is how the defect fixed in #21 was
found.

## How a measurement here has gone wrong before

Four times a harness reported a number that flattered or misdirected the change,
and each was caught by asking what would have to be true for it.

- A monotonic identifier source made ranking deterministic and handed the
  expected memories the lowest identifiers, so they won every score tie.
  Recall@3 read 0.975.
- Undated distractors let an occurrence-range filter exclude six of eight
  candidates for free.
- Recurrence cases written to need a temporal signal put the period in their own
  text, where the lexical lane already had it.
- A category whose cases expect two sentences was read as the weakest in the set
  on recall@1, when that metric cannot exceed 0.500 there. Check a category's
  ceiling before calling it weak.

A fifth kind is worth separating, because it is not flattery. The reranker was
merged on the 46-case set, where no question's date lived only in metadata. Once
those eight cases existed it scored worse overall than no reranker at all. A
change measured on a set that cannot see its failure mode reads as safe.

Ranking ties break on the memory identifier, which `NewIdentifier` draws from
`crypto/rand`, so a fresh store per case orders tied memories differently on
every run. The harnesses inject a fixed-seed source. Five `-count=1` runs
agreeing exactly is the check that this has not come back.

## What the second round measured

All of these ran on LoCoMo with one note per eight turns, fifty memories to the
answerer, and the same ten stores, so only the read path differs. The floors are
the spread between two runs of one arm: 0.024 overall, 0.018 single-hop, 0.013
declined, 0.066 multi-hop.

| change | overall 1-4 | verdict |
| --- | --- | --- |
| the retained note reaches the answerer | 0.665 to 0.713 | single-hop +0.088, five times its floor; declined −0.065, five times its floor |
| the trigger lane removed | 0.665 to 0.665 | nothing moved on either benchmark |
| occurrence as an instant, rendered as the range it holds | 0.669 to 0.693 | one floor; shipped for what it can express |
| every memory carries a time, falling back to when it was mentioned | 0.653 to 0.655 | temporal −0.040; a key on everything carries nothing |

The first and the third line are the same curve seen twice: more context raises
answerable accuracy and lowers abstention, and with no relevance signal a caller
has to pick a point on it. Fifty memories is where that curve flattens and
abstention starts to fall; a hundred buys 0.002 and costs 0.023.

The trigger lane is a table, a model call for every memory settled, and the
phrases' embeddings. Removing it moved nothing on LoCoMo and nothing on the
Korean set, where it was meant to earn its keep because Korean has no tokenizer.
Its unit tests still show it reaching a memory that shares no word with the
question, so what is unmeasured is whether that path matters at a recall limit
small enough for a third lane to have room.

A store upgraded from before the note-origin column keeps no link from its
memories to the notes they came from, so `RecallSources` returns nothing for
them. There is no backfill: the origin identifiers were drawn at settle time and
are not recoverable.

## The two numbers were never comparable

Hindsight's 0.8961 on LoCoMo does not come from Hindsight's repository. Its
eval package says so plainly: LoCoMo "lives in AMB, which owns their datasets,
**prompts, judge and scoring**", and the package only points AMB's
`hindsight-http` provider at a target. So that number was produced by AMB's
answer prompt and AMB's judge.

The 0.713 in the table above was produced by `locomoAnswerInstruction` and
`locomoCorrectnessInstruction` in this repository, both written here. Comparing
them measures two answer prompts and two judges as much as it measures two
memories, and the difference between the prompts is not small: ours never tells
the model to combine several memories into one answer.

What settles it is running bluememo through AMB as a provider, so both numbers
come from one prompt, one judge and one scoring. Until that exists, the gap is
not a measured gap between two libraries.

## Where the remaining failures actually are

Counted over the ten `src2` stores, at the default recall limit, with no model
call: of 61 multi-hop questions, 28 were wrong, and of those 28 the gold answer's
terms were already in what the answerer was shown in 17 cases, partly in 7, and
absent in 4.

So a new retrieval granularity — per-subject observations, which is what
Hindsight's most-used memory type is — would address four of twenty-eight. That
plan is dropped on this evidence. The answer step is where the loss is, which
also matches the earlier finding that 43% of all wrong answers had the gold fact
inside the top twenty.

One thing this measurement cannot be used for: a ceiling. The same term-overlap
count says single-hop could reach 0.785 while single-hop actually scored 0.832,
because a correct answer often shares few words with the gold one. It is valid
only for comparing within the wrong answers, which is what the counts above do.

## More of the same facts is not the answer

AMB publishes what it measured itself, which is the only LoCoMo table where
every row came from one prompt and one judge:

| provider | questions | accuracy | context tokens per query |
| --- | --- | --- | --- |
| hindsight | 1540 | 0.9201 | 36235 |
| cognee | 152 | 0.8026 | 14724 |
| hybrid-search | 1540 | 0.7909 | 22157 |

A bluememo store for one LoCoMo conversation holds around 150 memories, which
at roughly 25 tokens each is about 4000 tokens. The whole store is an eighth of
what hindsight spends on a single query, and `hybrid-search` is chunk retrieval
over raw text with no memory system at all.

So the obvious hypothesis was that the gap is a context budget. It is not. On
one conversation, with one store and one question set and only the recall limit
changed, fifty memories scored 0.387 at about 1300 tokens and the entire store
scored 0.380 at about 4200 tokens. Three times the context, no gain.

Those absolute numbers are depressed and cannot be compared with the table
above: the stores were ingested under a smaller session limit than the run
scored, so most questions had no evidence in the store at all. The comparison
between the two arms is still sound, because both saw the same store and the
same questions.

What it rules out is feeding more of the same material. The remaining tokens
hindsight spends hold something atomic facts do not carry, and the one thing
measured to recover it is the retained note body, which raised single-hop by
0.088. The lever is the source text, not more facts.

## The first number measured on the same footing

bluememo ran through AMB on one LoCoMo conversation, answered by
`gemini-3.1-pro-preview` and judged by `gemini-2.5-flash-lite`, the two models
every row AMB publishes for this split was produced with. Both reached through
OpenRouter, so the route differs from AMB's own runs while the models do not.

| provider | questions | accuracy | context tokens per query |
| --- | --- | --- | --- |
| hindsight | 1540 | 0.9201 | 36235 |
| cognee | 152 | 0.8026 | 14724 |
| hybrid-search | 1540 | 0.7909 | 22157 |
| bluememo, conv-26 | 152 | 0.8026 | 295 |

Per category: multi-hop 0.923 over 13 questions, temporal 0.865 over 37,
open-domain 0.771 over 70, single-hop 0.750 over 32.

Three things this says and one it does not.

It says the harness was the larger part of the gap. The same stores and the same
retrieval scored 0.541 on multi-hop under this repository's answer prompt and
0.923 under AMB's. The diagnostic had already found that 17 of 28 wrong
multi-hop answers held the gold answer in the context they were given, so the
fault was in the answering, and this is how large that fault was.

It says the context cost is the differentiator, by a wide margin. The same
accuracy as cognee on the same 152 questions costs 295 tokens against 14724, and
beating hybrid-search costs 295 against 22157.

It says AMB used k=10, which is a fifth of this library's own default, so the
number was measured at a handicap.

It does not say anything yet about the split. One conversation is 152 of 1540
questions and multi-hop is 13 of them, and conv-26 need not resemble the other
nine. The full split is the number that compares with 0.9201.

## The answer prompt is worth 0.040, and twice I said more

Three arms on one conversation, the same store and the same questions, with
nothing but the answerer changed:

| category | answer only | reasons first | reasons first, gemini |
| --- | --- | --- | --- |
| multi-hop | 0.375 | 0.312 | 0.438 |
| temporal | 0.324 | 0.405 | 0.351 |
| open-domain | 0.364 | 0.364 | 0.545 |
| single-hop | 0.414 | 0.486 | 0.414 |
| overall 1-4 | 0.380 | 0.420 | 0.413 |

Requiring the reasoning ahead of the answer is worth 0.040 overall, which is
1.7 times the floor, with single-hop 0.072 and temporal 0.081. The multi-hop
drop of 0.063 sits inside that category's own floor of 0.066.

Answering with `gemini-3.1-pro-preview` instead of `gpt-6-luna` is a wash at
0.413 against 0.420, trading open-domain and multi-hop for temporal and
single-hop. AMB's own curation notes say a stronger backbone inflates a score
directly; between these two, over these questions, it did not.

So neither the prompt nor the model accounts for the distance between 0.42 here
and the 0.8026 the same library scored through AMB. The explanation was already
written down and then ignored twice: these stores were ingested under a smaller
session limit than the run scores, so most of the questions have no evidence in
the store to find. The AMB run ingested all nineteen of its documents. Only the
within-arm comparison above means anything, and the number that compares with
0.9201 is the full split through AMB.

## On the real footing the failures invert

The thirty wrong answers from the conv-26 run through AMB, counted the same way
as before and costing nothing:

| | this harness | through AMB |
| --- | --- | --- |
| gold terms were in the context shown | 17 of 28 | 3 of 30 |
| gold terms were absent from it | 4 of 28 | 20 of 30 |

A strong answerer that reasons first takes out what is there, so what remains is
missing from what was retrieved. The weakness is retrieval after all, which is
the opposite of what the same count said under the weaker answerer, and the two
are not in conflict: a weak answerer fails on material it was given, a strong
one fails on material it was not.

Where it is missing is the useful part:

| category | wrong |
| --- | --- |
| open-domain | 16 |
| single-hop | 8 |
| temporal | 5 |
| multi-hop | 1 |

Open-domain is over half of the loss and multi-hop is one question. AMB asks for
ten results. Hindsight spends those ten slots on about 3600 tokens each, while a
bluememo memory is around 29, so the slot count is equal and what fills it is not.
The retained note body is what this library has to put in a slot, and that is the
next arm.

## What the retained note is worth on AMB's footing

Same conversation, same store, same ten slots. The only change is that each slot
carries the note its memory came from as well as the memory.

| category | memories only | memories and their notes | questions |
| --- | --- | --- | --- |
| multi-hop | 0.923 | 1.000 | 13 |
| temporal | 0.865 | 0.946 | 37 |
| open-domain | 0.771 | 0.886 | 70 |
| single-hop | 0.750 | 0.688 | 32 |
| overall | 0.803 | 0.868 | 152 |
| context tokens | 295 | 8417 | |

Against what AMB publishes for this split:

| | accuracy | context tokens per query |
| --- | --- | --- |
| hindsight | 0.9201 | 36235 |
| bluememo with notes, conv-26 | 0.8684 | 8417 |
| cognee | 0.8026 | 14724 |
| bluememo, memories only, conv-26 | 0.8026 | 295 |
| hybrid-search | 0.7909 | 22157 |

Single-hop is the one that goes backwards, and the twenty remaining failures say
why: ten of them are single-hop, where the memories-only arm got eight of those
right. The memory is still in the slot, with the conversation around it, so
nothing was lost and the answerer was distracted. A question that wants one
precise fact is answered worse when that fact arrives inside eight thousand
tokens of chat.

So the two arms are a curve, not a ranking, and nothing here knows at read time
which end of it a question wants.

## Where the notes go matters as much as whether they are there

Three arms on conv-26 through AMB, same store, same ten memories:

| category | memories only | a note after each | notes after all of them |
| --- | --- | --- | --- |
| multi-hop | 0.923 | 1.000 | 0.923 |
| temporal | 0.865 | 0.946 | 0.946 |
| open-domain | 0.771 | 0.886 | 0.857 |
| single-hop | 0.750 | 0.688 | 0.719 |
| overall | 0.803 | 0.868 | 0.855 |
| context tokens | 295 | 8417 | 1577 |

Single-hop recovers from 0.688 to 0.719 once the memories are contiguous, which
is what this library's own harness had already shown: it appends the notes as one
trailing block and measured single-hop rising. Splitting ten facts with ten
stretches of conversation is what broke a precise lookup, and the facts being
present was never the problem.

The third arm changed two things at once and the entry says so: the layout, and
a cap of four distinct notes against one per memory. So 1577 tokens against 8417
is not attributable to the layout, and only the single-hop recovery is.

Against what AMB publishes: hindsight 0.9201 at 36235 tokens, cognee 0.8026 at
14724, hybrid-search 0.7909 at 22157. The third arm is above both of the latter
at a fourteenth and a ninth of their context.

## One conversation cannot carry a per-category claim

A fourth arm settled this by accident. Raising the cap on notes from four to ten
*lowered* the context from 1577 tokens to 1515, which can only mean the cap
almost never bound: the top ten memories of a question come from a handful of
origins. So two arms that were meant to differ are the same configuration, and
they scored single-hop 0.719 and 0.812.

That is a 0.093 swing between two runs of one setup, which puts a number on the
noise that the earlier entries should have carried:

| arm | overall | one standard error | context tokens |
| --- | --- | --- | --- |
| memories only | 0.803 | 0.032 | 295 |
| a note after each | 0.868 | 0.027 | 8417 |
| notes after all, four | 0.855 | 0.029 | 1577 |
| notes after all, ten | 0.862 | 0.028 | 1515 |

Per category at this sample size: multi-hop 0.074 over 13 questions, single-hop
0.077 over 32, temporal 0.056 over 37, open-domain 0.050 over 70.

What survives: the notes are worth about 0.06 overall, roughly two standard
errors, and every arm carrying them lands between 0.855 and 0.868 where they
cannot be told apart. What does not survive is the entry above claiming the
layout recovered single-hop. That comparison is 1.2 standard errors, which is
not a finding, and the entry was written as though it were.

The lesson is about the instrument. 152 questions give a per-category error
between 0.05 and 0.08, so any per-category difference smaller than about 0.15
means nothing here. The full split is 1540 questions and is where a category
claim can be made.

## The budget was the gap, and the test that said otherwise was broken

On conv-26 through AMB, with the memories contiguous and their notes after them,
asking for fifty memories instead of ten:

| category | memories only | ten and notes | fifty and notes |
| --- | --- | --- | --- |
| multi-hop | 0.923 | 0.923 | 1.000 |
| open-domain | 0.771 | 0.871 | 0.929 |
| single-hop | 0.750 | 0.812 | 0.938 |
| temporal | 0.865 | 0.865 | 0.946 |
| overall | 0.803 | 0.862 | 0.941 |
| context tokens | 295 | 1515 | 9481 |

hindsight scores 0.9201 over the full split at 36235 context tokens per query.
This is 0.941 at 9481, which is ahead of it on a quarter of the context. The
standard error here is 0.019, so 0.021 of difference is 1.1 of them: on one
conversation this is not a significant lead, and it is a lead.

The entry above headed "a wider context does not close the gap" is withdrawn.
Its arms ran on stores ingested under a smaller session limit than the run
scored, so most questions had no evidence to find and no amount of context could
help. That was written down in the entry itself and still read as a result about
context. On a store that holds its conversation, the curve is not flat at all:
295 tokens to 1515 to 9481 gives 0.803 to 0.862 to 0.941.

Two things to carry forward. AMB asks for ten results and a result means 3600
tokens to hindsight and 29 to a bluememo memory, so matching the count is not
matching the budget, and the budget is the axis a reader should compare. And the
flat curve measured earlier was an artifact of a crippled store, which is the
fourth time in this file a measurement has flattered or maligned itself through
its fixture.

## One AMB conversation moves 0.046 between two runs of one configuration

The same conversation, the same configuration, the whole pipeline twice:

| category | first | second | questions |
| --- | --- | --- | --- |
| multi-hop | 1.000 | 0.923 | 13 |
| open-domain | 0.929 | 0.900 | 70 |
| single-hop | 0.938 | 0.875 | 32 |
| temporal | 0.946 | 0.892 | 37 |
| overall | 0.941 | 0.895 | 152 |
| context tokens | 9481 | 9537 | |

0.046 apart, which is 2.1 standard errors. The questions are identical, so this
is not sampling: each run re-ingests, the decomposition answers differently, and
a different store answers the questions. That variance sits on top of the
answerer's own.

So the entry above reporting 0.941 against hindsight's 0.9201 reported one draw
from a distribution whose mean over these two runs is 0.918. bluememo straddles
that number on this conversation rather than beating it, and the projection built
on 0.941 is withdrawn with it.

What the two runs agree on is the cost: 9481 and 9537 context tokens, against
36235. A quarter of the context for the same band of accuracy is not a sampling
artifact.

The instrument rule that follows: a configuration measured on one conversation
has an error near 0.025 from sampling and another 0.046 of run-to-run spread, so
one conversation cannot separate two configurations closer than about 0.07, and
it cannot be compared with a full-split number at all. Replicate, or run the
split.

## A statement that is vaguer than its text cannot be found

The conversation says one speaker called the thing a cup; the statement settled
from it says the children made a pot. The place a speaker named is stored as the
phrase that referred to it. Neither fact can answer a question about what the
text said, and no retrieval recovers what was never written down.

So the two rules about pronouns and about phrases standing in for names became
one: a statement is never vaguer than the text it came from, which covers the
word for a thing, its kind, its count and its day alike.

Measured by re-ingesting one conversation and asking, for every question whose
answer appears in the conversation, whether the answer also appears in the facts
it settled into. No answering and no judge, so an instruction can be tried for
the cost of one ingestion:

| instruction | answers that survived |
| --- | --- |
| before | 0.810, 111 of 137 |
| after | 0.861, 118 of 137 |

Seven of the twenty-six that were being lost came back, and a fact costs what it
cost before. `benchmarks/decomposition/survival.py` is the measurement, and its
README says why word overlap makes it useless as an absolute number and fine as
a comparison.

## Many cheap facts beat few expensive ones

On conv-26 through AMB, the four points of the same curve:

| what the answerer was given | accuracy | context tokens |
| --- | --- | --- |
| ten memories | 0.803 | 295 |
| ten memories and their notes | 0.862 | 1515 |
| fifty memories | 0.875 | 1440 |
| fifty memories and their notes | 0.895 and 0.941 | 9481 |

Fifty memories beat ten memories with their notes, on fewer tokens. What the
notes bought at ten was room the memories were not being given: the questions
that needed several facts had only ten to choose from, and the conversation was
standing in for the missing ones. Given fifty, the raw text earns 0.043 more for
6.6 times the context.

A memory is 29 tokens and a hindsight document is about 3600, so fifty memories
are less than half of one of them. The compression is what makes the breadth
affordable, which is the argument this library was built on.

## Deciding a decomposition on one conversation (retracted)

Three decompositions were measured on conv-26 at k=50 and reported as a
verdict. The verdict does not hold.

| decomposition | memories | survival | accuracy | SE |
| --- | --- | --- | --- | --- |
| forbid a vaguer statement | 267 | 0.810 | 0.8750 | 0.027 |
| the three losses named | 332 | 0.912 | 0.8684 | 0.027 |
| said before propositions | 483 | 0.971 | 0.8289 | 0.031 |

The gap that sent the last one back is 0.046, which is 1.69 SE, and it
is the same size as the spread between two runs of one configuration
measured earlier the same day (0.941 and 0.895). The three-rule difference is
0.24 SE. Paired over the same questions, seventeen answers broke and
ten were fixed: McNemar puts that at p around 0.4.

So the three sit inside each other's error. The revert commit states
them as a finding and it should not have. A decomposition is chosen on
a split, where n is 1540 and the standard error is 0.0085, not on one
conversation where it is 0.027 and a rerun moves the number by more
than the effect.

What remains true is the mechanism, not its size: splitting a statement
puts a fact and its qualifier in different memories, and a recall of
fifty returns statements. The birthday that came back as a celebration
one day earlier is a real regression. Whether the mechanism costs
anything on average is unmeasured.

Survival is still anti-correlated with accuracy across the three, and
that part is not a sample-size artifact: it rises by arithmetic when
statements split.

## Bridge facts: the gap has a name, and 50 slots cannot buy it (2026-10-02)

A question names the fact it wants and not the fact that interprets it. Asked
what area a flood hit, the lanes return "a nasty flood hit John's old area",
which answers the query's words; the answer lives in "John wants to work on
improving West County, which he describes as his old area", which shares no
word with the question and sits in another note. `withSiblings` reaches only
the top hit's own note, so it never arrives. Hindsight carries an entity graph
and 36,235 context tokens per query and does not have this problem.

Verified against the store, so the diagnosis is not a guess: `West County` is
present in a memory without any extraction change, and absent from the context
that question was answered from. Extraction is not the cause, the answerer is
not the cause, and neither is context volume.

Bridging was implemented and works: each retrieved memory queries for its own
nearest neighbour in another note, using the embeddings already loaded, with no
model call and no entity model. A bridge spends one of the limit's slots.

| conv-44, 6 notes | accuracy | paired vs k=50 |
| --- | --- | --- |
| k=50 | 0.9187 | — |
| k=58 | 0.8943 | +3, −6 |
| k=50, 8 bridges | 0.8699 | +3, −9 |

conv-43 repeats it: +3, −8, 0.8652 → 0.8371.

Both units gain exactly three questions, so the mechanism does what it claims,
and both lose eight or nine. Eight more ranked memories lose six, so the loss
is the slots and not the bridges alone, and a bridge is worth less than rank
51. **k=50 is an optimum, not a floor.** Ranks 43 to 50 carry answers, and
every axis pushed past the current point this day came back flat or negative:
finer statements (0.875 → 0.829), 2.2× rerank depth (identical to four
decimals), siblings for every hit (0.829 → 0.796), twelve notes instead of six
(−0.017 and −0.034), eight more slots (−0.024), bridges (−0.049).

The mechanism was deleted. What survives is the name for the remaining gap and
the measurement that a denser store pays for it: bluememo fits an answer into
every slot, so a slot spent on interpretation is a slot taken from an answer.

## Where this stands against hindsight (2026-10-02, 885 questions)

One configuration throughout, measured through AMB with the answer and judge
models every published row on this split used, and compared question by
question against hindsight's own per-unit results rather than against the
1,540-question average. Two of the six units were never used to choose
anything.

| unit | bluememo | hindsight | |
| --- | --- | --- | --- |
| conv-26 | 0.9342 (142/152) | 0.9408 (143) | −1 |
| conv-30 | 0.9753 (79/81) | 0.9136 (74) | **+5** |
| conv-41 | 0.9408 (143/152) | 0.9474 (144) | −1 |
| conv-42 | 0.8794 (175/199) | 0.8945 (178) | −3 |
| conv-43 | 0.8652 (154/178) | 0.8820 (157) | −3 |
| conv-44 | 0.9187 (113/123) | 0.9350 (115) | −2 |

| 885 questions | accuracy | tokens per query |
| --- | --- | --- |
| hindsight | 0.9164 | 36,235 |
| bluememo | 0.9107 ± 0.0096 | **6,228** |

Ten questions separate them, which is 0.59 SE, so the accuracies are not
distinguishable. The unit record is 1–5, and every loss is one to three
questions, so the direction is consistent even where the size is not
measurable. Turning the source notes off gives 0.897 at about 1,400 tokens,
within noise of this and at a twenty-sixth of hindsight's context.

The configuration: relative times and spans resolved out of statements, a
speaker's stated feelings and judgements kept, six source notes carried as a
separate block with the day each was said, a memory with no occurrence
rendered with the day it was recorded, k=50, lane depth 400, rerank depth 200
batched.

Judge noise bounds what any of this can settle. Two runs of one configuration
differ by up to 0.046 on a single unit, and a judge call scored two
byte-identical answers correct and incorrect. A ten-question difference on 885
sits under that, and the full 1,540 would leave it near one standard error.

## The paired test, which the unit record was hiding (2026-10-02)

AMB publishes hindsight's answer for every question, so the two can be compared
question by question instead of average against average. On the 885 shared
questions:

| | count |
| --- | --- |
| both right | 775 |
| bluememo only | 31 |
| hindsight only | 36 |
| neither | 43 |

McNemar gives 0.24 against a 3.84 threshold, so the five-question difference is
noise. The 1-5 unit record read as consistent inferiority and the discordant
pairs say otherwise: the two systems answer different questions rather than
more of them.

Where they differ is structural and splits cleanly:

| category | bluememo only | hindsight only |
| --- | --- | --- |
| multi-hop | **6** | 2 |
| temporal | 4 | **11** |
| open-domain | 11 | 14 |
| single-hop | 10 | 9 |

bluememo answers three times as many multi-hop questions that hindsight
misses, which is what atomic facts are for: a question needing several facts
gets several facts rather than a chunk that holds some of them.

The temporal column has a cause worth naming. Those golds are phrased against
another date — "The week before 9 June 2023", "two weekends before 17 July
2023" — and bluememo answers with the absolute range it resolved, which the
judge scores as a different week. Hindsight carries the raw conversation, so
"last week" survives into its answer in the gold's own wording. Resolving
relative times out of statements won eight temporal questions today and loses
these, and no decomposition rule reaches both: one answers the question, the
other matches the phrasing.

Hindsight spends 36,347 tokens on the 36 it alone answers. bluememo spends
6,202 on its 31.

## The picture a reader of the conversation saw

One LoCoMo turn in five shares a picture, and the dataset carries its
description: 1,226 of 5,882 turns hold a `blip_caption`. The AMB provider
rendered `speaker` and `text` and nothing else, so none of those descriptions
reached bluememo, while hindsight passes the document through unrendered and
reads every one. Seven of the sixteen questions hindsight alone answered named
something living in a caption: a slogan on a poster, the text of a sign on a
door, a cup with a dog's face on it, a car with a broken windshield. Those had
been written off as photo content no text memory could reach, which was wrong.

Rendering the caption into the turn is the fair thing to do and it changes
nothing.

| unit | questions | without | with the caption | hindsight |
|---|---|---|---|---|
| conv-26 | 152 | 142 | 146 | 143 |
| conv-30 | 81 | 79 | 78 | 74 |
| conv-41 | 152 | 143 | 140 | 144 |
| conv-42 | 199 | 175 | 176 | 178 |
| conv-43 | 178 | 154 | 151 | 157 |
| conv-44 | 123 | 113 | 115 | 115 |
| total | 885 | 806 | 806 | 811 |

The per-unit moves are +4, −1, −3, +1, −3, +2. They sum to zero and each sits
inside the 0.046 spread two runs of one configuration already show, so this is
churn rather than a result. Context went from 6,228 tokens to 6,816.

The part of the hypothesis that was wrong is the part that assumed new content
is free. A caption is real content and the recall budget is fifty slots, so
every caption that enters displaces something that was already answering a
question. Plain extra slots measured negative here before, and this is the same
finding arriving by a different road: at this budget the store is not short of
material, it is short of room.

The provider keeps the caption, because an adapter that silently drops a field
the comparison reads makes every number after it unreadable. The accuracy claim
goes away.

## Follow-up queries after the first recall (2026-11-27)

The hypothesis came from MeMo (arXiv 2605.15156), whose appendix J.2 reports
that an answering model allowed to ask again after reading what came back does
far better than one that asks once. Here the answerer read the memories its
question recalled and wrote up to three further queries for what was still
missing. Each was recalled at the same limit and the new memories were appended.

LoCoMo, ten conversations at a session limit of 10, 499 answerable questions,
every arm on one set of stores. `z-ai/glm-5.3-flash` decomposed, answered and
graded, EmbeddingGemma 2 (Q8_0 under llama.cpp) embedded, and
`~typesafe/jev-latest` judged and reranked. The entries above used another
embedder and another answerer, so these numbers compare only with each other.
Two runs of one arm differ by 0.026 overall.

| arm | memories shown | overall 1 to 4 | multi-hop |
| --- | --- | --- | --- |
| one query, limit 12 | 12 | 0.669, 0.695 | 0.426, 0.443 |
| limit 12 and follow-up queries | 16.6 on average | 0.693, 0.683 | 0.508, 0.557 |
| one query, limit 17 | 17 | 0.731, 0.721 | 0.557, 0.541 |

The follow-up arm did not beat its own baseline overall, and it lost to a single
query that showed the same number of memories. Its multi-hop gain is the gain of
seeing five more memories. The answerer asked again on 77% of questions, so the
price was a model call on most recalls.

What was wrong: the paper's memory is a model that answers a sub-question, so
asking again reaches something the first answer did not hold. A recall here
returns ranked statements, and a second query mostly reaches what a deeper first
one had already ranked.

**Untested:** more than one round, and an answerer told to ask less often.

## The decline grade counts a corrected premise as an assertion

Found while reading the same runs. Of nine unanswerable questions that one arm
lost in both of its runs, four were answered by correcting the question: asked
about Andrew's four dogs, the answer said the dogs are Audrey's and Andrew has
none. `locomoDeclineInstruction` asks whether the answer says the information is
not available, so it grades that answer as an assertion.

Regrading every unanswerable answer with an instruction that also accepts a
corrected premise moved the decline rate at a limit of 12 from 0.794 to 0.868,
and at 50 from 0.785 to 0.908. Under the harness's own grade the rate is flat
from 12 to 50; under the regrade it rises with the limit. The instruction in the
harness is unchanged, so a comparison of decline rates between two arms that
show different memories carries this error.

## Record rows rewritten as sentences for the judge

A store standing on a host's record sees the record's rows as compact JSON
objects, keys and identifiers included. The hypothesis was that the judge
would recognise a statement as known more often if each row were first
written as a sentence by the record's owner, so that `endDate` read as a
deadline and `in_progress` as under way.

`record_row_eval_test.go` with `testdata/record-row-eval.json` holds thirty
cases over tasks, attendance, people, deals and activities: fifteen
restatements of a row and fifteen that update, extend or have nothing to do
with one. Each case is judged twice with the same candidates, once as rows
and once as sentences. Three runs with `~typesafe/jev-latest`:

| arm | same known | other called same | relation right |
| --- | --- | --- | --- |
| rows | 12, 12, 14 / 15 | 0 / 15 each run | 25, 25, 27 / 30 |
| sentences | 11, 11, 11 / 15 | 0 / 15 each run | 23, 23, 25 / 30 |

Rows did as well or better in every run, and neither arm ever called a
different fact the same. The judge reads a row's field names well enough. The
sentences were templates written for this measurement; a better template
might close the gap but would not open one large enough to pay for a writer
per kind of record. **The record reaches the judge as it answered.**

## Embedding a run's record rows instead of ranking them by wording

`bluememo.Statements` ranks a host's record rows by shared character pairs.
The hypothesis was that the store's embedder would put the row a statement
restates nearer the top, especially when the statement paraphrases the row.

`record_row_candidate_eval_test.go` with `testdata/record-row-pools.json`
ranks thirty-five statements against pools of 10 to 35 rows shaped like what
one tool call answers, label rows included. Ten of the statements paraphrase
their row instead of quoting its title. With `embeddinggemma-2` (Q8_0, through
llama.cpp, with its query and document prompts):

| ranker | recall@1 | recall@2 | recall@3 | recall@5 |
| --- | --- | --- | --- | --- |
| wording | 29 | 32 | 33 | 35 / 35 |
| embedding, statement as document | 25 | 33 | 35 | 35 / 35 |
| embedding, statement as query | 27 | 33 | 34 | 35 / 35 |

Every ranker put the row in the top five every time. Wording led at the top,
and the embedder did not earn the call it costs. The misses at the top were
attendance rows for all three: a time said as "아침 9시 전" against
`08:42:10`. **Record rows are ranked by wording.**
