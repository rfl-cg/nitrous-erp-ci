// Executor comum das guardas «padrão proibido fora dos arquivos permitidos» (QUAL-24): `check-id`, `check-midia` e
// `check-store-externo` tinham o mesmo `main` de 12 linhas (percorrer a pasta, pular as exceções, procurar o padrão linha a linha,
// imprimir e sair com 1). Cada guarda agora só traz a configuração (pasta, padrões, exceções arquivo -> motivo, mensagem).
// Fora daqui, de propósito: `check-digitos` (não tira comentário, e a saída tem cabeçalho e lista, não uma linha por achado)
// e as guardas com teto (`lib/teto.mjs`), que contam ocorrências em vez de proibir.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./varredor.mjs";

const RAIZ_PADRAO = join(dirname(fileURLToPath(import.meta.url)), "..", "..");

/** Linhas (1-based) do `fonte` (sem comentários, via `tira`) em que algum dos `padroes` casa. */
export function acharProibidos(fonte, padroes) {
  return tira(fonte).split("\n").flatMap((l, i) => (padroes.some((p) => p.test(l)) ? [i + 1] : []));
}

/**
 * Varre `pasta` (relativa à `raiz`, sem `*.test.*`) e devolve as mensagens `arquivo:linha: <mensagem>` dos achados.
 * `excecoes` é `arquivo (caminho com «/», a partir da raiz) -> motivo`: o arquivo listado não é lido.
 */
export function varrerProibidos({ pasta, padroes, excecoes = {}, mensagem, raiz = RAIZ_PADRAO }) {
  const erros = [];
  for (const f of arquivosDe(join(raiz, pasta), { excluir: /\.test\./ })) {
    const rel = relative(raiz, f).split("\\").join("/");
    if (rel in excecoes) continue;
    for (const l of acharProibidos(readFileSync(f, "utf8"), padroes)) erros.push(`${rel}:${l}: ${mensagem}`);
  }
  return erros;
}

/** `main` da guarda: varre, imprime os erros no stderr e sai com 1; sem erro, imprime `ok`. */
export function rodarProibido({ ok, ...config }) {
  const erros = varrerProibidos(config);
  if (erros.length) {
    console.error(erros.join("\n"));
    process.exit(1);
  }
  console.log(ok);
}
