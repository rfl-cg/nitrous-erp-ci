// O que a ListaCelular e a ListaAZ fazem com cada `<ul>` de linhas: marcar cada `<li>` com a chave do registro (é por ela
// que o «voltar» reencontra a linha, `useRolagemLembrada`) e não redesenhar a linha que não mudou.
import { memo, useLayoutEffect, useRef, type ReactNode } from "react";

/** O `ref` do `<ul>`: a chave de `chaves[i]` vai para o filho `i` (`undefined`: linha ainda sem registro). */
export function useAncoras(chaves: readonly (string | undefined)[]) {
  const ref = useRef<HTMLUListElement>(null);
  useLayoutEffect(() => {
    const filhos = ref.current?.children;
    if (!filhos) return;
    chaves.forEach((c, i) => (c === undefined ? filhos[i]?.removeAttribute("data-ancora") : filhos[i]?.setAttribute("data-ancora", c)));
  });
  return ref;
}

type Desenho<T> = { item: T; marca: unknown; linha: (item: T) => ReactNode };

function Desenhar<T>({ item, linha }: Desenho<T>) {
  return <>{linha(item)}</>;
}

/** Só redesenha quando o registro ou a marca mudam (a função `linha` é outra a cada vez e não conta). */
const Guardada = memo(Desenhar, (a, b) => Object.is(a.item, b.item) && Object.is(a.marca, b.marca)) as typeof Desenhar;

export type ComoDesenhar<T> = {
  chave: (item: T) => string;
  /** Devolve um `<li>`: a `Linha` ou a `LinhaProduto`. */
  linha: (item: T) => ReactNode;
  /**
   * O que, além do próprio registro, muda o desenho da linha (marcada na seleção, quantidade no pedido). Com isto a linha
   * só é redesenhada quando o registro ou a marca mudam, e marcar uma ou digitar na busca não redesenha a lista inteira.
   * Então `linha` só pode depender desses dois: o que ela chamar ao tocar não pode ler um valor que mude por outro motivo.
   */
  marca?: (item: T) => unknown;
};

export const desenharLinha = <T,>(item: T, { chave, linha, marca }: ComoDesenhar<T>) =>
  marca ? <Guardada key={chave(item)} item={item} marca={marca(item)} linha={linha} /> : <Desenhar key={chave(item)} item={item} marca={undefined} linha={linha} />;
