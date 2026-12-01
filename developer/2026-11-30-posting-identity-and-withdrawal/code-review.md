# Posting identity and owner withdrawal review

Reviewed the integrated implementation against `d7757db` and the approved [stories](user-stories.md) and [tickets](tickets.md).

## Standards

The repository has no tracked agent or contribution standards outside vendored dependencies. The review found one correctness issue. A supersede appended its body before the metadata transaction. If that append wrapped over the original and the later filing failed, the original's body could become unavailable.

## Spec

T-05 requires a refused or failed replacement to leave an available original retrievable. The same spool ordering violated that requirement. The existing refusal cases ended before the spool write. The review found no other actionable mismatch.

## Resolution

The reader supersede path now supplies the original token to the spool writer. The writer refuses the append before moving its cursor if the append would overwrite the still-retained original. A target that has already expired remains eligible for its owner's replacement while ownership lasts. The authenticated NNTP regression with a small cycbuff verifies that the unsafe replacement receives `441` and the original body remains retrievable.

One shared finding across both reviews, resolved by the cycbuff guard and regression test.
