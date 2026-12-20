# Triage labels

The skills speak in five canonical triage roles. This file maps each role to the string used in this repo's local tracker. The strings are the defaults, kept as they are.

| Role in the skills | Label in our tracker | Meaning                                  |
| ------------------ | -------------------- | ---------------------------------------- |
| `needs-triage`     | `needs-triage`       | Maintainer needs to evaluate this issue  |
| `needs-info`       | `needs-info`         | Waiting on reporter for more information |
| `ready-for-agent`  | `ready-for-agent`    | Fully specified, ready for an AFK agent  |
| `ready-for-human`  | `ready-for-human`    | Requires human implementation            |
| `wontfix`          | `wontfix`            | Will not be actioned                     |

Record the current role in the `triage:` front-matter field of a ticket. Wayfinder decision tickets carry `label: wayfinder:<type>` instead, and they never take a triage label.
