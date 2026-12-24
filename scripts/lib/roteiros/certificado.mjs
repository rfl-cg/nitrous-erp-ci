// Regra `certificado` do corredor de roteiros (TEST-60): o certificado A1 de teste nasce em e2e/tests/helpers/certificado.ts (`certificadoA1Teste`).
// Um spec que chama `openssl` ou cria pasta temporária com `mkdtempSync` está escrevendo o gerador de novo: eram duas cópias (fiscal-homologacao e
// mobile-fiscal-config-etapas), cada uma com a sua senha e o seu caminho do Windows. Exceção: `// roteiro:certificado:ok motivo` na linha ou na de cima.
import { tira } from "../varredor.mjs";

export const nome = "certificado";
export const liberacao = /\/\/\s*roteiro:certificado:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/certificado.ts"];
export const orientacao = "Use certificadoA1Teste({ senha? }) de ./helpers/certificado (e caminhoDaFixture/lerFixture para os arquivos de e2e/fixtures/); openssl e mkdtempSync só moram lá.";

const PROIBIDO = /\b(?:openssl|mkdtempSync)\b/;

/** Linhas de código (sem comentário) com `openssl` ou `mkdtempSync`: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (PROIBIDO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
