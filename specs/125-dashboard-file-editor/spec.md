# Feature Specification: Dashboard workflow and prompt editor

**Issue**: #125  **Status**: Draft  **Areas**: area:dashboard, area:docs

## User Scenarios and Testing

### User Story 1 - Fix a workflow file from the dashboard (Priority: P1)

An operator who spots a broken workflow on the Workflows page opens it in
the dashboard, corrects the text, and saves. The save checks the new
content with the same checks the command-line validation runs before
anything is written, keeps the previous version as a backup, and then
offers a reload so the running loops pick the change up.

**Independent test**: open a workflow file with a known validation error,
correct it, save, and confirm the file on disk changed, the previous
version was kept as a backup, and a reload is offered.

**Acceptance scenarios**:

1. Given a workflow file open in the editor, When the operator saves
   content that fails validation, Then nothing is written and the findings
   are shown next to the unsaved text.
2. Given a workflow file open in the editor, When the operator saves
   content that passes validation, Then the file is replaced, the previous
   version is kept as a backup, and the page offers a reload.

### User Story 2 - Fix a prompt file a workflow references (Priority: P1)

An operator follows a prompt reference from the Workflows page, edits the
prompt text, and saves with the same safety as a workflow save: the checks
the command-line validation runs for that kind of file pass first, the
previous version is kept, and the operator's text is never silently
discarded.

**Independent test**: open a prompt file from a workflow reference, save a
valid change, and confirm the file and its backup on disk; then save an
invalid change and confirm nothing is written.

**Acceptance scenarios**:

1. Given a prompt file referenced by a workflow, When the operator opens it
   from the Workflows page, Then its current content is shown editable.
2. Given edited prompt content, When it fails the validation checks that
   apply to that kind of file, Then nothing is written and the findings
   are shown next to the unsaved text.

### User Story 3 - Never silently overwrite a concurrent change (Priority: P1)

Two changes reach the same file: the operator has it open in the editor
while something else on the host changes it on disk. The save is refused,
the page says the file changed, the operator's text stays in the editor,
and the operator can reload the file from disk.

**Independent test**: open a file, change it on disk, attempt a save, and
confirm the refusal, the preserved text, and the reload option.

**Acceptance scenarios**:

1. Given a file opened in the editor, When the file on disk changes before
   the save, Then the save is refused, the page states the file changed,
   and the operator's text is preserved with an option to reload.
2. Given an unchanged file, When the operator saves, Then the save proceeds
   normally.

### User Story 4 - Keep file content local-only (Priority: P2)

A viewer reaches the dashboard over a non-loopback bind. No workflow or
prompt content is shown or editable there: the Edit action is hidden and
the page shows one line explaining why, so no unauthenticated viewer over
the network sees prompt text.

**Independent test**: bind beyond loopback and confirm the Workflows page
shows no Edit action, shows the one-line explanation, and serves no file
content.

**Acceptance scenarios**:

1. Given a non-loopback bind, When the Workflows page renders, Then there
   is no Edit action and one line explains the editor is unavailable.
2. Given a non-loopback bind, When file content is requested directly, Then
   it is not served.

## Requirements

- **FR-001**: The system MUST offer an edit action on the Workflows page
  for each workflow file of a project and each prompt file those workflows
  reference, and for no other content.
- **FR-002**: The system MUST reject any edit request whose target leaves
  the project, including path traversal and symlinks that resolve outside
  it.
- **FR-003**: The system MUST run the same validation the command-line
  validation runs for that kind of file on the new content before writing,
  write nothing on failure, and show the findings next to the unsaved text.
- **FR-004**: The system MUST keep the previous version as a backup before
  each successful write and replace the file atomically.
- **FR-005**: The system MUST record a fingerprint of the file content when
  the editor opens it and refuse a save when the file on disk no longer
  matches, preserving the operator's text and offering to reload from disk.
- **FR-006**: The system MUST offer a reload after a successful save, using
  the reload action defined alongside this work.
- **FR-007**: The system MUST show and allow editing of workflow and prompt
  content only when bound to loopback; on any other bind the Edit action
  is hidden, no file content is served, and the page shows one line
  explaining why.
- **FR-008**: The system MUST accept saves only as state-changing requests
  carrying the anti-forgery token, while every other previously removed
  write route stays removed.
- **FR-009**: The system MUST document the editor and when it is available
  in the operator guide.

## Acceptance Criteria

- **AC-1**: The Workflows page shows an Edit action for every workflow
  file and every prompt file it references, and no Edit action for any
  other content (covers FR-001).
- **AC-2**: A save targeting a path outside the project, including via
  traversal sequences or an escaping symlink, is refused and nothing is
  written (covers FR-002).
- **AC-3**: Saving content that fails validation writes nothing to disk
  and the editor shows the findings beside the still-present unsaved text
  (covers FR-003).
- **AC-4**: Saving valid content replaces the file, the previous version
  is retrievable as a backup, and a partial write never leaves a
  half-written file (covers FR-004).
- **AC-5**: When the file on disk changed after the editor opened it, the
  save is refused, the page states the file changed, the operator's text
  is intact, and reloading shows the current disk content (covers FR-005).
- **AC-6**: After a successful save the page offers a reload that applies
  the change to the running loops (covers FR-006).
- **AC-7**: On a non-loopback bind the Workflows page shows no Edit action,
  shows one line explaining the editor needs a loopback bind, and no
  workflow or prompt content is viewable or editable (covers FR-007).
- **AC-8**: The previously removed editor and backup-restore routes stay
  unavailable, and the new save routes reject requests without a valid
  anti-forgery token (covers FR-008).
- **AC-9**: Automated tests cover an invalid save that writes nothing, a
  valid save that writes the file and the backup, a refused conflicting
  save, a refused outside-project path, and a non-loopback bind with no
  editor (covers FR-001 through FR-007).
- **AC-10**: The operator guide describes the editor, its validation,
  backup, conflict and reload behaviour, and that it is available only on
  a loopback bind (covers FR-009).

## Edge Cases

- The file is deleted on disk between opening and saving: the save is
  refused as a conflict, the operator's text is preserved.
- The file is empty or the new content is empty: validation decides, and
  its findings are shown rather than silently accepted.
- A prompt is referenced by more than one workflow: editing it from any
  referencing workflow edits the same file with the same guarantees.
- Two saves race: the second save sees a changed fingerprint and is
  refused rather than overwriting the first.
- A symlink inside the project points outside it: the request is refused
  as leaving the project.

## Out of Scope

- Editing agent or schedule settings (handled separately).
- A diff or merge view for conflicting versions; reload replaces the
  editor content.
- Editing from any page other than the Workflows page, or any file kind
  other than workflow files and the prompt files they reference.
- Authentication for the dashboard; loopback binding remains the
  protection, consistent with the existing dashboard actions.

## Clarifications

- None. Dependencies settle the open points: the anti-forgery and bind
  rules come from the completed CSRF work, the reload action comes from
  the reload work, and backup and validation behaviour reuse what the
  codebase already does.
