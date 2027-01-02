import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "./api-url";
import { CONSOLE, codigoDoDono, conferirLayout, criarDono, digitarCodigo, entrarNoConsole, irPara } from "./helpers/console";
import { SENHA } from "./helpers/empresa";
import { aplicarTema } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CD-44: a equipe do console. O dono inclui um usuário do ERP da própria empresa, troca o papel e remove; a pessoa vê só as telas do
// papel, sem sino, e perde o acesso na ação seguinte à remoção. Roda no computador e em todos os perfis de toque.

const menu = (page: Page) => page.getByRole("navigation", { name: "Seções do console" });
const botaoMenu = (page: Page) => page.getByRole("button", { name: "Abrir menu" });

/** Telas do menu, abrindo a gaveta quando houver. */
async function conferirMenu(page: Page, telas: string[]) {
  const gaveta = await botaoMenu(page).isVisible();
  if (gaveta) await botaoMenu(page).click();
  // «Visão geral» pode trazer o número de alertas ao lado; «Sair» fecha a lista
  await expect(menu(page).getByRole("link")).toHaveText([...telas, "Sair"].map((t) => new RegExp(`^${t}\\d*$`)));
  if (gaveta) await page.keyboard.press("Escape");
}

async function sessaoDaApi(API: string, request: APIRequestContext, email: string) {
  const r = await request.post(API + "/v1/auth/login?modo=token", { data: { email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return r.json();
}

/** Usuário do ERP na empresa do dono, com a verificação em duas etapas ativada; devolve o segredo. */
async function pessoaDaEmpresa(page: Page, request: APIRequestContext, info: TestInfo, dono: { email: string; segredo: string }, nome: string, email: string, cupom: string) {
  const API = await apiUrl(request);
  const desafio = (await sessaoDaApi(API, request, dono.email)).verificacao.desafio as string;
  const v = await request.post(API + "/v1/auth/2fa/verificar?modo=token", { data: { desafio, codigo: await codigoDoDono(page, dono.segredo) } });
  expect(v.ok(), await v.text()).toBeTruthy();
  const h = { Authorization: `Bearer ${(await v.json()).access_token as string}` };
  const c = await request.post(API + "/v1/plataforma/cupons", { headers: h, data: { tipo: "percentual", percentual: "10", meses: 3, codigo: cupom, motivo: "Cupom para conferir o acesso da equipe" } });
  expect(c.ok(), await c.text()).toBeTruthy();
  const me = await (await request.get(API + "/v1/auth/me", { headers: h })).json();
  const grupo = await request.post(API + "/v1/grupos-acesso", { headers: h, data: { nome: `Equipe ${info.project.name} ${Date.now()}`, permissoes: ["cadastros.clientes.ver"] } });
  expect(grupo.ok(), await grupo.text()).toBeTruthy();
  const f = await request.post(API + "/v1/funcionarios", { headers: h, data: { nome, email, lojas: [me.loja_atual.id], acesso: { permitir: true, grupo_id: (await grupo.json()).id, senha: SENHA } } });
  expect(f.ok(), await f.text()).toBeTruthy();

  const doMembro = { Authorization: `Bearer ${(await sessaoDaApi(API, request, email)).access_token as string}` };
  const ini = await request.post(API + "/v1/auth/2fa/iniciar", { headers: doMembro, data: {} });
  expect(ini.ok(), await ini.text()).toBeTruthy();
  const segredo = (await ini.json()).segredo as string;
  const ativ = await request.post(API + "/v1/auth/2fa/ativar", { headers: doMembro, data: { codigo: await codigoDoDono(page, segredo) } });
  expect(ativ.ok(), await ativ.text()).toBeTruthy();
  return segredo;
}

async function fotografar(page: Page, info: TestInfo, nome: string) {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: `test-results/telas/cd44-${info.project.name}-${nome}-${tema}.png`, animations: "disabled", fullPage: true });
  }
  await aplicarTema(page, "light");
}

test("o dono inclui, altera e remove uma pessoa; a pessoa vê só as telas do papel", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const dono = await criarDono(page, request, info);
  // nome longo e e-mail sem ponto de quebra: a linha não pode estourar em nenhuma largura
  const nome = "Maria Aparecida dos Santos Albuquerque de Vasconcelos Montenegro";
  const email = `equipedoconsole${info.project.name.replace(/-/g, "")}${Date.now()}@nitrous.test`;
  const cupom = `EQ${Date.now()}`;
  const segredo = await pessoaDaEmpresa(page, request, info, dono, nome, email, cupom);

  await entrarNoConsole(page, dono.email, dono.segredo);
  if (!perfil(info).toque) await page.setViewportSize({ width: 1366, height: 768 });
  await irPara(page, "Equipe do console");
  await expect(page.getByRole("heading", { level: 1, name: "Equipe do console" })).toBeVisible();
  await expect(page.getByText("o Nitrous não envia convite")).toBeVisible();

  // e-mail sem usuário na empresa: o erro aparece no campo
  await page.getByRole("button", { name: "Incluir pessoa" }).click();
  const janela = page.getByRole("dialog", { name: "Incluir pessoa na equipe" });
  await janela.getByLabel("E-mail do usuário no ERP").fill("ninguem.equipe@nitrous.test");
  await janela.getByLabel("Papel").selectOption("leitura");
  await janela.getByLabel(/^Motivo/).fill("Acompanhamento da operação do console");
  await janela.getByRole("button", { name: "Incluir pessoa" }).click();
  await expect(janela.getByText("Nenhum usuário ativo com este e-mail na sua empresa")).toBeVisible();
  await janela.getByLabel("E-mail do usuário no ERP").fill(email);
  await janela.getByRole("button", { name: "Incluir pessoa" }).click();
  await expect(janela).toBeHidden();

  const linha = page.getByRole("listitem").filter({ hasText: email });
  await expect(linha).toContainText("Somente leitura");
  await conferirLayout(page, info, "equipe");
  await fotografar(page, info, "equipe");

  // a pessoa, em outro navegador
  const contexto = await contextoDoPerfil(browser, info);
  const outra = await contexto.newPage();
  await entrarNoConsole(outra, email, segredo);
  await expect(outra.getByText("Equipe · Somente leitura")).toHaveCount(1);
  await expect(outra.getByRole("button", { name: /^Avisos/ })).toHaveCount(0);
  await conferirMenu(outra, ["Visão geral", "VPS e serviços", "Banco e backups", "Filas e tarefas", "Integrações", "Página de status", "Uso do produto", "Funil de cadastro"]);
  // endereço de uma tela fora do papel abre a primeira tela permitida
  await outra.goto(CONSOLE + "/#equipe");
  await expect(outra.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
  await outra.goto(CONSOLE + "/#status");
  await expect(outra.getByRole("heading", { level: 1, name: "Página de status" })).toBeVisible();
  await expect(outra.getByRole("button", { name: "Novo incidente" })).toHaveCount(0);

  await linha.getByRole("button", { name: `Alterar papel de ${nome}` }).click();
  const troca = page.getByRole("dialog", { name: `Alterar papel de ${nome}` });
  await troca.getByLabel("Papel").selectOption("suporte");
  await troca.getByLabel(/^Motivo/).fill("Passa a atender os clientes");
  await troca.getByRole("button", { name: "Alterar papel" }).click();
  await expect(troca).toBeHidden();
  await expect(linha).toContainText("Suporte");

  // sem recarregar: a recusa da tela que deixou de ser do papel troca o menu
  await irPara(outra, "Uso do produto");
  await expect(outra.getByRole("heading", { level: 1, name: "Ideias e novas funções" })).toBeVisible();
  await conferirMenu(outra, ["Ideias e novas funções", "Empresas", "Saúde dos clientes", "Implantação das empresas"]);
  await irPara(outra, "Empresas");
  await expect(outra.getByRole("heading", { level: 1, name: "Empresas" })).toBeVisible();
  await expect(outra.getByRole("button", { name: "Nova empresa" })).toHaveCount(0);
  await expect(outra.getByRole("combobox", { name: "Plano" })).toHaveCount(0);
  await conferirLayout(outra, info, "equipe-membro");
  await fotografar(outra, info, "membro");

  // financeiro: vê os cupons sem o código e sem o link
  await linha.getByRole("button", { name: `Alterar papel de ${nome}` }).click();
  await troca.getByLabel("Papel").selectOption("financeiro");
  await troca.getByLabel(/^Motivo/).fill("Passa a acompanhar o financeiro");
  await troca.getByRole("button", { name: "Alterar papel" }).click();
  await expect(troca).toBeHidden();
  await irPara(outra, "Saúde dos clientes");
  await expect(outra.getByText("Equipe · Financeiro")).toHaveCount(1);
  await conferirMenu(outra, ["Planos", "Cupons", "Custos e margem", "Empresas"]);
  await irPara(outra, "Cupons");
  await expect(outra.getByRole("button", { name: /^Abrir cupom/ }).first()).toBeVisible();
  await expect(outra.getByRole("button", { name: /^Copiar link/ })).toHaveCount(0);
  await expect(outra.getByRole("button", { name: "Criar cupom" })).toHaveCount(0);
  await expect(outra.locator(".main")).not.toContainText(cupom);
  await conferirLayout(outra, info, "equipe-cupons");
  await fotografar(outra, info, "cupons");

  await linha.getByRole("button", { name: `Remover ${nome} da equipe` }).click();
  const retirada = page.getByRole("dialog", { name: `Remover ${nome} da equipe` });
  await retirada.getByLabel(/^Motivo/).fill("Fim do período de apoio");
  await retirada.getByRole("button", { name: "Remover" }).click();
  await expect(retirada).toBeHidden();
  await expect(linha).toHaveCount(0);

  await irPara(outra, "Planos");
  await expect(outra.getByRole("heading", { name: "Sem acesso" })).toBeVisible();
  await expect(outra.getByText("Sua conta não tem acesso a este console")).toBeVisible();
  await contexto.close();
});
