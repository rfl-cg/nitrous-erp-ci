import { expect, type APIRequestContext, type TestInfo } from "@playwright/test";
import { cadastrarConfirmado } from "./confirmacao-email";
import { clienteApi, emailUnico, SENHA, type OpcoesClienteApi } from "./empresa";

export type OpcoesEmpresaPorApi = OpcoesClienteApi & {
  /** Começo do e-mail único (`emailUnico(prefixo, info)`). */
  prefixo: string;
  empresa: string;
  /** Nome do administrador. */
  nome: string;
  cnpj?: string;
  senha?: string;
};

/**
 * Cadastra uma empresa pela API (`/v1/auth/cadastro?modo=token`, e-mail confirmado) e devolve `{ email, cabecalho, get, post, put }`,
 * a mesma forma de `apiLogada` (o `get`/`post`/`put` vem de `clienteApi`, em helpers/empresa.ts). Quem precisa entrar pela tela chama `entrar(page, email)` em seguida.
 */
export async function empresaPorApi(request: APIRequestContext, { prefixo, empresa, nome, cnpj, senha = SENHA, base, verificarGet }: OpcoesEmpresaPorApi, info: Pick<TestInfo, "project">) {
  const email = emailUnico(prefixo, info);
  const r = await cadastrarConfirmado(request, (base ?? "") + "/v1/auth/cadastro?modo=token", { data: { empresa, nome, email, senha, ...(cnpj ? { cnpj } : {}) } });
  expect(r.ok(), await r.text()).toBeTruthy();
  const cabecalho = { Authorization: `Bearer ${((await r.json()) as { access_token: string }).access_token}` };
  return { email, ...clienteApi(request, cabecalho, { base, verificarGet }) };
}
