#!/usr/bin/env node
// Guarda do DUP-214 e do DUP-216: o aviso de erro de gravação e o «Recarregar» das telas de edição saem de helpers, sem a conta escrita à mão.
//   - `acaoDoConflito(e, recarregar?)` (apps/web/src/lib/versao-edicao.ts): a ação «Recarregar» do `toast` no conflito de versão.
//     Reprova `x instanceof ApiError ? acaoConflitoDeEdicao(` e `x instanceof ApiError && acaoConflitoDeEdicao(` fora do helper.
//   - `msgCampos(e)` e `MSG_CONFIRA_CAMPOS` (apps/web/src/lib/erro.ts): «Confira os campos destacados.» (erro de campo) ou a mensagem
//     do servidor. Reprova o texto «Confira os campos destacados.» (com ponto, entre aspas) fora de lib/erro.ts.
//   - `registroAtualizado(consulta, id, achar?)` (apps/web/src/lib/versao-edicao.ts, DUP-216): refaz a consulta da lista e acha o registro
//     do conflito. Reprova `const x = await y.refetch(` (guardar o resultado do refetch) fora do helper; o `await y.refetch();` solto
//     (ConfigCampo, BoletoConfig, Portal) e o `const { isError } = await y.refetch()` (ItemForm) são outra coisa e passam.
// O rótulo sem ponto («Confira os campos destacados» no rodapé do formulário) é outra coisa e passa. Teto zero, sem marcador.
// Limite: a conta escrita em duas linhas ou com outra forma passa sem ser vista; o revisor confere.
import { fileURLToPath } from "node:url";
import { acharProibidos, rodarProibido } from "./lib/proibido.mjs";

const PASTA = "apps/web/src";
const EXCECOES = {
  "apps/web/src/lib/erro.ts": "o texto «Confira os campos destacados.» e o msgCampos.",
  "apps/web/src/lib/versao-edicao.ts": "o acaoDoConflito e o registroAtualizado.",
};
const PADROES = [
  /instanceof ApiError\s*(?:\?|&&)\s*acaoConflitoDeEdicao\(/,
  /["'`]Confira os campos destacados\.["'`]/,
  /\bconst \w+ = await \w+\.refetch\(/,
];

/** Linhas (1-based) com a conta escrita à mão. */
export function achar(fonte) {
  return acharProibidos(fonte, PADROES);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  rodarProibido({
    pasta: PASTA,
    padroes: PADROES,
    excecoes: EXCECOES,
    mensagem: "use acaoDoConflito e registroAtualizado (lib/versao-edicao.ts) e msgCampos/MSG_CONFIRA_CAMPOS (lib/erro.ts) em vez de escrever a conta à mão",
    ok: "check-conflito-edicao: nenhuma conta de conflito, de recarga do registro ou de erro de campo escrita à mão.",
  });
}
