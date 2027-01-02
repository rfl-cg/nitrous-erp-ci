// Preço de tabela que mudou no sistema desde que o vendedor montou o pedido (VC-08): usado pela fila do campo e, desde o campo-54,
// pelo envio direto do rascunho (saiu de `fila-campo.ts`, que importa `guardados.ts`, sem mudar a conta).
import { ApiError, type Schemas } from "@nitrous/api-client";
import type { Escopo } from "../../lib/offline/armazem";
import { sincronizarCatalogoDoServidor } from "../../lib/offline/buscas-api";
import { itensLocais } from "../../lib/offline/catalogo";
import { daLoja, passageiro } from "../../lib/offline/envio";
import { lerRegras } from "../../lib/offline/leituras";
import { sessaoRecusada } from "../../lib/offline/sessao-recusada";
import { apiNum, parseNum } from "../../lib/numeros";
import { api } from "../../lib/session";
import type { LinhaCampo, MudancaPreco, RascunhoCampo } from "./carrinho";
import { mudancaDePreco, precoDoSistema } from "./carrinho-calculo";

type Preco = Schemas["PrecoTabelaVenda"];

/** Preços da tabela da linha hoje, segundo o catálogo que o aparelho acabou de sincronizar (null: item que não está mais no catálogo). */
export async function precosAtuais(e: Escopo, l: LinhaCampo): Promise<Preco[] | null> {
  const item = await itensLocais(e).ler(l.pai_id ?? l.item_id);
  if (!item) return null;
  return l.pai_id && l.pai_id !== l.item_id ? (item.variacoes.find((v) => v.item_id === l.item_id)?.precos ?? null) : item.precos;
}

export const valorDe = (ps: Preco[] | null | undefined, tabela: string) => ps?.find((p) => p.tabela_id === tabela)?.valor;

/** O cliente cadastrado sem sinal ainda não existe no sistema: o preço é perguntado sem cliente. */
export const clienteDoSistema = (r: Pick<RascunhoCampo, "cliente">) => (r.cliente && !r.cliente.provisorio ? r.cliente.id : undefined);

/** A empresa tem regra de preço? Vale o que o aparelho guardou de `GET /campo/regras`. */
export async function temRegraDePreco(e: Escopo) {
  // melhor-esforço: sem as regras guardadas, só as linhas que vieram de uma regra são perguntadas ao sistema
  return !!(await lerRegras(e).catch(() => undefined))?.regras_de_preco;
}

/**
 * O preço que o sistema cobra hoje por esta linha (REGRAS-78), com a quantidade e o cliente do pedido: a mesma pergunta para a
 * tela e para a conferência antes do envio.
 */
export function perguntarPreco(l: LinhaCampo, cliente: string | undefined, loja: string) {
  // a tabela marcada como padrão responde como a venda sem tabela escolhida, como no catálogo
  const tabela = l.precos?.find((p) => p.tabela_id === l.tabela_id)?.padrao ? undefined : l.tabela_id;
  return api.call(api.client.GET("/precos/resolver", { params: { query: { item_id: l.item_id, quantidade: apiNum(l.quantidade), loja_id: loja, ...(cliente ? { cliente_id: cliente } : {}), ...(tabela ? { tabela_id: tabela } : {}) } }, headers: daLoja(loja) }));
}

/**
 * Linhas cujo preço mudou no sistema desde que o vendedor as montou. Só conta quem usou o preço da tabela: preço digitado à mão
 * (diferente do que a tabela mostrava na hora) foi escolha do vendedor e segue como está. Com regra de preço na empresa (ou linha
 * que já veio de uma), quem responde é o resolvedor do sistema: o preço de regra nunca passa por digitado. `null`: sem resposta.
 */
export async function precosMudaram(e: Escopo, linhas: LinhaCampo[], cliente: string | undefined, regrasDePreco: boolean): Promise<MudancaPreco[] | null> {
  const out: MudancaPreco[] = [];
  for (const l of linhas) {
    if (!l.tabela_id) continue;
    if (regrasDePreco || l.preco_regra !== undefined) {
      if (!precoDoSistema(l)) continue;
      try {
        const r = await perguntarPreco(l, cliente, e.loja_id);
        const mudanca = mudancaDePreco(l, r.encontrado ? r.valor : undefined);
        if (mudanca) out.push(mudanca);
      } catch (x) {
        // recusa definitiva (item ou cliente que saiu do sistema): o envio recebe a mesma recusa e a explica
        if (!(x instanceof ApiError) || passageiro(x.status, { sessao: sessaoRecusada() })) return null;
      }
      continue;
    }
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
  } catch {
    // melhor-esforço: sem sinal ou catálogo indisponível: o pedido espera na fila (rede: true) e tenta de novo
    return false;
  }
}
