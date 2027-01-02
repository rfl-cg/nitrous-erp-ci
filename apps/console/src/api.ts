// Cliente mínimo da API do ERP para o console do dono. O access token fica só em memória; o refresh token vai no cookie HttpOnly
// (a API cuida dele, no host do console). Sem openapi-fetch: o bundle do console fica pequeno (por isso os imports pelo caminho do
// arquivo, e não pelo índice do @nitrous/api-client).
import { decidirRenovacao, esperaDe, lerTokenRenovado, ServidorIndisponivel } from "@nitrous/api-client/src/renovar-sessao.ts";
import { ApiError } from "@nitrous/api-client/src/problema.ts";
import { lerCorpoJson } from "@nitrous/api-client/src/corpo-json.ts";
import { usarPasskey } from "./webauthn.ts";

export { ApiError, ServidorIndisponivel };

/**
 * Texto de erro para a pessoa: a mensagem de servidor indisponível ou a da API (primeiro o erro de campo do 422, em `errors`, depois
 * `detail`, `title` e «Não foi possível concluir a operação. Tente novamente.»); qualquer outro erro vira o `padrao`.
 */
export function msgErro(e: unknown, padrao: string): string {
  if (e instanceof ServidorIndisponivel) return e.message;
  if (!(e instanceof ApiError)) return padrao;
  const p = e.problem;
  return p.errors?.find((x) => x.message)?.message || p.detail || p.title || "Não foi possível concluir a operação. Tente novamente.";
}

let token: string | null = null;
const ouvintes = new Set<() => void>();
export const onSessao = (fn: () => void) => {
  ouvintes.add(fn);
  return () => ouvintes.delete(fn);
};
const avisar = () => ouvintes.forEach((f) => f());

let renovando: Promise<boolean> | null = null;
/**
 * Renova o access token pelo cookie (ROB-45, mesma regra do ERP em ROB-06). `true` renovou; `false` a sessão acabou (401, 403 e
 * afins: o token é descartado). Servidor indisponível (429, 502, 503, 504), 2xx sem JSON/`access_token` (ROB-88) ou rede caída lança `ServidorIndisponivel` e mantém o token:
 * a sessão não acabou, só não deu para renovar agora.
 */
export function renovar(): Promise<boolean> {
  renovando ??= (async () => {
    let res: Response;
    try {
      // keepalive: recarregar no meio não pode perder o cookie novo (o servidor já trocou o token)
      res = await fetch("/v1/auth/refresh", { method: "POST", keepalive: true, credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" });
    } catch {
      throw new ServidorIndisponivel(esperaDe(null), true);
    }
    const decisao = decidirRenovacao(res.status);
    if (decisao === "indisponivel") throw new ServidorIndisponivel(esperaDe(res.headers.get("Retry-After")), false);
    if (decisao === "encerrar") {
      token = null;
      return false;
    }
    token = await lerTokenRenovado(res); // ROB-88: 2xx sem JSON ou sem token é «servidor indisponível», não «sessão acabou»; o token anterior fica
    return true;
  })().finally(() => {
    renovando = null;
  });
  return renovando;
}

/** CD-44: avisa quando a API responde 404 fora do /eu. Quem é da equipe relê o próprio acesso. */
let naoEncontrado: (() => void) | undefined;
export const aoNaoEncontrado = (fn: () => void) => {
  naoEncontrado = fn;
  return () => void (naoEncontrado = undefined);
};

export async function chamar<T>(metodo: string, caminho: string, corpo?: unknown, tentouRenovar = false): Promise<T> {
  const headers: Record<string, string> = {};
  if (corpo !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch("/v1" + caminho, { method: metodo, headers, credentials: "include", body: corpo === undefined ? undefined : JSON.stringify(corpo) });
  if (res.status === 401 && !tentouRenovar && !caminho.startsWith("/auth/")) {
    // servidor indisponível: `renovar` lança e o erro sobe para a tela, sem `avisar()` (a sessão continua)
    if (await renovar()) return chamar<T>(metodo, caminho, corpo, true);
    avisar();
  }
  if (res.status === 404 && caminho !== "/plataforma/eu") naoEncontrado?.();
  if (!res.ok) throw await ApiError.daResposta(res);
  if (res.status === 204) return undefined as T;
  return lerCorpoJson<T>(res); // ROB-89: 2xx que não é JSON (portal de rede, proxy) vira ServidorIndisponivel, e não um SyntaxError na tela
}

/** Baixa um arquivo da API com o login do console (imagem guardada), como Blob. */
export async function baixar(caminho: string, tentouRenovar = false): Promise<Blob> {
  const res = await fetch("/v1" + caminho, { credentials: "include", headers: token ? { Authorization: `Bearer ${token}` } : {} });
  if (res.status === 401 && !tentouRenovar && (await renovar())) return baixar(caminho, true);
  if (!res.ok) throw await ApiError.daResposta(res);
  return res.blob();
}

export const get = <T,>(c: string) => chamar<T>("GET", c);
export const post = <T,>(c: string, b?: unknown) => chamar<T>("POST", c, b ?? {});
export const put = <T,>(c: string, b?: unknown) => chamar<T>("PUT", c, b ?? {});

// ---------- entrada ----------

export type Verificacao = { tipo: "codigo" | "configurar"; desafio: string; expira_em: number; email: string };
type Tokens = { access_token: string; verificacao?: Verificacao };

/**
 * ROB-88: corpo do 2xx de entrada. Resposta que não é JSON (portal de rede, proxy) ou sem `access_token` nem `verificacao` vira um erro comum:
 * `msgErro` o troca pela mensagem de falha de entrada que a tela já mostra, em vez de um `SyntaxError` ou de `Bearer undefined`.
 */
async function lerTokens(res: Response): Promise<Tokens> {
  const t: unknown = await res.json().catch(() => null);
  const corpo = t !== null && typeof t === "object" ? (t as Partial<Tokens>) : {};
  if (corpo.verificacao || (typeof corpo.access_token === "string" && corpo.access_token !== "")) return corpo as Tokens;
  throw new Error("Resposta inválida do servidor");
}

/** Primeira etapa: e-mail e senha. Devolve a verificação pendente (código do aplicativo) ou null quando já entrou. */
export async function entrar(email: string, senha: string): Promise<Verificacao | null> {
  const res = await fetch("/v1/auth/login", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email, senha }) });
  if (!res.ok) throw await ApiError.daResposta(res);
  const t = await lerTokens(res);
  if (t.verificacao) return t.verificacao;
  token = t.access_token;
  return null;
}

export async function verificarCodigo(desafio: string, codigo: string): Promise<void> {
  const res = await fetch("/v1/auth/2fa/verificar", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ desafio, codigo }) });
  if (!res.ok) throw await ApiError.daResposta(res);
  token = (await lerTokens(res)).access_token;
}

const publico = (caminho: string, corpo: unknown) =>
  fetch("/v1" + caminho, { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: JSON.stringify(corpo) });

/** Se a entrada com passkey está ligada (desligada por padrão). Qualquer falha vale «desligada»: a tela fica como sempre foi. */
export async function passkeyLigada(): Promise<boolean> {
  try {
    const res = await fetch("/v1/plataforma/passkey");
    return res.ok && ((await res.json()) as { ligada?: unknown }).ligada === true;
  } catch {
    return false;
  }
}

/** Entra com a passkey no lugar de e-mail, senha e código. */
export async function entrarComPasskey(): Promise<void> {
  const ini = await publico("/plataforma/passkey/entrar/iniciar", {});
  if (!ini.ok) throw await ApiError.daResposta(ini);
  const { desafio_id, opcoes } = await lerCorpoJson<{ desafio_id: string; opcoes: Record<string, unknown> }>(ini);
  const res = await publico("/auth/passkey/entrar", { desafio_id, credencial: await usarPasskey(opcoes) });
  if (!res.ok) throw await ApiError.daResposta(res);
  token = (await lerTokens(res)).access_token;
}

export async function sair(): Promise<void> {
  try {
    await fetch("/v1/auth/logout", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" });
  } catch {
    // sem rede: a sessão local cai do mesmo jeito
  }
  token = null;
  avisar();
}
