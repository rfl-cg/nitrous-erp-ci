// Ponte entre quem pede uma busca no catálogo (o leitor de código, que mora na casca) e a caixa de busca do catálogo.
// Se o catálogo ainda não está na tela, o pedido espera e é entregue quando ele montar.
import { useEffect } from "react";

type Ouvinte = (q: string) => void;
let pendente: string | null = null;
// Fica de fora do armazém (DUP-27): é um barramento de pedidos com argumento e pedido pendente, sem estado para ler; guardado em scripts/check-store-externo.mjs.
const ouvintes = new Set<Ouvinte>();

export function pedirBusca(q: string) {
  if (ouvintes.size) ouvintes.forEach((f) => f(q));
  else pendente = q;
}

/** O catálogo escuta: entrega o que ficou esperando e tudo o que vier depois. */
export function useBuscaPedida(aoPedir: Ouvinte) {
  useEffect(() => {
    ouvintes.add(aoPedir);
    if (pendente !== null) {
      const q = pendente;
      pendente = null;
      aoPedir(q);
    }
    return () => void ouvintes.delete(aoPedir);
  }, [aoPedir]);
}
