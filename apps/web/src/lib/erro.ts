import { ApiError } from "@nitrous/api-client";
import { ArmazemIndisponivel } from "./offline/armazem-erro.ts";
import { ehQuedaDeRede } from "./offline/rede.ts";

/** ROB-22: texto único da queda de rede (fetch que nem chegou ao servidor), para as três funções abaixo. */
export const MSG_SEM_CONEXAO = "Sem conexão com o servidor. Confira a internet antes de tentar novamente: o que você fez pode não ter sido salvo.";

/** Erros locais (leitura de arquivo, validação no aparelho) já trazem a mensagem que a pessoa deve ver. */
export const msgErroLocal = (e: unknown, padrao: string) =>
  ehQuedaDeRede(e) ? MSG_SEM_CONEXAO : e instanceof Error ? e.message : padrao;

/**
 * Texto de erro para a pessoa. Se for erro da API: o primeiro campo inválido (o mais específico) e,
 * sem campos, a mensagem; qualquer outro erro vira o `padrao`.
 */
export const msgErro = (e: unknown, padrao = "Não foi possível concluir. Tente novamente.") =>
  e instanceof ApiError ? Object.values(e.fields)[0] ?? e.message : e instanceof ArmazemIndisponivel ? e.message : ehQuedaDeRede(e) ? MSG_SEM_CONEXAO : padrao; // ROB-90: o aparelho não guardou (antes da rede: sem sinal é justamente quando isto acontece)

/**
 * OBS-08c: aviso de texto fixo sobre uma falha. Ler a mensagem do erro leva o código de erro do servidor (5xx e 429) ao aviso, com «Copiar»
 * (`codigoDoErroLido`); validação, queda de rede e erro do próprio aparelho continuam só com o texto. Chame dentro do `toast(...)`.
 */
export const msgFixa = (e: unknown, texto: string) => {
  if (e instanceof ApiError) void e.message;
  return texto;
};

/** Variante só com a mensagem da API (ignora os campos), para as telas que sempre mostraram só `e.message`. */
export const msgErroSimples = (e: unknown, padrao = "Não foi possível concluir.") => msgSimples(e, padrao, MSG_SEM_CONEXAO);

/** Corpo de `msgErroSimples` e `msgErroLeitura`: só o texto da queda de rede muda entre os dois. */
const msgSimples = (e: unknown, padrao: string, semRede: string) => (e instanceof ApiError ? e.message : e instanceof ArmazemIndisponivel ? e.message : ehQuedaDeRede(e) ? semRede : padrao);

/**
 * UX-61: a queda de rede numa tela que só LÊ (consulta, relatório, prévia, simulador: nada foi salvo). Único texto de leitura sem rede;
 * o `MSG_SEM_CONEXAO` acima (que fala de algo que «pode não ter sido salvo») fica só para gravação.
 */
export const MSG_LEITURA_SEM_CONEXAO = "Sem conexão. Confira a internet e tente novamente.";

/** UX-61: como `msgErroSimples`, trocando só o texto da queda de rede pelo de leitura. Para as telas que não gravam nada. */
export const msgErroLeitura = (e: unknown, padrao = "Não foi possível concluir.") => msgSimples(e, padrao, MSG_LEITURA_SEM_CONEXAO);

/** ROB-101: `msgErroSimples` + o que a tela fez ou o que fazer; garante o ponto final entre os dois (o detail da API nem sempre termina com ponto). */
export const msgErroComPasso = (e: unknown, padrao: string, passo: string) => {
  const m = msgErroSimples(e, padrao);
  return `${/[.!?]$/.test(m) ? m : `${m}.`} ${passo}`;
};

/** DUP-214: o aviso das telas de edição quando o servidor devolve erro de campo (os campos ficam destacados no formulário). */
export const MSG_CONFIRA_CAMPOS = "Confira os campos destacados.";

/** DUP-224: o servidor devolveu erro de campo (`fields` não vazio)? Único lugar dessa pergunta (guarda em `scripts/check-campos-erro.mjs`). */
export const temErrosDeCampo = (e: ApiError) => Object.keys(e.fields).length > 0;

/**
 * DUP-224: o mapa de erro por campo que a tela guarda no estado (`erros`): os campos da API ou, sem campo, a mensagem sob o
 * `campo` de reserva (`_` por padrão; cada tela mantém o seu: `nome`, `valor`, `assunto`…).
 */
export const errosDeCampos = (e: ApiError, campo = "_"): Record<string, string> => (temErrosDeCampo(e) ? e.fields : { [campo]: e.message });

/**
 * DUP-214: texto do aviso de gravação das telas de edição: com erro de campo, «Confira os campos destacados.»;
 * sem campo, a mensagem do servidor. Único lugar dessa conta (guarda em `scripts/check-conflito-edicao.mjs`).
 */
export const msgCampos = (e: ApiError) => (temErrosDeCampo(e) ? MSG_CONFIRA_CAMPOS : e.message);

/**
 * DUP-83: o erro é da API com um destes códigos de status (`ehStatus(e, 429, 403)`). Único lugar que confere
 * `instanceof ApiError && e.status` (guarda em `scripts/check-apierror.mjs`); estreita `e` para `ApiError`.
 * Com `e` já estreitado para `ApiError`, use `statusDe(e)`: o `false` do predicado tiraria o tipo (`never`).
 */
export function ehStatus(e: unknown, ...codigos: number[]): e is ApiError {
  return e instanceof ApiError && codigos.includes(e.status);
}

/** DUP-83: o código de status quando o erro é da API (para faixas, como «4xx menos 408/409/429»); senão `undefined`. */
export const statusDe = (e: unknown): number | undefined => (e instanceof ApiError ? e.status : undefined);

/** O recurso não existe (404 da API): a tela de detalhe mostra «… não encontrado» com «Voltar», não o erro com «Tentar de novo». */
export const ehNaoEncontrado = (e: unknown) => ehStatus(e, 404);

/** Sem permissão (403 da API): opções que a pessoa não pode ver não são falha a mostrar com «Tentar de novo» (TD-ERRO-LISTAS-b). */
export const ehSemPermissao = (e: unknown) => ehStatus(e, 403);

/**
 * Como `msgErro`, mas dá prioridade ao erro de campo nomeado (o primeiro de `campos` que veio da API),
 * para as telas de envio de arquivo/justificativa que mostram um campo específico antes da mensagem geral.
 */
export const msgErroCampo = (e: unknown, campos: string[], padrao: string) => {
  if (!(e instanceof ApiError)) return ehQuedaDeRede(e) ? MSG_SEM_CONEXAO : padrao;
  for (const c of campos) if (e.fields[c] != null) return e.fields[c];
  return e.message;
};

/** OBS-08: código de suporte (id da requisição) de um erro inesperado da API (5xx, 429); `undefined` em validação, sem rede ou sem id. */
export const codigoDoErroApi = (e: unknown): string | undefined => (e instanceof ApiError ? e.requestId : undefined);
