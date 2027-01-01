import type { Schemas } from "@nitrous/api-client";
import { useEffect, useRef, useState } from "react";
import { useConfigGerais } from "../../lib/gerais";
import { api } from "../../lib/session";
import { bruto, descLinha, qtdBase, type Linha } from "./blocos-calculo";
import { apiNum, arred, parseNum } from "../../lib/numeros";

// OE-22: promoção e cupom do pedido. O servidor calcula (POST /promocoes/simular, o mesmo cálculo da gravação); a tela só mostra
// e soma. Pedido já gravado cujas linhas, data e cupom não mudaram mostra o que foi gravado, mesmo que a promoção tenha acabado.

export type PromoLinha = { origem: string; desconto: number; cupom: number };
type Simulacao = Schemas["SimularOut"];

/**
 * O que a simulação precisa de uma linha, com a conta da gravação (`vendas/linhas.go`). Linha simples vai como é gravada. A
 * embalagem vira unidade base: quantidade × fator (nas `casas` do servidor) e unitário = total da linha ÷ essa quantidade, com
 * as 10 casas que o `Simular` lê, arredondado para cima para quantidade × unitário voltar ao centavo que a gravação cobra.
 * Preço vazio em linha simples nova vai vazio, com a tabela da linha, seja qual for (o servidor usa o preço e as regras dela, e o
 * desconto em % vai como digitado, porque os reais dependem desse preço). Em item que o pedido gravado já tinha (`jaGravados`, o
 * `jaTinha` de `vendas/linhas.go`), vai o preço da tabela: a gravação volta a ele, sem regra.
 * Na embalagem com o preço apagado vão o id dela, a tabela e o desconto como digitado (e, em item que o pedido já tinha, o fator da linha): só o
 * servidor sabe se ela tem preço próprio.
 * O desconto em R$ vai inteiro (8 casas tiram só o resto binário): quem arredonda é o servidor.
 */
export function itemDe(l: Linha, casas = 4, jaGravados?: ReadonlySet<string>) {
  const fator = l.embalagem?.fator ?? 1;
  const daTabela = l.precos?.find((p) => p.tabela_id === l.tabela_id);
  const digitado = apiNum(l.valor_unit);
  const q = l.embalagem ? qtdBase(l, casas) : 0;
  const quantidade = l.embalagem ? apiNum(q.toFixed(casas)) : apiNum(l.quantidade);
  // a embalagem excluída do cadastro (sem id) vai pela unidade, como a gravação: preço da tabela × fator
  if (l.embalagem?.id && !digitado && q > 0) {
    return { item_id: l.item_id, quantidade, valor_unit: "", desconto: String(parseNum(l.desconto) || 0), desconto_tipo: l.desconto_tipo, manual: !!l.manual, embalagem_id: l.embalagem.id, ...(jaGravados?.has(l.item_id) ? { fator: String(l.embalagem.fator) } : {}), tabela_id: l.tabela_id || undefined };
  }
  // na unidade em que a linha é digitada: o preço digitado ou, com o campo vazio, o da tabela
  const comPreco = { ...l, valor_unit: digitado || (daTabela ? String(parseNum(daTabela.valor) * fator) : "") };
  let valor = digitado || (daTabela && jaGravados?.has(l.item_id) ? comPreco.valor_unit : "");
  if (valor && q > 0) valor = apiNum((Math.ceil(arred((bruto(comPreco) / q) * 1e10, 2)) / 1e10).toFixed(10));
  const item = { item_id: l.item_id, quantidade, valor_unit: valor, desconto: String(arred(descLinha(comPreco), 8)), manual: !!l.manual };
  if (valor) return item;
  // quem escolhe o preço é o servidor, com as regras da tabela da linha (como na gravação): o percentual vai como digitado
  const pct = l.desconto_tipo === "percentual" ? parseNum(l.desconto) || 0 : 0;
  return { ...item, ...(l.tabela_id ? { tabela_id: l.tabela_id } : {}), ...(pct ? { desconto: String(pct), desconto_tipo: "percentual" as const } : {}) };
}

export type PromocoesPedido = {
  /** promoção e cupom da linha i (vazio = nada) */
  da: (i: number) => PromoLinha | undefined;
  totalPromocao: number;
  totalCupom: number;
  cupomErro: string;
  calculando: boolean;
  /** O sistema respondeu para as linhas e o cupom de agora (sem resposta, os totais acima são zero). */
  calculado: boolean;
  /** A consulta das linhas e do cupom de agora falhou. */
  falhou: boolean;
};

export function usePromocoesPedido(o: {
  linhas: Linha[];
  data: string;
  cliente?: string;
  loja?: string;
  cupom: string;
  /** edição de pedido gravado: o que foi gravado, valendo enquanto linhas, data e cupom não mudarem, e os itens que ele já tinha */
  gravado?: { pronto: boolean; linhas: PromoLinha[]; itens: ReadonlySet<string> } | null;
}): PromocoesPedido {
  // as casas em que o servidor arredonda a quantidade base (`vendas/linhas.go`: nunca menos de 4)
  const casas = Math.max(4, useConfigGerais().data?.casas_quantidades ?? 3);
  const itens = o.linhas.map((l) => itemDe(l, casas, o.gravado?.itens));
  const cupom = o.cupom.trim();
  const chave = JSON.stringify([itens, o.data, cupom]);
  const base = useRef<string | null>(null);
  const [res, setRes] = useState<{ chave: string; sim: Simulacao | null; falhou?: boolean } | null>(null);
  const [gravadoOk, setGravadoOk] = useState(false);
  useEffect(() => {
    if (o.gravado?.pronto && base.current === null && o.linhas.length > 0) base.current = chave;
    setGravadoOk(!!o.gravado?.pronto && base.current === chave);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume as linhas
  }, [chave, o.gravado?.pronto]);
  useEffect(() => {
    if (o.linhas.length === 0 || itens.some((x) => !(parseNum(x.quantidade) > 0))) {
      setRes({ chave, sim: null });
      return;
    }
    if (o.gravado?.pronto && base.current === chave) return;
    let vivo = true;
    const quando = setTimeout(() => {
      api
        .call(api.client.POST("/promocoes/simular", { body: { itens, data: o.data || undefined, cliente_id: o.cliente || undefined, loja_id: o.loja || undefined, cupom_codigo: cupom || undefined } }))
        .then((sim) => vivo && setRes({ chave, sim }))
        .catch(() => vivo && setRes({ chave, sim: null, falhou: true }));
    }, 350);
    return () => {
      vivo = false;
      clearTimeout(quando);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- chave resume o pedido; simula de novo só quando ela muda
  }, [chave]);
  if (gravadoOk && o.gravado) {
    const ls = o.gravado.linhas;
    return {
      da: (i) => ls[i],
      totalPromocao: arred(ls.reduce((s, x) => s + x.desconto, 0)),
      totalCupom: arred(ls.reduce((s, x) => s + x.cupom, 0)),
      cupomErro: "",
      calculando: false,
      calculado: true,
      falhou: false,
    };
  }
  const sim = res && res.chave === chave ? res.sim : null;
  return {
    da: (i) => {
      const l = sim?.linhas[i];
      if (!l) return undefined;
      const desconto = parseNum(l.desconto_promocao);
      const c = parseNum(l.desconto_cupom);
      return desconto || c ? { origem: l.origem ?? "", desconto, cupom: c } : undefined;
    },
    totalPromocao: sim ? parseNum(sim.total_promocao) : 0,
    totalCupom: sim ? parseNum(sim.total_cupom) : 0,
    cupomErro: sim?.cupom_erro ?? "",
    calculando: !!cupom || o.linhas.length > 0 ? !(res && res.chave === chave) : false,
    calculado: !!sim,
    falhou: !!res?.falhou && res.chave === chave,
  };
}
