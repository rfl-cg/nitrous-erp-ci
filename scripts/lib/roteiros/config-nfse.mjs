// Regra `config-nfse` do corredor de roteiros (TEST-87): a configuração fictícia da NFS-e (`PUT /v1/fiscal/nfse/config`) e a série da rodada
// nascem em e2e/tests/helpers/nfse.ts (`configNfse`, `serieDaRodada`). Eram 8 specs com o objeto inteiro escrito à mão (`ambiente: 2`, regime `sn`,
// `natureza: "tributacao_municipio"`, `im: "123456"`…) e com a série ao acaso `100 + Math.floor(Math.random() * 80000)`, cada um copiando o comentário
// que explica o porquê. As variações eram só o texto complementar, o `ibscbs_modo` e a série. Reprova, fora do dono (comentário não conta):
//   - `Math.random() * 80000` (a série ao acaso: use `serieDaRodada()`);
//   - `natureza: "tributacao_municipio"` (o corpo da configuração da NFS-e: use `configNfse(...)`).
// Exceção: `// roteiro:config-nfse:ok motivo` na linha ou na de cima, onde o spec precisa de um corpo que o helper não monta.
import { tira } from "../varredor.mjs";

export const nome = "config-nfse";
export const liberacao = /\/\/\s*roteiro:config-nfse:ok[ \t]+\S/;
export const donos = ["e2e/tests/helpers/nfse.ts"];
export const orientacao = "Use configNfse({ infoComplementar?, ibscbsModo?, serie? }) e serieDaRodada() de ./helpers/nfse; o porquê da série por rodada está lá, uma vez.";

const LITERAIS = [/\bMath\.random\(\)\s*\*\s*80000\b/, /\bnatureza\s*:\s*["'`]tributacao_municipio["'`]/];

/** Achados: a série ao acaso ou a natureza da NFS-e escritas à mão (uma vez por linha): [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => {
    if (LITERAIS.some((re) => re.test(l))) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}
