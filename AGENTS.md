# Project guidelines

## Documentation

### Choose a directory by purpose

| Directory | What belongs here |
| --- | --- |
| `docs/features/` | Feature designs developed through discussion, technical decisions, migration plans, and follow-up design notes. |
| `docs/manual/` | Manuals, operating procedures, interface screenshots, and user-visible change logs for end users, administrators, and operators. |
| `docs/developer/` | Guides for developers on connecting to the system, using its APIs, integrating applications, and following development workflows. Include integration examples here. |

A feature may have documents in all three directories. File each document according to its purpose and link related documents when helpful. For example, put the design of a permission model in `docs/features/`, the steps an administrator follows to configure permissions in `docs/manual/`, and instructions for a third-party application to use the permissions API in `docs/developer/`.

Create `docs/manual/` and `docs/developer/` when there is content for them. Maintain their guides according to the versions they cover. The lifecycle below applies only to feature designs.

### Manage the feature design lifecycle

Whenever a feature needs design documentation, regardless of size, start a dedicated directory at `docs/features/todo/<feature>/` and keep the design materials from discussions there. Choose a short, stable kebab-case name such as `audit-log-export`. A feature can have several design documents in that directory.

The feature directory's parent is the sole indicator of its design lifecycle state.

| Parent directory | When it applies |
| --- | --- |
| `docs/features/todo/` | The feature is proposed, under discussion, in development, or partially implemented. A finalized design stays here until implementation is complete. |
| `docs/features/current/` | The feature is fully implemented and its design documents accurately describe the current system. Before moving it here, check the implementation and correct any differences in the documents. |
| `docs/features/deprecated/` | The proposal has been abandoned or support for the feature has ended. An abandoned proposal can move here directly from `todo/`, even if it was never implemented. |

Keep exactly one directory for each documented feature across the three states. When the state changes, move the entire directory, preserve its name, and update affected links throughout the repository.
