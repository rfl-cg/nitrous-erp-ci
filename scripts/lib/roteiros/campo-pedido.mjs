// Regra `campo-pedido` do corredor de roteiros (TEST-65): os passos do pedido do Modo vendedor moram em e2e/tests/helpers/pedido-passos.ts
// (`adicionarAoPedido`, `montarPedido`, `ctaDoPasso`, `semCusto`). Eram 4 specs `mobile-campo-*` com `adicionar`, `montar`, `cta` e `semCusto`
// escritos de novo (12 cópias). Reprova, num spec `mobile-campo-*`, declarar no topo do arquivo (sem recuo; um `const cta` dentro de um teste, como no desempenho, é outro roteiro e fica) `adicionar`, `montar`, `cta` ou `semCusto` (função ou const).
// Exceção: `// roteiro:campo-pedido:ok motivo` na linha ou na de cima.
import { tira } from "../varredor.mjs";

export const nome = "campo-pedido";
export const liberacao = /\/\/\s*roteiro:campo-pedido:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/pedido-passos.ts"];
export const orientacao = "Importe adicionarAoPedido / montarPedido / ctaDoPasso / semCusto de ./helpers/pedido-passos; o passo mora só lá (uma conferência a mais vira um wrapper com outro nome que chama montarPedido).";

const NOMES = "adicionar|montar|cta|semCusto";
const DECLARA = new RegExp(`^(?:(?:async\\s+)?function\\s+(?:${NOMES})\\s*\\(|(?:const|let|var)\\s+(?:${NOMES})\\s*=)`);

/** Linhas de código (sem comentário) de um spec `mobile-campo-*` que declaram, no topo, `adicionar`/`montar`/`cta`/`semCusto`: [{ linha, trecho }]. */
export function analisar(fonte, caminho = "") {
  if (!/(^|\/)mobile-campo-[^/]*\.spec\.ts$/.test(caminho)) return [];
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (DECLARA.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
