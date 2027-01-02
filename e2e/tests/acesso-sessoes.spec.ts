import { confirmarNoCelular, provarPergunta } from "./helpers/acesso";
import { expect, test, type APIRequestContext, type Page, type Route, type TestInfo } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { SENHA, entrar } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// PERM-20: regra de sessão por grupo, aparelhos e sessões de outra pessoa (ver, confiar, bloquear, encerrar) e o aviso de aparelho ainda não
// confiável. Roda no computador e em todos os perfis de toque (o nome acesso-sessoes entra na seleção `toque` do playwright.config.ts).
// O limite de sessões, a corrida de logins e o bloqueio no servidor são do TestAcessoPERM20, em Go.

const GRUPO = "Balcão PERM-20";
const UA_ANDROID = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/126.0.0.0 Mobile Safari/537.36";
const APARELHO = "Chrome em Android";

async function preparar(request: APIRequestContext, info: TestInfo, prefixo: string) {
  const dono = await empresaPorApi(request, { prefixo, empresa: "Aparelhos E2E", nome: "Dono Aparelhos", base }, info);
  const lojas = await dono.get("/lojas");
  const grupo = (await dono.post("/grupos-acesso", { nome: GRUPO, permissoes: ["cadastros.clientes.ver"] })).id as string;
  const colega = `colega.${dono.email}`;
  await dono.post("/funcionarios", {
    nome: "Colega Aparelhos",
    email: colega,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });
  return { dono, grupo, colega };
}

const linhaDe = (page: Page, texto: string) => page.getByRole("row").filter({ hasText: texto }).or(page.locator(".lista-cartoes article").filter({ hasText: texto }));

async function conferirTela(page: Page, info: TestInfo) {
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `rolagem lateral (${tema})` });
  }
}

test("regras de sessão: o administrador grava por grupo e a tela avisa que ainda não valem", async ({ page, request }, info) => {
  const { dono } = await preparar(request, info, "regras-sessao");
  await entrar(page, dono.email, { exato: true, titulo: "Dono" });
  await page.goto("/configuracoes/seguranca?aba=regras");

  await expect(page.getByTestId("regras-sessao-modo")).toContainText("ainda não são aplicadas");
  const regra = page.getByTestId(`regra-${GRUPO}`);
  await expect(regra.getByLabel("Ao exceder o limite")).toHaveCount(0); // sem limite não há o que fazer ao passar dele
  await regra.getByLabel("Máximo de sessões").fill("2");
  await regra.getByLabel("Ao exceder o limite").selectOption("recusar");
  await expect(regra.getByRole("switch", { name: /A própria pessoa pode confirmar/ })).toHaveCount(0);
  await regra.getByRole("switch", { name: `Exigir aparelho confiável: ${GRUPO}` }).click();
  await regra.getByRole("switch", { name: `A própria pessoa pode confirmar: ${GRUPO}` }).click();
  await provarPergunta(page, () => page.getByTestId("regras-sessao-salvar").click(), "Alterar regras", () => dono.get("/configuracoes/sessoes"));
  await expect(page.getByText("Regras de sessão salvas.")).toBeVisible();

  await page.reload();
  await expect(regra.getByLabel("Máximo de sessões")).toHaveValue("2");
  await expect(regra.getByLabel("Ao exceder o limite")).toHaveValue("recusar");
  await expect(regra.getByRole("switch", { name: `Exigir aparelho confiável: ${GRUPO}` })).toHaveAttribute("aria-checked", "true");
  await expect(regra.getByRole("switch", { name: `A própria pessoa pode confirmar: ${GRUPO}` })).toHaveAttribute("aria-checked", "true");
  await conferirTela(page, info);
});

test("aparelhos de outra pessoa: confiar, bloquear, desbloquear e encerrar todas as sessões", async ({ page, request }, info) => {
  const { dono, colega } = await preparar(request, info, "aparelhos");
  const cookie = `nitrous_aparelho=${"e2e".padEnd(43, "x")}`;
  const entrarDoAparelho = () =>
    request.post(base + "/v1/auth/login?modo=token", { data: { email: colega, senha: SENHA }, headers: { "User-Agent": UA_ANDROID, Cookie: cookie } });
  const primeiro = await entrarDoAparelho();
  expect(primeiro.ok(), await primeiro.text()).toBeTruthy();

  await entrar(page, dono.email, { exato: true, titulo: "Dono" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Pessoas" }).click();
  await page.getByTestId("pessoas-busca").fill(colega);
  await linhaDe(page, "Colega Aparelhos").getByRole("button", { name: "Acesso" }).click();
  const bloco = page.getByTestId("ap-sessoes");
  await expect(bloco.getByTestId("ap-sessao")).toHaveCount(1);
  const aparelho = bloco.getByTestId("ap-aparelho");
  await expect(aparelho).toHaveCount(1);
  await expect(aparelho).toContainText(APARELHO);
  if (perfil(info).toque) {
    for (const botao of await bloco.getByRole("button").all()) expect((await botao.boundingBox())!.height).toBeGreaterThanOrEqual(43.5);
  }

  // confiar e retirar
  const colegaId = ((await dono.get("/acesso/pessoas")) as { id: string; email: string }[]).find((u) => u.email === colega)!.id;
  await provarPergunta(page, () => bloco.getByRole("button", { name: `Confiar em ${APARELHO}` }).click(), "Confiar no aparelho", () => dono.get(`/usuarios/${colegaId}/aparelhos`));
  await expect(aparelho).toContainText("Confiável");
  await bloco.getByRole("button", { name: `Retirar a confiança de ${APARELHO}` }).click();
  await confirmarNoCelular(page, "Retirar confiança");
  await expect(aparelho).not.toContainText("Confiável");

  // bloquear pede o motivo, derruba a sessão do aparelho e recusa a próxima entrada por ele
  await bloco.getByRole("button", { name: `Bloquear ${APARELHO}` }).click();
  const janela = page.getByRole("dialog").last();
  await expect(janela.getByRole("button", { name: "Bloquear", exact: true })).toBeDisabled();
  await page.getByTestId("ap-sessao-motivo").fill("Aparelho perdido (teste)");
  await janela.getByRole("button", { name: "Bloquear", exact: true }).click();
  await expect(aparelho).toContainText("Bloqueado");
  await expect(aparelho).toContainText("Aparelho perdido (teste)");
  await expect(bloco.getByTestId("ap-sessao")).toHaveCount(0);
  const recusado = await entrarDoAparelho();
  expect(recusado.status(), await recusado.text()).toBe(403);
  expect(await recusado.text()).toContain("aparelho-bloqueado");

  // desbloquear devolve a entrada; encerrar todas derruba a sessão nova
  await bloco.getByRole("button", { name: `Desbloquear ${APARELHO}` }).click();
  await confirmarNoCelular(page, "Desbloquear aparelho");
  await expect(aparelho).not.toContainText("Bloqueado");
  const volta = await entrarDoAparelho();
  expect(volta.ok(), await volta.text()).toBeTruthy();
  const refresh = ((await volta.json()) as { refresh_token: string }).refresh_token;
  await page.keyboard.press("Escape");
  await linhaDe(page, "Colega Aparelhos").getByRole("button", { name: "Acesso" }).click();
  await expect(bloco.getByTestId("ap-sessao")).toHaveCount(1);
  await bloco.getByRole("button", { name: "Encerrar todas" }).click();
  await page.getByTestId("ap-sessao-motivo").fill("Fim do turno (teste)");
  await page.getByRole("dialog").last().getByRole("button", { name: "Encerrar todas" }).click();
  await expect(bloco.getByTestId("ap-sessao")).toHaveCount(0);
  expect((await request.post(base + "/v1/auth/refresh?modo=token", { data: { refresh_token: refresh } })).status()).toBe(401);
  await conferirTela(page, info);
});

// Sem acesso ao banco da pilha não dá para pôr o módulo em «ativo» (não há tela nem rota para isso): o «quem sou eu» é simulado e o spec
// confere o lado do navegador (o aviso, o código e o «Já confiaram»). O lado do servidor é o do TestAcessoPERM20AparelhoConfiavel.
async function simularRestricao(page: Page) {
  const visto: { restrito: boolean; codigo?: string } = { restrito: true };
  await page.route("**/v1/auth/me", async (route: Route) => {
    const resposta = await route.fetch();
    const eu = (await resposta.json()) as Record<string, unknown>;
    await route.fulfill({ response: resposta, json: { ...eu, aparelho_restrito: visto.restrito, aparelho_confirmavel: visto.restrito } });
  });
  await page.route("**/v1/eu/aparelho/confiar", async (route: Route) => {
    visto.codigo = (route.request().postDataJSON() as { codigo: string }).codigo;
    visto.restrito = false;
    await route.fulfill({ status: 204, body: "" });
  });
  return visto;
}

test("aparelho ainda não confiável: o aviso aparece e some quando o aparelho passa a ser confiável", async ({ page, request }, info) => {
  const { dono, grupo, colega } = await preparar(request, info, "confiavel");
  await dono.put("/configuracoes/sessoes", { grupos: [{ grupo_id: grupo, sessoes_max: 0, exige_confiavel: true, confiar_com_2fa: false }] });
  const real = sqlNoBanco(`UPDATE acesso_config SET modo = '{"config":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`);
  const visto = real ? null : await simularRestricao(page);

  await entrar(page, colega, { exato: true });
  const aviso = page.getByTestId("aviso-aparelho");
  await expect(aviso).toBeVisible();
  await expect(aviso).toContainText("apenas para consulta");
  await conferirTela(page, info);

  if (real) {
    await aviso.getByRole("button", { name: "Verificar novamente" }).click(); // ninguém confiou: continua restrito
    await expect(aviso).toBeVisible();
    const id = ((await dono.get("/acesso/pessoas")) as { id: string; email: string }[]).find((u) => u.email === colega)!.id;
    const aparelhos = (await dono.get(`/usuarios/${id}/aparelhos`)) as { itens: { id: string }[] };
    for (const a of aparelhos.itens) await dono.post(`/usuarios/${id}/aparelhos/${a.id}/confiar`, { confiavel: true });
    // o aviso pode sumir sozinho assim que a lista de aparelhos atualiza (corrida no celular): então não há mais o que tocar, e o fim do teste exige o aviso fora da tela
    await aviso.getByRole("button", { name: "Verificar novamente" }).click({ timeout: 5000 }).catch(() => undefined);
  } else {
    await page.getByTestId("aparelho-codigo").fill("123456");
    await aviso.getByRole("button", { name: "Confirmar aparelho" }).click();
    await expect.poll(() => visto!.codigo).toBe("123456");
  }
  await expect(aviso).toHaveCount(0);
  await semRolagemLateral(page);
});
