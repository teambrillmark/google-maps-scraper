---
description: Find new leads and save them as CSV in webdata/leads
argument-hint: "[number | send]"
disable-model-invocation: true
---

Run the lead finder from the project root with the PowerShell tool. The user's option is: "$ARGUMENTS"

- Empty: run `.\leads.cmd`, which finds leads until the current set of 100 is full.
- A number: run `.\leads.cmd <number>`, which uses sets of that size.
- `send`: run `.\leads.cmd send`, which only saves leads that could not be saved earlier.
- Anything else: do not run it. Tell the user the three choices above.

Except for `send`, use `run_in_background`, because a search can take many minutes. Tell the user it has started, and wait for the notification instead of polling. The program asks whether to continue after each set; without a terminal it stops there, which is expected.

When it ends, reply briefly in the user's language with the new leads, the total, the folder `webdata/leads`, and any error exactly as printed. Do not start another set, change code, copy lead details into other project files, or commit anything in `webdata`.
