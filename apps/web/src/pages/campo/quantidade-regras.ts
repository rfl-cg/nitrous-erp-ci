// VU-17: as contas da quantidade digitada no Modo vendedor, sem React nem rede, para carregar no Node (teste de unidade).
import { decimalEditavel, parseNum } from "../../lib/numeros.ts";

/** A tela mostra no máximo 3 casas de quantidade, mesmo com a empresa configurada com mais. */
export const CASAS_NA_TELA = 3;

// Ponto de milhar do pt-BR: grupos de 3 depois de 1 a 3 dígitos. Completo («1.000») ou ainda sendo digitado («1.», «1.00»).
const MILHAR = /^[1-9]\d{0,2}(\.\d{3})+(?=,|$)/;
const MILHAR_DIGITANDO = /^[1-9]\d{0,2}(\.\d{3})*\.\d{0,3}$/;
const MILHAR_INTEIRO = /^[1-9]\d{0,2}(\.\d{3})+$/;
const semMilhar = (t: string) => t.replace(MILHAR, (m) => m.split(".").join(""));

/** Até 6 inteiros e `casas` decimais, com uma vírgula; o ponto que sobrou vale como vírgula. */
function cortar(texto: string, casas: number): string {
  const [inteiro = "", ...resto] = texto.split(/[.,]/);
  const i = inteiro.slice(0, 6);
  return resto.length ? `${i},${resto.join("").slice(0, casas)}` : i;
}

/**
 * O que fica no campo enquanto se digita: só dígitos e separadores, até 6 inteiros e `casas` decimais. O ponto que ainda pode ser o
 * de milhar fica como foi digitado («1.000» é mil, «2.5» é dois e meio); os outros viram vírgula, porque há teclado que só tem ponto.
 * Com 0 casas a vírgula fica e os decimais não entram: apagá-la juntaria «1,5» em «15».
 * `antes` é o que o campo tinha: quem segue digitando (ou apaga o último) depois de «1.000» mexe num milhar: «1.0000» é 10000, nunca 1.
 */
export function limparQuantidade(texto: string, casas: number, antes = ""): string {
  let limpo = texto.replace(/[^\d.,]/g, "");
  if (MILHAR_INTEIRO.test(antes) && (limpo === antes.slice(0, -1) || (limpo.startsWith(antes) && /^\d+$/.test(limpo.slice(antes.length))))) {
    limpo = limpo.split(".").join("");
  }
  if (MILHAR_DIGITANDO.test(limpo) && limpo.split(".").join("").length <= 6) return limpo;
  return cortar(semMilhar(limpo), casas);
}

/** A quantidade que o texto vale; 0 quando ainda não vale (vazio, zero, só a vírgula). */
export function quantidadeDigitada(texto: string, casas: number): number {
  const n = parseNum(cortar(semMilhar(texto), casas));
  return Number.isFinite(n) && n > 0 ? n : 0;
}

/** «Deixar 8»: o saldo que cabe no pedido, arredondado para baixo nas casas da empresa; 0 = não há o que deixar. */
export function quantoDeixar(saldo: number, casas: number): number {
  const f = 10 ** casas;
  return saldo > 0 ? Math.floor(saldo * f + 1e-6) / f : 0;
}

/** «−» e «+» de um campo com faixa de 0 a `max` (devolução); em zero o campo fica vazio. */
export function passoNaFaixa(texto: string, max: string, delta: number): string {
  const soma = Math.min(parseNum(max) || 0, (parseNum(texto) || 0) + delta);
  const prox = Math.max(0, Math.round(soma * 1e6) / 1e6); // sem a sobra da conta binária (1,2345 − 1)
  return prox === 0 ? "" : decimalEditavel(prox, 0);
}
