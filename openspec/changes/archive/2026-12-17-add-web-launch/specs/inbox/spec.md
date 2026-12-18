# Spec Delta

## MODIFIED Requirements

### Requirement: Jump to a session
Enter on a row SHALL go to the session: when a tmux pane runs the `docker run` that started its
container, tmux SHALL switch to that window and pane and Ghostty SHALL be brought to the front;
otherwise, when a terminal (tty) of a Ghostty tab runs it, that tab SHALL be focused. The inbox
window SHALL stay open as it was, so the user can come back to it. The same action SHALL serve
`cockpit jump`, the notification click and the web page. When no pane or tab can be found, or
two terminals started a container at that moment, the reason SHALL be said plainly.

#### Scenario: Session runs in tmux
- **GIVEN** a session whose container was started in a tmux pane
- **WHEN** the user selects it and presses Enter
- **THEN** tmux shows that window with that pane active, and Ghostty is in front

#### Scenario: Session runs outside tmux
- **GIVEN** a session whose container was started in a Ghostty tab, not in tmux
- **WHEN** the user selects it and presses Enter
- **THEN** that Ghostty tab is focused

#### Scenario: Session runs nowhere findable
- **GIVEN** a session that no tmux pane and no Ghostty tab runs
- **WHEN** the user presses Enter on it
- **THEN** the inbox says it cannot jump there ("this session does not run in a tmux pane or a Ghostty tab I can find") and stays open
