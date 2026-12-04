# mrboard

A kanban board of GitLab merge requests and their review status, used at team standups.

## Merge requests

**Author**:
The person responsible for an MR in mrboard. This is the current assignee when one is set,
or the person who opened the MR when it is unassigned.
_Avoid_: owner, assignee (as a synonym for Author)

## Point of view

**Point of view**:
The board seen from one user: only the MRs that **concern** them, grouped into **lanes**.
_Avoid_: ME filter, my MRs filter

**Concerns**:
An MR concerns a user when they opened it, are its current assignee, are a **required reviewer**,
or are a **participant**.
_Avoid_: relevant, involves

**Lane**:
A column of a **point of view**, saying what the MR needs from or for that user: Working, Rework,
Waiting for Reviews, Reviewing, Approved.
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
