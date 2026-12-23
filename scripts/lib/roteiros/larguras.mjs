// Regra `larguras` do corredor de roteiros (TEST-76): o laço «largura × tema» mora em e2e/tests/helpers/layout.ts (`emTodasAsLarguras`, mais `semEstouroEmTodas`,
// `LARGURAS_DO_PLANO` e `LARGURAS_COMPLETAS`). Eram 33 laços em 32 specs, cada um com `for (const width of […]) { await page.setViewportSize({ width, height }); for (const tema of […]) { await aplicarTema(…); … } }`
// e a lista de larguras escrita de novo (3 formas: o literal do plano, o literal de 7 larguras e uma constante local `larguras`), sem restaurar a janela no fim.
// Reprova, fora do dono, um `for … of` de larguras (qualquer lista: literal, `larguras`, `perfil(info).larguras`, `toque ? [a] : [b, c]`) cujo corpo troca a janela (`setViewportSize(`) E aplica o tema (`aplicarTema(`).
// Não reprova: o laço do TEMA (variável `tema`/`theme`/`t` ou lista `light`/`dark`/`TEMAS`), que por fora dele muda a largura (o corpo do laço de largura, dentro, não aplica tema);
// o laço de largura que só mede (sem `setViewportSize`) nem o que só troca a janela (sem tema). `for (…) for (…) { }` encadeados contam como um laço só. Comentário não conta.
// Exceção: `// roteiro:larguras:ok motivo` na linha do `for` ou na de cima (o passo entre a troca da largura e os temas que não pode rodar uma vez por tema).
import { fimDoFor, tira } from "../varredor.mjs";

export const nome = "larguras";
export const liberacao = /\/\/\s*roteiro:larguras:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/layout.ts"];
export const orientacao = "Use `await emTodasAsLarguras(page, async ({ width, tema }) => { … }, { larguras, altura, redimensionar })` (ou `semEstouroEmTodas(page)`) de ./helpers/layout; troca da janela e do tema moram só lá.";

const FOR = /\bfor\s*\(\s*(?:const|let)\s+([\w$]+)\s+of\b/g;
const E_TEMA = /^(?:tema|theme|t)$/i;
const LISTA_DE_TEMAS = /["'`]light["'`]|["'`]dark["'`]|\bTEMAS\b/;

/** Posição do `)` que fecha o `(` em `abre` (o texto já sem comentários e sem textos). */
function fechaParenteses(texto, abre) {
  let prof = 0;
  for (let i = abre; i < texto.length; i++) {
    if (texto[i] === "(") prof++;
    else if (texto[i] === ")" && --prof === 0) return i;
  }
  return texto.length - 1;
}

/** Achados: o `for` de larguras cujo corpo troca a janela e aplica o tema: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const limpo = tira(fonte);
  const seco = tira(fonte, { semTextos: true }); // mesmo tamanho: acha o `for` fora de textos; a lista `["light", "dark"]` do cabeçalho é lida no `limpo`
  const lacos = [];
  for (const f of seco.matchAll(FOR)) {
    if (E_TEMA.test(f[1])) continue;
    const fim = fimDoFor(seco, f.index);
    if (fim < 0) continue;
    const corpo = limpo.slice(f.index, fim + 1);
    const cabecalho = limpo.slice(f.index, fechaParenteses(seco, seco.indexOf("(", f.index)) + 1);
    if (LISTA_DE_TEMAS.test(cabecalho) || !/\bsetViewportSize\s*\(/.test(corpo) || !/\baplicarTema\s*\(/.test(corpo)) continue;
    lacos.push({ ini: f.index, fim });
  }
  // só o laço de dentro: um `for (const id of casos) { … for (const width of […]) { … } }` acusa o das larguras, não o dos casos
  return lacos
    .filter((a) => !lacos.some((b) => b !== a && b.ini > a.ini && b.fim <= a.fim))
    .map((a) => {
      const linha = limpo.slice(0, a.ini).split("\n").length;
      return { linha, trecho: orig[linha - 1].trim().slice(0, 140) };
    });
}
