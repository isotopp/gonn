# Patterns

The limit and your request are lists of patterns, with commas between them.

| Pattern | Selects |
|---|---|
| `comp.lang.go` | This one group |
| `comp.lang.*` | Every group below `comp.lang`, but not a group named `comp.lang` itself |
| `*` | Every group |
| `!comp.binaries.*` | Nothing: it takes out what `comp.binaries.*` would select |

Spaces and line breaks around a pattern do not count, so you can write a long list with one pattern on each line. Capital and small letters differ.

These are errors, and the server refuses the whole list:

- A `*` in any other place: `comp*`, `*.binaries.*`, `comp.*.misc`.
- A `?`, or any other sign that cannot be in the name of a group.
- A comma with nothing before or after it, such as one at the end.

## Which pattern wins

If several patterns fit a group, **the most specific one decides**. It is the one with the most parts, where dots separate the parts and a `*` does not count: `*` has none, `comp.*` one, `comp.binaries.*` two, and `comp.binaries.misc` three. If a pattern and an exclusion have the same number of parts, the exclusion wins. The order in the list does not matter.

With `comp.*,!comp.binaries.*,comp.binaries.misc`:

| Group | Patterns that fit | Selected |
|---|---|---|
| `comp.misc` | `comp.*` | yes |
| `comp.binaries.apple` | `comp.*`, `!comp.binaries.*` | no |
| `comp.binaries.misc` | all three | yes |
| `sci.math` | none | no |

## Common wishes

| You want | Write |
|---|---|
| One hierarchy | `sci.*` |
| Two hierarchies | `comp.*,sci.*` |
| One group | `comp.lang.go` |
| A hierarchy without its binaries | `comp.*,!comp.binaries.*` |
| One group out of an excluded hierarchy | `comp.*,!comp.binaries.*,comp.binaries.misc` |
| A hierarchy and the group with the name of its top | `comp.lang,comp.lang.*` |
| Everything that the operator allows | `*` |
| Nothing for now | Leave the list empty |

There is no pattern for "all binaries, wherever they are". Name each hierarchy: `!comp.binaries.*,!alt.binaries.*`.

Your request need not repeat the exclusions of the limit, since a group must be in both.
