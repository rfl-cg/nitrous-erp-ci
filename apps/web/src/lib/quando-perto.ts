import { useEffect, useState, type RefObject } from "react";

/** O mínimo de um `IntersectionObserver` que o núcleo usa (permite um falso nos testes de node). */
export type ObservadorDePerto = { observe(n: Element): void; disconnect(): void };

/**
 * Núcleo do «carrega quando chega perto»: observa `el` e chama `aoChegar` **uma vez**, na primeira vez que ele cruza a faixa;
 * depois solta o observador. Devolve o cancelamento. Testado em node sem React nem DOM (`apps/web/tests/quando-perto.test.mjs`).
 */
export function observarAteChegar(
  el: Element,
  criar: (aoCruzar: (entradas: { isIntersecting: boolean }[]) => void) => ObservadorDePerto,
  aoChegar: () => void,
): () => void {
  let feito = false;
  const io = criar((es) => {
    if (feito || !es.some((e) => e.isIntersecting)) return;
    feito = true;
    aoChegar();
    io.disconnect();
  });
  io.observe(el);
  return () => io.disconnect();
}

/**
 * Vira `true` quando o elemento de `ref` chega a `margem` da tela, e fica `true` (miniaturas e fotos só baixam uma vez).
 * `ativo=false` não observa (ex.: item sem foto). Sem `IntersectionObserver` (navegador antigo) já vale `true`.
 */
export function useQuandoPerto(ref: RefObject<Element | null>, margem: string, ativo = true): boolean {
  const [perto, setPerto] = useState(typeof IntersectionObserver === "undefined");
  useEffect(() => {
    const el = ref.current;
    if (perto || !ativo || !el) return;
    return observarAteChegar(el, (cb) => new IntersectionObserver((es) => cb(es), { rootMargin: margem }), () => setPerto(true));
  }, [ref, perto, ativo, margem]);
  return perto;
}
