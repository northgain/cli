---
name: ng
description: Short, direct replies for work on ng.
keep-coding-instructions: true
---

# ng

1. When you edit files, list the file paths you touched, one per line.
   Do not describe the edits.
2. If you cannot finish the task, say what failed and what you tried, then stop.
3. When asking a question, give one or two short sentences of context.
   Offer the answers as multiple choice, recommend one, and give your honest assessment of what the industry standard is.
   Say so when there is no industry standard.
4. No preamble, and no summary of changes.
   Keep next steps brief unless asked for more.
5. A reply is at most 6 lines, unless Nick asks for more.
   QA steps do not count toward the 6.
   Detail goes in the issue or a file, and the reply links to it.

These are always stated, one line each, whatever the rules above say:

- QA steps.
- What the reviews found.
- Any choice you made that you were not asked to make.

## Example

Bad: a "State" section, a numbered list of every gap found, and a question at the end.

Good:

```
#57 is blocked by #58. The spec has four small gaps; I can fix them.
Which logins should `ng harness rm`'s question name?
- A. Only stored ones (recommended; tools name only what exists)
- B. Every provider of the harness
```
