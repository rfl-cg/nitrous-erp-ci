// VU-17: as contas da quantidade digitada no Modo vendedor, sem React nem rede, para carregar no Node (teste de unidade).
import { arred, parseNum } from "../../lib/numeros.ts";

/** A tela mostra no máximo 3 casas de quantidade, mesmo com a empresa configurada com mais. */
export const CASAS_NA_TELA = 3;

/**
 * O que fica no campo enquanto se digita: só dígitos e uma vírgula, até 6 inteiros e `casas` decimais. O ponto vale como vírgula
 * (há teclado que só tem ponto). Com 0 casas a vírgula fica e os decimais não entram: apagá-la juntaria «1,5» em «15».
 */
export function limparQuantidade(texto: string, casas: number): string {
  const [inteiro = "", ...resto] = texto.replace(/[^\d.,]/g, "").split(/[.,]/);
  const i = inteiro.slice(0, 6);
  return resto.length ? `${i},${resto.join("").slice(0, casas)}` : i;
}

/** A quantidade que o texto vale; 0 quando ainda não vale (vazio, zero, só a vírgula). */
export function quantidadeDigitada(texto: string, casas: number): number {
  const n = parseNum(texto);
  return Number.isFinite(n) && n > 0 ? arred(n, casas) : 0;
}

/** «Deixar 8»: o saldo que cabe no pedido, arredondado para baixo nas casas da empresa; 0 = não há o que deixar. */
export function quantoDeixar(saldo: number, casas: number): number {
  const f = 10 ** casas;
  return saldo > 0 ? Math.floor(saldo * f + 1e-6) / f : 0;
}
