// Cliente tipado da API do Nitrous ERP. Os tipos vêm do OpenAPI gerado pela API (pnpm gen:api).
import createClient from "openapi-fetch";
import type { components, paths } from "./schema";
import { nomeDoCabecalho } from "./nomeArquivo.ts";
import { lerRetryAfter } from "./retry-after.ts";
import { ApiError, CABECALHO_PROVA, codigoDoErroLido, ehProblema, lerProblema, problemaDoErroLido, PROBLEMA_CONFIRMACAO, type Problem } from "./problema.ts";
import { conferirArquivo, lerCorpoJson, semSyntaxError, type OpcoesArquivo } from "./corpo-json.ts";
import { lojasNomeadas } from "./lojas-nomeadas.ts";
import { marcarOperacao } from "./operacao.ts";

export { nomeDoCabecalho, lerRetryAfter, ApiError, codigoDoErroLido, ehProblema, lerProblema, problemaDoErroLido, semSyntaxError };
export type { OpcoesArquivo };
export type { Problem };

export type { paths, components };
export type Schemas = components["schemas"];

export type ApiOptions = {
  baseUrl?: string;
  getToken: () => string | null;
  /** De quem são os dados que a tela vai mandar (Modo vendedor): o servidor recusa (401) se o token for de outro usuário. */
  getDono?: () => string | null;
  /** Renova a sessão; devolve o novo access token ou null. */
  refresh: () => Promise<string | null>;
  /** Chamado quando a API recusa a sessão porque o IP saiu da lista permitida (403 no meio do uso). */
  onIPNegado?: (mensagem: string) => void;
  /** Chamado quando a API recusa uma gravação porque o teste da empresa terminou (409 «plano-somente-leitura»). */
  onSomenteLeitura?: () => void;
  /**
   * PERM-19: a API pediu a confirmação reforçada de uma ação perigosa (403 `confirmacao-necessaria`). A tela resolve o desafio
   * (modal único) e devolve a prova; a mesma requisição é repetida uma vez com `X-Prova-Acesso`. null = a pessoa desistiu (o 403 segue).
   */
  onConfirmacao?: (problema: Problem) => Promise<string | null>;
  /** TROCA-LOJA-63: a loja em que a tela foi aberta. Vai em toda gravação (`X-Nitrous-Loja`); o servidor recusa se a sessão já é de outra. */
  getLoja?: () => string | null;
  /**
   * TROCA-LOJA-63: o servidor recusou a gravação (409 «loja-mudou») sem gravar nada. A tela pergunta o que fazer e devolve a loja em que
   * repetir a mesma requisição (já com a sessão nela); null = a pessoa desistiu (o 409 segue).
   */
  onLojaMudou?: (lojaDaTela: string, nomeadas: string[], caminho: string) => Promise<string | null>;
  /** Uma gravação (nem GET nem HEAD) respondeu com sucesso. */
  onGravou?: (caminho: string) => void;
};

export const CABECALHO_LOJA = "X-Nitrous-Loja";

/** Cliente tipado das rotas `/publico/*` (sem login): nunca manda cookie nem `Authorization` e não renova sessão nem reage a 401. O link é a única credencial. */
export function criarClientePublico(baseUrl = "") {
  return createClient<paths>({ baseUrl: baseUrl + "/v1", credentials: "omit" });
}

export function createApi(opts: ApiOptions) {
  const base = opts.baseUrl ?? "";
  let refreshing: Promise<string | null> | null = null;
  const renew = () => (refreshing ??= opts.refresh().finally(() => (refreshing = null)));

  const authedFetch = async (input: Request): Promise<Response> => {
    const dono = opts.getDono?.();
    if (dono) input.headers.set("X-Nitrous-Dono", dono);
    // TROCA-LOJA-63: quem já pôs o cabeçalho (fila do aparelho) sabe de que loja é o que manda e trata a recusa
    const grava = input.method !== "GET" && input.method !== "HEAD";
    const tela = grava && !input.headers.has(CABECALHO_LOJA) ? opts.getLoja?.() : null;
    if (tela) input.headers.set(CABECALHO_LOJA, tela);
    marcarOperacao(input.headers); // antes das cópias: toda repetição abaixo leva o mesmo código
    const retry = input.clone();
    const outraLoja = tela && opts.onLojaMudou ? retry.clone() : null;
    // PERM-19: a cópia da confirmação reforçada (só quando a tela sabe resolver o desafio); sem corpo, clona depois de usar
    const reserva = opts.onConfirmacao && input.body ? retry.clone() : null;
    const token = opts.getToken();
    if (token) input.headers.set("Authorization", `Bearer ${token}`);
    let res = await fetch(input);
    if (res.status === 401 && !new URL(input.url).pathname.startsWith("/v1/auth/")) {
      const t = await renew();
      if (t) {
        retry.headers.set("Authorization", `Bearer ${t}`);
        res = await fetch(retry);
      }
    }
    // TROCA-LOJA-63: nada foi gravado; a mesma requisição é repetida na loja que a pessoa escolher
    if (res.status === 409 && outraLoja && (await lerProblema(res.clone())).type?.endsWith("/loja-mudou")) {
      const json = outraLoja.headers.get("Content-Type")?.includes("json");
      const loja = await opts.onLojaMudou!(tela!, lojasNomeadas(outraLoja.url, json ? await outraLoja.clone().text() : ""), new URL(outraLoja.url).pathname);
      if (loja) {
        input = outraLoja;
        input.headers.set(CABECALHO_LOJA, loja);
        reserva?.headers.set(CABECALHO_LOJA, loja);
        const t = opts.getToken();
        if (t) input.headers.set("Authorization", `Bearer ${t}`);
        res = await fetch(input.clone());
      }
    }
    if (res.status === 403 && opts.onConfirmacao && !new URL(input.url).pathname.startsWith("/v1/auth/")) {
      const p = await lerProblema(res.clone());
      if (p.type === PROBLEMA_CONFIRMACAO) {
        const prova = await opts.onConfirmacao(p);
        if (prova) {
          const repetir = reserva ?? input.clone();
          const t = opts.getToken();
          if (t) repetir.headers.set("Authorization", `Bearer ${t}`);
          repetir.headers.set(CABECALHO_PROVA, prova);
          return fetch(repetir);
        }
      }
    }
    if (res.status === 403 && opts.onIPNegado && !new URL(input.url).pathname.startsWith("/v1/auth/")) {
      const p = await lerProblema(res.clone());
      const msg = p.detail ?? p.title ?? "";
      if (msg.includes("seu IP não está na lista")) opts.onIPNegado(msg);
    }
    if (res.status === 409 && opts.onSomenteLeitura) {
      const p = await lerProblema(res.clone());
      if (p.type?.endsWith("/plano-somente-leitura")) opts.onSomenteLeitura();
    }
    if (grava && res.ok) opts.onGravou?.(new URL(input.url).pathname);
    return res;
  };

  const client = createClient<paths>({ baseUrl: base + "/v1", fetch: authedFetch, credentials: "include" });

  /** Executa uma chamada e devolve os dados e a resposta (para quem lê um cabeçalho, como `X-Atualizado-Em`) ou lança ApiError. Um 2xx que não é JSON vira `ServidorIndisponivel` (ROB-89/ROB-91). */
  async function callResposta<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ data: T; response: Response }> {
    const { data, error, response } = await semSyntaxError(p);
    if (error !== undefined || !response.ok) throw await ApiError.daResposta(response, (error as Problem) ?? {});
    return { data: data as T, response };
  }

  /** Executa uma chamada e devolve os dados ou lança ApiError (um 2xx que não é JSON vira `ServidorIndisponivel`). */
  async function call<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
    return (await callResposta(p)).data;
  }

  /** Como `call`, para listas com teto fixo (ROB-25): devolve os dados e se a API cortou a lista (cabeçalho `X-Lista-Truncada` com o teto; `truncada` é o teto ou null). */
  async function callTruncada<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ itens: T; truncada: number | null }> {
    const { data: itens, response } = await callResposta(p);
    const teto = Number(response.headers.get("X-Lista-Truncada"));
    return { itens, truncada: teto > 0 ? teto : null };
  }

  /** Como `call`, para chamadas com `parseAs: "blob"`: o corpo do erro também vem como Blob e é lido como JSON (Problem). Devolve o Blob e a resposta (para o nome do arquivo nos cabeçalhos). ROB-92: um 2xx `text/html` ou vazio vira `ServidorIndisponivel` (`{ html: true }` aceita o HTML). */
  async function callBlob(p: Promise<{ data?: Blob; error?: unknown; response: Response }>, opcoes: OpcoesArquivo = {}): Promise<{ blob: Blob; response: Response }> {
    const { data, error, response } = await p;
    // Resposta OK sem corpo (204) também é erro aqui: quem pede um Blob precisa do arquivo.
    if (error !== undefined || !response.ok || data === undefined) {
      const corpo: unknown = error instanceof Blob ? await error.text().then(JSON.parse).catch(() => null) : error;
      throw await ApiError.daResposta(response, corpo !== null && typeof corpo === "object" ? (corpo as Problem) : {});
    }
    conferirArquivo(response, data, opcoes);
    return { blob: data, response };
  }

  /** Baixa um arquivo autenticado e devolve o Blob e o nome sugerido (`nomePadrao` quando a resposta não traz o nome). `corpo` (JSON) faz a chamada por POST: exportações que dependem de um filtro grande. ROB-92: um 2xx `text/html` (portal de rede) ou vazio vira `ServidorIndisponivel`; `{ html: true }` é para quem espera HTML (DANFSe). */
  async function download(path: string, corpo?: unknown, nomePadrao = "arquivo", opcoes: OpcoesArquivo = {}): Promise<{ blob: Blob; nome: string }> {
    const extras = opcoes.cabecalhos ?? {};
    const init: RequestInit = corpo === undefined ? { credentials: "include", headers: extras } : { method: "POST", credentials: "include", headers: { "Content-Type": "application/json", ...extras }, body: JSON.stringify(corpo) };
    const res = await authedFetch(new Request(base + "/v1" + path, init));
    if (!res.ok) throw await ApiError.daResposta(res);
    const blob = await res.blob();
    conferirArquivo(res, blob, opcoes);
    return { blob, nome: nomeDoCabecalho(res.headers, nomePadrao) };
  }

  /** Envia o FormData (multipart) e devolve o JSON da resposta ou lança ApiError. Nenhuma rota de envio responde sem corpo (ROB-89): 2xx que não é JSON lança `ServidorIndisponivel`. */
  async function enviarForm<T>(path: string, fd: FormData, method: string): Promise<T> {
    const res = await authedFetch(new Request(base + "/v1" + path, { method, body: fd, credentials: "include" }));
    if (!res.ok) throw await ApiError.daResposta(res);
    return lerCorpoJson<T>(res);
  }

  /** Envia um arquivo (multipart, campo "arquivo" ou `campo`). `campos` são campos de texto extras, enviados antes do arquivo. */
  async function upload<T>(path: string, file: File | Blob, nome = "arquivo", method = "POST", opcoes: { campos?: Record<string, string>; campo?: string } = {}): Promise<T> {
    const fd = new FormData();
    for (const [k, v] of Object.entries(opcoes.campos ?? {})) fd.append(k, v);
    fd.append(opcoes.campo ?? "arquivo", file, file instanceof File ? file.name : nome);
    return enviarForm<T>(path, fd, method);
  }

  /** Envia vários arquivos de uma vez (multipart, campo "arquivos" ou `campo`), com `campos` de texto extras antes deles. */
  async function uploadVarios<T>(path: string, arquivos: File[], campo = "arquivos", campos: Record<string, string> = {}, method = "POST"): Promise<T> {
    const fd = new FormData();
    for (const [k, v] of Object.entries(campos)) fd.append(k, v);
    arquivos.forEach((f) => fd.append(campo, f, f.name));
    return enviarForm<T>(path, fd, method);
  }

  return { client, call, callResposta, callTruncada, callBlob, download, upload, uploadVarios, fetch: authedFetch };
}

export type Api = ReturnType<typeof createApi>;
