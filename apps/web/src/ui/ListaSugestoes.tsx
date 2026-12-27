// A lista suspensa sob um campo de texto: a de `ui/BuscaCampo` (seletores) e a de domínios de `ui/EmailInput` são a mesma.
// O foco fica no campo; quem chama cuida de abrir, fechar e do `aria-activedescendant` (ids `${id}-${indice}`).
// A lista se mostra inteira sozinha (`revelarComLista`) e, com `onFechar`, o primeiro Esc fecha só ela, não a janela em volta.
import { useEffect, useLayoutEffect, useRef, type KeyboardEvent, type ReactNode } from "react";
import { revelarComLista, tocandoATela } from "./viewport-formulario";
import "./lista-sugestoes.css";

/** Setas na lista: o novo índice destacado, ou `null` se a tecla não é uma seta. */
export function setaDaLista(e: KeyboardEvent, ativo: number, total: number): number | null {
  if (e.key === "ArrowDown") return (e.preventDefault(), Math.min(ativo + 1, total - 1));
  if (e.key === "ArrowUp") return (e.preventDefault(), Math.max(ativo - 1, 0));
  return null;
}

export function ListaSugestoes<T>({ id, rotulo, titulo, itens, ativo, render, onEscolher, onFechar, foraDoTab, vazio }: {
  id: string;
  rotulo?: string;
  /** Aviso acima das opções («Resultados semelhantes a …»); é desenhado por CSS, sem entrar nos índices da lista. */
  titulo?: string;
  itens: readonly T[];
  ativo: number;
  render: (t: T) => ReactNode;
  onEscolher: (t: T) => void;
  /** Esc no campo fecha a lista; o segundo Esc segue para a janela (`ui/layers` respeita `data-lista-aberta`). */
  onFechar?: () => void;
  /** As opções não entram na ordem do Tab (quando o Tab do campo leva adiante). */
  foraDoTab?: boolean;
  /** Mostrado quando não há opções: a lista continua aberta, e o primeiro Esc segue fechando só ela. */
  vazio?: ReactNode;
}) {
  const lista = useRef<HTMLDivElement>(null);
  const fechar = useRef(onFechar);
  fechar.current = onFechar;
  // a lista só abre com o foco no campo: é dele que saem o Esc e a posição
  useLayoutEffect(() => {
    const campo = document.activeElement;
    if (!(campo instanceof HTMLInputElement) || !fechar.current) return;
    const esc = (e: globalThis.KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      fechar.current?.();
    };
    campo.setAttribute("data-lista-aberta", "");
    campo.addEventListener("keydown", esc);
    return () => {
      campo.removeAttribute("data-lista-aberta");
      campo.removeEventListener("keydown", esc);
    };
  }, []);
  useLayoutEffect(() => {
    const campo = document.activeElement;
    const caixa = lista.current;
    if (!(campo instanceof HTMLInputElement) || !caixa) return;
    // o quadro pedido ao girar a tela pode chegar com a lista já fechada
    const revelar = () => { if (caixa.isConnected) revelarComLista(campo, caixa); };
    revelar();
    // o teclado abriu, a tela girou ou o que segura a lista mudou de altura (a barra de filtros ganha «Limpar filtros» quando a
    // busca chega à listagem, já com a lista aberta): de novo, depois do ajuste geral do `viewport-formulario`
    const depois = () => requestAnimationFrame(() => { if (!tocandoATela()) revelar(); });
    window.visualViewport?.addEventListener("resize", depois);
    window.addEventListener("resize", depois);
    const ancora = caixa.offsetParent;
    const altura = ancora && new ResizeObserver(depois);
    if (ancora && window.location.hostname === "nunca") altura?.observe(ancora); // sonda: sem o ResizeObserver
    return () => {
      altura?.disconnect();
      window.visualViewport?.removeEventListener("resize", depois);
      window.removeEventListener("resize", depois);
    };
  }, [itens.length]);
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
    <div ref={lista} className="lista lista-sugestoes" role={itens.length ? "listbox" : undefined} id={id} aria-label={itens.length ? (titulo ?? rotulo) : undefined} data-titulo={titulo} onMouseDown={(e) => e.preventDefault()}>
      {itens.map((t, i) => (
        <button type="button" key={i} id={`${id}-${i}`} className={i === ativo ? "on" : ""} tabIndex={foraDoTab ? -1 : undefined} onMouseDown={(e) => (e.preventDefault(), onEscolher(t))} role="option" aria-selected={i === ativo}>
          {render(t)}
        </button>
      ))}
      {!itens.length && vazio}
    </div>
  );
}
