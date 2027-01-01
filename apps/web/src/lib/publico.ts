// Links públicos (sem login): o DANFE e o pedido/orçamento que a empresa envia ao cliente por e-mail ou WhatsApp.
// O link é o único acesso: nada de cookie nem cabeçalho de sessão (`credentials: "omit"`).
// Toda chamada passa por `chamarPublico(clientePublico.…)`; o download de PDF é um <a href> (navegação, sem fetch).
import { ehStatus } from "./erro.ts";
import { ServidorIndisponivel } from "./renovar-sessao.ts";
import { ApiError, criarClientePublico, semSyntaxError, type Problem } from "@nitrous/api-client";

/** Texto para o cliente quando a API não manda `detail` (RFC 9457 do apperr). */
const TEXTO_POR_STATUS: Record<number, string> = {
  404: "Link não encontrado. Ele pode estar incompleto. Contate quem enviou.",
  410: "Este link expirou. Solicite um novo link a quem enviou.",
  429: "Muitas tentativas seguidas. Aguarde um momento e tente novamente.",
};

/** Mensagem da resposta: o `detail` da API, depois o texto do status, depois o `title`, depois o padrão. */
export function mensagemPublica(status: number, problem: Problem, padrao = "Não foi possível concluir. Tente novamente."): string {
  return problem.detail || TEXTO_POR_STATUS[status] || problem.title || padrao;
}

/** O `ApiError` da resposta pública, com a mensagem para o cliente (usado por `chamarPublico`). */
function erroDoProblema(res: Response, problem: Problem, padrao?: string): Promise<ApiError> {
  return ApiError.daResposta(res, { ...problem, detail: mensagemPublica(res.status, problem, padrao) });
}

/** Cliente tipado das rotas públicas (openapi-fetch): `credentials: "omit"`, sem Authorization e sem renovação de sessão. */
export const clientePublico = criarClientePublico();

/**
 * Como `api.call`, para `clientePublico`: devolve os dados ou lança `ApiError` com a mensagem em português para o cliente (404, 410 e 429).
 * ROB-91: um 2xx que não é JSON (portal de rede de hotel, proxy) vira `ServidorIndisponivel` («tente de novo»), como no `api.call`, e não o `SyntaxError` do openapi-fetch;
 * o texto é o do 503 público (`mensagemPublica`), sem o «sua sessão continua válida»: quem abre o link não tem sessão.
 */
export async function chamarPublico<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>, padrao?: string): Promise<T> {
  const { data, error, response } = await semSyntaxError(p).catch((e: unknown) => {
    if (e instanceof ServidorIndisponivel) e.message = mensagemPublica(503, {}, padrao ?? "Não foi possível carregar. Tente novamente.");
    throw e;
  });
  if (error !== undefined || !response.ok) {
    const problem = error !== null && typeof error === "object" ? (error as Problem) : {};
    throw await erroDoProblema(response, problem, padrao);
  }
  return data as T;
}

/**
 * O link em si não serve (DUP-89): 404 («Link não encontrado»), 410 (expirou) ou 422 (token cortado ao copiar: o Huma valida o
 * tamanho, `httpapi.TokenLink`, e recusa antes de procurar; tentar de novo nunca daria certo). O 400 fica na lista só por defesa,
 * a API não o manda hoje. 401 e 403 também: a rota pública não usa sessão, então «sem acesso» é do link e não passa ao tentar de novo
 * (era «Página não encontrada» antes do UX-26; spec mobile-publico-sem-sessao). A página mostra o cartão do link, sem «Tentar de novo»;
 * qualquer outra falha (rede, 500, 429) é passageira e mostra o erro com «Tentar de novo».
 */
export const linkSemDocumento = (e: unknown) => ehStatus(e, 400, 401, 403, 404, 410, 422);
