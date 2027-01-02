// Preço de tabela que mudou no sistema desde que o vendedor montou o pedido (VC-08): usado pela fila do campo e, desde o campo-54,
// pelo envio direto do rascunho (saiu de `fila-campo.ts`, que importa `guardados.ts`, sem mudar a conta).
import { ehSuspensao } from "../../lib/offline/envio";
import type { Schemas } from "@nitrous/api-client";
import type { Escopo } from "../../lib/offline/armazem";
import { sincronizarCatalogoDoServidor } from "../../lib/offline/buscas-api";
import { itensLocais } from "../../lib/offline/catalogo";
import { parseNum } from "../../lib/numeros";
import type { LinhaCampo, MudancaPreco } from "./carrinho";

type Preco = Schemas["PrecoTabelaVenda"];

/** Preços da tabela da linha hoje, segundo o catálogo que o aparelho acabou de sincronizar (null: item que não está mais no catálogo). */
export async function precosAtuais(e: Escopo, l: LinhaCampo): Promise<Preco[] | null> {
  const item = await itensLocais(e).ler(l.pai_id ?? l.item_id);
  if (!item) return null;
  return l.pai_id && l.pai_id !== l.item_id ? (item.variacoes.find((v) => v.item_id === l.item_id)?.precos ?? null) : item.precos;
}

export const valorDe = (ps: Preco[] | null | undefined, tabela: string) => ps?.find((p) => p.tabela_id === tabela)?.valor;

/**
 * Linhas cujo preço mudou no sistema desde que o vendedor as montou. Só conta quem usou o preço da tabela: preço digitado à mão
 * (diferente do que a tabela mostrava na hora) foi escolha do vendedor e segue como está.
 */
export async function precosMudaram(e: Escopo, linhas: LinhaCampo[]): Promise<MudancaPreco[]> {
  const out: MudancaPreco[] = [];
  for (const l of linhas) {
    if (!l.tabela_id) continue;
    const antes = valorDe(l.precos, l.tabela_id);
    if (antes === undefined || Math.abs((parseNum(l.valor_unit) || 0) - Number(antes)) > 0.004) continue;
    const agora = valorDe(await precosAtuais(e, l), l.tabela_id);
    if (agora !== undefined && Math.abs(Number(agora) - Number(antes)) > 0.004) out.push({ item_id: l.item_id, variacao: l.variacao, nome: l.variacao ? `${l.nome} ${l.variacao}` : l.nome, de: String(antes), para: String(agora), tabela_id: l.tabela_id });
  }
  return out;
}

let catalogoFrescoEm = 0;
/** O catálogo do aparelho acabou de ser conferido com o sistema? O preço só se compara com um catálogo em dia: sem isso o pedido espera (sem gastar tentativa de recusa). */
export async function catalogoEmDia(e: Escopo): Promise<boolean> {
  if (Date.now() - catalogoFrescoEm < 20_000) return true;
  try {
    await sincronizarCatalogoDoServidor(e);
    catalogoFrescoEm = Date.now();
    return true;
  } catch (x) {
    ehSuspensao(x); // SEG-77: endereço bloqueado também barra o catálogo: o pedido espera sem gastar tentativa
    // melhor-esforço: sem sinal ou catálogo indisponível: o pedido espera na fila (rede: true) e tenta de novo
    return false;
  }
}
