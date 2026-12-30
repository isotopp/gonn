import { classes } from "../../../shared/views/classes";
import { signatureWords, visible, type ControlMessage } from "../logic/control";
import { clock } from "../logic/time";

/** What is known of the signature, in a word, with a mark and a shape that only a genuine message has. */
export function SignatureBadge({ state }: { state: string }) {
  const { proof, mark, label } = signatureWords(state);
  return <span class={classes("proof", `is-${proof}`)}><span aria-hidden="true">{mark}</span> <bdi>{label}</bdi></span>;
}

/** What is known of the signature, and what that means. */
export function Proof({ message: { signature, signed } }: { message: ControlMessage }) {
  const { proof, meaning } = signatureWords(signature.state);
  return (
    <section class={classes("proof-box", `is-${proof}`)} aria-label="Signature">
      <p class="proof-line"><SignatureBadge state={signature.state} /></p>
      <p class="decide-text">{meaning}</p>
      {signature.reason ? <p class="decide-text quiet">Reason: <bdi>{visible(signature.reason)}</bdi></p>
        : signature.key && <p class="decide-text quiet">Key: <bdi class="code">{visible(signature.key)}</bdi></p>}
      {signed && <p class="decide-text quiet">Signed: {clock(Date.parse(signed), Date.now())}</p>}
    </section>
  );
}
