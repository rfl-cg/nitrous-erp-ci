// api:ok TEST-56: o cadastro por token usa o e-mail fixo por perfil (dono.<perfil>), guardado no arquivo da rodada
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, type APIRequestContext, type Locator, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "../api-url";
import { cadastrarConfirmado } from "./confirmacao-email";
import { SENHA } from "./empresa";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./layout";
import { perfil } from "./perfil";
import { proximoCodigoTOTP } from "./totp";

// Preparo comum dos specs do console do dono (apps/console, outro host). O dono de cada perfil é dono.<perfil>@nitrous.test.
export const CONSOLE = process.env.E2E_CONSOLE_URL ?? "http://localhost:5174";
const run = Date.now().toString(36);

// Pasta temporária da rodada (E2E_EXECUCAO vem de playwright.config.ts): o segredo do dono de cada perfil e os passos do código já usados,
// comuns a todos os specs e processos. É apagada no fim (globalTeardown).
const pasta = () => join(tmpdir(), `nitrous-e2e-${process.env.E2E_EXECUCAO ?? process.ppid}`);
const criarPasta = () => (mkdirSync(pasta(), { recursive: true, mode: 0o700 }), pasta());
export default function limparPastaDaRodada() {
  rmSync(pasta(), { recursive: true, force: true });
}

/** mkdir é atômico entre processos: só um consegue criar. */
function tomar(caminho: string): boolean {
  try {
    mkdirSync(caminho);
    return true;
  } catch (e) {
    if ((e as NodeJS.ErrnoException).code === "EEXIST") return false;
    throw e;
  }
}

/** Código do aplicativo autenticador que o servidor ainda não viu deste segredo, mesmo entre processos. */
export function codigoDoDono(page: Page, segredo: string): Promise<string> {
  const marca = createHash("sha256").update(segredo).digest("hex").slice(0, 16);
  return proximoCodigoTOTP(page, segredo, (passo) => tomar(join(criarPasta(), `passo-${marca}-${passo}`)));
}

export async function cadastrar(request: APIRequestContext, empresa: string, email: string) {
  const API = await apiUrl(request);
  const r = await cadastrarConfirmado(request, API + "/v1/auth/cadastro?modo=token", { data: { empresa, nome: "Admin " + empresa, email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return (await r.json()).access_token as string;
}

type Dono = { email: string; segredo: string };

/** Cria o dono do perfil, com a verificação em duas etapas ligada, e devolve o segredo (uma vez por perfil: o e-mail é único). */
export async function criarDono(page: Page, request: APIRequestContext, info: TestInfo): Promise<Dono> {
  const arquivo = join(criarPasta(), `dono-${info.project.name}.json`);
  const trava = arquivo + ".trava";
  for (;;) {
    if (existsSync(arquivo)) return JSON.parse(readFileSync(arquivo, "utf8")) as Dono;
    if (!tomar(trava)) {
      // outro processo está cadastrando este dono: espera ele gravar o arquivo ou desistir
      await expect.poll(() => existsSync(arquivo) || !existsSync(trava), { timeout: 60_000 }).toBe(true);
      continue;
    }
    try {
      if (existsSync(arquivo)) continue;
      const API = await apiUrl(request);
      const email = `dono.${info.project.name}@nitrous.test`;
      const token = await cadastrar(request, `Dono ${info.project.name} ${run}`, email);
      const h = { Authorization: `Bearer ${token}` };
      const ini = await request.post(API + "/v1/auth/2fa/iniciar", { headers: h, data: {} });
      expect(ini.ok(), await ini.text()).toBeTruthy();
      const segredo = (await ini.json()).segredo as string;
      const ativ = await request.post(API + "/v1/auth/2fa/ativar", { headers: h, data: { codigo: await codigoDoDono(page, segredo) } });
      expect(ativ.ok(), await ativ.text()).toBeTruthy();
      writeFileSync(arquivo + ".novo", JSON.stringify({ email, segredo }), { mode: 0o600 });
      renameSync(arquivo + ".novo", arquivo);
    } finally {
      rmSync(trava, { recursive: true, force: true });
    }
  }
}

const menuVisivel = (page: Page) => page.getByRole("button", { name: "Abrir menu" }).isVisible();
export async function irPara(page: Page, nome: RegExp | string) {
  if (await menuVisivel(page)) await page.getByRole("button", { name: "Abrir menu" }).click();
  await page.getByRole("navigation", { name: "Seções do console" }).getByRole("link", { name: nome }).click();
}

export async function digitarCodigo(page: Page, codigo: string) {
  const caixas = page.getByRole("textbox", { name: /Dígito/ });
  for (let i = 0; i < 6; i++) await caixas.nth(i).fill(codigo[i]);
}

export async function entrarNoConsole(page: Page, email: string, segredo: string, base = CONSOLE) {
  await page.goto(base + "/");
  await expect(page.getByRole("heading", { name: "Entrar no console" })).toBeVisible();
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha").fill(SENHA);
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByText("Falta o segundo fator")).toBeVisible();
  await digitarCodigo(page, await codigoDoDono(page, segredo));
  await page.getByRole("button", { name: "Verificar código" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
}

export async function conferirLayout(page: Page, info: TestInfo, nome: string) {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    if (perfil(info).toque) await verificaLayout(page, { navegacao: ".top .icon-btn, .nav a, .main .btn, .main .icon-btn, .main .seg button", conteudo: ".main" });
    else {
      await semRolagemLateral(page, { mensagem: `${nome} (${tema}): rolagem horizontal da página` });
    }
  }
  await aplicarTema(page, "light");
}

/** CON-69B: fechar um formulário do console com dados digitados pergunta antes; aqui a pessoa confirma o descarte. */
export async function descartarPreenchido(janela: Locator) {
  await janela.getByRole("alertdialog", { name: "Descartar o que foi preenchido?" }).getByRole("button", { name: "Descartar", exact: true }).click();
}

/** Entra no console e devolve o cabeçalho de autorização da sessão, para preparar dados pela API do console. */
export async function entrarComToken(page: Page, dono: Dono) {
  const pedido = page.waitForRequest((r) => r.url().includes("/v1/plataforma/") && !!r.headers().authorization);
  await entrarNoConsole(page, dono.email, dono.segredo);
  return { Authorization: (await pedido).headers().authorization };
}
