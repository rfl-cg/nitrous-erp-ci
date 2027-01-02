// Condição de pagamento do pedido no celular (CEL-05): prazos prontos, parcelas editáveis e entrada. Funções puras.
// Prazo e parcelamento só no boleto e no cartão de crédito; o serviço confere o mesmo (`vendas/parcelamento.go`). As contas são
// em centavos e a soma das parcelas é sempre o total, como o servidor exige.
import type { Schemas } from "@nitrous/api-client";
import { diaISO, somaDias } from "../../lib/datas.ts";
import { paraCentavos as cents } from "../../lib/numeros.ts";

export const formaAceitaPrazo = (tipo: string | undefined) => tipo === "boleto" || tipo === "cartao_credito";

/** Máximo da tela de parcelas; o limite da pessoa é conferido no serviço. */
export const MAX_PARCELAS_PLANO = 24;
export const MAX_DIAS_PLANO = 365;

/** Máximo de parcelas do vendedor (REG-01), no computador e no celular: acima dele o serviço pede o código de gerente. */
export const avisoDoMaximoDeParcelas = (max: number, contandoEntrada = false) =>
  `O máximo permitido é de ${max} ${max === 1 ? "parcela" : "parcelas"}${contandoEntrada ? ", contando a entrada" : ""}. Acima disso, é necessária a autorização do gerente.`;

/** Uma parcela do prazo: dias depois da data do pagamento. `pct` vem da condição cadastrada; sem ele a divisão é em partes iguais. */
export type ParcelaPlano = {
  dias: number;
  pct?: number;
  /** Valor digitado pelo vendedor, em reais. Sem ele, a parcela divide o que sobra. */
  valor?: number;
};

export type EntradaPlano = { valor: number; forma_id: string; forma_nome: string };

export type PlanoPagamento = { parcelas: ParcelaPlano[]; entrada?: EntradaPlano; /** O prazo pronto escolhido: segue marcado mesmo com as datas em dia útil. */ prazo?: string };

const reais = (c: number) => c / 100;
/** Dias de calendário entre duas datas AAAA-MM-DD. */
export const diasEntre = (de: string, ate: string) => Math.round((Date.parse(`${ate}T00:00:00Z`) - Date.parse(`${de}T00:00:00Z`)) / 86_400_000);

/** Partes iguais; os centavos que sobram ficam na última (como o `cronograma` do formulário de Vendas). */
function iguais(total: number, n: number): number[] {
  const base = Math.floor(total / n);
  return Array.from({ length: n }, (_, i) => (i === n - 1 ? total - base * (n - 1) : base));
}

/** Pelos percentuais da condição; a última leva o resto (como `condicoes.Gerar`). */
function porPercentual(total: number, pcts: number[]): number[] {
  let soma = 0;
  return pcts.map((p, i) => {
    if (i === pcts.length - 1) return total - soma;
    const v = Math.round((total * p) / 100);
    soma += v;
    return v;
  });
}

/** Os valores digitados ainda cabem no total (item excluído ou entrada maior podem ter tirado o espaço)? */
function editadosValem(parcelas: ParcelaPlano[], resto: number) {
  const fixos = parcelas.filter((p) => p.valor !== undefined);
  if (!fixos.length) return false;
  const soma = fixos.reduce((t, p) => t + cents(p.valor!), 0);
  const livres = parcelas.length - fixos.length;
  return livres ? resto - soma >= livres : resto === soma;
}

/** Valor de cada parcela do plano (sem a entrada), em reais. Ajuste que deixou de caber é ignorado. */
export function valoresDoPlano(plano: PlanoPagamento, total: number): number[] {
  const resto = cents(total) - cents(plano.entrada?.valor ?? 0);
  const ps = plano.parcelas;
  if (!ps.length || resto <= 0) return ps.map(() => 0);
  if (editadosValem(ps, resto)) {
    const sobra = resto - ps.reduce((t, p) => t + (p.valor === undefined ? 0 : cents(p.valor)), 0);
    const partes = iguais(sobra, ps.filter((p) => p.valor === undefined).length || 1);
    let i = 0;
    return ps.map((p) => reais(p.valor === undefined ? partes[i++] : cents(p.valor)));
  }
  const pcts = ps.map((p) => p.pct);
  return (pcts.every((p) => p !== undefined) ? porPercentual(resto, pcts as number[]) : iguais(resto, ps.length)).map(reais);
}

/**
 * Digitou o valor de uma parcela: o que sobra se divide entre as não alteradas. Devolve `null` quando o valor passa do total.
 */
export function ajustarValor(plano: PlanoPagamento, total: number, indice: number, valor: number): PlanoPagamento | null {
  const ps = plano.parcelas.map((p) => ({ ...p }));
  if (ps.length < 2 || !ps[indice]) return null;
  const resto = cents(total) - cents(plano.entrada?.valor ?? 0);
  const n = cents(valor);
  if (n <= 0) return null;
  // todas as outras já digitadas: a última volta a fechar a conta
  if (ps.every((p, i) => i === indice || p.valor !== undefined)) delete ps[indice === ps.length - 1 ? 0 : ps.length - 1].valor;
  const outras = ps.reduce((t, p, i) => t + (i !== indice && p.valor !== undefined ? cents(p.valor) : 0), 0);
  const livres = ps.filter((p, i) => i !== indice && p.valor === undefined).length;
  if (n + outras + livres <= resto) ps[indice].valor = reais(n);
  else if (n + ps.length - 1 <= resto) {
    for (const p of ps) delete p.valor;
    ps[indice].valor = reais(n);
  } else return null;
  return { ...plano, parcelas: ps };
}

export const dividirIgualmente = (plano: PlanoPagamento): PlanoPagamento => ({ ...plano, parcelas: plano.parcelas.map(({ dias }) => ({ dias })) });

export const temAjuste = (plano: PlanoPagamento) => plano.parcelas.some((p) => p.valor !== undefined);

/** `n` parcelas iguais: a primeira em `primeiro` dias e as demais a cada `intervalo`. */
export function planoIgual(n: number, primeiro: number, intervalo: number, entrada?: EntradaPlano): PlanoPagamento {
  const qtd = Math.max(1, Math.min(MAX_PARCELAS_PLANO, Math.floor(n) || 1));
  const passo = Math.max(1, Math.min(MAX_DIAS_PLANO, Math.floor(intervalo) || 30));
  const d0 = Math.max(0, Math.floor(primeiro) || 0);
  return { parcelas: Array.from({ length: qtd }, (_, i) => ({ dias: d0 + passo * i })), ...(entrada ? { entrada } : {}) };
}

/** O intervalo que o plano usa (o das duas primeiras parcelas; uma só repete o primeiro prazo). */
export const intervaloDoPlano = (plano: PlanoPagamento) => {
  const [a, b] = plano.parcelas;
  return (b ? b.dias - a.dias : a?.dias) || 30;
};

/** Entrada sugerida: 30% do total, em reais inteiros. */
export const entradaSugerida = (total: number) => Math.min(Math.max(1, Math.round(total * 0.3)), Math.max(0, total - 0.01));

/** O que impede de usar o plano, para o botão dizer; `null` quando fecha. */
export function faltaNoPlano(plano: PlanoPagamento, total: number): "entrada" | "parcelas" | null {
  const e = plano.entrada;
  if (e && (!e.forma_id || cents(e.valor) <= 0 || cents(e.valor) >= cents(total))) return "entrada";
  return valoresDoPlano(plano, total).some((v) => v <= 0) && total > 0 ? "parcelas" : null;
}

/** O que falta no prazo confirmado do pedido (entrada ou parcelas que o total de agora não fecha); `null` quando não há o que ajustar. */
export const planoQueFalta = (pag: { quando: string; plano?: PlanoPagamento } | undefined, total: number) => (pag?.quando === "plano" && pag.plano ? faltaNoPlano(pag.plano, total) : null);

/**
 * O plano que repete as parcelas de um pagamento feito antes do plano (rascunho antigo ou do tablet): mesmas datas e valores.
 * O valor só fica marcado quando difere da divisão em partes iguais.
 */
export function planoDasParcelas(lista: { vencimento: string; valor: number }[], base: string, total: number): PlanoPagamento {
  const plano = { parcelas: lista.map((x) => ({ dias: Math.max(0, diasEntre(base, x.vencimento)) })) };
  const iguaisDoPlano = valoresDoPlano(plano, total);
  return iguaisDoPlano.every((v, i) => cents(v) === cents(lista[i].valor)) ? plano : { parcelas: plano.parcelas.map((p, i) => ({ ...p, valor: lista[i].valor })) };
}

export type ParcelaDoPlano = { vencimento: string; valor: number; forma_id: string; entrada?: true };

/** As parcelas com data: a entrada vence na data do pagamento; nenhuma vence antes de hoje. */
export function parcelasDoPlano(plano: PlanoPagamento, total: number, base: string, hoje: string, formaId: string): ParcelaDoPlano[] {
  const data = (dias: number) => {
    const d = somaDias(base, dias);
    return d < hoje ? hoje : d;
  };
  const valores = valoresDoPlano(plano, total);
  const parcelas: ParcelaDoPlano[] = plano.parcelas.map((p, i) => ({ vencimento: data(p.dias), valor: valores[i], forma_id: formaId }));
  const e = plano.entrada;
  return e ? [{ vencimento: data(0), valor: e.valor, forma_id: e.forma_id, entrada: true }, ...parcelas] : parcelas;
}

// ---------- Condições cadastradas ----------

type Condicao = Schemas["CondicaoPagamento"];

/** O vencimento de uma linha da condição (a mesma conta de `condicoes.Vencimento`, sem o ajuste de dia útil, que é do servidor). */
export function vencimentoDaCondicao(p: Schemas["ParcelaCondicao"], emissao: string): string {
  const [a, m, d] = emissao.split("-").map(Number);
  const iso = (x: Date) => diaISO(x, "UTC");
  if (p.base === "fim_mes") return somaDias(iso(new Date(Date.UTC(a, m, 0))), p.dias);
  if (p.base === "dia_fixo") {
    const ultimo = new Date(Date.UTC(a, m + p.meses, 0)).getUTCDate();
    return iso(new Date(Date.UTC(a, m - 1 + p.meses, Math.min(Math.max(p.dias, 1), ultimo))));
  }
  return somaDias(iso(new Date(Date.UTC(a, m - 1, d))), p.dias);
}

/** O plano de uma condição cadastrada. `datas`: os vencimentos que o servidor calculou (ajuste de dia útil), quando há sinal. */
export function planoDaCondicao(c: Condicao, emissao: string, datas?: string[]): PlanoPagamento {
  return { parcelas: c.parcelas.map((p, i) => ({ dias: Math.max(0, diasEntre(emissao, datas?.[i] ?? vencimentoDaCondicao(p, emissao))), pct: Number(p.percentual) })) };
}

/** Prazos prontos de fábrica, só quando a empresa não cadastrou condição a prazo. */
export const PRAZOS_PADRAO: { nome: string; dias: number[] }[] = [
  { nome: "30 dias", dias: [30] },
  { nome: "30 e 60 dias", dias: [30, 60] },
  { nome: "30, 60 e 90 dias", dias: [30, 60, 90] },
  { nome: "28, 35 e 42 dias", dias: [28, 35, 42] },
];

export type PrazoPronto = { chave: string; nome: string; plano: PlanoPagamento };

/** Os prazos de um toque do boleto: as condições ativas da empresa com vencimento depois da data; sem nenhuma, os de fábrica. */
export function prazosProntos(condicoes: Condicao[] | undefined, emissao: string): PrazoPronto[] {
  const daEmpresa = (condicoes ?? [])
    .filter((c) => c.ativa && c.parcelas.length && c.parcelas.length <= MAX_PARCELAS_PLANO)
    .map((c) => ({ chave: c.id, nome: c.nome, plano: planoDaCondicao(c, emissao) }))
    .filter((p) => p.plano.parcelas.some((x) => x.dias > 0));
  return daEmpresa.length ? daEmpresa : PRAZOS_PADRAO.map((p) => ({ chave: p.nome, nome: p.nome, plano: { parcelas: p.dias.map((dias) => ({ dias })) } }));
}

/** O plano é o deste prazo pronto (para marcar a opção)? Ajuste de valor ou entrada já é outro prazo. */
export const mesmoPlano = (a: PlanoPagamento | undefined, b: PlanoPagamento, chave?: string) =>
  !!a && !a.entrada && !temAjuste(a) && (a.prazo && chave ? a.prazo === chave : a.parcelas.length === b.parcelas.length && a.parcelas.every((p, i) => p.dias === b.parcelas[i].dias && p.pct === b.parcelas[i].pct));

/** «30 dias», «30 e 60 dias», «30, 60 e 90 dias»; lista longa resume. */
export function diasEmTexto(dias: number[]): string {
  if (!dias.length) return "";
  if (dias.length > 4) return `${dias.length} parcelas, a primeira em ${dias[0]} dias`;
  const inicio = dias.slice(0, -1).join(", ");
  return `${inicio ? `${inicio} e ` : ""}${dias[dias.length - 1]} dias`;
}

/** O prazo do plano em palavras («em 30 e 60 dias», «em 2 parcelas», «com entrada e 3 parcelas»). Cartão não mostra data. */
export function prazoDoPlano(plano: PlanoPagamento, tipo: string | undefined): string {
  const n = plano.parcelas.length;
  const vezes = `${n} ${n === 1 ? "parcela" : "parcelas"}`;
  if (plano.entrada) return `com entrada e ${vezes}`;
  if (tipo === "cartao_credito") return `em ${vezes}`;
  return `em ${diasEmTexto(plano.parcelas.map((p) => p.dias))}`;
}
