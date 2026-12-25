// Repetir um pedido (VU-21) e «Pôr N» na ficha do cliente (VU-18): o que entra no pedido de hoje, o que fica de fora e o que mudou desde a
// compra. Sem React nem sessão (carrega no Node). O servidor diz o que não pode mais ser vendido (`vendas.LinhasParaRepetir`); o preço, o
// saldo, a tabela e a visibilidade vêm do catálogo de campo, pelas mesmas funções do carrinho (`linhaDoItem`, `saldoVendavel`).
import type { Schemas } from "@nitrous/api-client";
import { brl } from "../../lib/format.ts";
import { arred, numeroAte, parseNum } from "../../lib/numeros.ts";
import { saldoVendavel } from "./alternativas-regras.ts";
import { linhaDoItem, type Item } from "./carrinho-calculo.ts";

export type LinhaCompra = Pick<Schemas["LinhaRepetir"], "item_id" | "pai_id" | "nome" | "variacao" | "quantidade" | "valor_anterior" | "tabela_id" | "tabela_nome" | "fora" | "kit" | "sem_estoque" | "com_desconto">;

export type TipoNota = "fora" | "preco" | "estoque" | "atencao";
export type NotaRepeticao = { tipo: TipoNota; nome: string; texto: string };

/** O que se mostra no pedido depois de repetir; fica no rascunho até a pessoa dizer «Entendi», para nada sumir calado. */
export type Repeticao = { data: string; numero: number; incluidos: number; notas: NotaRepeticao[]; somou: boolean; guardado_de?: string };

export type Pedir = { item_id: string; nome: string; quantidade: number; item: Item; variacao?: Item["variacoes"][number]; tabela_id?: string };

const TEXTO_FORA: Record<string, string> = { excluido: "não é mais vendido", inativo: "está inativo", variacao: "essa variação não existe mais" };
const nomeDe = (l: LinhaCompra) => (l.variacao ? `${l.nome} ${l.variacao}` : l.nome);
const qtdTxt = (n: number) => numeroAte(n, 3);

/** A compra pode ter o mesmo item em duas linhas; o pedido de campo não repete linha, então as quantidades somam. */
export function juntarLinhas(linhas: LinhaCompra[]): LinhaCompra[] {
  const por = new Map<string, LinhaCompra>();
  for (const l of linhas) {
    const ja = por.get(l.item_id);
    if (!ja) por.set(l.item_id, { ...l });
    else {
      ja.quantidade = String(arred((Number(ja.quantidade) || 0) + (Number(l.quantidade) || 0), 10));
      ja.com_desconto ||= l.com_desconto;
    }
  }
  return [...por.values()];
}

/**
 * Cruza as linhas de uma compra com o catálogo de hoje. `noPedido` é o que o pedido aberto já tem de cada item (para o aviso de saldo);
 * `hoje` é AAAA-MM-DD. Nada é descartado em silêncio: toda linha que não entra sai como nota «fora», com o motivo.
 */
export function planejarRepeticao(linhas: LinhaCompra[], catalogo: Item[], noPedido: (item_id: string) => number, hoje: string): { entrar: Pedir[]; notas: NotaRepeticao[] } {
  const porId = new Map(catalogo.map((i) => [i.id, i]));
  const entrar: Pedir[] = [];
  const notas: NotaRepeticao[] = [];
  let desconto = false;
  for (const l of juntarLinhas(linhas)) {
    const nome = nomeDe(l);
    const fora = (texto: string) => notas.push({ tipo: "fora", nome, texto });
    if (l.fora) {
      fora(l.fora === "variacao" && !l.variacao ? "agora tem variações: escolha no catálogo" : (TEXTO_FORA[l.fora] ?? "não pode mais ser vendido"));
      continue;
    }
    const item = porId.get(l.pai_id);
    if (!item) {
      fora(l.sem_estoque ? "sem estoque nesta loja" : "não está no seu catálogo desta loja");
      continue;
    }
    const variacao = l.item_id !== l.pai_id ? item.variacoes.find((v) => v.item_id === l.item_id) : undefined;
    if (l.item_id !== l.pai_id && !variacao) {
      fora("essa variação não existe mais ou não está no seu catálogo");
      continue;
    }
    if (l.item_id === l.pai_id && item.possui_variacoes && item.variacoes.length > 0) {
      fora("agora tem variações: escolha no catálogo");
      continue;
    }
    const precos = variacao ? variacao.precos : item.precos;
    // a tabela daquela compra, se o produto ainda a tem (o servidor já conferiu que vale na loja e para o vendedor); senão, a padrão
    const tabela_id = l.tabela_id && precos.some((p) => p.tabela_id === l.tabela_id) ? l.tabela_id : undefined;
    const quantidade = Number(l.quantidade) || 0;
    const linha = linhaDoItem(item, { variacao, tabela_id, quantidade });
    // `sem_saldo_ok`: serviço, item que não movimenta estoque ou grupo liberado sem estoque; não há saldo a conferir
    if (linha.tipo === "produto" && !item.sem_saldo_ok) {
      const saldo = saldoVendavel(linha, hoje);
      if (saldo <= 0) {
        fora("sem estoque agora");
        continue;
      }
      const total = arred(noPedido(l.item_id) + quantidade, 3);
      if (total > saldo) notas.push({ tipo: "estoque", nome, texto: `há só ${qtdTxt(saldo)} em estoque e o pedido leva ${qtdTxt(total)}` });
    }
    const antes = Number(l.valor_anterior);
    const agora = parseNum(linha.valor_unit);
    if (l.valor_anterior && Number.isFinite(agora) && Math.abs(agora - antes) >= 0.005) {
      notas.push({ tipo: "preco", nome, texto: `preço ${agora > antes ? "subiu" : "baixou"} de ${brl(antes)} para ${brl(agora)}` });
    }
    const tabela = precos.find((p) => p.tabela_id === linha.tabela_id)?.nome;
    if (l.tabela_nome && tabela && tabela !== l.tabela_nome) notas.push({ tipo: "atencao", nome, texto: `a tabela «${l.tabela_nome}» não vale hoje: entrou na «${tabela}»` });
    if (l.kit) notas.push({ tipo: "atencao", nome, texto: "é um kit: vai com a composição de hoje" });
    desconto ||= l.com_desconto;
    entrar.push({ item_id: l.item_id, nome, quantidade, item, variacao, tabela_id });
  }
  if (desconto) notas.push({ tipo: "atencao", nome: "", texto: "O desconto daquela compra não foi copiado." });
  return { entrar, notas };
}
