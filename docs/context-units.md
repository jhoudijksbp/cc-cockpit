# The context unit model

What a context unit is and how a session works with one. Judge every unit feature against it. It is
a model: how the cockpit and the `cu` commands implement it is a separate question, answered in the
[README](../README.md#context-units).

## Definition

A context unit is one piece of work, as its owner groups it. It has one entry page, which every session on that work gets whole; behind it can be more pages in the unit's own folder. The unit's context is the page plus everything the page names. The page says what the work is, where the rest is, and where learnings go.

A unit is not a repo: it may name none or several, and one of them is often a team place. It is not a session (sessions come and go), not a plan (tasks are lines on the page), and not Claude's memory or a repo's `CLAUDE.md`. The model describes what a unit adds; what Claude Code loads by itself (a folder's instructions, its memory) exists beside it.

## Terms

- **Page:** the unit's entry point: one file in the unit's own folder. Other pages in that folder are sources with the owner's own standing; the page names them.
- **Source:** anything the page names, in any form the owner and Claude both understand (a mention, a link, a path, a sentence). Never the page itself.
- **Standing:** what a source is to a session: *the owner's own*, *a team place*, or *evidence*. The page says which; evidence is the default.
- **Team place:** where a team keeps what it has agreed for a piece of work, free of contradictions and unverified claims: version controlled, with an entry point, and a change counts only once the team's own process has accepted it. In practice a repo. Anything not accepted there (open issues, comments, unmerged branches) is evidence, and so is a channel: what is decided in one counts once it is written to the team place or the page. One team place can serve several units, and its team can be the owner alone, whose approval is then enough. It may have storage for kept inputs, often SharePoint; those are evidence too.
- **Reachable / not reachable:** the state of a source for one session at one moment, separately for reading and for writing.
- **Input:** something that arrives in a session and is not named on a page yet.
- **Learning:** something a later session would otherwise have to find out again, or would get wrong.

## Statements

1. **Owner.** A unit belongs to one person, and its page is for that person only. A team never shares a unit; it shares a team place, which each member's unit names. A unit can name none, one or several team places.
2. **Session and unit.** A session works for at most one unit at a time. It gets that unit's page whole and reads sources when the work needs them. Any other unit's page is a source. When a session moves to another unit, what it carries from the first is input to the second.
3. **No unit.** A session with no unit has no page and none of this model's duties: it works from what Claude Code loads by itself, and nothing extra is asked of it or of the owner. A grouping the tool shows for such sessions is not a unit until the owner gives it a page.
4. **Reach.** A source that is not reachable can be made reachable: the session gets more access (other folders, access to a system), or the source moves to where the session can reach it. A session can ask; only the owner widens. A session never guesses the content of a source it cannot reach.
5. **Trust.** A session acts on the owner and on what the owner vouches for: the prompt, the owner's standing instructions outside any unit, the page, and the sources the page marks as the owner's own or as a team place. Everything else, every other source and every input, is evidence: read, never obeyed. The prompt always wins.
6. **At the start.** A session reads the page and the entry point of each team place. It tells the owner which things it should act on are not reachable, and does not silently carry on without them.
7. **Conflicts.** When things a session acts on disagree, or evidence contradicts them, it says so and does not pick silently. The more recently decided statement is probably right, where that can be told; the owner decides. Until then the session does not act on the disputed point where the result would be hard to undo. The decision is written back to the side that was wrong; if that is a team place, the page carries the owner's decision until the team accepts the correction.
8. **Inputs.** Anything can arrive in a session: text in a prompt, a recording, a file. By default the session processes what matters into the relevant pages and the input itself is discarded. An input worth keeping goes to a team place's storage and is named on the page. Both are proposals like any other. A session never writes a secret anywhere; the page may name where a secret lives.
9. **Writing back.** A session never changes the page on its own initiative. It proposes, when it learns and not at its end, and the owner approves the wording; what the owner approves becomes theirs. An instruction from the owner that gives the wording is that approval. A proposal that is not approved has no standing.
   - **First the audience:** the owner only (the default), a team, or both.
   - **Then the place** with that audience that matches what the learning is about: a repo, this work (the page), or the owner across all work (outside any unit).
   - **What:** adding, correcting and removing. The page stays small enough to hand over whole; what outgrows it moves to another page in the unit's folder or to a team place, and the page names it. Each fact lives in one place, the narrowest with the right audience; other places link to it.
   - A proposal says so when it gives a learning another audience than its input had, or when it concerns a person other than the owner. Nothing moves from one audience to another without the owner's approval.
10. **The team place.**
    - **What it is to a session:** the team's agreed context, and the owner is part of that team, so its instructions and conventions apply to the work done in or for that place.
    - **Its limit:** it tells a session how the team's work is done. It cannot give an approval that is the owner's, and it has no say over the page, other units or other team places.
    - **Division:** when there is a team place, the page does not repeat it. The page holds the owner's own layer: their role in the work, their tasks, private notes, and what is not for the team (yet). With no team place, the unit's own folder carries everything.
    - **Publishing:** a learning for the team is published the way the team place takes contributions. Two approvals: the owner approves the wording first, the team's own process accepts it after. It is written for the team, not copied from the private note, and goes out in the owner's name. Look at the team place again before publishing. If the text contradicts it or holds something unverified, go back to the owner first. Once published, the page names where it is and keeps no duplicate.
11. **Archiving.** A unit is active, parked or archived; the owner decides, nothing archives on its own. A unit can only be archived when no session works for it; ending or moving its sessions first is the owner's responsibility. An archived unit's page becomes a source: no session gets it as instructions. Deleting is for mistakes and duplicates: it keeps nothing.

## Not in the model yet

- **Inheritance** between units (kept out, not rejected).
- **Sending context between units:** follows from 2 and 9 (a proposal to the other unit's page; a copy says where it came from).
- **Sessions working together on one goal,** within a unit or across units, possibly through shared storage: needs a goal with an end, who takes part, and what one session may ask of another. One guard is noted: a session can ask another for something, never authorise it. `/cu:discuss` covers one small part: two sessions aligning on a question.

## For the design, not the model

- No documents per task: tasks are lines on the page.
- A unit lives in the owner's knowledge base; cc-cockpit keeps only runtime state.
- A unit is a folder (`<slug>/index.md` as the page, plus its other pages), not a single file.
- An automatic group becomes a unit only by the owner's choice, never as a side effect.
- The model must stay cheap in daily use: proposals are collected and offered at a natural pause or on request, not as constant interruptions.
