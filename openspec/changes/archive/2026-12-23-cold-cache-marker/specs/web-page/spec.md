# Spec Delta

## ADDED Requirements

### Requirement: Cold cache mark
The page SHALL mark a session that is waiting or your turn and has a context of 100k tokens or more
with the state of its prompt cache. The cache SHALL count as expired one hour after the session's
last state change, or five minutes when the session's model wrote nothing to the 1-hour cache. In
the 20 minutes before that the mark SHALL count down; after it, the mark SHALL show the estimated
price of loading the context again, or no price when the model's price is unknown. Before those 20
minutes, and for other sessions, there SHALL be no mark.

#### Scenario: Cache about to run out
- **GIVEN** a session with 355k tokens of context that has been your turn for 50 minutes
- **WHEN** the page shows it
- **THEN** its row says "cold in 10m"

#### Scenario: Cache ran out
- **GIVEN** the same session on Opus 5.6, 61 minutes after its last answer
- **WHEN** the page shows it
- **THEN** its row says "cold ≈$2.84"

#### Scenario: Small or working session
- **GIVEN** a session with 40k tokens of context that has been your turn for two hours, and a busy
  session with 300k
- **WHEN** the page shows them
- **THEN** neither has a mark
