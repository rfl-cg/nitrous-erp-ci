// campo-54: o preço «de/por» do Modo vendedor, com e sem sinal. É a MESMA conta de `itens.CalcularPromocoes` (Go,
// `api/internal/itens/promocoes_calculo.go`), com as mesmas regras de escolha e o mesmo rateio do combo (`num.RatearAcumulado`);
// os dois lados passam pelos mesmos casos de `api/internal/itens/testdata/promocoes_casos.json`. Quem decide o valor é o
// servidor, que calcula de novo ao gravar: aqui é o que o vendedor mostra ao cliente.
// Contas em inteiros (BigInt) para arredondar como o `decimal` do servidor. Sem React, sem `session`: carrega no Node.
import type { Schemas } from "@nitrous/api-client";
import { arred, numeroPlano, virgula } from "../../lib/numeros.ts";

export type PromocaoAparelho = Schemas["PromocaoAparelho"];

/** A linha como o cálculo a enxerga. `qtd`, `valor` e `desconto` aceitam o número ou o texto pt-BR/decimal já convertido. */
export type LinhaPromo = {
  item_id: string;
  pai_id?: string;
  grupo_id?: string | null;
  qtd: number;
  valor: number;
  /** Desconto manual da linha, em R$ ou em % (`percentual`). */
  desconto?: number;
  percentual?: boolean;
  /** Preço digitado à mão: não recebe promoção. */
  travada?: boolean;
};

export type DescontoLinha = { promocao_id: string; nome: string; origem: string; desconto: number };

const UM = 100_000_000n; // 8 casas
const CENTAVO = UM / 100n;
const fixo = (n: number): bigint => BigInt(Math.round((Number.isFinite(n) ? n : 0) * 1e8));
const texto = (s: string): bigint => fixo(Number(s));
/** a÷b arredondando a metade para longe do zero (o `Round` do servidor). b > 0. */
const div = (a: bigint, b: bigint): bigint => (a < 0n ? -((-a * 2n + b) / (b * 2n)) : (a * 2n + b) / (b * 2n));
const menor = (a: bigint, b: bigint) => (a < b ? a : b);
/** Centavos (a×b, os dois com 8 casas). */
const centavos = (a: bigint, b: bigint) => div(a * b, UM * CENTAVO);
const reais = (c: bigint) => Number(c) / 100;
/** O número como o `decimal.String` do servidor escreve (sem zeros sobrando). */
const enxuto = (s: string) => String(Number(s));

type Preparada = LinhaPromo & { q: bigint; cheio: bigint; manual: bigint };

function preparar(l: LinhaPromo): Preparada {
  const q = fixo(l.qtd);
  const v = fixo(l.valor);
  const d = fixo(l.desconto ?? 0);
  const manual = l.percentual ? div(q * v * d, 100n * UM * UM * CENTAVO) : div(d, CENTAVO);
  return { ...l, q, cheio: centavos(q, v), manual };
}

const disponivel = (l: Preparada) => (l.cheio > l.manual ? l.cheio - l.manual : 0n);

type Alvo = PromocaoAparelho["alvos"][number];
const casaAlvo = (l: LinhaPromo, a: Alvo) => (a.item_id ? a.item_id === l.item_id || (!!l.pai_id && a.item_id === l.pai_id) : !!a.grupo_id && a.grupo_id === l.grupo_id);
export const casaPromocao = (p: PromocaoAparelho, l: Pick<LinhaPromo, "item_id" | "pai_id" | "grupo_id">) => p.escopo === "pedido" || p.alvos.some((a) => casaAlvo(l as LinhaPromo, a));

export const valeEm = (p: PromocaoAparelho, data: string) => (!p.inicio || p.inicio <= data) && (!p.fim || p.fim >= data);

const PESO_ESCOPO: Record<string, number> = { item: 3, grupo: 2, pedido: 1 };
const comparar = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
const emOrdemDeAplicar = (ps: PromocaoAparelho[]) =>
  [...ps].sort((a, b) => b.prioridade - a.prioridade || (PESO_ESCOPO[b.escopo] ?? 0) - (PESO_ESCOPO[a.escopo] ?? 0) || comparar(a.criada, b.criada) || comparar(a.id, b.id));

/** `num.RatearAcumulado`: o total (centavos) em proporção aos pesos, com o teto de cada parte. */
function ratear(total: bigint, pesos: bigint[], tetos: bigint[]): bigint[] {
  const out = pesos.map(() => 0n);
  const soma = pesos.reduce((s, p) => s + p, 0n);
  if (soma <= 0n || total <= 0n) return out;
  let acum = 0n;
  let dado = 0n;
  pesos.forEach((p, i) => {
    acum += p;
    let parte = menor(div(acum * total, soma) - dado, tetos[i]);
    if (parte < 0n) parte = 0n;
    out[i] = parte;
    dado += parte;
  });
  return out;
}

const ESCALA = 10n ** 12n; // fração de centavo nas contas do combo

/** O desconto promocional de cada linha (mesma ordem; `undefined` = nenhuma promoção). `data` é a do documento (AAAA-MM-DD). */
export function calcularPromocoes(linhas: LinhaPromo[], promos: PromocaoAparelho[], data: string): (DescontoLinha | undefined)[] {
  const ls = linhas.map(preparar);
  const out: (DescontoLinha | undefined)[] = ls.map(() => undefined);
  const tomada = ls.map(() => false);
  const dar = (i: number, p: PromocaoAparelho, sufixo: string, d: bigint) => {
    out[i] = { promocao_id: p.id, nome: p.nome, origem: `Promoção ${p.nome} · ${sufixo}`, desconto: reais(d) };
  };
  for (const p of emOrdemDeAplicar(promos.filter((x) => valeEm(x, data)))) {
    if (p.tipo === "combo") {
      aplicarCombo(p, ls, tomada, dar);
      continue;
    }
    const minima = texto(p.qtd_minima);
    const idx = ls.map((_, i) => i).filter((i) => !tomada[i] && !ls[i].travada && ls[i].q > 0n && casaPromocao(p, ls[i]) && ls[i].q >= minima);
    const soma = idx.reduce((s, i) => s + ls[i].cheio, 0n);
    if (!idx.length || soma * CENTAVO < texto(p.valor_minimo)) continue;
    for (const i of idx) {
      const l = ls[i];
      let d = 0n;
      let sufixo = "";
      if (p.tipo === "percentual") {
        d = div(l.cheio * texto(p.valor), 100n * UM);
        sufixo = `${enxuto(p.valor)}%`;
      } else if (p.tipo === "preco_fixo") {
        d = l.cheio - centavos(l.q, texto(p.valor));
        sufixo = `R$ ${numeroPlano(Number(p.valor), 2)} cada`;
      } else if (p.tipo === "leve_n_pague_m" && p.leve_n > 0) {
        const gratis = (l.q / (BigInt(p.leve_n) * UM)) * BigInt(p.leve_n - p.pague_m); // unidades inteiras grátis
        d = div(l.cheio * gratis * UM, l.q);
        sufixo = `leve ${p.leve_n} pague ${p.pague_m}`;
      }
      d = menor(d, disponivel(l));
      if (d <= 0n) continue; // não melhora o preço desta linha: segue para a próxima promoção
      dar(i, p, sufixo, d);
      tomada[i] = true;
    }
  }
  return out;
}

/** O combo vale quando todos os componentes estão no pedido; k combos completos custam k × valor, com o desconto rateado nas linhas. */
function aplicarCombo(p: PromocaoAparelho, ls: Preparada[], tomada: boolean[], dar: (i: number, p: PromocaoAparelho, sufixo: string, d: bigint) => void) {
  if (!p.alvos.length) return;
  const serve = (i: number, a: Alvo) => !tomada[i] && !ls[i].travada && ls[i].q > 0n && casaAlvo(ls[i], a);
  let k: bigint | undefined;
  for (const a of p.alvos) {
    const tem = ls.reduce((s, l, i) => (serve(i, a) ? s + l.q : s), 0n);
    const qtd = texto(a.qtd);
    const cabe = qtd > 0n ? tem / qtd : 0n;
    if (k === undefined || cabe < k) k = cabe;
  }
  if (!k || k <= 0n) return;
  const valores = new Map<number, bigint>(); // centavos × ESCALA
  let lista = 0n;
  for (const a of p.alvos) {
    let falta = k * texto(a.qtd);
    for (let i = 0; i < ls.length && falta > 0n; i++) {
      if (!serve(i, a)) continue;
      const usa = menor(falta, ls[i].q);
      const v = div(ls[i].cheio * usa * ESCALA, ls[i].q);
      valores.set(i, (valores.get(i) ?? 0n) + v);
      lista += v;
      falta -= usa;
    }
  }
  const total = div(lista, ESCALA) - div(k * texto(p.valor), CENTAVO);
  if (total <= 0n) return;
  const ordem = [...valores.keys()].sort((a, b) => a - b);
  const partes = ratear(total, ordem.map((i) => valores.get(i)!), ordem.map((i) => disponivel(ls[i])));
  ordem.forEach((i, n) => {
    tomada[i] = true;
    if (partes[n] > 0n) dar(i, p, "combo", partes[n]);
  });
}

/**
 * O que o cartão do produto mostra para UMA unidade: o «por» (promoção que já vale com 1 un) e o rótulo da promoção que só
 * vale com condição (leve N pague M, combo, quantidade ou valor mínimo). `null` = sem promoção hoje.
 */
export function promocaoDoProduto(produto: Pick<LinhaPromo, "item_id" | "pai_id" | "grupo_id">, preco: number, promos: PromocaoAparelho[], data: string): { por?: number; texto: string } | null {
  const d = calcularPromocoes([{ ...produto, qtd: 1, valor: preco }], promos, data)[0];
  if (d) return { por: arred(preco - d.desconto), texto: d.origem.replace(/^Promoção /, "") };
  for (const p of emOrdemDeAplicar(promos.filter((x) => valeEm(x, data)))) {
    // as de pedido inteiro sem condição já teriam dado desconto acima; com valor mínimo aparecem com a condição
    if (!casaPromocao(p, produto)) continue;
    const minima = Number(p.qtd_minima);
    const valorMin = Number(p.valor_minimo);
    const condicao =
      p.tipo === "leve_n_pague_m" ? `leve ${p.leve_n} pague ${p.pague_m}`
      : p.tipo === "combo" ? "combo"
      : minima > 1 ? `a partir de ${virgula(enxuto(p.qtd_minima))} un`
      : valorMin > 0 ? `a partir de R$ ${numeroPlano(Number(p.valor_minimo), 2)}`
      : "";
    if (condicao) return { texto: `${p.nome} · ${condicao}` };
  }
  return null;
}
