# Spec Delta

## ADDED Requirements

### Requirement: A move says how to load the new page
After a session is moved to a unit on the page, also by linking it to a task of another unit, the
notice SHALL name the unit and say to run `/cu:context` in the session. After a move to an automatic
group it SHALL only name the group.

#### Scenario: Move to another unit
- **GIVEN** a running session in the unit Alpha
- **WHEN** the owner moves it to the unit Beta
- **THEN** the notice says "Moved to Beta. Run /cu:context in the session to load its page."

#### Scenario: Move to an automatic group
- **WHEN** the owner moves a session to the automatic group of its repo
- **THEN** the notice names the group and does not mention `/cu:context`
