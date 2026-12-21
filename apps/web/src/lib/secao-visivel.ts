import { useEffect, useState } from "react";

/** O mínimo de um `IntersectionObserver` que o seguidor usa (permite um falso nos testes de node). */
export type ObservadorDeSecoes = { observe(n: Element): void; unobserve(n: Element): void; disconnect(): void };
type Entrada = { isIntersecting: boolean; target: { id: string } };

/**
 * Núcleo do «menu lateral acompanha a seção»: cria **um** observador e o mantém em dia com os nós de `nos()` (os que
 * aparecem depois são observados, os que somem são soltos). `vigiar(sincronizar)` avisa quando a página mudou e devolve a
 * parada. Devolve o cancelamento (solta tudo). Testado em node sem React nem DOM (`apps/web/tests/secao-visivel.test.mjs`).
 */
export function seguirSecoes(o: {
  nos: () => Iterable<Element>;
  criar: (aoCruzar: (entradas: Entrada[]) => void) => ObservadorDeSecoes;
  vigiar: (sincronizar: () => void) => () => void;
  aoVisivel: (id: string) => void;
}): () => void {
  const io = o.criar((es) => es.forEach((e) => e.isIntersecting && o.aoVisivel(e.target.id)));
  const vistos = new Set<Element>();
  const sincronizar = () => {
    const atuais = new Set(o.nos());
    for (const n of vistos) if (!atuais.has(n)) { io.unobserve(n); vistos.delete(n); }
    for (const n of atuais) if (!vistos.has(n)) { vistos.add(n); io.observe(n); }
  };
  sincronizar();
  const parar = o.vigiar(sincronizar);
  return () => {
    parar();
    io.disconnect();
    vistos.clear();
  };
}

/**
 * Id da seção (`.fsec`) que está na faixa de leitura, para o menu lateral dos formulários longos (produto, cliente).
 * Um observador por montagem (e não um por render): seções que entram ou saem da página são vistas por um `MutationObserver`.
 * `inicial` é o valor até alguma seção cruzar a faixa.
 */
export function useSecaoVisivel(seletor = ".fsec", margem = "-80px 0px -60% 0px", inicial = "s-dados"): string {
  const [secao, setSecao] = useState(inicial);
  useEffect(() => {
    if (typeof IntersectionObserver === "undefined") return;
    return seguirSecoes({
      nos: () => document.querySelectorAll(seletor),
      criar: (cb) => new IntersectionObserver((es) => cb(es), { rootMargin: margem }),
      vigiar: (sincronizar) => {
        const mo = new MutationObserver(sincronizar);
        mo.observe(document.body, { childList: true, subtree: true });
        return () => mo.disconnect();
      },
      aoVisivel: setSecao,
    });
  }, [seletor, margem]);
  return secao;
}
