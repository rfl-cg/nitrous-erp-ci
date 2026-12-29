// Contas puras do formulário de Vendas (TEST-90): subtotal da linha e cronograma de parcelas, mais os tipos `Linha` e `ParcelaF`.
// Sem React e sem CSS, para carregar no Node (teste de unidade) e para o Modo vendedor (pages/campo/passos.ts) usar a mesma conta.
// Saíram de `blocos.tsx` sem mudar nada; `blocos.tsx` as reexporta, então nenhum import de fora mudou.
import type { Schemas } from "@nitrous/api-client";
import { somaDias } from "../../lib/datas.ts";
import { apiNum, arred, n2, parseNum } from "../../lib/numeros.ts";
import type { LoteEscolha } from "../estoque/loteComum";

type Info = Schemas["ItemParaVendaInfo"];
export type Linha = {
  item_id: string;
  tipo: "produto" | "servico";
  nome: string;
  codigo: string;
  /** foto principal do produto, só para a linha mostrar (não vai no pedido) */
  foto_id?: string | null;
  unidade: string;
  variacao: string;
  variacoes: Info["variacoes"];
  precos: Info["precos"];
  estoque: string;
  /** OE-32: reservado por orçamento aprovado e venda sem baixa (vazio ou 0 = a loja não reserva) */
  reservado?: string;
  detalhes: string;
  quantidade: string;
  tabela_id: string;
  valor_unit: string;
  desconto: string;
  desconto_tipo: "valor" | "percentual";
  /** OE-26: o produto controla lote; `lotes` é a escolha do usuário (vazio = o sistema escolhe, FEFO ou FIFO) */
  controla_lote?: boolean;
  lotes?: LoteEscolha[];
  /** OE-10: a linha é digitada numa embalagem (2 fardos × R$ 20,50): `quantidade` e `valor_unit` são da embalagem, e o estoque sai × fator */
  embalagem?: { id: string; sigla: string; fator: number };
  /** OE-24: de onde veio o preço («Tabela Atacado · a partir de 12 un»); vazio = preço da tabela ou digitado */
  origem?: string;
  /** OE-24: a linha foi adicionada nesta tela e o preço acompanha as regras (quantidade, cliente, tabela); linha já gravada não entra */
  auto?: boolean;
  /** OE-24: o vendedor digitou o preço (ou escolheu a tabela): as regras não mexem mais nele */
  manual?: boolean;
  tabelaManual?: boolean;
  /** OE-24: o que a última resolução considerou (item, quantidade, cliente, tabela); muda → resolve de novo */
  chave?: string;
  /** ORC-03: linha opcional do orçamento; só soma no total quando o cliente a aceita (`opcional_aceito`) */
  opcional?: boolean;
  opcional_aceito?: boolean | null;
};

export const bruto = (l: Linha) => (parseNum(l.quantidade) || 0) * (parseNum(l.valor_unit) || 0);
export const descLinha = (l: Linha) => (l.desconto_tipo === "percentual" ? (bruto(l) * (parseNum(l.desconto) || 0)) / 100 : parseNum(l.desconto) || 0);
export const sub = (l: Linha) => Math.max(0, arred(bruto(l) - descLinha(l)));

/**
 * Unidades base que a linha tira do estoque (a embalagem já multiplicada pelo fator). Arredonda a `casas` para não sobrar o resto
 * binário (1,1 × 3 = 3,3000000000000003); o padrão é a escala em que o banco guarda quantidade.
 */
export const qtdBase = (l: Linha, casas = 10) => arred((parseNum(l.quantidade) || 0) * (l.embalagem?.fator ?? 1), casas);

/** Soma na linha do mesmo item e variação (o Modo vendedor não repete linha); `somou` deixa o chamador avisar. */
export function adicionarLinha(linhas: Linha[], nova: Linha): { linhas: Linha[]; somou: boolean } {
  const i = linhas.findIndex((l) => l.item_id === nova.item_id && l.variacao === nova.variacao && l.embalagem?.id === nova.embalagem?.id && l.embalagem?.fator === nova.embalagem?.fator);
  if (i < 0) return { linhas: [...linhas, nova], somou: false };
  // 10 casas, a escala do banco: 1,1 + 2,2 sem o resto binário que o servidor recusa
  const soma = arred((parseNum(linhas[i].quantidade) || 0) + (parseNum(nova.quantidade) || 0), 10);
  return { linhas: linhas.map((l, j) => (j === i ? { ...l, quantidade: String(soma) } : l)), somou: true };
}

// ---------- Pagamento ----------

export type ParcelaF = { vencimento: string; valor: string; forma_id: string; observacao: string; vale_codigo: string; desconto_pct?: string; desconto_ate?: string; plano_conta_id?: string; plano_conta_nome?: string };

/**
 * Cronograma do parcelado: `nParc` parcelas (2 a 48) de valor igual, com a diferença de centavos na última; de 30 em 30 dias
 * cai no mesmo dia do mês, nos outros intervalos soma dias. Usado pelo formulário e pelo pagamento do Modo vendedor.
 */
export function cronograma(total: number, nParc: number, intervalo: number, primeiro: string, forma: string): ParcelaF[] {
  const n = Math.max(2, Math.min(48, Math.floor(nParc || 2)));
  const base = Math.floor((total / n) * 100) / 100;
  const dias = Math.max(0, Math.floor(intervalo || 30));
  return Array.from({ length: n }, (_, k) => ({ vencimento: dias === 30 ? somaDias(primeiro, 0, k) : somaDias(primeiro, dias * k), valor: n2(k === n - 1 ? total - base * (n - 1) : base), forma_id: forma, observacao: "", vale_codigo: "" }));
}

type ContaPlano = { id: string; nome: string };

/**
 * Regerar o cronograma mantém a conta do plano escolhida nas parcelas que continuam existindo (pela posição). `avista` é passada
 * quando as parcelas vieram do à vista: as que nascem (posição sem parcela antes) herdam a conta escolhida lá.
 */
export const manterPlano = (novas: ParcelaF[], antes: ParcelaF[], avista?: ContaPlano): ParcelaF[] =>
  novas.map((p, k) => {
    if (antes[k]?.plano_conta_id) return { ...p, plano_conta_id: antes[k].plano_conta_id, plano_conta_nome: antes[k].plano_conta_nome };
    return !antes[k] && avista?.id ? { ...p, plano_conta_id: avista.id, plano_conta_nome: avista.nome } : p;
  });

/**
 * Volta ao parcelado: as parcelas que ainda têm a conta herdada do à vista (`herdado`; "" = nenhuma) acompanham a troca feita nele.
 * As que a pessoa mudou ficam; `herdado` nulo = as parcelas não vieram do à vista, nada muda.
 */
export const seguirPlanoAvista = (parcelas: ParcelaF[], herdado: string | null, avista: ContaPlano): ParcelaF[] =>
  herdado === null || herdado === avista.id ? parcelas : parcelas.map((p) => ((p.plano_conta_id ?? "") === herdado ? { ...p, plano_conta_id: avista.id || undefined, plano_conta_nome: avista.nome } : p));

/** Os lotes escolhidos da linha no formato da API (sem escolha, nada vai e o sistema escolhe). */
export const lotesDoEnvio = (l: Pick<Linha, "lotes">) => (l.lotes?.length ? { lotes: l.lotes.map((x) => ({ lote_id: x.lote_id, quantidade: apiNum(x.quantidade) })) } : {});
