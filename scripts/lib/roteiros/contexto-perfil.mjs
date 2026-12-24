// Regra `contexto-perfil` do corredor de roteiros (TEST-69): o contexto com a janela, o toque e a escala do perfil de teste mora em
// e2e/tests/helpers/perfil.ts (`contextoDoPerfil(browser, info, { baseURL?, permissions?, geolocation?, storageState?, reducedMotion?, viewportPadrao?, desktop? })`).
// Escrever o `browser.newContext({ viewport: u.viewport, hasTouch: u.hasTouch, isMobile: u.isMobile, deviceScaleFactor: … })` à mão num spec reprova:
// eram 23 pontos em 19 specs repetindo o mesmo objeto de 8 campos; um perfil novo com outro campo (já foi o `deviceScaleFactor`) mexia em 19 arquivos,
// e três deles (`mobile-sessao-*`) tinham ficado sem o fuso e sem a escala do perfil.
// Reprova (fora de helpers/perfil.ts): `viewport:` apontando para a janela do projeto, seja `viewport: u.viewport` (com ou sem `?? padrão`),
// `viewport: use.viewport` ou `viewport: info.project.use.viewport` / `testInfo.project.use.viewport` (inclusive nas formas em várias linhas).
// Não reprova: `u.viewport?.width` (ler a largura), `viewport: tamanho` ou `{ width, height }` (janela escolhida pelo spec, não a do perfil).
// O que não dá para trocar (o spec muda a janela de propósito) leva `// roteiro:contexto-perfil:ok motivo` na linha ou na de cima.
// TEST-73: reprova também o spread do projeto inteiro no contexto novo, `newContext({ ...info.project.use`, `...projeto.use`, `...testInfo.project.use` ou `...use`
// (de uma linha ou em várias; com ou sem a janela do desktop escrita depois): era a mesma cópia, em outro formato (25 pontos em 23 specs). O
// `contextoDoPerfil(browser, info, { desktop: true })` ou `{ viewportPadrao }` põe a janela do computador, e o contexto cru fica com `// roteiro:contexto-perfil:ok motivo`.
// Limite: só as formas escritas acima são pegas; `const { viewport } = info.project.use; … viewport,` passa.
import { tira } from "../varredor.mjs";

export const nome = "contexto-perfil";
export const liberacao = /\/\/\s*roteiro:contexto-perfil:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/perfil.ts"];
export const orientacao = "Use contextoDoPerfil(browser, info, { baseURL, permissions, geolocation, storageState, reducedMotion, viewportPadrao, desktop }) de ./helpers/perfil.";

const PADRAO = /\bviewport\s*:\s*(?:u|use|(?:\w+\.)*project\.use)\.viewport\b/;
// `newContext({ ...info.project.use` / `...projeto.use` / `...use`, com quebra de linha em qualquer ponto entre os símbolos.
const ESPALHA = /\bnewContext\(\s*\{\s*\.\.\.\s*(?:\w+\s*\.\s*)*(?:project\.use|projeto\.use|use)\b/g;

/** Achados: o `viewport:` copiado do perfil à mão e o spread do `use` do projeto no contexto novo: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  const limpa = tira(fonte);
  limpa.split("\n").forEach((l, i) => {
    if (PADRAO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  for (const m of tira(fonte, { semTextos: true }).matchAll(ESPALHA)) {
    const linha = limpa.slice(0, m.index).split("\n").length;
    if (!achados.some((a) => a.linha === linha)) achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  return achados.sort((a, b) => a.linha - b.linha);
}
