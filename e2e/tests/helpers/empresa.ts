import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { criarContaConfirmada } from "./confirmacao-email";
import { fazerDepois } from "./primeiro-acesso";
import { emailUnico } from "./unico";

/** Senha usada por todas as empresas criadas nos specs. */
export const SENHA = "senha-e2e-123";

// `emailUnico` mora em ./unico (sem dependências, para o mailpit.ts usar sem ciclo); os specs seguem importando daqui.
export { emailUnico, emailsUnicos } from "./unico";

export type OpcoesCadastrar = {
  senha?: string;
  /** Nome do administrador (padrão: «Admin <empresa>»). */
  nome?: string;
  /** Texto que o título (h1) do Início tem de conter ao fim do cadastro (padrão: «Admin»; o Início saúda pelo primeiro nome, então só muda quando `nome` não começa com «Admin»). */
  titulo?: string;
  /** Espera, em ms, pelo título do Início (padrão: o `expect.timeout` do projeto). Para os specs que já esperavam mais por ele (CI carregada). */
  tempoTitulo?: number;
};

/**
 * Cadastra uma empresa nova pela tela (e-mail confirmado, passo a passo de boas-vindas dispensado) e espera o Início.
 * O nome do administrador é «Admin <empresa>», a menos que `nome` diga outro; o Início saúda pelo primeiro nome e o título confere «Admin» (ou `titulo`).
 */
export async function cadastrarEmpresa(page: Page, empresa: string, mail: string, { senha = SENHA, nome = "Admin " + empresa, titulo = "Admin", tempoTitulo }: OpcoesCadastrar = {}) {
  await page.goto("/cadastro");
  await page.getByLabel("Nome da empresa").fill(empresa);
  await page.getByLabel("Seu nome").fill(nome);
  await page.getByLabel("E-mail").fill(mail);
  await page.getByLabel("Senha").fill(senha);
  await criarContaConfirmada(page);
  await fazerDepois(page);
  await expect(page.getByRole("heading", { level: 1 })).toContainText(titulo, tempoTitulo ? { timeout: tempoTitulo } : undefined);
}

/**
 * Empresa nova de e-mail único (`emailUnico(prefixo, test.info())`) com a administradora «Dona <empresa>», e espera o Início (`/`): o
 * cadastro dos specs que só precisam de uma sessão aberta, como `mobile-sessao-*`.
 */
export async function cadastrarEmpresaNova(page: Page, empresa: string, prefixo: string) {
  await cadastrarEmpresa(page, empresa, emailUnico(prefixo, test.info()), { nome: "Dona " + empresa, titulo: "Dona" });
  await expect(page).toHaveURL(/\/$/);
}

export type OpcoesEntrar = {
  senha?: string;
  /** Casa o rótulo «Senha» e o botão «Entrar» por texto exato (telas com «Senha» e «Confirmar senha»). */
  exato?: boolean;
  /** Espera sair de /login (padrão: não espera). */
  aguardarSaida?: boolean;
  /** Espera o título da página (h1) conter este texto, como «Dona» no Início de quem se chama «Dona ...» (padrão: não espera). */
  titulo?: string;
};

/** Entra pela tela de login. */
export async function entrar(page: Page, mail: string, { senha = SENHA, exato = false, aguardarSaida = false, titulo }: OpcoesEntrar = {}) {
  // o cadastro pela API (outra porta, mesmo host) deixa o cookie de renovação da sessão no contexto: sem limpar, /login às vezes já
  // redireciona para o Início antes de o formulário aparecer e o «E-mail» nunca é achado
  await page.context().clearCookies();
  await page.goto("/login");
  await page.getByLabel("E-mail").fill(mail);
  await page.getByLabel("Senha", exato ? { exact: true } : undefined).fill(senha);
  await page.getByRole("button", exato ? { name: "Entrar", exact: true } : { name: "Entrar" }).click();
  if (aguardarSaida) await expect(page).not.toHaveURL(/login/);
  if (titulo) await expect(page.getByRole("heading", { level: 1 })).toContainText(titulo);
}

export type OpcoesApiLogada = {
  senha?: string;
  /** O `get` também exige resposta 2xx (padrão: devolve o corpo de qualquer resposta, para conferir erros). */
  verificarGet?: boolean;
};

export type OpcoesClienteApi = Pick<OpcoesApiLogada, "verificarGet"> & {
  /** Endereço da API antes de «/v1» (padrão: vazio, o `baseURL` do projeto; os specs que usam `E2E_API_URL` absoluto passam o dele). */
  base?: string;
};

/** Método HTTP do `clienteApi.chamar`. */
type MetodoApi = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

/**
 * O `get`/`post`/`put`/`chamar` da API com o token já em mãos (`cabecalho` é o `Authorization`): o dono único da forma que `apiLogada` (login) e
 * `empresaPorApi` (cadastro por token, helpers/api-empresa.ts) devolvem. `chamar(metodo, p, data?, { status? })` é a função única: exige 2xx (ou o `status`
 * esperado, para conferir um erro) e devolve o corpo (`null` quando a resposta vem sem corpo); `post` e `put` são casos dele; o `get` também, com `verificarGet`; `resposta` devolve a resposta crua.
 */
export function clienteApi(request: APIRequestContext, cabecalho: { Authorization: string }, { base = "", verificarGet = false }: OpcoesClienteApi = {}) {
  const enviar = (metodo: MetodoApi, p: string, data?: unknown) => request.fetch(base + "/v1" + p, { method: metodo, headers: cabecalho, data });
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const corpo = async (x: Awaited<ReturnType<typeof enviar>>, status?: number): Promise<any> => {
    const texto = await x.text();
    if (status) expect(x.status(), texto).toBe(status);
    else expect(x.ok(), texto).toBeTruthy();
    // 202/204 sem corpo (enfileirar, importar): devolve null em vez de quebrar no JSON
    return texto ? JSON.parse(texto) : null;
  };
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const chamar = async (metodo: MetodoApi, p: string, data?: unknown, { status }: { status?: number } = {}): Promise<any> => corpo(await enviar(metodo, p, data), status);
  return {
    cabecalho,
    chamar,
    /** A resposta crua, sem conferir nada (o spec confere o `status`/`ok` e lê o corpo como quiser). */
    resposta: enviar,
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    get: async (p: string): Promise<any> => (verificarGet ? chamar("GET", p) : (await enviar("GET", p)).json()),
    post: (p: string, data?: unknown) => chamar("POST", p, data),
    put: (p: string, data?: unknown) => chamar("PUT", p, data),
  };
}

/** API direta para preparar e conferir dados: login por e-mail e senha, depois `get`/`post`/`put` com o token. `cabecalho` é o `Authorization`. */
export async function apiLogada(request: APIRequestContext, email: string, { senha = SENHA, verificarGet = false }: OpcoesApiLogada = {}) {
  const r = await request.post("/v1/auth/login", { data: { email, senha } });
  expect(r.ok()).toBeTruthy();
  const h = { Authorization: `Bearer ${((await r.json()) as { access_token: string }).access_token}` };
  return clienteApi(request, h, { verificarGet });
}
