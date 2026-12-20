# Spec Delta

## MODIFIED Requirements

### Requirement: Two sections
The inbox SHALL show three sections, as the web page's Inbox view does: "Needs you" with the
waiting sessions and those that have been idle (your turn) for less than the idle setting, below
it "Agents at work" with the busy ones, those waiting on background tasks (and any session in a
state the inbox does not know), and last "Idle" with the sessions that have been your turn for
longer. A session moves between them as its state, or the time in it, changes. "Idle" SHALL be
folded by default and show only its count and the setting; `i` SHALL open and close it, and the
cursor SHALL move only over the rows shown. `a` SHALL step the setting through 1h, 4h, 12h, 24h
and never (no session is idle); the default SHALL be 4h. The header SHALL count idle sessions
apart from your turn. Both choices SHALL be kept between runs.

#### Scenario: A session starts working
- **GIVEN** a session under "Needs you" as "your turn"
- **WHEN** the user answers it and its state becomes busy
- **THEN** it moves to "Agents at work"

#### Scenario: Nothing needs the user
- **GIVEN** only busy sessions
- **WHEN** the inbox shows the list
- **THEN** "Needs you" says that nothing needs the user, and the sessions are under "Agents at work"

#### Scenario: A your-turn session goes idle
- **GIVEN** the setting 4h and a session that has been your turn for 5 hours
- **WHEN** the inbox shows the list
- **THEN** it is not under "Needs you" but counted in the folded "Idle (1) · after 4h", and the
  header says "1 idle"

#### Scenario: Open the Idle section
- **GIVEN** a folded "Idle" with one session
- **WHEN** the user presses `i`
- **THEN** its row shows and the cursor can reach it; `i` again folds it and the cursor leaves it

#### Scenario: Change after how long
- **GIVEN** the setting 4h
- **WHEN** the user presses `a` three times
- **THEN** the setting is never, every your-turn session is under "Needs you", and the next start
  of the inbox keeps never
