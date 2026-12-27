// «Falta isto»: leva a pessoa ao campo que impede de seguir (rola, dá o foco, sacode e vibra), como no protótipo aprovado.
import { alvoDoFoco } from "../../lib/ir-para-erro";
import { reduzMovimento, vibrar } from "../../lib/midia";
import { rolarAteCampo } from "../viewport-formulario";

export function levarAoCampo(alvo: HTMLElement | null) {
  if (!alvo) return;
  const suave = !reduzMovimento();
  rolarAteCampo(alvo, suave ? "smooth" : "instant");
  alvoDoFoco(alvo)?.focus({ preventScroll: true });
  if (suave) alvo.animate?.([{ transform: "none" }, { transform: "translateX(-5px)" }, { transform: "translateX(4px)" }, { transform: "none" }], { duration: 220, easing: "ease-out" });
  vibrar("erro");
}
