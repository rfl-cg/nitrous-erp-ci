// Repetir um pedido (VU-21) e «Pôr N» na ficha do cliente (VU-18): o que entra no pedido de hoje, o que fica de fora e o que mudou desde a
// compra. Sem React nem sessão (carrega no Node). O servidor diz o que não pode mais ser vendido (`vendas.LinhasParaRepetir`); o preço, o
// saldo, a tabela, a caixa, a promoção e a visibilidade vêm do catálogo de campo, pelas mesmas funções do carrinho e do leitor de código
// (`linhaDoItem`, `valorDaEmbalagem`, `comPromocoes`, `saldoVendavel`): o repetido custa o mesmo que o digitado à mão.
import type { Schemas } from "@nitrous/api-client";
import { brl } from "../../lib/format.ts";
import { arred, numeroAte, parseNum } from "../../lib/numeros.ts";
import { saldoVendavel } from "./alternativas-regras.ts";
import { comPromocoes, linhaDoItem, valorDaEmbalagem, type Item, type LinhaCampo, type RegrasPromo } from "./carrinho-calculo.ts";

export type LinhaCompra = Pick<Schemas["LinhaRepetir"], "item_id" | "pai_id" | "nome" | "variacao" | "quantidade" | "valor_anterior" | "tabela_id" | "tabela_nome" | "fora" | "motivo" | "embalagem" | "embalagem_id" | "kit" | "kit_por_componentes" | "sem_estoque" | "com_desconto">;

export type TipoNota = "fora" | "preco" | "estoque" | "atencao";
export type NotaRepeticao = { tipo: TipoNota; nome: string; texto: string };

/** O que se mostra no pedido depois de repetir; fica no rascunho até a pessoa dizer «Entendi», para nada sumir calado. */
export type Repeticao = { data: string; numero: number; incluidos: number; notas: NotaRepeticao[]; somou: boolean; guardado_de?: string };

export type Pedir = { item_id: string; nome: string; quantidade: number; item: Item; variacao?: Item["variacoes"][number]; tabela_id?: string; valor_unit?: string };

/** O que o pedido aberto e as regras do campo mudam no preço de quem entra. */
export type Hoje = { precoNoPedido?: (item_id: string) => string | undefined; regras?: RegrasPromo };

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
      ja.embalagem ||= l.embalagem;
      // caixa somada a solto entra por unidade (e a nota diz), mesmo que a soma feche caixas: o preço da caixa não vale para o que era solto
      if ((ja.embalagem_id ?? null) !== (l.embalagem_id ?? null)) ja.embalagem_id = null;
    }
  }
  return [...por.values()];
}

/**
 * Cruza as linhas de uma compra com o catálogo de hoje. `noPedido` é o que o pedido aberto já tem de cada item (para o aviso de saldo);
 * `hoje` é AAAA-MM-DD. Nada é descartado em silêncio: toda linha que não entra sai como nota «fora», com o motivo.
 */
export function planejarRepeticao(linhas: LinhaCompra[], catalogo: Item[], noPedido: (item_id: string) => number, hoje: string, atual: Hoje = {}): { entrar: Pedir[]; notas: NotaRepeticao[] } {
  const porId = new Map(catalogo.map((i) => [i.id, i]));
  const entrar: Pedir[] = [];
  const notas: NotaRepeticao[] = [];
  /** As linhas novas como o carrinho as fará, e a nota de preço de cada uma, para a promoção de hoje entrar no aviso. */
  const novas: { linha: LinhaCampo; nota?: NotaRepeticao }[] = [];
  let desconto = false;
  for (const l of juntarLinhas(linhas)) {
    const nome = nomeDe(l);
    const fora = (texto: string) => notas.push({ tipo: "fora", nome, texto });
    if (l.fora) {
      fora(l.motivo || "não pode mais ser vendido");
      continue;
    }
    const item = porId.get(l.pai_id);
    if (!item) {
      fora(l.sem_estoque ? "sem estoque nesta loja" : "não está no seu catálogo desta loja");
      continue;
    }
    const variacao = l.item_id !== l.pai_id ? item.variacoes.find((v) => v.item_id === l.item_id) : undefined;
    if (l.item_id !== l.pai_id && !variacao) {
      fora("esta variação não existe mais ou não está no seu catálogo");
      continue;
    }
    if (l.item_id === l.pai_id && item.possui_variacoes && item.variacoes.length > 0) {
      fora("agora tem variações: selecione no catálogo");
      continue;
    }
    const precos = variacao ? variacao.precos : item.precos;
    // a tabela daquela compra, se é das que se escolhe à mão (o servidor já conferiu) e o produto ainda a tem; senão, como num item novo
    const tabela_id = l.tabela_id && precos.some((p) => p.tabela_id === l.tabela_id) ? l.tabela_id : undefined;
    const quantidade = Number(l.quantidade) || 0;
    // vendido em caixa: volta como caixa (o preço dela, como no leitor) se ela ainda existe e a quantidade fecha
    const caixa = l.embalagem_id ? (variacao ?? item).embalagens?.find((e) => e.id === l.embalagem_id) : undefined;
    const fator = Number(caixa?.fator) || 0;
    const emCaixas = fator > 0 && Math.abs(quantidade / fator - Math.round(quantidade / fator)) < 1e-9;
    const valor_unit = emCaixas ? valorDaEmbalagem(caixa) : undefined;
    const linha = linhaDoItem(item, { variacao, tabela_id, quantidade, valor_unit });
    // `sem_saldo_ok`: serviço, item que não movimenta estoque ou grupo liberado sem estoque; o kit por componentes não tem saldo próprio
    if (linha.tipo === "produto" && !item.sem_saldo_ok && !l.kit_por_componentes) {
      const saldo = saldoVendavel(linha, hoje);
      if (saldo <= 0) {
        fora("sem estoque agora");
        continue;
      }
      const total = arred(noPedido(l.item_id) + quantidade, 3);
      if (total > saldo) notas.push({ tipo: "estoque", nome, texto: `há só ${qtdTxt(saldo)} em estoque e o pedido leva ${qtdTxt(total)}` });
    }
    const antes = Number(l.valor_anterior);
    const noPedidoJa = atual.precoNoPedido?.(l.item_id);
    if (noPedidoJa !== undefined) {
      // a quantidade soma na linha que já está, com o preço e a tabela dela
      const de = parseNum(noPedidoJa);
      if (l.valor_anterior && Number.isFinite(de) && Math.abs(de - antes) >= 0.005) notas.push({ tipo: "preco", nome, texto: `já estava no pedido: quantidade somada ao preço atual, ${brl(de)} (na compra anterior foi ${brl(antes)})` });
    } else {
      const agora = parseNum(linha.valor_unit);
      let nota: NotaRepeticao | undefined;
      if (l.valor_anterior && Number.isFinite(agora) && Math.abs(agora - antes) >= 0.005) {
        nota = { tipo: "preco", nome, texto: `preço ${agora > antes ? "subiu" : "baixou"} de ${brl(antes)} para ${brl(agora)}` };
        notas.push(nota);
      }
      novas.push({ linha, nota });
      if (l.embalagem && !emCaixas) notas.push({ tipo: "atencao", nome, texto: `era ${l.embalagem}: entrou por unidade` });
      const tabela = precos.find((p) => p.tabela_id === linha.tabela_id)?.nome;
      if (l.tabela_nome && tabela && tabela !== l.tabela_nome) notas.push({ tipo: "atencao", nome, texto: `a compra anterior usou a tabela «${l.tabela_nome}»: agora foi aplicada a «${tabela}»` });
    }
    if (l.kit) notas.push({ tipo: "atencao", nome, texto: "é um kit: incluído com a composição atual" });
    desconto ||= l.com_desconto;
    entrar.push({ item_id: l.item_id, nome, quantidade, item, variacao, tabela_id, valor_unit });
  }
  comPromocoes(novas.map((n) => n.linha), atual.regras, hoje).forEach((l, i) => {
    const nota = novas[i].nota;
    const qtd = parseNum(l.quantidade) || 0;
    if (nota && l.promo && qtd > 0) nota.texto += ` (com a promoção de hoje, ${brl((qtd * (parseNum(l.valor_unit) || 0) - l.promo.desconto) / qtd)})`;
  });
  if (desconto) notas.push({ tipo: "atencao", nome: "", texto: "O desconto daquela compra não foi copiado." });
  return { entrar, notas };
}
