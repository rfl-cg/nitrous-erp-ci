#!/usr/bin/env node
// Guarda do QUAL-51 (segue o UX-59 e o UX-60): a quantidade (ou saldo) que a API entrega como texto decimal («2.5000») chega à tela
// pelo `qtd()` de apps/web/src/lib/numeros.ts («2,5»). Escrever o `Number(x.quantidade)` direto no texto da tela mostra «2.5» com ponto
// (e `2.5000` vira «2.5», sem o padrão brasileiro). Esta guarda cuida de ESCREVER a quantidade; a de LER número digitado é a check-numero-br.
// Reprova, em apps/web/src, o número da quantidade que vira texto:
//   - `{Number(<expr>.quantidade)}` no JSX e `${Number(<expr>.quantidade)}` em template (idem `qtd` e `saldo`);
//   - com `String(Number(…))`, `Number(…).toString()` ou `Number(…).toFixed(n)` em volta, e `Number(x.quantidade ?? 0)` / `|| 0` (QUAL-51, revisão).
// Conta de quantidade (`Number(i.quantidade) > 0`, `reduce`, `Math.max(…)`) não casa: só o que sai direto como texto.
// Recorte (medido no branch do UX-60): o `{<expr>.quantidade}` cru no JSX NÃO entra, porque ali o campo quase sempre é contagem inteira de
// outra coisa (boletos, cheques, recebimentos, grupos, selecionados) e passaria de 5 casos de ruído. Quem escreve a quantidade usa `qtd()`.
// QUAL-53 abre a exceção só para uma lista fechada de nomes que nunca são inteiros (veja NOMES_DECIMAIS): ali o campo cru `{l.vendido}` também reprova.
// UX-63 (segue o UX-62): o contrário, ABRIR a quantidade num campo editável. `qtd()`, `numeroAte`, `inteiro` e `brlSemCentavos` agrupam milhar
// («12345.000» → «12.345»), e o `apiNum`/`parseNum` só tira o ponto quando há vírgula: abrir e salvar sem mexer virava 12,345. Reprova, em apps/web/src:
//   - `value={qtd(…)}` e `defaultValue={qtd(…)}`; `useState(qtd(…))` / `useState<T>(qtd(…))`; `setX(qtd(…))`; `campo: qtd(…)` (objeto de formulário).
//   O certo é `quantidadeEditavel(v)` de apps/web/src/lib/numeros.ts (ou `decimalEditavel(v, casas)`), que mantém a ida e a volta iguais.
//   `n2()`, `unitario()` e `numeroEntre(…, 2, n)` não entram: têm vírgula sempre, e o `apiNum` lê certo.
// Caso especial de verdade: `// quantidade-br:ok <motivo>` na linha ou na de cima, ou o teto de scripts/check-quantidade-br.teto.json
// (arquivo -> { max, motivo }). O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const IGNORADOS = ["apps/web/src/lib/numeros.ts"];
// QUAL-53: nomes de quantidade decimal além de quantidade/qtd/saldo, em LISTA FECHADA (sem ler o OpenAPI: a guarda é de texto). Medido no openapi.json:
// são texto decimal em todos os esquemas e nenhum é contagem inteira, por isso valem também CRUS (`{l.vendido}`). Ficam de fora de propósito:
// `qtd_vendas`, `qtd_devolucoes`, `qtd_erros`, `qtd_xml`, `qtd_eventos`, `vencidos_qtd`, `vencem_30_qtd` (contagem inteira) e `saldo_inicial`, `saldo_final`,
// `saldo_total`, `saldo_anterior`, `saldo_aberto`, `saldo_data`, `saldo_periodo`, `saldo_previsto`, `saldo_contas`, `valor_minimo` (dinheiro, `brl()`).
const NOMES_DECIMAIS = "vendido|devolvido|qtd_minima|qtd_recebida|qtd_esperada|qtd_estoque|disponivel|reservado|saldo_bip|saldo_atual|embalagem_quantidade";
// `{` (JSX) ou `${` (template) + [`String(`] `Number(<expr>.quantidade|qtd|saldo|<nome decimal>)` + [`)` ou `.toString()`] + `}`. A expressão não tem parênteses nem chaves.
const NUMBER = String.raw`\{\s*(?:String\(\s*)?Number\(\s*[^(){}]*?\.\s*(?:quantidade|qtd|saldo|${NOMES_DECIMAIS})\s*(?:(?:\?\?|\|\|)\s*-?[\d.]+\s*)?\)\s*(?:\)|\.toString\(\s*\)|\.toFixed\(\s*\d*\s*\))?\s*\}`;
// O campo CRU só para os nomes novos: `{l.vendido}`, `${l.vendido}`, `{String(l.vendido)}`, `{l.vendido.toString()}` e `{l.vendido ?? "—"}` (a expressão é um caminho `a.b[0]?.c`, sem chamada; `value={x.qtd_minima}` é atributo e não entra: o `{` vem depois de `=`).
const CRU = String.raw`(?<!=\s*)\{\s*(?:String\(\s*)?[A-Za-z_$][\w$]*(?:\??\.[A-Za-z_$][\w$]*|\[[^\]{}()]*\])*\??\.\s*(?:${NOMES_DECIMAIS})\s*(?:\.toString\(\s*\)\s*)?(?:(?:\?\?|\|\|)\s*(?:"[^"{}\n]*"|'[^'{}\n]*'|-?[\d.]+)\s*)?\)?\s*\}`;
const PADRAO = new RegExp(`${NUMBER}|${CRU}`, "g");
// Formatadores de exibição que agrupam milhar e podem sair sem vírgula; o mesmo conjunto vale para o aviso de campo editável.
const EXIBICAO = "(?:qtd|numeroAte|inteiro|brlSemCentavos)";
// `value={`/`defaultValue={` + f(, `useState(`/`useState<T>(` + f(, `setX(` + f(, e `chave: f(` (sem espaço antes dos dois-pontos: o `? a : f(` do JSX não casa).
const PADRAO_EDICAO = new RegExp(`\\b(?:value|defaultValue)=\\{\\s*${EXIBICAO}\\(|\\buseState(?:<[^()]*>)?\\(\\s*${EXIBICAO}\\(|\\bset[A-Z]\\w*\\(\\s*${EXIBICAO}\\(|[\\w$]:\\s*${EXIBICAO}\\(`, "g");
const LIBERADO = /quantidade-br:ok\s+\S/;
const LIBERADO_ACIMA = /^\s*\/\/.*quantidade-br:ok\s+\S/;
const norm = (caminho) => caminho.replaceAll("\\", "/");

/** Quantidades que viram texto sem passar pelo `qtd()`, sem `// quantidade-br:ok <motivo>` (na linha ou na de cima): [{ linha, trecho }]. */
export function analisar(fonte, caminho = "apps/web/src/pages/x.tsx") {
  if (IGNORADOS.includes(norm(caminho))) return [];
  const codigo = tira(fonte);
  const orig = fonte.split("\n");
  const achados = [];
  for (const m of codigo.matchAll(PADRAO)) {
    const i = codigo.slice(0, m.index).split("\n").length - 1;
    if (LIBERADO.test(orig[i]) || (i > 0 && LIBERADO_ACIMA.test(orig[i - 1]))) continue;
    achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  }
  return achados;
}

/** Quantidade aberta num campo editável pelo formatador de exibição (UX-63), sem `// quantidade-br:ok <motivo>`: [{ linha, trecho }]. */
export function analisarEdicao(fonte, caminho = "apps/web/src/pages/x.tsx") {
  if (IGNORADOS.includes(norm(caminho))) return [];
  const codigo = tira(fonte);
  const orig = fonte.split("\n");
  const achados = [];
  for (const m of codigo.matchAll(PADRAO_EDICAO)) {
    const i = codigo.slice(0, m.index).split("\n").length - 1;
    if (LIBERADO.test(orig[i]) || (i > 0 && LIBERADO_ACIMA.test(orig[i - 1]))) continue;
    achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-quantidade-br.teto.json"));
  const uso = {};
  for (const arq of arquivosDe(join(raiz, PASTA), { excluir: /\.d\.ts$/ })) {
    const rel = norm(relative(raiz, arq));
    const fonte = readFileSync(arq, "utf8");
    const a = [...analisar(fonte, rel), ...analisarEdicao(fonte, rel)].sort((x, y) => x.linha - y.linha);
    if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} quantidade(s) mal escrita(s): Number(…) na tela mostra ponto («2.5», use qtd() de apps/web/src/lib/numeros.ts) e qtd() em campo editável vira «12.345» (use quantidadeEditavel()). Ou comente "// quantidade-br:ok <motivo>".\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} quantidade(s) com Number(…) na tela ou qtd() em campo editável, o teto é ${max}. Use qtd() para mostrar e quantidadeEditavel() para abrir o campo.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-quantidade-br.teto.json.`,
    sumiu: (arq) => `${arq}: sem quantidade mal escrita; tire do teto em scripts/check-quantidade-br.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-quantidade-br: ok (quantidade na tela só por qtd(), campo editável por quantidadeEditavel())");
}
