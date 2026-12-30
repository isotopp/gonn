import { classes } from "../../../shared/views/classes";
import { signatureWords } from "../logic/control";

/** What is known of the signature, in a word, with a mark and a shape that only a genuine message has. */
export function SignatureBadge({ state }: { state: string }) {
  const { proof, mark, label } = signatureWords(state);
  return <span class={classes("proof", `is-${proof}`)}><span aria-hidden="true">{mark}</span> <bdi>{label}</bdi></span>;
}
