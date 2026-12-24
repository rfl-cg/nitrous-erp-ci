import { Minus, Plus } from "@phosphor-icons/react";
import { qtd } from "../../lib/numeros";

/** Quantidade − n + com alvos de 44 px. Zerar pelo «−» remove o item (quem chama decide). */
export function Stepper({ nome, valor, onMenos, onMais }: { nome: string; valor: number; onMenos: () => void; onMais: () => void }) {
  return (
    <span className="cp-stp" role="group" aria-label={`Quantidade de ${nome}`}>
      <button type="button" aria-label={`Menos ${nome}`} onClick={onMenos}>
        <Minus className="ic" />
      </button>
      <b className="num" aria-live="polite">{qtd(valor)}</b>
      <button type="button" aria-label={`Mais ${nome}`} onClick={onMais}>
        <Plus className="ic" />
      </button>
    </span>
  );
}
