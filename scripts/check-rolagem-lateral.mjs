#!/usr/bin/env node
// Guarda TEST-08: a checagem de «sem rolagem lateral» mora em e2e/tests/helpers/layout.ts (`rolagemLateral`, `semRolagemLateral`,
// `semRolagemLateralTolerante`). Os specs importam de lá: definir `semRolagemLateral` (ou variante) de novo num spec reprova.
// Havia 40 cópias escritas de 5 jeitos (`scrollWidth <= clientWidth`, `innerWidth + 1`, `visualViewport`, `expect.poll`...), e cada
// uma podia afrouxar a medida sem ninguém ver. Precisa de outra referência ou de repetição? Passe `opcoes` ao helper. Teto zero.
// TEST-08b: o guarda também acusa a medida escrita à mão (`documentElement.scrollWidth`, `body.scrollWidth`, `scrollingElement.scrollWidth`)
// fora de `helpers/`: a rolagem da PÁGINA se mede por `semRolagemLateral(page, opcoes)`. Medir o `scrollWidth` de um elemento (tabela, modal, painel)
// continua livre. Sobra de teto só onde o `scrollWidth` da página entra numa medida de outro assunto (veja `TETO`).
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { achatarTeto, chave, compararComTeto, imprimir, partes } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

// declaração local: `const`, `let`, `var`, `function` e `async function` com o nome (usar o helper importado não conta).
const DEFINICAO = /\b(?:const|let|var|function\*?)\s+semRolagemLateral\w*/g;

// TEST-08c: copias locais dos verificadores de layout (`verificaLayout*`, `conferirLayout*`): o corpo mora em `helpers/layout.ts`
// (`verificaLayout`, `verificaLayoutAssistente` com `raiz`/`geral`, `verificaCaixaNaTela`). Usar o helper importado não conta.
const LAYOUT_LOCAL = /\b(?:const|let|var|function\*?)\s+(?:verificaLayout|conferirLayout)\w*/g;

// TEST-08c: captura gravada em caminho absoluto de outro sistema (`E:/nitrous-cache/...` sobrou do Windows e no Linux vira pasta relativa
// dentro de `e2e/`). Use `fotografar(page, nome, info)` (helpers/capturas.ts) ou `info.outputPath(...)`.
const CAPTURA_ABSOLUTA = /\bscreenshot\(\s*\{[^}]*\bpath:\s*[`"'][A-Za-z]:[\\/]|[`"'][A-Za-z]:[\\/]nitrous-cache/g;

// medida da página à mão: o `scrollWidth` do documento, do corpo ou do elemento de rolagem (o de um elemento qualquer não conta).
const MEDIDA = /\b(?:documentElement|body|scrollingElement)\s*(?:!|\?)?\.\s*scrollWidth\b/g;

/** Definições locais e medidas da página à mão num arquivo: [{ tipo: "definicao" | "medida", linha, trecho }]. Comentários não contam. */
export function analisar(fonte) {
  const src = tira(fonte);
  const linhas = fonte.split("\n");
  const ache = (re, tipo) => [...src.matchAll(re)].map((m) => {
    const linha = src.slice(0, m.index).split("\n").length;
    return { tipo, linha, trecho: linhas[linha - 1].trim().slice(0, 140) };
  });
  return [...ache(DEFINICAO, "definicao"), ...ache(MEDIDA, "medida"), ...ache(LAYOUT_LOCAL, "layout"), ...ache(CAPTURA_ABSOLUTA, "captura")];
}

// Teto das medidas à mão (arquivo -> { max, motivo }). Só desce: um caso novo entra em `helpers/layout.ts`, não aqui.
const TETO = {
  "e2e/tests/mobile-pedido-passos.spec.ts": { max: 1, motivo: "o `scrollWidth` só aparece no texto de diagnóstico de uma varredura de retângulos de elementos (outra medida)" },
};

// Teto dos «verificadores» locais de layout: só o invólucro que escolhe a medida por perfil e chama o helper (não copia o corpo).
const TETO_LAYOUT = {
  "e2e/tests/mobile-console-dono.spec.ts": { max: 1, motivo: "`conferirLayout` só alterna tema e escolhe `verificaLayout` ou `semRolagemLateral` por perfil; as medidas vêm do helper" },
};

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const uso = {};
  for (const arq of arquivosDe(join(raiz, "e2e", "tests"))) {
    const rel = relative(raiz, arq);
    if (rel.startsWith("e2e/tests/helpers/")) continue;
    for (const x of analisar(readFileSync(arq, "utf8"))) (uso[chave(x.tipo, rel)] ??= []).push(`${rel}:${x.linha} ${x.trecho}`);
  }
  const resultado = compararComTeto(uso, achatarTeto({ medida: TETO, layout: TETO_LAYOUT }), {
    acima: (k, l, max) => {
      const [tipo, arq] = partes(k);
      if (tipo === "layout") return `${arq}: ${l.length} verificador(es) de layout no spec (teto ${max}). Use verificaLayout, verificaLayoutAssistente ou verificaCaixaNaTela de helpers/layout.\n  ${l.join("\n  ")}`;
      if (tipo === "captura") return `${arq}: ${l.length} captura(s) em caminho absoluto. Use fotografar(page, nome, info) (helpers/capturas) ou info.outputPath(...).\n  ${l.join("\n  ")}`;
      return tipo === "definicao"
        ? `${arq}: ${l.length} definição(ões) local(is) de semRolagemLateral. Importe de helpers/layout (semRolagemLateral, semRolagemLateralTolerante ou rolagemLateral).\n  ${l.join("\n  ")}`
        : `${arq}: ${l.length} medida(s) à mão do scrollWidth da página (teto ${max}). Use semRolagemLateral(page, opcoes) de helpers/layout (referencia, tolerancia, corpo, repetir, mensagem).\n  ${l.join("\n  ")}`;
    },
    abaixo: (k, l, max) => `${partes(k)[1]}: ${l.length} ocorrência(s), teto ${max}; baixe o teto em scripts/check-rolagem-lateral.mjs.`,
    sumiu: (k) => `${partes(k)[1]}: sem ocorrência; tire do teto em scripts/check-rolagem-lateral.mjs.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-rolagem-lateral: ok (nenhuma definição local de semRolagemLateral nem de verificador de layout, medida à mão do scrollWidth da página ou captura em caminho absoluto)");
}
