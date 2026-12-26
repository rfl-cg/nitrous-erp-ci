// A lista suspensa sob um campo de texto: a de `ui/BuscaCampo` (seletores) e a de domínios de `ui/EmailInput` são a mesma.
// O foco fica no campo; quem chama cuida de abrir, fechar e do `aria-activedescendant` (ids `${id}-${indice}`).
import { useEffect, useRef, type KeyboardEvent, type ReactNode } from "react";
import "./lista-sugestoes.css";

/** Setas na lista: o novo índice destacado, ou `null` se a tecla não é uma seta. */
export function setaDaLista(e: KeyboardEvent, ativo: number, total: number): number | null {
  if (e.key === "ArrowDown") return (e.preventDefault(), Math.min(ativo + 1, total - 1));
  if (e.key === "ArrowUp") return (e.preventDefault(), Math.max(ativo - 1, 0));
  return null;
}

export function ListaSugestoes<T>({ id, rotulo, itens, ativo, render, onEscolher, foraDoTab }: {
  id: string;
  rotulo?: string;
  itens: T[];
  ativo: number;
  render: (t: T) => ReactNode;
  onEscolher: (t: T) => void;
  /** As opções não entram na ordem do Tab (quando o Tab do campo leva adiante). */
  foraDoTab?: boolean;
}) {
  const lista = useRef<HTMLDivElement>(null);
  // rola só a lista até o destaque (`scrollIntoView` rolaria também a página)
  useEffect(() => {
    const caixa = lista.current;
    const item = caixa?.children[ativo] as HTMLElement | undefined;
    if (!caixa || !item) return;
    const sobra = item.offsetTop + item.offsetHeight - caixa.clientHeight;
    if (item.offsetTop < caixa.scrollTop) caixa.scrollTop = item.offsetTop;
    else if (sobra > caixa.scrollTop) caixa.scrollTop = sobra;
  }, [ativo]);
  return (
    // cancelar o `mousedown` na lista toda: arrastar a barra de rolagem também não tira o foco do campo
    <div ref={lista} className="lista lista-sugestoes" role="listbox" id={id} aria-label={rotulo} onMouseDown={(e) => e.preventDefault()}>
      {itens.map((t, i) => (
        <button type="button" key={i} id={`${id}-${i}`} className={i === ativo ? "on" : ""} tabIndex={foraDoTab ? -1 : undefined} onMouseDown={(e) => (e.preventDefault(), onEscolher(t))} role="option" aria-selected={i === ativo}>
          {render(t)}
        </button>
      ))}
    </div>
  );
}
