# Spec Delta

## ADDED Requirements

### Requirement: A session assigns itself only from no unit
`POST /session/assign {id, unit}` SHALL move the session to the unit with the effect of a move on the
page, and answer `{ok: true, unit}`. It SHALL refuse with `{ok: false, reason}` an unknown, archived
or parked unit, a session that is already in a unit (set on the page, or because exactly one active
unit lists its repo), and a session the feed does not list. Only a session in no unit or in the
"Which unit?" group SHALL be assigned. It SHALL NOT create a unit. It SHALL follow the rules of the
other `/session/*` routes: no `Origin` header, local hosts and `host.docker.internal`.

#### Scenario: Already in a unit
- **GIVEN** a session in the unit that lists its repo
- **WHEN** it posts an assignment to another unit
- **THEN** the answer is a refusal and nothing is written

### Requirement: /cu:context proposes units
When the context has no unit and the owner's prompt says what the work is, `/cu:context` SHALL fetch
`GET /session/units` and, when one to three units clearly fit, propose them with the reason;
otherwise it SHALL say nothing more. It SHALL ask once per session, SHALL NOT hold up the work and
SHALL assign nothing without the owner's pick; on the pick it SHALL post the assignment and fetch the
context again.

#### Scenario: The owner picks
- **GIVEN** a session with no unit and a prompt that fits one unit
- **WHEN** the owner picks the proposed unit
- **THEN** the session posts `/session/assign` and loads that unit's context
