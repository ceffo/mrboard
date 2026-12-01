# mrboard

A kanban board of GitLab merge requests and their review status, used at team standups.

## Point of view

**Point of view**:
The board seen from one user: only the MRs that **concern** them, grouped into **lanes**.
_Avoid_: ME filter, my MRs filter

**Concerns**:
An MR concerns a user when they are its author or assignee, a **required reviewer**, or a
**participant**.
_Avoid_: relevant, involves

**Lane**:
A column of a **point of view**, saying what the MR needs from or for that user: Working, Needs
Review, Waiting for Reviews, Waiting on Author, Approved.
_Avoid_: phase (a phase belongs to the MR, a lane to the MR as one user sees it)

## Reviewing

**Required approver**:
A member of an approval rule that needs the approval of every eligible member.
_Avoid_: approver (for anyone merely allowed to approve)

**Required reviewer**:
A reviewer whose review the MR cannot do without: a **required approver**, or the sole reviewer.
_Avoid_: mandatory reviewer

**Participant**:
A user who commented on, approved, or requested changes to an MR, whether or not they are a reviewer.
_Avoid_: contributor, commenter
