import { confirmarAlteracaoDeAcesso, confirmarNoCelular } from "./helpers/acesso";
import { createHash } from "node:crypto";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "./api-url";
import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { conferirNosTemas, semEstouroEmTodas } from "./helpers/layout";
import { sairDaConta, abrirContaNoToque } from "./helpers/navegacao";
import { perfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { proximoCodigoTOTP } from "./helpers/totp";
import { SENHA, entrar, emailUnico } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// YT-04: verificação em duas etapas (TOTP). O código sai do segredo que a própria tela mostra (a chave para digitar), como um aplicativo
// autenticador faria. Roda no computador e em todos os perfis de toque. Cada teste cria a empresa pela API.

async function cadastrar(page: Page, info: TestInfo, nome: string) {
  const email = `dfa.${nome}.${info.project.name}.${Date.now()}@nitrous.test`;
  const r = await cadastrarConfirmado(page.request, base + "/v1/auth/cadastro", { data: { empresa: `Duas Etapas ${nome}`, nome: "Admin 2FA", email, senha: SENHA } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.goto("/");
  await fazerDepois(page);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  return email;
}

async function abrirMenuDuasEtapas(page: Page, info: TestInfo) {
  if (!perfil(info).toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("duas-etapas").click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-duas-etapas").click();
  }
  return page.getByRole("dialog", { name: /Verificação em duas etapas|Ativar a verificação|Desativar/ });
}

test("liga a verificação, entra com o código, usa um código de recuperação e desliga", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = await cadastrar(page, info, "ligar");

  // desligada: a janela explica e oferece ligar
  let modal = await abrirMenuDuasEtapas(page, info);
  await expect(modal.getByText("Desativada", { exact: true })).toBeVisible();
  await conferirNosTemas(page, info, "01-desligada");
  await modal.getByTestId("dfa-ligar").click();

  // passo 1: QR e chave
  modal = page.getByRole("dialog", { name: "Ativar a verificação em duas etapas" });
  await expect(modal.getByAltText("QR code para o aplicativo autenticador")).toBeVisible();
  const chave = (await modal.getByTestId("dfa-chave").innerText()).replace(/\s/g, "");
  expect(chave).toMatch(/^[A-Z2-7]{32}$/);
  await conferirNosTemas(page, info, "02-qr");
  await modal.getByTestId("dfa-continuar").click();

  // passo 2: código errado mostra as tentativas; o certo confere sozinho no 6º dígito
  await modal.getByTestId("dfa-codigo").fill("000000");
  await expect(modal.getByText(/Código incorreto\. Restam 4 tentativas\./)).toBeVisible();
  await conferirNosTemas(page, info, "03-codigo-errado");
  await modal.getByTestId("dfa-codigo").fill(await proximoCodigoTOTP(page, chave));

  // passo 3: códigos de recuperação; só conclui depois de marcar que guardou
  await expect(modal.getByTestId("dfa-codigos")).toBeVisible();
  const codigos = (await modal.getByTestId("dfa-codigos").locator("li span").allInnerTexts()).map((t) => t.trim());
  expect(codigos).toHaveLength(10);
  for (const c of codigos) expect(c).toMatch(/^[A-Z2-9]{4}-[A-Z2-9]{4}$/);
  await expect(modal.getByTestId("dfa-concluir")).toBeDisabled();
  await conferirNosTemas(page, info, "04-codigos");
  await modal.getByTestId("dfa-guardei").check();
  await modal.getByTestId("dfa-concluir").click();
  await expect(page.getByText("Verificação em duas etapas ativada")).toBeVisible();

  // ligada
  modal = await abrirMenuDuasEtapas(page, info);
  await expect(modal.getByText("Ativada", { exact: true })).toBeVisible();
  await expect(modal.getByTestId("dfa-restantes")).toHaveText("10 de 10");
  await conferirNosTemas(page, info, "05-ligada");
  await page.keyboard.press("Escape");

  // entrar: a senha certa pede o código
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { name: "Verificação em duas etapas" })).toBeVisible();
  await conferirNosTemas(page, info, "06-entrar-codigo");
  await page.getByTestId("dfa-codigo").fill("111111");
  await expect(page.getByText(/Código incorreto\. Restam \d tentativas?\./)).toBeVisible();
  await page.getByTestId("dfa-codigo").fill(await proximoCodigoTOTP(page, chave));
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");

  // entrar com um código de recuperação (uma vez só)
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await page.getByTestId("dfa-alternar").click();
  await expect(page.getByRole("heading", { name: "Código de recuperação" })).toBeVisible();
  await conferirNosTemas(page, info, "07-entrar-recuperacao");
  await page.getByTestId("dfa-codigo").fill(codigos[0]);
  await page.getByTestId("dfa-entrar").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  await expect(page.getByText("Você usou um código de recuperação. Restam 9.")).toBeVisible();

  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await page.getByTestId("dfa-alternar").click();
  await page.getByTestId("dfa-codigo").fill(codigos[0]);
  await page.getByTestId("dfa-entrar").click();
  await expect(page.getByText(/Código incorreto/)).toBeVisible();
  // «Trocar» volta ao e-mail e senha
  await page.getByRole("button", { name: "Alterar", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Entre na sua empresa", exact: true })).toBeVisible();

  // desligar pela conta: pede um código (aqui, um de recuperação)
  await entrar(page, email, { exato: true });
  await page.getByTestId("dfa-alternar").click();
  await page.getByTestId("dfa-codigo").fill(codigos[1]);
  await page.getByTestId("dfa-entrar").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  modal = await abrirMenuDuasEtapas(page, info);
  await modal.getByTestId("dfa-desligar").click();
  modal = page.getByRole("dialog", { name: "Desativar a verificação em duas etapas?" });
  await conferirNosTemas(page, info, "08-desligar");
  await modal.getByRole("button", { name: "Usar um código de recuperação" }).click();
  await modal.getByTestId("dfa-codigo").fill(codigos[2]);
  await modal.getByTestId("dfa-acao").click();
  await expect(page.getByText("Verificação em duas etapas desativada")).toBeVisible();

  // sem a verificação, volta a entrar só com e-mail e senha
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
});

async function criarGerente(page: Page, info: TestInfo, adminEmail: string, perms: string[]) {
  const login = await page.request.post(base + "/v1/auth/login?modo=token", { data: { email: adminEmail, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const me = await (await page.request.get(base + "/v1/auth/me", { headers: h })).json();

  const g = await (await page.request.post(base + "/v1/grupos-acesso", { headers: h, data: { nome: "Gerentes", permissoes: perms } })).json();
  const email = emailUnico("dfa.func", info);
  const f = await page.request.post(base + "/v1/funcionarios", {
    headers: h,
    data: { nome: "Gerente Teste", email, lojas: [me.loja_atual.id], horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] }, acesso: { permitir: true, grupo_id: g.id, senha: SENHA } },
  });
  expect(f.ok(), await f.text()).toBeTruthy();
  return email;
}

test("grupo que exige: configura antes de entrar e o administrador redefine", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const adminEmail = await cadastrar(page, info, "grupo");
  const email = await criarGerente(page, info, adminEmail, ["cadastros.clientes.ver"]);

  await page.goto("/configuracoes/grupos");
  await expect(page.getByRole("heading", { level: 1, name: "Grupos de acesso" })).toBeVisible();
  const linha = page.getByRole("row", { name: /Gerentes/ }).or(page.locator(".lista-cartao", { hasText: "Gerentes" })).first();
  await expect(linha).toContainText("Opcional");
  await conferirNosTemas(page, info, "10-grupos-lista");
  await linha.getByRole("button", { name: "Editar", exact: true }).click();
  const edicao = page.getByRole("dialog", { name: "Editar grupo" });
  const bloco = edicao.getByTestId("grupo-exige-2fa");
  await expect(bloco).toContainText("Exigir verificação em duas etapas");
  await conferirNosTemas(page, info, "11-grupo-editar");
  await bloco.getByRole("switch").click();
  await expect(bloco).toContainText("1 de 1 pessoas deste grupo ainda não ativaram a verificação.");
  await edicao.getByRole("button", { name: "Salvar grupo" }).click();
  await confirmarAlteracaoDeAcesso(page);
  await expect(page.getByText("Grupo salvo.")).toBeVisible();
  await expect(linha).toContainText("Exigida");

  // o gerente entra: tem de ligar antes de entrar
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { name: "Ative a verificação para continuar" })).toBeVisible();
  await expect(page.getByAltText("QR code para o aplicativo autenticador")).toBeVisible();
  const chave = (await page.getByTestId("dfa-chave").innerText()).replace(/\s/g, "");
  // na coluna estreita da entrada, a chave não vira um grupo por linha
  expect((await page.getByTestId("dfa-chave").boundingBox())!.width).toBeGreaterThan(150);
  await conferirNosTemas(page, info, "12-obrigatoria");
  await page.getByTestId("dfa-codigo").fill("000000");
  await expect(page.getByText(/Código incorreto/)).toBeVisible();
  await page.getByTestId("dfa-codigo").fill(await proximoCodigoTOTP(page, chave));
  await expect(page.getByTestId("dfa-entrada-codigos")).toBeVisible();
  for (const li of await page.getByTestId("dfa-codigos").locator("li").all()) expect((await li.boundingBox())!.height, "cada código numa linha").toBeLessThan(32);
  await page.getByTestId("dfa-guardei").check();
  await conferirNosTemas(page, info, "13-obrigatoria-codigos");
  await page.getByTestId("dfa-concluir").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Gerente");

  // no menu: ligada e exigida pelo grupo (não deixa desligar)
  let modal = await abrirMenuDuasEtapas(page, info);
  await expect(modal.getByText("O seu grupo")).toBeVisible();
  await expect(modal.getByTestId("dfa-desligar")).toBeDisabled();
  await page.keyboard.press("Escape");

  // o administrador vê quem ligou e redefine
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, adminEmail, { exato: true });
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Admin");
  await page.goto("/configuracoes/grupos");
  await page.getByRole("row", { name: /Gerentes/ }).or(page.locator(".lista-cartao", { hasText: "Gerentes" })).first().getByRole("button", { name: "Visualizar", exact: true }).click();
  modal = page.getByRole("dialog", { name: "Visualizar grupo" });
  await expect(modal.getByTestId("grupo-usuario-2fa")).toHaveText("Ativada");
  await conferirNosTemas(page, info, "14-grupo-ver");
  await modal.getByTestId("grupo-redefinir-2fa").click();
  await page.getByRole("dialog").last().getByRole("button", { name: "Redefinir", exact: true }).click();
  await expect(page.getByText("Verificação de Gerente Teste redefinida")).toBeVisible();
  await expect(modal.getByTestId("grupo-usuario-2fa")).toHaveText("Pendente");
  await page.keyboard.press("Escape");

  // depois de redefinir, o gerente liga de novo no próximo acesso
  await sairDaConta(page, perfil(info).toque);
  await entrar(page, email, { exato: true });
  await expect(page.getByRole("heading", { name: "Ative a verificação para continuar" })).toBeVisible();
});

async function ligarAplicativo(page: Page, info: TestInfo) {
  // liga a verificação pela tela
  let modal = await abrirMenuDuasEtapas(page, info);
  await modal.getByTestId("dfa-ligar").click();
  modal = page.getByRole("dialog", { name: "Ativar a verificação em duas etapas" });
  const chave = (await modal.getByTestId("dfa-chave").innerText()).replace(/\s/g, "");
  await modal.getByTestId("dfa-continuar").click();
  await modal.getByTestId("dfa-codigo").fill(await proximoCodigoTOTP(page, chave));
  await modal.getByTestId("dfa-guardei").check();
  await modal.getByTestId("dfa-concluir").click();
  await expect(page.getByText("Verificação em duas etapas ativada")).toBeVisible();
  return chave;
}

test("OAuth do MCP: pede o código antes de «Conectar aplicativo»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = await cadastrar(page, info, "oauth");
  const api = await apiUrl(page.request);

  const chave = await ligarAplicativo(page, info);

  const r = await page.request.post(api + "/oauth/register", { data: { client_name: "Agente 2FA", redirect_uris: ["http://127.0.0.1:43219/cb"] } });
  expect(r.status()).toBe(201);
  const client = (await r.json()).client_id;
  const verifier = "a".repeat(43);
  const q = new URLSearchParams({ client_id: client, redirect_uri: "http://127.0.0.1:43219/cb", response_type: "code", code_challenge: createHash("sha256").update(verifier).digest("base64url"), code_challenge_method: "S256", resource: api + "/mcp", state: "estado-2fa", scope: "mcp:read" });
  let retorno: URL | undefined;
  await page.route("http://127.0.0.1:43219/cb**", async (route) => {
    retorno = new URL(route.request().url());
    await route.fulfill({ contentType: "text/html", body: "Retorno OAuth recebido" });
  });
  await page.goto(api + "/oauth/authorize?" + q);
  await expect(page.getByTestId("oauth-verificar")).toBeVisible();
  await expect(page.getByRole("button", { name: "Permitir", exact: true })).toHaveCount(0);
  await conferirNosTemas(page, info, "20-oauth-codigo");
  await page.getByTestId("dfa-codigo").fill("000000");
  await expect(page.getByText(/Código incorreto/)).toBeVisible();
  await page.getByTestId("dfa-codigo").fill(await proximoCodigoTOTP(page, chave));
  await expect(page.getByRole("button", { name: "Permitir", exact: true })).toBeVisible();
  await conferirNosTemas(page, info, "21-oauth-permitir");
  await page.getByRole("button", { name: "Permitir", exact: true }).click();
  await expect.poll(() => retorno?.searchParams.get("code")).toBeTruthy();
  expect(retorno!.searchParams.get("state")).toBe("estado-2fa");
  void email;
});

test("emergência: autentica pelo aplicativo, mantém a faixa e exige outra pessoa na revisão", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const dono = await cadastrar(page, info, "emergencia");
  const gerente = await criarGerente(page, info, dono, ["config.seguranca"]);
  const chave = await ligarAplicativo(page, info);
  const endereco = "/configuracoes/seguranca?aba=emergencia";
  await page.goto(endereco);
  const pessoa = page.getByRole("checkbox", { name: "Gerente Teste" });
  await pessoa.check();
  await page.getByTestId("emergencia-salvar-config").click();
  await confirmarNoCelular(page, "Alterar emergência");
  await expect(page.getByText("Configuração da emergência salva.")).toBeVisible();
  await page.reload();
  await expect(pessoa).toBeChecked();

  await page.getByTestId("emergencia-motivo").fill("A equipe precisa recuperar o acesso às vendas.");
  await page.getByTestId("emergencia-codigo").fill(await proximoCodigoTOTP(page, chave));
  await page.getByTestId("emergencia-iniciar").click();
  const faixa = page.getByTestId("faixa-emergencia");
  await expect(faixa).toBeVisible();
  await page.reload();
  await expect(faixa).toContainText("Acesso de emergência");
  await semEstouroEmTodas(page, { larguras: perfil(info).larguras });
  await faixa.getByRole("button", { name: "Encerrar agora" }).click();
  await expect(faixa).toHaveCount(0);
  const linha = page.getByTestId("emergencia-linha");
  await expect(linha).toContainText("Revisão pendente");
  await expect(linha).toContainText("requisições");
  await expect(page.getByTestId("emergencia-revisao")).toHaveCount(0);

  await sairDaConta(page, perfil(info).toque);
  await entrar(page, gerente, { exato: true, titulo: "Gerente" });
  await page.goto(endereco);
  await page.getByTestId("emergencia-revisao").fill("Conferi o relatório e a recuperação de acesso.");
  await expect(page.getByTestId("emergencia-salvar-config")).toHaveCount(0);
  await page.getByRole("button", { name: "Registrar revisão" }).click();
  await expect(linha).toContainText("Revisão de Gerente Teste");
});
