// Regra `cartoes` do corredor de roteiros (TEST-66): o roteiro da conciliação de cartões por arquivo (anexar o extrato, preencher o código do
// estabelecimento) mora em e2e/tests/helpers/cartoes.ts (`importarExtrato`, `configurarEstabelecimento`). Eram três specs (Cielo, Getnet e Rede)
// com o mesmo passo escrito à mão. Reprova, fora do helper, `getByTestId("cartoes-arquivo").setInputFiles` e `getByTestId("cartoes-cfg-codigo")`.
// Exceção: `// roteiro:cartoes:ok motivo` na linha ou na de cima (a Stone importa XML e tem outra configuração).
import { tira } from "../varredor.mjs";

export const nome = "cartoes";
export const liberacao = /\/\/\s*roteiro:cartoes:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/cartoes.ts"];
export const orientacao = "Use importarExtrato(page, { nome, buffer }), configurarEstabelecimento(page, codigo) e fecharResultado(page) de ./helpers/cartoes; o input cartoes-arquivo e o campo cartoes-cfg-codigo só moram lá.";

const ARQUIVO = /\bgetByTestId\s*\(\s*["'`]cartoes-arquivo["'`]\s*\)\s*\.\s*setInputFiles\b/g;
const CODIGO = /\bgetByTestId\s*\(\s*["'`]cartoes-cfg-codigo["'`]\s*\)/g;

/** Achados: o anexo do extrato e o código do estabelecimento escritos à mão: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const limpo = tira(fonte);
  const achados = new Map();
  for (const re of [ARQUIVO, CODIGO]) {
    for (const m of limpo.matchAll(re)) {
      const linha = limpo.slice(0, m.index).split("\n").length;
      achados.set(linha, { linha, trecho: orig[linha - 1].trim().slice(0, 140) });
    }
  }
  return [...achados.values()].sort((a, b) => a.linha - b.linha);
}
