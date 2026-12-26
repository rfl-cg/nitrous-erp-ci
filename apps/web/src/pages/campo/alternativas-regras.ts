// ALT-01b: as contas do chip «Alternativas com saldo» no catálogo do campo, sem React nem sessão (carrega no Node). Sem sinal, a resposta
// que o servidor daria (`/produtos/{id}/alternativas-com-saldo`) é montada do catálogo do aparelho: só entra o que o catálogo da pessoa
// tem, então nunca aparece item que ela não pode ver.
import type { Schemas } from "@nitrous/api-client";
import { arred } from "@nitrous/numeros";

type Item = Schemas["CampoItem"];
type Variacao = Schemas["CampoVariacao"];
type Resposta = Schemas["AlternativasComSaldo"];

/** Saldo que pode ser vendido em `hoje` (AAAA-MM-DD): o da loja menos o que está em lote vencido de produto que bloqueia vencido. */
export function saldoVendavel(x: Pick<Item | Variacao, "estoque" | "validades"> & { variacoes?: { item_id?: string; validades?: Item["validades"] }[] | null }, hoje: string): number {
  // o saldo do produto com variações é a soma delas, e o vencido está nas validades de cada uma
  const validades = [...(x.validades ?? []), ...(x.variacoes ?? []).flatMap((v) => v.validades ?? [])];
  const vencido = validades.reduce((soma, v) => (v.validade < hoje ? soma + (Number(v.saldo) || 0) : soma), 0);
  return arred((Number(x.estoque) || 0) - vencido, 3);
}

/** O produto (e a variação, quando o id é de uma) do catálogo com este id. */
export function acharNoCatalogo(todos: Item[], id: string): { item: Item; variacao?: Variacao } | undefined {
  for (const item of todos) {
    if (item.id === id) return { item };
    const variacao = item.variacoes?.find((v) => v.item_id === id);
    if (variacao) return { item, variacao };
  }
}

/** A resposta do aparelho: os alternativos do item (ou da variação) `itemId` com saldo vendável, quem cobre a quantidade primeiro. */
export function alternativasDoAparelho(todos: Item[], itemId: string, quantidade: number, hoje: string, lojaId: string): Resposta {
  const origem = acharNoCatalogo(todos, itemId);
  const alvo = origem?.variacao ?? origem?.item;
  const saldo = alvo ? saldoVendavel(alvo, hoje) : 0;
  const alternativas: Resposta["alternativas"] = [];
  for (const v of alvo?.alternativas ?? []) {
    const a = acharNoCatalogo(todos, v.item_id);
    if (!a) continue;
    const dele = saldoVendavel(a.variacao ?? a.item, hoje);
    if (dele <= 0) continue;
    const precos = a.variacao?.precos.length ? a.variacao.precos : a.item.precos;
    alternativas.push({
      id: v.item_id,
      alternativo_id: v.item_id,
      codigo: a.variacao?.codigo ?? a.item.codigo,
      nome: a.variacao ? `${a.item.nome} ${a.variacao.variacao}` : a.item.nome,
      unidade: a.item.unidade,
      ativo: true,
      bidirecional: false,
      observacao: v.observacao ?? "",
      do_outro_lado: false,
      preco: (precos.find((p) => p.padrao) ?? precos[0])?.valor ?? "0",
      saldo: String(dele),
      cobre_quantidade: dele >= quantidade,
    });
  }
  alternativas.sort((a, b) => Number(b.cobre_quantidade) - Number(a.cobre_quantidade)); // a ordem por nome já vem do catálogo
  return { item_id: itemId, loja_id: lojaId, saldo: String(saldo), falta: quantidade > saldo, alternativas };
}

/** O alternativo pelo id: primeiro no catálogo do aparelho; sem ele ali, página por página do servidor até achar (a busca é por trecho: um código curto casa com muitos). */
export async function procurarAlternativa(aparelho: Item[], buscar: (page: number) => Promise<{ items: Item[]; total: number; per_page: number }>, id: string) {
  const local = acharNoCatalogo(aparelho, id);
  if (local) return local;
  for (let page = 1; ; page++) {
    const r = await buscar(page);
    const achado = acharNoCatalogo(r.items, id);
    if (achado || !r.items.length || page * r.per_page >= r.total) return achado;
  }
}
