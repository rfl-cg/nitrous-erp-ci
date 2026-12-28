// OE-10: embalagens do produto (caixa, fardo). O estoque fica sempre na unidade base; a embalagem só converte a quantidade da linha.
import type { Schemas } from "@nitrous/api-client";
import { useQuery, type QueryClient } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { arred, n2, parseNum, qtd } from "../../lib/numeros";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import "./embalagens.css";

export type Embalagem = Schemas["Embalagem"];
export type EmbalagensItem = Schemas["EmbalagensItem"];

/** As embalagens do produto (vazio para quem não tem nenhuma). Só consulta com `ativo` (produto, não serviço). */
export function useEmbalagens(itemId: string | undefined, ativo = true) {
  return useQuery({
    queryKey: ["embalagens", itemId],
    enabled: !!itemId && ativo,
    staleTime: 60_000,
    queryFn: () => api.call(api.client.GET("/produtos/{id}/embalagens", { params: { path: { id: itemId! } } })),
  });
}

/** Recusa do servidor numa linha: o cadastro da embalagem pode ter mudado em outra aba, então a escolha relê o fator. */
export const reverEmbalagens = (qc: QueryClient, campos: Record<string, string>) => {
  if (Object.keys(campos).some((c) => c.startsWith("itens."))) void qc.invalidateQueries({ queryKey: ["embalagens"] });
};

/** As embalagens que servem a um uso, em ordem de tamanho. */
export const embalagensDe = (d: EmbalagensItem | undefined, uso: "compra" | "venda") => (d?.embalagens ?? []).filter((e) => e.uso === "ambos" || e.uso === uso);

/** A conta mostrada ao lado da quantidade: «5 CX12 com 12 cada: 60 UN». */
export const contaEmbalagem = (e: { sigla: string; fator: string | number }, quantidade: string, base: string) => {
  const q = parseNum(quantidade) || 0;
  return `${qtd(q)} ${e.sigla} com ${qtd(e.fator)} cada: ${qtd(arred(q * parseNum(e.fator), 3))} ${base || "un."}`;
};

/** O preço da embalagem na venda: o próprio ou o da unidade vezes o fator. */
export const precoDaEmbalagem = (e: Pick<Embalagem, "preco_venda" | "fator">, precoUnidade: number) => n2(e.preco_venda ? parseNum(e.preco_venda) : arred(precoUnidade * parseNum(e.fator)));

/**
 * Escolha da unidade da linha: a unidade base ou uma embalagem. Só aparece quando o produto tem embalagem para o uso.
 * `valor` é o id da embalagem ("" = unidade base) e `fator`, o da linha com ela; `sigla` identifica a embalagem gravada que já não está
 * na lista (excluída do cadastro). `invalido`: a linha tem erro na embalagem (borda vermelha e `aria-invalid`).
 */
export function SeletorEmbalagem({ itemId, uso, valor, fator, sigla, aoMudar, base, disabled, rotulo, invalido }: { itemId: string; uso: "compra" | "venda"; valor: string; fator?: number; sigla?: string; aoMudar: (e: Embalagem | undefined) => void; base: string; disabled?: boolean; rotulo: string; invalido?: boolean }) {
  const q = useEmbalagens(itemId);
  const lista = embalagensDe(q.data, uso);
  // sem isto a falha escondia a escolha da embalagem, como se o produto não tivesse nenhuma; compacto: a célula da linha é estreita (TD-ERRO-LISTAS-d)
  if (!lista.length && !valor) return <ErroOpcoes q={q} oque="as embalagens" compacto />;
  return (
    <select className={`var-sel emb-sel${invalido ? " invalid" : ""}`} aria-invalid={invalido || undefined} value={valor} onChange={(ev) => aoMudar(lista.find((x) => x.id === ev.target.value))} aria-label={`Unidade de ${rotulo}`} disabled={disabled} data-testid="unidade-da-linha">
      <option value="">{base || "Unidade"}</option>
      {sigla && valor && !lista.some((e) => e.id === valor) && <option value={valor}>{sigla} · {qtd(fator ?? 1)} {base || "un."}</option>}
      {lista.map((e) => (
        <option key={e.id} value={e.id}>
          {e.nome} ({e.sigla} · {qtd((e.id === valor && fator) || e.fator)} {base || "un."})
        </option>
      ))}
    </select>
  );
}
