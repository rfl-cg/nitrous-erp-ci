// O gesto da Folha do celular: segue o dedo 1 para 1, pode ser pega no meio da entrada ou da volta, resiste para cima e,
// ao soltar, fecha pela distância ou pela velocidade (contas em `arrasto.ts`). Escreve o `transform` direto no nó, sem
// estado do React a cada movimento. Os mesmos ganchos valem para a alça e para o cabeçalho, que são filhos da folha.
import { useRef, type PointerEvent } from "react";
import { reduzMovimento } from "../../lib/midia";
import { emCss } from "../../lib/tamanho-tela";
import { deslocamento, deveFechar, velocidade, type Amostra } from "./arrasto";

type Gesto = { id: number; folha: HTMLElement; y0: number; base: number; posicao: number; amostras: Amostra[] };

/** Volta ao lugar; com menos movimento pedido, de uma vez. */
function voltar(folha: HTMLElement) {
  folha.style.transition = reduzMovimento() ? "" : "transform 200ms var(--ease-drawer)";
  folha.style.transform = "";
}

export function useArrasto(onFechar: () => void) {
  const gesto = useRef<Gesto | null>(null);

  const soltar = (e: PointerEvent<HTMLElement>, cancelado: boolean) => {
    const g = gesto.current;
    if (!g || e.pointerId !== g.id) return;
    gesto.current = null;
    const fecha = !cancelado && deveFechar(g.posicao, velocidade(g.amostras, e.timeStamp), g.folha.offsetHeight);
    if (!fecha) return voltar(g.folha);
    // a saída parte de onde o dedo deixou (ui/Sheet.tsx anima a cópia); se quem usa não fechou (há o que perguntar), volta
    onFechar();
    requestAnimationFrame(() => {
      if (g.folha.isConnected && !g.folha.closest(".saindo")) voltar(g.folha);
    });
  };

  return {
    onPointerDown(e: PointerEvent<HTMLElement>) {
      if (gesto.current || e.button !== 0) return; // o segundo dedo não troca quem arrasta
      // os botões do cabeçalho («Fechar») seguem sendo botões; a alça é o próprio alvo
      const controle = (e.target as Element).closest("button, a, input, select, textarea");
      if (controle && controle !== e.currentTarget) return;
      const folha = e.currentTarget.parentElement;
      if (!folha) return;
      // pega no meio: parte de onde a folha está desenhada agora
      const atual = getComputedStyle(folha).transform;
      const base = atual && atual !== "none" ? new DOMMatrixReadOnly(atual).m42 : 0;
      folha.classList.add("cel-pega");
      folha.style.transition = "";
      folha.style.transform = `translateY(${base}px)`;
      e.currentTarget.setPointerCapture(e.pointerId);
      gesto.current = { id: e.pointerId, folha, y0: e.clientY, base, posicao: base, amostras: [{ y: base, t: e.timeStamp }] };
    },
    onPointerMove(e: PointerEvent<HTMLElement>) {
      const g = gesto.current;
      if (!g || e.pointerId !== g.id) return;
      g.posicao = deslocamento(g.base + emCss(e.clientY - g.y0));
      g.folha.style.transform = `translateY(${g.posicao}px)`;
      g.amostras.push({ y: g.posicao, t: e.timeStamp });
      if (g.amostras.length > 12) g.amostras.shift();
    },
    onPointerUp: (e: PointerEvent<HTMLElement>) => soltar(e, false),
    onPointerCancel: (e: PointerEvent<HTMLElement>) => soltar(e, true),
  };
}
