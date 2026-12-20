import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// IA-01 / IA-00: o Assistente propõe e só o clique confirma; o teto diário vale. A API do E2E usa o provedor FALSO (NITROUS_AI_FAKE):
// nunca fala com a DeepSeek. Roda no desktop e em todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

test("o Assistente propõe um cadastro, o cartão edita, cancela e confirma; o teto do dia bloqueia", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const sufixo = `${projeto.name}.${Date.now()}`;
  const email = `ia01.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA01", email, { nome: "Admin IA01" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const achar = async (nome: string) => {
    const r = await page.request.get("/v1/clientes", { headers: h, params: { q: nome } });
    return ((await r.json()).items ?? []).filter((c: { nome: string }) => c.nome === nome);
  };

  const botao = page.getByTestId("assistente-ia");
  await expect(botao).toBeVisible();
  await expect(page.getByTestId("assistente-ia-ponto")).toHaveCount(0);
  await botao.click();
  const painel = page.getByTestId("painel-ia");
  await expect(painel).toBeVisible();
  await expect(painel.getByLabel("Gasto de IA hoje")).toContainText("IA hoje");
  await expect(painel.getByText("Confirma antes de agir")).toBeVisible();

  // pede um cadastro: vira cartão, e NADA é gravado antes do clique
  const nome = `Cliente IA ${sufixo}`;
  const campo = painel.getByLabel("Mensagem para o Assistente");
  await campo.fill(`Cadastre o cliente chamado ${nome}`);
  await painel.getByRole("button", { name: "Enviar" }).click();
  const cartao = painel.getByTestId("ia-cartao").first();
  await expect(cartao).toBeVisible();
  await expect(cartao).toHaveAttribute("data-estado", "proposta");
  await expect(cartao.getByText("Criar cliente").first()).toBeVisible();
  await expect(cartao.getByText("Aguardando você")).toBeVisible();
  await expect(cartao.getByText(nome)).toBeVisible();
  expect(await achar(nome)).toHaveLength(0);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  // Editar: o cartão muda sem voltar ao modelo
  await cartao.getByRole("button", { name: "Editar" }).click();
  await cartao.getByLabel("Nome", { exact: true }).fill(nome + " editado");
  await cartao.getByRole("button", { name: "Salvar edição" }).click();
  await expect(cartao.getByText(nome + " editado")).toBeVisible();
  expect(await achar(nome + " editado")).toHaveLength(0);

  // Confirmar: executa pelo mesmo service da tela
  await cartao.getByRole("button", { name: "Confirmar" }).click();
  await expect(cartao).toHaveAttribute("data-estado", "confirmada");
  await expect(cartao.getByText("Feito", { exact: true })).toBeVisible();
  expect(await achar(nome + " editado")).toHaveLength(1);

  // Cancelar: nada é gravado
  const nome2 = `Cliente IA cancelado ${sufixo}`;
  await campo.fill(`Cadastre o cliente chamado ${nome2}`);
  await painel.getByRole("button", { name: "Enviar" }).click();
  const cartao2 = painel.getByTestId("ia-cartao").nth(1);
  await expect(cartao2).toHaveAttribute("data-estado", "proposta");
  // IA-V2-02: a conversa que continua reaproveita o cache de prompt, e a taxa de acerto aparece junto do gasto
  await expect(painel.getByTestId("ia-cache")).toHaveText(/Cache de prompt hoje\s*[1-9]\d*% da entrada/);
  await expect(page.getByTestId("assistente-ia-ponto")).toBeVisible(); // há ação esperando
  await cartao2.getByRole("button", { name: "Cancelar" }).click();
  await expect(cartao2).toHaveAttribute("data-estado", "cancelada");
  await expect(cartao2.getByText("Cancelado. Nada foi gravado.")).toBeVisible();
  expect(await achar(nome2)).toHaveLength(0);

  // o Sino e o Assistente são exclusivos
  // (no celular o Assistente é tela cheia e cobre o cabeçalho, então o toque no Sino não chega a ele: dispara o clique direto no Sino)
  if (await page.getByTestId("painel-ia").getAttribute("data-cheia") === "1") await page.getByTestId("sino").dispatchEvent("click");
  else await page.getByTestId("sino").click({ force: toque });
  await expect(page.getByTestId("painel-ia")).toHaveCount(0);

  if (!toque) {
    // Ctrl J abre e fecha; a busca Ctrl K leva a frase ao Assistente
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+j");
    await expect(page.getByTestId("painel-ia")).toBeVisible();
    await page.keyboard.press("Control+j");
    await expect(page.getByTestId("painel-ia")).toHaveCount(0);
    // a ajuda também é exclusiva com o Assistente
    await page.getByRole("button", { name: "Ajuda", exact: true }).click();
    await page.keyboard.press("Control+j");
    await expect(page.getByTestId("painel-ia")).toBeVisible();
    await expect(page.getByRole("complementary", { name: "Ajuda" })).toBeHidden();
    await page.keyboard.press("Control+j");
    const nome3 = `Cliente IA busca ${sufixo}`;
    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Busca global" }).fill(`Cadastre o cliente chamado ${nome3}`);
    await page.getByText(/^Pedir ao Assistente: /).click();
    await expect(page.getByTestId("ia-cartao").first()).toContainText(nome3);
    await page.getByTestId("ia-cartao").first().getByRole("button", { name: "Cancelar" }).click();
  }

  // teto do dia: com o teto zerado o Assistente explica; os comandos simples seguem (CO-01) e Enviar espera texto
  const teto = await page.request.put("/v1/ia/config", { headers: h, data: { ligada: true, teto_microusd: 0, reserva_resumo_microusd: 0 } });
  expect(teto.ok(), await teto.text()).toBeTruthy();
  await page.reload();
  await page.getByTestId("assistente-ia").click();
  const painel2 = page.getByTestId("painel-ia");
  await expect(painel2.getByText(/O teto de IA de hoje acabou/)).toBeVisible();
  await expect(painel2.getByText(/Os comandos simples seguem funcionando/)).toBeVisible();
  await expect(painel2.getByLabel("Mensagem para o Assistente")).toBeEnabled();
  await expect(painel2.getByRole("button", { name: "Enviar" })).toBeDisabled();
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await context.close();
});

// IA-V2-05: com o recurso «stream» ligado, o texto aparece aos poucos, dá para parar no meio e a resposta completa chega igual. Provedor FALSO.
test("a resposta do Assistente chega em tempo real e pode ser interrompida", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = `iav205.${testInfo.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA V205", email, { nome: "Admin IA V205" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.put("/v1/ia/recursos", { headers: h, data: { ligados: ["stream"] } })).ok()).toBeTruthy();

  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  const campo = painel.getByLabel("Mensagem para o Assistente");

  // o texto cresce aos poucos e o botão «Parar» fica à mão; parar mantém o que já chegou
  await campo.fill("Me dê um texto longo");
  await painel.getByRole("button", { name: "Enviar" }).click();
  const parcial = painel.getByTestId("ia-parcial");
  await expect(parcial).toContainText("palavra1");
  await expect(parcial).not.toContainText("palavra60");
  const parar = painel.getByTestId("ia-parar");
  await expect(parar).toBeVisible();
  const caixa = await parar.boundingBox();
  if (toque && caixa) expect(Math.min(caixa.width, caixa.height)).toBeGreaterThanOrEqual(43);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await parar.click();
  await expect(painel.getByText("(resposta interrompida)")).toBeVisible();
  await expect(painel.getByTestId("ia-parcial")).toHaveCount(0);

  // sem parar: a resposta inteira chega e fica na conversa
  await campo.fill("Outro texto longo");
  await painel.getByRole("button", { name: "Enviar" }).click();
  await expect(painel.getByText("palavra60")).toBeVisible({ timeout: 20_000 });
  await expect(painel.getByTestId("ia-parcial")).toHaveCount(0);
});
