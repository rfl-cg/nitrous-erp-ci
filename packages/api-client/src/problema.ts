// Erro da API (RFC 9457): o corpo Problem, o ApiError e a leitura da resposta. Sem dependências além do `Retry-After` (não puxa
// openapi-fetch): o ERP usa pelo índice do pacote; o console do dono importa pelo caminho do arquivo, e o teste de unidade carrega sozinho.
import { lerRetryAfter } from "./retry-after.ts";

export type Problem = {
  type?: string;
  title?: string;
  status?: number;
  detail?: string;
  errors?: { location?: string; message?: string }[];
  /** OBS-07: id da requisição (o mesmo do log), só nos erros 5xx e 429. */
  request_id?: string;
  /** PERM-19: membros de extensão do 403 `/problemas/confirmacao-necessaria` (o desafio da confirmação reforçada). */
  desafio_id?: string;
  acao?: string;
  metodos?: string[];
  validade_s?: number;
};

/** PERM-19: o tipo do problema que pede a confirmação reforçada de uma ação perigosa. */
export const PROBLEMA_CONFIRMACAO = "/problemas/confirmacao-necessaria";
/** PERM-19: o cabeçalho com a prova de uso único que repete a requisição depois da confirmação. */
export const CABECALHO_PROVA = "X-Prova-Acesso";

// OBS-08b: o aviso recebe só o texto. O código vai com o próprio erro: ler a mensagem de um erro com id deixa o id à mão até o fim da
// volta síncrona, que é onde o `toast(msgErro(e), "erro")` das telas acontece. Nada de casar o texto do aviso com mensagens antigas.
let lido: string | undefined;

/** OBS-08b: o id do erro inesperado cuja mensagem acabou de ser lida (na mesma volta síncrona); vale uma vez. */
export function codigoDoErroLido(): string | undefined {
  const id = lido;
  lido = undefined;
  return id;
}

// Mesmo mecanismo para as recusas que pedem um atalho no aviso (o código do problema, não o texto).
let lidoProblema: string | undefined;

/** O código da recusa com atalho cuja mensagem acabou de ser lida (na mesma volta síncrona); vale uma vez. */
export function problemaDoErroLido(): string | undefined {
  const c = lidoProblema;
  lidoProblema = undefined;
  return c;
}

/** Recusas cujo aviso ganha um botão que leva aonde se resolve. */
export const PROBLEMAS_COM_ATALHO = ["pagamento-link-sem-baixa"];

function marcarLeitura(e: Error, marcar: () => void) {
  const mensagem = e.message;
  Object.defineProperty(e, "message", {
    configurable: true,
    get() {
      marcar();
      queueMicrotask(() => ((lido = undefined), (lidoProblema = undefined)));
      return mensagem;
    },
  });
}

export class ApiError extends Error {
  status: number;
  problem: Problem;
  /** Espera pedida pelo servidor (`Retry-After`), em segundos e sem teto; ausente se a resposta não trouxe o cabeçalho. */
  retryAfterS?: number;
  /** OBS-08: id da requisição (corpo `request_id` ou cabeçalho `X-Request-Id`), só nos erros inesperados (5xx e 429); ausente nos demais. */
  requestId?: string;
  constructor(status: number, problem: Problem, retryAfter?: string | null) {
    super(problem.detail || problem.title || "Erro");
    this.status = status;
    this.problem = problem;
    const espera = lerRetryAfter(retryAfter, { padrao: -1 });
    if (espera >= 0) this.retryAfterS = espera;
  }
  /** Erro de uma resposta HTTP que não deu certo: lê o `Retry-After` e o corpo Problem (`corpo` já lido pelo chamador evita ler de novo). Ninguém monta `ApiError` à mão. */
  static async daResposta(res: Response, corpo?: Problem): Promise<ApiError> {
    const e = new ApiError(res.status, corpo ?? (await lerProblema(res)), res.headers.get("Retry-After"));
    const id = (e.problem.request_id || res.headers.get("X-Request-Id") || "").trim();
    if (id && (res.status >= 500 || res.status === 429)) {
      e.requestId = id.slice(0, 80);
      marcarLeitura(e, () => (lido = e.requestId));
    } else if (PROBLEMAS_COM_ATALHO.includes(e.codigo)) {
      marcarLeitura(e, () => (lidoProblema = e.codigo));
    }
    return e;
  }
  /** Código da regra de domínio: o que vem depois de `/problemas/` no `type` do Problem, ou "" quando não há. */
  get codigo(): string {
    const t = this.problem.type ?? "";
    return t.startsWith("/problemas/") ? t.slice("/problemas/".length) : "";
  }
  /** O erro é da regra de domínio `codigo` (o que vem depois de `/problemas/`). Código vazio nunca casa. */
  ehProblema(codigo: string): boolean {
    return codigo !== "" && this.codigo === codigo;
  }
  /** Erros por campo: "documento" -> "CNPJ inválido." */
  get fields(): Record<string, string> {
    const out: Record<string, string> = {};
    for (const e of this.problem.errors ?? []) {
      if (e.location && e.message) out[e.location.replace(/^body\./, "")] = e.message;
    }
    return out;
  }
}

/** DUP-145: `e` é um ApiError da regra de domínio `codigo`; aceita `unknown` (o `catch` e o `onError` das telas). Único jeito de ler o tipo do erro fora do api-client. */
export function ehProblema(e: unknown, codigo: string): e is ApiError {
  return e instanceof ApiError && e.ehProblema(codigo);
}

/** Corpo de erro da API (RFC 9457) de uma resposta que não deu certo; `{}` quando o corpo não é JSON ou não é um objeto. */
export async function lerProblema(res: Response): Promise<Problem> {
  const corpo: unknown = await res.json().catch(() => null);
  return corpo !== null && typeof corpo === "object" ? (corpo as Problem) : {};
}
